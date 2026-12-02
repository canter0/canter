package controlplane

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Stripe API v1 can prune idempotency keys after 24 hours. Keep a margin for
// clock skew and never replay an unresolved create outside this window.
const checkoutReplayWindow = 23 * time.Hour

type billingCheckoutSummary struct {
	ID        string     `json:"id"`
	PlanID    string     `json:"planId"`
	Status    string     `json:"status"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
}

type billingCheckoutAttempt struct {
	id, plan, phase, sessionID, parameters, email string
	startedAt, expiresAt                          *time.Time
}

func (a billingCheckoutAttempt) summary(status string) *billingCheckoutSummary {
	return &billingCheckoutSummary{ID: a.id, PlanID: a.plan, Status: status, ExpiresAt: a.expiresAt}
}

type stripeCheckoutSession struct {
	ID           string            `json:"id"`
	URL          string            `json:"url"`
	Status       string            `json:"status"`
	Customer     string            `json:"customer"`
	Reference    string            `json:"client_reference_id"`
	Subscription string            `json:"subscription"`
	Expires      int64             `json:"expires_at"`
	Metadata     map[string]string `json:"metadata"`
}

func (a billingCheckoutAttempt) matches(session stripeCheckoutSession, workspace, customer string) bool {
	if session.ID == "" || session.Customer != customer || session.Reference != workspace {
		return false
	}
	if a.sessionID != "" && a.sessionID != session.ID {
		return false
	}
	return a.parameters == "" || (session.Metadata["canter_checkout_intent"] == a.id && session.Metadata["canter_plan"] == a.plan)
}

type billingCheckoutRequest struct {
	PlanID    string `json:"planId"`
	ResumeID  string `json:"attemptId"`
	ReplaceID string `json:"replaceAttemptId"`
}

type billingCheckoutResult struct {
	summary *billingCheckoutSummary
	url     string
	advance bool
}

// The browser return is a lookup, never evidence of payment. Scope it to a
// current owner before returning the organization that started Checkout.
func (h *HTTPServer) billingCheckoutReturn(w http.ResponseWriter, r *http.Request, intent string) {
	w.Header().Set("Cache-Control", "no-store")
	p, err := h.human(r)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	var workspace string
	err = h.service.Store.pool.QueryRow(r.Context(), `SELECT b.workspace_id
		FROM workspace_billing b JOIN memberships m ON m.workspace_id=b.workspace_id
		WHERE b.checkout_intent_id=$1 AND m.account_id=$2 AND m.role='owner'`, intent, p.Account.ID).Scan(&workspace)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"workspaceId": workspace})
}

func (h *HTTPServer) readBillingCheckout(ctx context.Context, workspace string) (*billingCheckoutSummary, error) {
	// Ordinary Billing reads don't lock workspaces without a pending attempt.
	var attempt billingCheckoutAttempt
	err := h.service.Store.pool.QueryRow(ctx, `SELECT checkout_intent_id,checkout_plan,checkout_phase,checkout_expires_at
		FROM workspace_billing WHERE workspace_id=$1 AND checkout_phase IN ('pending','expired')`, workspace).
		Scan(&attempt.id, &attempt.plan, &attempt.phase, &attempt.expiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if attempt.phase == "expired" {
		return attempt.summary("expired"), nil
	}

	check, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	result, err := h.billingCheckoutStep(check, workspace, "", billingCheckoutRequest{})
	if err != nil {
		// The attempt is still durable if Stripe or the status check is unavailable.
		return attempt.summary("checking"), nil
	}
	return result.summary, nil
}

func (h *HTTPServer) startBillingCheckout(ctx context.Context, workspace, email string, request billingCheckoutRequest) (string, error) {
	if err := h.config.Billing.ValidatePrices(ctx); err != nil {
		return "", err
	}
	if request.PlanID == "pro" && h.config.Billing.Config.ProPriceID == "" {
		return "", fmt.Errorf("%w: Pro is not configured", ErrConflict)
	}
	// Each advance commits exactly one transition before proceeding: expire the
	// old attempt, record the new intent, or link the Stripe customer.
	for range 4 {
		result, err := h.billingCheckoutStep(ctx, workspace, email, request)
		if err != nil || result.url != "" {
			return result.url, err
		}
		if !result.advance {
			return "", fmt.Errorf("%w: Canter is checking the existing checkout. Refresh Billing for its status.", ErrConflict)
		}
	}
	return "", fmt.Errorf("%w: checkout changed during your request. Refresh Billing and try again.", ErrConflict)
}

func (h *HTTPServer) billingCheckoutStep(ctx context.Context, workspace, email string, request billingCheckoutRequest) (billingCheckoutResult, error) {
	plan := request.PlanID
	b := h.config.Billing
	store := h.service.Store
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return billingCheckoutResult{}, err
	}
	defer tx.Rollback(ctx)
	if plan != "" {
		if _, err = tx.Exec(ctx, `INSERT INTO workspace_billing(workspace_id) VALUES($1) ON CONFLICT DO NOTHING`, workspace); err != nil {
			return billingCheckoutResult{}, err
		}
	}
	var customer string
	var a billingCheckoutAttempt
	err = tx.QueryRow(ctx, `SELECT COALESCE(customer_id,''),checkout_intent_id,checkout_plan,checkout_phase,checkout_id,
		checkout_parameters,checkout_customer_email,checkout_started_at,checkout_expires_at
		FROM workspace_billing WHERE workspace_id=$1 FOR UPDATE`, workspace).
		Scan(&customer, &a.id, &a.plan, &a.phase, &a.sessionID, &a.parameters, &a.email, &a.startedAt, &a.expiresAt)
	if err != nil {
		return billingCheckoutResult{}, err
	}
	if request.ResumeID != "" && (a.id != request.ResumeID || a.plan != plan || a.phase != "pending") {
		return billingCheckoutResult{}, fmt.Errorf("%w: checkout changed. Refresh Billing before continuing.", ErrConflict)
	}
	if a.phase != "pending" {
		if plan == "" {
			if a.phase == "expired" {
				return billingCheckoutResult{summary: a.summary("expired")}, nil
			}
			return billingCheckoutResult{}, nil
		}
		if request.ReplaceID != "" && request.ReplaceID != a.id {
			return billingCheckoutResult{}, fmt.Errorf("%w: checkout changed. Refresh Billing before switching plans.", ErrConflict)
		}
		if err = b.checkForExistingCheckout(ctx, workspace, customer); err != nil {
			return billingCheckoutResult{}, err
		}
		id, err := newID("chk_")
		if err != nil {
			return billingCheckoutResult{}, err
		}
		params := h.billingCheckoutParameters(workspace, plan, id)
		_, err = tx.Exec(ctx, `UPDATE workspace_billing SET checkout_intent_id=$2,checkout_plan=$3,checkout_parameters=$4,checkout_customer_email=$5,
			checkout_started_at=$6,checkout_phase='pending',checkout_id='',checkout_url='',checkout_expires_at=NULL,
			checkout_attempt=checkout_attempt+1,updated_at=now() WHERE workspace_id=$1`, workspace, id, plan, params.Encode(), email, store.now())
		if err != nil {
			return billingCheckoutResult{}, err
		}
		return billingCheckoutResult{advance: true}, tx.Commit(ctx)
	}

	replaying := a.startedAt != nil && store.now().Before(a.startedAt.Add(checkoutReplayWindow))
	unresolved := "checking"
	if !replaying {
		unresolved = "needs_review"
	}
	samePlan := plan == a.plan
	if customer == "" {
		if !samePlan || !replaying {
			return billingCheckoutResult{summary: a.summary(unresolved)}, nil
		}
		var result struct {
			ID string `json:"id"`
		}
		if err = b.request(ctx, http.MethodPost, "/v1/customers", url.Values{
			"email": {a.email}, "metadata[canter_workspace_id]": {workspace},
		}, "canter-customer-"+workspace, &result); err != nil {
			return billingCheckoutResult{}, fmt.Errorf("%w: Canter could not confirm the billing account. Refresh Billing and try again.", ErrConflict)
		}
		if result.ID == "" {
			return billingCheckoutResult{}, fmt.Errorf("%w: payment provider returned an incomplete customer", ErrConflict)
		}
		if _, err = tx.Exec(ctx, `UPDATE workspace_billing SET customer_id=$2,checkout_customer_email='',updated_at=now() WHERE workspace_id=$1`, workspace, result.ID); err != nil {
			return billingCheckoutResult{}, err
		}
		return billingCheckoutResult{advance: true}, tx.Commit(ctx)
	}

	session, err := b.findBillingCheckout(ctx, workspace, customer, a)
	if err != nil {
		return billingCheckoutResult{}, err
	}
	if session == nil {
		if !samePlan || !replaying {
			return billingCheckoutResult{summary: a.summary(unresolved)}, nil
		}
		if err = b.checkForExistingCheckout(ctx, workspace, customer); err != nil {
			return billingCheckoutResult{}, err
		}
		params, err := url.ParseQuery(a.parameters)
		if err != nil || len(params) == 0 {
			return billingCheckoutResult{}, fmt.Errorf("%w: checkout needs reconciliation", ErrConflict)
		}
		params.Set("customer", customer)
		var created stripeCheckoutSession
		// A cached 500 still uses this identity. A later status read can recover
		// an object created by Stripe, and never assumes a missing object is final.
		if err = b.request(ctx, http.MethodPost, "/v1/checkout/sessions", params, "canter-checkout-"+a.id, &created); err != nil {
			return billingCheckoutResult{}, fmt.Errorf("%w: Canter could not confirm checkout. Refresh Billing before starting again.", ErrConflict)
		}
		if !a.matches(created, workspace, customer) {
			return billingCheckoutResult{}, fmt.Errorf("%w: checkout does not match this billing attempt", ErrConflict)
		}
		session = &created
	}
	if session.Status == "open" && plan != "" && !samePlan {
		if request.ReplaceID != a.id {
			return billingCheckoutResult{}, fmt.Errorf("%w: there is an open checkout for another plan. Refresh Billing to resume or switch it.", ErrConflict)
		}
		// A payment can finish between the read and expire call. Confirm the
		// terminal state with Stripe before allowing a replacement.
		path := "/v1/checkout/sessions/" + url.PathEscape(session.ID)
		_ = b.request(ctx, http.MethodPost, path+"/expire", nil, "", nil)
		if err = b.request(ctx, http.MethodGet, path, nil, "", session); err != nil {
			return billingCheckoutResult{}, err
		}
		if !a.matches(*session, workspace, customer) {
			return billingCheckoutResult{}, fmt.Errorf("%w: checkout does not match this billing attempt", ErrConflict)
		}
	}

	switch session.Status {
	case "open":
		if session.Expires <= 0 {
			return billingCheckoutResult{}, fmt.Errorf("%w: payment provider returned an incomplete checkout", ErrConflict)
		}
		expires := time.Unix(session.Expires, 0)
		if a.sessionID != session.ID || a.expiresAt == nil || !a.expiresAt.Equal(expires) {
			if _, err = tx.Exec(ctx, `UPDATE workspace_billing SET checkout_id=$2,checkout_expires_at=$3,checkout_url=$4,updated_at=now()
				WHERE workspace_id=$1`, workspace, session.ID, expires, session.URL); err != nil {
				return billingCheckoutResult{}, err
			}
			a.expiresAt = &expires
		}
		result := billingCheckoutResult{summary: a.summary("open")}
		if samePlan {
			current, _, err := b.currentBillingSubscription(ctx, customer, "")
			if err != nil {
				return billingCheckoutResult{}, err
			}
			if current != nil {
				return billingCheckoutResult{}, fmt.Errorf("%w: this workspace already has billing; use Manage billing", ErrConflict)
			}
			target, parseErr := url.Parse(session.URL)
			if parseErr != nil || target.Scheme != "https" || target.Host != "checkout.stripe.com" || target.User != nil {
				return billingCheckoutResult{}, fmt.Errorf("%w: payment provider returned an invalid checkout link", ErrConflict)
			}
			result.url = session.URL
		}
		return result, tx.Commit(ctx)
	case "expired":
		if err = setCheckoutPhase(ctx, tx, workspace, "expired"); err != nil {
			return billingCheckoutResult{}, err
		}
		return billingCheckoutResult{summary: a.summary("expired"), advance: plan != "" && request.ResumeID == ""}, tx.Commit(ctx)
	case "complete":
		return b.finishBillingCheckout(ctx, tx, workspace, customer, a, *session, plan != "" && request.ResumeID == "")
	default:
		return billingCheckoutResult{summary: a.summary("checking")}, nil
	}
}

func setCheckoutPhase(ctx context.Context, tx pgx.Tx, workspace, phase string) error {
	_, err := tx.Exec(ctx, `UPDATE workspace_billing SET checkout_phase=$2,checkout_url='',checkout_expires_at=NULL,
		checkout_parameters='',checkout_customer_email='',updated_at=now() WHERE workspace_id=$1`, workspace, phase)
	return err
}

func (b *BillingGateway) finishBillingCheckout(ctx context.Context, tx pgx.Tx, workspace, customer string, a billingCheckoutAttempt, session stripeCheckoutSession, allowReplacement bool) (billingCheckoutResult, error) {
	if session.Subscription == "" {
		return billingCheckoutResult{summary: a.summary("confirming")}, nil
	}
	current, matched, err := b.currentBillingSubscription(ctx, customer, session.Subscription)
	if err != nil || matched == nil || (current != nil && current.ID != matched.ID) {
		return billingCheckoutResult{summary: a.summary("confirming")}, nil
	}
	actualPlan, err := b.subscriptionPlan(*matched)
	if err != nil || actualPlan != a.plan {
		return billingCheckoutResult{summary: a.summary("checking")}, nil
	}
	if err = b.applyBillingSubscription(ctx, tx, workspace, current); err != nil {
		return billingCheckoutResult{}, err
	}
	if current == nil {
		if err = setCheckoutPhase(ctx, tx, workspace, "expired"); err != nil {
			return billingCheckoutResult{}, err
		}
		return billingCheckoutResult{summary: a.summary("expired"), advance: allowReplacement}, tx.Commit(ctx)
	}
	if billingSubscriptionStatus(current, actualPlan) != "active" {
		return billingCheckoutResult{summary: a.summary("confirming")}, tx.Commit(ctx)
	}
	if err = setCheckoutPhase(ctx, tx, workspace, "finished"); err != nil {
		return billingCheckoutResult{}, err
	}
	return billingCheckoutResult{}, tx.Commit(ctx)
}

func (b *BillingGateway) findBillingCheckout(ctx context.Context, workspace, customer string, a billingCheckoutAttempt) (*stripeCheckoutSession, error) {
	if a.sessionID != "" {
		var session stripeCheckoutSession
		if err := b.request(ctx, http.MethodGet, "/v1/checkout/sessions/"+url.PathEscape(a.sessionID), nil, "", &session); err != nil {
			return nil, err
		}
		if !a.matches(session, workspace, customer) {
			return nil, fmt.Errorf("%w: checkout does not match this billing attempt", ErrConflict)
		}
		return &session, nil
	}

	if a.startedAt == nil {
		return nil, fmt.Errorf("%w: checkout is missing its start time", ErrConflict)
	}
	sessions, err := b.listBillingCheckoutSessions(ctx, customer, url.Values{"created[gte]": {strconv.FormatInt(a.startedAt.Add(-time.Minute).Unix(), 10)}})
	if err != nil {
		return nil, err
	}
	var found *stripeCheckoutSession
	for i := range sessions {
		if a.matches(sessions[i], workspace, customer) {
			if found != nil {
				return nil, fmt.Errorf("%w: multiple checkout sessions need reconciliation", ErrConflict)
			}
			found = &sessions[i]
		}
	}
	return found, nil
}

func (b *BillingGateway) listBillingCheckoutSessions(ctx context.Context, customer string, filter url.Values) ([]stripeCheckoutSession, error) {
	filter.Set("customer", customer)
	filter.Set("limit", "100")
	var page struct {
		Data    []stripeCheckoutSession `json:"data"`
		HasMore bool                    `json:"has_more"`
	}
	if err := b.request(ctx, http.MethodGet, "/v1/checkout/sessions", filter, "", &page); err != nil {
		return nil, err
	}
	if page.HasMore {
		return nil, fmt.Errorf("%w: checkout history needs reconciliation", ErrConflict)
	}
	return page.Data, nil
}

func (b *BillingGateway) checkForExistingCheckout(ctx context.Context, workspace, customer string) error {
	if customer == "" {
		return nil
	}
	current, _, err := b.currentBillingSubscription(ctx, customer, "")
	if err != nil {
		return err
	}
	if current != nil {
		return fmt.Errorf("%w: this workspace already has billing; use Manage billing", ErrConflict)
	}
	sessions, err := b.listBillingCheckoutSessions(ctx, customer, url.Values{"status": {"open"}})
	if err != nil {
		return err
	}
	for _, session := range sessions {
		if session.Customer == customer && session.Reference == workspace && session.Status == "open" {
			return fmt.Errorf("%w: an earlier checkout is still open. Return to that checkout or contact support.", ErrConflict)
		}
	}
	return nil
}

func (h *HTTPServer) billingCheckoutParameters(workspace, plan, attempt string) url.Values {
	returnURL := strings.TrimRight(h.config.PublicURL, "/") + "/billing/return?"
	success := url.Values{"checkout": {"complete"}, "attempt": {attempt}}
	cancel := url.Values{"checkout": {"canceled"}, "attempt": {attempt}}
	b := h.config.Billing
	params := url.Values{
		"mode": {"subscription"}, "client_reference_id": {workspace}, "payment_method_collection": {"always"}, "payment_method_types[]": {"card"},
		"success_url": {returnURL + success.Encode()}, "cancel_url": {returnURL + cancel.Encode()},
		"metadata[canter_checkout_intent]": {attempt}, "metadata[canter_plan]": {plan},
		"subscription_data[metadata][canter_workspace_id]": {workspace}, "subscription_data[metadata][canter_plan]": {plan},
	}
	if plan == "pro" {
		params.Set("line_items[0][price]", b.Config.ProPriceID)
		params.Set("line_items[0][quantity]", "1")
		params.Set("line_items[1][price]", b.Config.ProUsagePriceID)
	} else {
		params.Set("line_items[0][price]", b.Config.PaygPriceID)
	}
	return params
}
