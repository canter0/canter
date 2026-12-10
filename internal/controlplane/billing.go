package controlplane

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/canter0/canter/pricing"
	"github.com/jackc/pgx/v5"
)

type BillingState struct {
	Checkout             *billingCheckoutSummary `json:"checkout,omitempty"`
	ProviderUnavailable  bool                    `json:"providerUnavailable,omitempty"`
	MeteringIssue        string                  `json:"meteringIssue,omitempty"`
	MeteredAt            *time.Time              `json:"meteredAt,omitempty"`
	PendingPlanID        string                  `json:"pendingPlanId,omitempty"`
	PendingPlanAt        *time.Time              `json:"pendingPlanAt,omitempty"`
	PaymentMethod        *BillingPaymentMethod   `json:"paymentMethod"`
	PaymentReady         bool                    `json:"paymentReady"`
	Usage                BillingUsage            `json:"usage"`
	HasBillingAccount    bool                    `json:"hasBillingAccount"`
	PlanID               string                  `json:"planId"`
	Status               string                  `json:"status"`
	CheckoutEnabled      bool                    `json:"checkoutEnabled"`
	PeriodStart          *time.Time              `json:"periodStart"`
	PeriodEnd            *time.Time              `json:"periodEnd"`
	CancelAtPeriodEnd    bool                    `json:"cancelAtPeriodEnd"`
	Bill                 pricing.Bill            `json:"bill"`
	PendingEvents        int                     `json:"pendingEvents"`
	ReconciliationEvents int                     `json:"reconciliationEvents"`
}

func (s *Store) billingState(ctx context.Context, workspace string) (BillingState, error) {
	out := BillingState{PlanID: "payg", Status: "not_started"}
	var subscription string
	err := s.pool.QueryRow(ctx, `SELECT plan_id,status,COALESCE(subscription_id,''),period_start,period_end,cancel_at_period_end,customer_id IS NOT NULL FROM workspace_billing WHERE workspace_id=$1`, workspace).Scan(&out.PlanID, &out.Status, &subscription, &out.PeriodStart, &out.PeriodEnd, &out.CancelAtPeriodEnd, &out.HasBillingAccount)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	var usage int64
	if out.PeriodStart != nil && out.PeriodEnd != nil {
		err = s.pool.QueryRow(ctx, `SELECT COALESCE(SUM(amount_cents),0),COUNT(*) FILTER(WHERE sent_at IS NULL),COUNT(*) FILTER(WHERE needs_reconciliation) FROM billing_usage_events WHERE workspace_id=$1 AND subscription_id=$2 AND occurred_at>=$3 AND occurred_at<$4`, workspace, subscription, out.PeriodStart, out.PeriodEnd).Scan(&usage, &out.PendingEvents, &out.ReconciliationEvents)
		if err != nil {
			return out, err
		}
	}
	err = s.pool.QueryRow(ctx, `SELECT succeeded_at,issue FROM billing_collection_status WHERE workspace_id=$1`, workspace).Scan(&out.MeteredAt, &out.MeteringIssue)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	out.Bill, err = pricing.Calculate(out.PlanID, usage)
	if err != nil {
		return out, err
	}
	out.Usage, err = s.billingUsage(ctx, workspace, subscription, out)
	return out, err
}

func (h *HTTPServer) billingPublic(w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) == 2 && parts[0] == "checkout-return" && r.Method == http.MethodGet {
		h.billingCheckoutReturn(w, r, parts[1])
		return
	}
	if len(parts) == 1 && parts[0] == "plans" && r.Method == http.MethodGet {
		catalog := pricing.Current()
		writeJSON(w, http.StatusOK, map[string]any{"catalog": catalog, "checkoutEnabled": h.config.Billing.Ready()})
		return
	}
	if len(parts) == 1 && parts[0] == "webhook" && r.Method == http.MethodPost {
		h.billingWebhook(w, r)
		return
	}
	if len(parts) == 1 && parts[0] == "usage" && r.Method == http.MethodPost {
		b := h.config.Billing
		if !b.Ready() {
			writeError(w, http.StatusServiceUnavailable, fmt.Errorf("billing is not enabled"))
			return
		}
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(token), []byte(b.Config.IngestToken)) != 1 {
			writeStoreError(w, ErrUnauthorized)
			return
		}
		var event BillingUsageEvent
		if !decodeLimit(w, r, &event, 16<<10) {
			return
		}
		if err := h.service.Store.RecordBillingUsage(r.Context(), event); err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "queued", "id": event.ID})
		return
	}
	writeError(w, http.StatusNotFound, ErrNotFound)
}

func (h *HTTPServer) workspaceBilling(w http.ResponseWriter, r *http.Request, p Principal, workspace string, parts []string) {
	if len(parts) == 0 && r.Method == http.MethodGet {
		w.Header().Set("Cache-Control", "no-store")
		enabled := h.config.Billing.Ready()
		var checkout *billingCheckoutSummary
		if enabled && p.Account != nil && p.Installation == nil && r.Header.Get("Authorization") == "" {
			role, err := h.service.Store.Membership(r.Context(), p.Account.ID, workspace)
			if err != nil {
				writeStoreError(w, err)
				return
			}
			if role == "owner" {
				checkout, err = h.readBillingCheckout(r.Context(), workspace)
				if err != nil {
					writeStoreError(w, err)
					return
				}
			}
		}
		state, err := h.service.Store.billingState(r.Context(), workspace)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		state.CheckoutEnabled = enabled
		state.Checkout = checkout
		if state.CheckoutEnabled && state.HasBillingAccount {
			state.PaymentMethod, state.PaymentReady, err = h.service.Store.billingPaymentReadiness(r.Context(), workspace, h.config.Billing)
			if err != nil {
				state.ProviderUnavailable = true
			}
		}
		if state.CheckoutEnabled && state.Status == "active" && !state.ProviderUnavailable {
			state.PendingPlanID, state.PendingPlanAt, err = h.pendingBillingPlan(r.Context(), workspace)
			if err != nil {
				state.ProviderUnavailable = true
			}
		}
		writeJSON(w, http.StatusOK, state)
		return
	}
	// Payment authority is always human-owned, even if a request also supplies
	// a bearer header. Enforce Origin here as well as at the general boundary.
	if r.Method != http.MethodPost {
		methodNotAllowed(w)
		return
	}
	if p.Account == nil || p.Installation != nil || r.Header.Get("Authorization") != "" || !h.trustedHumanOrigin(r) {
		writeStoreError(w, ErrForbidden)
		return
	}
	role, err := h.service.Store.Membership(r.Context(), p.Account.ID, workspace)
	if err != nil || role != "owner" {
		writeStoreError(w, ErrForbidden)
		return
	}
	if !h.config.Billing.Ready() {
		writeError(w, http.StatusServiceUnavailable, fmt.Errorf("Payments are not open yet. No subscription has been started."))
		return
	}
	if len(parts) == 1 && parts[0] == "checkout" {
		var request billingCheckoutRequest
		if !decodeLimit(w, r, &request, 4096) {
			return
		}
		if request.PlanID == "" {
			request.PlanID = "payg"
		}
		if _, ok := pricing.Find(request.PlanID); !ok {
			writeError(w, http.StatusBadRequest, fmt.Errorf("unknown billing plan"))
			return
		}
		address, err := h.startBillingCheckout(r.Context(), workspace, p.Account.Email, request)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, map[string]string{"url": address})
		return
	}
	if len(parts) == 1 && parts[0] == "plan-change" {
		var input struct {
			PlanID    string `json:"planId"`
			PeriodEnd int64  `json:"periodEnd"`
		}
		if !decodeLimit(w, r, &input, 4096) {
			return
		}
		if _, ok := pricing.Find(input.PlanID); !ok {
			writeError(w, http.StatusBadRequest, fmt.Errorf("unknown billing plan"))
			return
		}
		if err := h.changeBillingPlan(r.Context(), workspace, input.PlanID, input.PeriodEnd); err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"scheduled": true})
		return
	}
	if len(parts) == 1 && parts[0] == "portal" {
		var customer string
		err := h.service.Store.pool.QueryRow(r.Context(), `SELECT customer_id FROM workspace_billing WHERE workspace_id=$1 AND customer_id IS NOT NULL`, workspace).Scan(&customer)
		if err != nil {
			writeStoreError(w, ErrNotFound)
			return
		}
		var result struct {
			URL string `json:"url"`
		}
		err = h.config.Billing.request(r.Context(), http.MethodPost, "/v1/billing_portal/sessions", url.Values{"customer": {customer}, "configuration": {h.config.Billing.Config.PortalConfigurationID}, "return_url": {strings.TrimRight(h.config.PublicURL, "/") + "/app/billing"}}, "", &result)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, result)
		return
	}
	writeError(w, http.StatusNotFound, ErrNotFound)
}

func (h *HTTPServer) billingWebhook(w http.ResponseWriter, r *http.Request) {
	b := h.config.Billing
	if b == nil || b.Config.WebhookSecret == "" {
		writeError(w, http.StatusServiceUnavailable, fmt.Errorf("billing webhook not configured"))
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid webhook body"))
		return
	}
	if !verifyBillingSignature(raw, r.Header.Get("Stripe-Signature"), b.Config.WebhookSecret, time.Now()) {
		writeStoreError(w, ErrUnauthorized)
		return
	}
	var event struct {
		ID   string `json:"id"`
		Type string `json:"type"`
		Data struct {
			Object struct {
				Mode              string `json:"mode"`
				Customer          string `json:"customer"`
				ID                string `json:"id"`
				Status            string `json:"status"`
				AmountPaid        int64  `json:"amount_paid"`
				Currency          string `json:"currency"`
				StatusTransitions struct {
					PaidAt int64 `json:"paid_at"`
				} `json:"status_transitions"`
			} `json:"object"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &event) != nil || event.ID == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid webhook event"))
		return
	}
	// CLI card-setup sessions are reconciled by the bound browser session, not
	// by subscription processing. A setup-mode completion must never reach the
	// subscription path.
	if event.Type == "checkout.session.completed" && event.Data.Object.Mode == "setup" {
		writeJSON(w, http.StatusOK, map[string]bool{"received": true})
		return
	}
	switch event.Type {
	case "checkout.session.completed", "customer.subscription.created", "customer.subscription.updated", "customer.subscription.deleted", "invoice.paid", "invoice.payment_failed":
	default:
		writeJSON(w, http.StatusOK, map[string]bool{"received": true})
		return
	}
	if event.Data.Object.Customer == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("missing billing customer"))
		return
	}
	tx, err := h.service.Store.pool.Begin(r.Context())
	if err != nil {
		writeStoreError(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	result, err := tx.Exec(r.Context(), `INSERT INTO billing_webhook_events(id) VALUES($1) ON CONFLICT DO NOTHING`, event.ID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if result.RowsAffected() == 0 {
		writeJSON(w, http.StatusOK, map[string]bool{"received": true})
		return
	}
	var workspace string
	err = tx.QueryRow(r.Context(), `SELECT workspace_id FROM workspace_billing WHERE customer_id=$1 FOR UPDATE`, event.Data.Object.Customer).Scan(&workspace)
	if errors.Is(err, pgx.ErrNoRows) {
		// A shared Stripe account also delivers Autodisc events. Ignore customers
		// outside this application's durable association; never import them.
		if err = tx.Commit(r.Context()); err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"received": true})
		return
	}
	if err != nil {
		writeStoreError(w, err)
		return
	}
	// Count actual positive settled invoices once, independently of the current
	// subscription state. Usage, checkout completion and zero-dollar invoices
	// are not payment conversions. The event's signature was verified above.
	invoice := event.Data.Object
	if event.Type == "invoice.paid" && invoice.ID != "" && invoice.Status == "paid" && invoice.AmountPaid > 0 && strings.EqualFold(invoice.Currency, pricing.Current().Currency) && invoice.StatusTransitions.PaidAt > 0 {
		if _, err = tx.Exec(r.Context(), `INSERT INTO billing_paid_invoices(invoice_id,workspace_id,amount_paid,currency,paid_at) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, invoice.ID, workspace, invoice.AmountPaid, strings.ToLower(invoice.Currency), time.Unix(invoice.StatusTransitions.PaidAt, 0)); err != nil {
			writeStoreError(w, err)
			return
		}
	}
	// Replayed or out-of-order events always apply current provider state.
	current, _, err := b.currentBillingSubscription(r.Context(), event.Data.Object.Customer, "")
	if err == nil {
		err = b.applyBillingSubscription(r.Context(), tx, workspace, current)
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"received": true})
}

type BillingUsageEvent struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspaceId"`
	AmountCents int64     `json:"amountCents"`
	Resource    string    `json:"resource"`
	RateVersion string    `json:"rateVersion"`
	OccurredAt  time.Time `json:"occurredAt"`
}

// RecordBillingUsage accepts already-rated usage only from the trusted producer.
// No human/agent API can set amounts, grant credits, or mark a plan paid.
func (s *Store) RecordBillingUsage(ctx context.Context, e BillingUsageEvent) error {
	if len(e.ID) < 8 || len(e.ID) > 100 || e.AmountCents <= 0 || e.AmountCents > 100_000_000 || strings.TrimSpace(e.Resource) == "" || len(e.Resource) > 200 || strings.TrimSpace(e.RateVersion) == "" || len(e.RateVersion) > 100 || e.OccurredAt.IsZero() || e.OccurredAt.After(s.now().Add(time.Minute)) || e.OccurredAt.Before(s.now().Add(-34*24*time.Hour)) {
		return fmt.Errorf("invalid usage event")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var customer, subscription, status string
	var start, end *time.Time
	err = tx.QueryRow(ctx, `SELECT COALESCE(customer_id,''),COALESCE(subscription_id,''),status,period_start,period_end FROM workspace_billing WHERE workspace_id=$1 FOR UPDATE`, e.WorkspaceID).Scan(&customer, &subscription, &status, &start, &end)
	if err != nil {
		return err
	}
	// Resolve a retry before checking the current period: a previously accepted
	// event remains a successful retry after the billing cycle has advanced.
	var existing BillingUsageEvent
	err = tx.QueryRow(ctx, `SELECT workspace_id,amount_cents,resource,rate_version,occurred_at FROM billing_usage_events WHERE id=$1`, e.ID).Scan(&existing.WorkspaceID, &existing.AmountCents, &existing.Resource, &existing.RateVersion, &existing.OccurredAt)
	if err == nil {
		if existing.WorkspaceID != e.WorkspaceID || existing.AmountCents != e.AmountCents || existing.Resource != e.Resource || existing.RateVersion != e.RateVersion || !existing.OccurredAt.Equal(e.OccurredAt.Truncate(time.Microsecond)) {
			return ErrConflict
		}
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if status != "active" || customer == "" || subscription == "" || start == nil || end == nil || e.OccurredAt.Before(*start) || !e.OccurredAt.Before(*end) {
		return fmt.Errorf("%w: usage must belong to an active paid billing period", ErrConflict)
	}
	_, err = tx.Exec(ctx, `INSERT INTO billing_usage_events(id,workspace_id,customer_id,subscription_id,amount_cents,resource,rate_version,occurred_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, e.ID, e.WorkspaceID, customer, subscription, e.AmountCents, e.Resource, e.RateVersion, e.OccurredAt)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (b *BillingGateway) DispatchUsage(ctx context.Context, s *Store) error {
	if !b.Ready() {
		return nil
	}
	if err := b.ValidatePrices(ctx); err != nil {
		return err
	}
	// A durable first-attempt timestamp bounds provider deduplication. Events
	// whose result is uncertain for 23 hours require reconciliation, not replay.
	_, err := s.pool.Exec(ctx, `UPDATE billing_usage_events SET needs_reconciliation=true WHERE sent_at IS NULL AND first_attempt_at < now()-interval '23 hours'`)
	if err != nil {
		return err
	}
	for i := 0; i < 100; i++ {
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return err
		}
		var id, customer string
		var amount int64
		var occurred time.Time
		err = tx.QueryRow(ctx, `SELECT id,customer_id,amount_cents,occurred_at FROM billing_usage_events WHERE sent_at IS NULL AND NOT needs_reconciliation ORDER BY created_at FOR UPDATE SKIP LOCKED LIMIT 1`).Scan(&id, &customer, &amount, &occurred)
		if errors.Is(err, pgx.ErrNoRows) {
			tx.Rollback(ctx)
			return nil
		}
		if err != nil {
			tx.Rollback(ctx)
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE billing_usage_events SET first_attempt_at=COALESCE(first_attempt_at,now()) WHERE id=$1`, id)
		if err != nil {
			tx.Rollback(ctx)
			return err
		}
		if err = tx.Commit(ctx); err != nil {
			return err
		}
		// Multiple dispatchers may attempt the same event; Stripe's stable
		// identifier and idempotency key make those concurrent retries safe.
		values := url.Values{"event_name": {b.Config.MeterEventName}, "identifier": {id}, "payload[stripe_customer_id]": {customer}, "payload[value]": {strconv.FormatInt(amount, 10)}, "timestamp": {strconv.FormatInt(occurred.Unix(), 10)}}
		if err = b.request(ctx, http.MethodPost, "/v1/billing/meter_events", values, "canter-usage-"+id, nil); err != nil {
			return err
		}
		if _, err = s.pool.Exec(ctx, `UPDATE billing_usage_events SET sent_at=now() WHERE id=$1 AND sent_at IS NULL`, id); err != nil {
			return err
		}
	}
	return nil
}
