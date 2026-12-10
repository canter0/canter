package controlplane

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The CLI card step runs Stripe Checkout in setup mode only: a card is saved
// on the workspace Customer, never charged, and no subscription, invoice,
// price or default payment method is created or changed.
const cliSetupReplayWindow = 23 * time.Hour

var errCLISetupForeign = fmt.Errorf("%w: another sign-in is finishing card setup for this workspace", ErrConflict)
var errCLIBillingUnavailable = errors.New("card setup is not configured on this deployment; Canter cannot verify a card on file")
var errCLISetupLost = fmt.Errorf("%w: card setup could not be recovered after provider recovery; run canter login again", ErrConflict)
var errCLIAssociation = fmt.Errorf("%w: no personal workspace is associated with this account", ErrConflict)

type cliSetupAttempt struct {
	ID, WorkspaceID, AccountID, InitiatingRequestID, State    string
	Parameters, StripeSessionID, CheckoutURL, PaymentMethodID string
	CreatedAt, UpdatedAt                                      time.Time
}

// cliSetupSession is the provider's checkout-session shape for setup mode.
type cliSetupSession struct {
	ID          string            `json:"id"`
	URL         string            `json:"url"`
	Status      string            `json:"status"`
	Mode        string            `json:"mode"`
	Customer    string            `json:"customer"`
	Reference   string            `json:"client_reference_id"`
	SetupIntent string            `json:"setup_intent"`
	Livemode    bool              `json:"livemode"`
	Metadata    map[string]string `json:"metadata"`
}

// cliSetupIntent is the provider's setup-intent shape used during verification.
type cliSetupIntent struct {
	ID            string            `json:"id"`
	Status        string            `json:"status"`
	Customer      string            `json:"customer"`
	Livemode      bool              `json:"livemode"`
	PaymentMethod *stripeCardMethod `json:"payment_method"`
}

// cliSetupResult is what the approve/status handlers report to the browser.
type cliSetupResult struct {
	Ready       bool
	CheckoutURL string
}

// expectedLivemode pins the Stripe environment to the configured key, so a
// test-mode object can never satisfy a live-mode server or the reverse. Only
// the four explicit key forms are trusted; anything else fails closed.
func (b *BillingGateway) expectedLivemode() (livemode bool, known bool) {
	switch key := b.Config.SecretKey; {
	case strings.HasPrefix(key, "sk_live_"), strings.HasPrefix(key, "rk_live_"):
		return true, true
	case strings.HasPrefix(key, "sk_test_"), strings.HasPrefix(key, "rk_test_"):
		return false, true
	}
	return false, false
}

// cliLivemodeMatches reports whether a provider object's environment is
// exactly the one this deployment's key selects.
func (b *BillingGateway) cliLivemodeMatches(livemode bool) bool {
	want, known := b.expectedLivemode()
	return known && livemode == want
}

func cliBillingReady(b *BillingGateway) bool {
	if b == nil || !b.Ready() {
		return false
	}
	_, known := b.expectedLivemode()
	return known
}

// cliSetupParameters are persisted with the attempt so every replay sends
// byte-equivalent create parameters under the same idempotency key.
func cliSetupParameters(publicURL, attemptID, requestID string) url.Values {
	base := strings.TrimRight(publicURL, "/") + "/cli/activate?flow=" + url.QueryEscape(requestID)
	return url.Values{
		"mode":                          {"setup"},
		"payment_method_types[0]":       {"card"},
		"client_reference_id":           {attemptID},
		"metadata[canter_cli_setup_id]": {attemptID},
		"success_url":                   {base + "&checkout=return"},
		"cancel_url":                    {base + "&checkout=cancel"},
	}
}

func validCLICheckoutURL(raw string) bool {
	target, err := url.Parse(raw)
	return err == nil && target.Scheme == "https" && target.Host == "checkout.stripe.com" && target.User == nil && target.Port() == ""
}

func (a cliSetupAttempt) matches(session cliSetupSession, customer string) bool {
	if session.ID == "" || session.Customer != customer || session.Reference != a.ID || session.Mode != "setup" {
		return false
	}
	if session.Metadata["canter_cli_setup_id"] != a.ID {
		return false
	}
	return a.StripeSessionID == "" || a.StripeSessionID == session.ID
}

// cliEnsureCustomer returns the workspace Stripe customer, creating it
// idempotently under the workspace_billing row lock when absent. It never
// overwrites a customer that is already linked.
func (h *HTTPServer) cliEnsureCustomer(ctx context.Context, workspace, email string) (string, error) {
	store := h.service.Store
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `INSERT INTO workspace_billing(workspace_id) VALUES($1) ON CONFLICT DO NOTHING`, workspace); err != nil {
		return "", err
	}
	var customer string
	if err = tx.QueryRow(ctx, `SELECT COALESCE(customer_id,'') FROM workspace_billing WHERE workspace_id=$1 FOR UPDATE`, workspace).Scan(&customer); err != nil {
		return "", err
	}
	if customer != "" {
		return customer, tx.Commit(ctx)
	}
	var result struct {
		ID string `json:"id"`
	}
	if err = h.config.Billing.request(ctx, http.MethodPost, "/v1/customers", url.Values{
		"email": {email}, "metadata[canter_workspace_id]": {workspace},
	}, "canter-customer-"+workspace, &result); err != nil {
		return "", err
	}
	if result.ID == "" {
		return "", fmt.Errorf("%w: payment provider returned an incomplete customer", ErrConflict)
	}
	if _, err = tx.Exec(ctx, `UPDATE workspace_billing SET customer_id=$2,updated_at=now() WHERE workspace_id=$1 AND customer_id IS NULL`, workspace, result.ID); err != nil {
		return "", err
	}
	return result.ID, tx.Commit(ctx)
}

// cliEligibleCard lists the customer's card payment methods and returns one
// that is attached to the customer and unexpired, if any.
func (b *BillingGateway) cliEligibleCard(ctx context.Context, customer string, now time.Time) (*stripeCardMethod, error) {
	var page struct {
		Data    []stripeCardMethod `json:"data"`
		HasMore bool               `json:"has_more"`
	}
	if err := b.request(ctx, http.MethodGet, "/v1/customers/"+url.PathEscape(customer)+"/payment_methods", url.Values{"type": {"card"}, "limit": {"100"}}, "", &page); err != nil {
		return nil, err
	}
	if page.HasMore {
		return nil, fmt.Errorf("%w: card history needs reconciliation", ErrConflict)
	}
	for i := range page.Data {
		pm := page.Data[i]
		if pm.ID == "" || pm.Customer != customer || pm.Type != "card" || len(pm.Card.Last4) != 4 {
			continue
		}
		if pm.Card.ExpMonth < 1 || pm.Card.ExpMonth > 12 || pm.Card.ExpYear < now.Year() || (pm.Card.ExpYear == now.Year() && pm.Card.ExpMonth < int(now.Month())) {
			continue
		}
		return &pm, nil
	}
	return nil, nil
}

// cliLoadPendingAttempt returns the workspace's durable pending setup attempt,
// or nil when none exists.
func (s *Store) cliLoadPendingAttempt(ctx context.Context, q querier, workspace string) (*cliSetupAttempt, error) {
	var a cliSetupAttempt
	err := q.QueryRow(ctx, `SELECT id,workspace_id,account_id,initiating_request_id,state,parameters,stripe_session_id,checkout_url,payment_method_id,created_at,updated_at FROM cli_setup_attempts WHERE workspace_id=$1 AND state='pending'`, workspace).
		Scan(&a.ID, &a.WorkspaceID, &a.AccountID, &a.InitiatingRequestID, &a.State, &a.Parameters, &a.StripeSessionID, &a.CheckoutURL, &a.PaymentMethodID, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// cliFindSetupSession recovers a Stripe session created for this attempt by
// exact customer + metadata + reference lookup. It is the fail-closed
// recovery for creates whose response or idempotency record was lost.
func (b *BillingGateway) cliFindSetupSession(ctx context.Context, customer string, a cliSetupAttempt) (*cliSetupSession, error) {
	sessions, err := b.cliListSetupSessions(ctx, customer)
	if err != nil {
		return nil, err
	}
	var found *cliSetupSession
	for i := range sessions {
		if a.matches(sessions[i], customer) {
			if found != nil {
				return nil, fmt.Errorf("%w: multiple card-setup sessions need reconciliation", ErrConflict)
			}
			found = &sessions[i]
		}
	}
	return found, nil
}

func (b *BillingGateway) cliListSetupSessions(ctx context.Context, customer string) ([]cliSetupSession, error) {
	var page struct {
		Data    []cliSetupSession `json:"data"`
		HasMore bool              `json:"has_more"`
	}
	if err := b.request(ctx, http.MethodGet, "/v1/checkout/sessions", url.Values{"customer": {customer}, "limit": {"100"}}, "", &page); err != nil {
		return nil, err
	}
	if page.HasMore {
		return nil, fmt.Errorf("%w: checkout history needs reconciliation", ErrConflict)
	}
	return page.Data, nil
}

// cliPersistSetupSession records the Stripe session ID and URL on the attempt
// once they are known, so later retries reuse the same session.
func (s *Store) cliPersistSetupSession(ctx context.Context, attemptID string, session cliSetupSession) error {
	_, err := s.pool.Exec(ctx, `UPDATE cli_setup_attempts SET stripe_session_id=$2,checkout_url=$3,updated_at=$4 WHERE id=$1 AND state='pending'`, attemptID, session.ID, session.URL, s.now())
	return err
}

// cliVerifySetupSession confirms a setup-mode session with the provider: exact
// customer, reference, metadata and environment, status complete, a succeeded
// SetupIntent, and a usable unexpired card attached to that customer. The
// browser return URL is never proof.
// cliAttemptMatchesSession validates identity and environment for any
// recovered or known session before its URL or state is trusted.
func (b *BillingGateway) cliVerifySetupSession(ctx context.Context, customer string, a cliSetupAttempt, session cliSetupSession) (string, error) {
	if !a.matches(session, customer) || !b.cliLivemodeMatches(session.Livemode) {
		return "", fmt.Errorf("%w: card-setup session does not match this attempt", ErrConflict)
	}
	if session.Status != "complete" {
		return "", nil
	}
	if session.SetupIntent == "" {
		return "", fmt.Errorf("%w: card-setup session is missing its confirmation", ErrConflict)
	}
	var intent cliSetupIntent
	if err := b.request(ctx, http.MethodGet, "/v1/setup_intents/"+url.PathEscape(session.SetupIntent), url.Values{"expand[]": {"payment_method"}}, "", &intent); err != nil {
		return "", err
	}
	if intent.ID != session.SetupIntent || intent.Customer != customer || !b.cliLivemodeMatches(intent.Livemode) || intent.Status != "succeeded" || intent.PaymentMethod == nil {
		return "", fmt.Errorf("%w: card setup was not completed", ErrConflict)
	}
	pm := intent.PaymentMethod
	if pm.ID == "" || pm.Customer != customer || pm.Type != "card" || len(pm.Card.Last4) != 4 {
		return "", fmt.Errorf("%w: card setup did not save a usable card", ErrConflict)
	}
	now := time.Now().UTC()
	if pm.Card.ExpMonth < 1 || pm.Card.ExpMonth > 12 || pm.Card.ExpYear < now.Year() || (pm.Card.ExpYear == now.Year() && pm.Card.ExpMonth < int(now.Month())) {
		return "", fmt.Errorf("%w: card setup saved an expired card", ErrConflict)
	}
	return pm.ID, nil
}

// cliCompleteSetup marks the attempt complete and stores the verified card.
func (s *Store) cliCompleteSetup(ctx context.Context, attemptID, paymentMethod string) error {
	_, err := s.pool.Exec(ctx, `UPDATE cli_setup_attempts SET state='complete',payment_method_id=$2,checkout_url='',updated_at=$3 WHERE id=$1 AND state='pending'`, attemptID, paymentMethod, s.now())
	return err
}

func (s *Store) cliFailSetup(ctx context.Context, attemptID string) error {
	_, err := s.pool.Exec(ctx, `UPDATE cli_setup_attempts SET state='failed',checkout_url='',updated_at=$2 WHERE id=$1 AND state='pending'`, attemptID, s.now())
	return err
}

// cliNewSetupAttempt inserts the durable pending attempt for this workspace.
// The unique partial index serializes concurrent approvals for the same
// workspace; a recovered attempt is returned instead of a duplicate.
func (s *Store) cliNewSetupAttempt(ctx context.Context, workspace, account, requestID, publicURL string) (*cliSetupAttempt, error) {
	id, err := newID(cliSetupIDPfx)
	if err != nil {
		return nil, err
	}
	a := cliSetupAttempt{ID: id, WorkspaceID: workspace, AccountID: account, InitiatingRequestID: requestID, State: "pending", Parameters: cliSetupParameters(publicURL, id, requestID).Encode(), CreatedAt: s.now()}
	_, err = s.pool.Exec(ctx, `INSERT INTO cli_setup_attempts(id,workspace_id,account_id,initiating_request_id,state,parameters,created_at,updated_at) VALUES($1,$2,$3,$4,'pending',$5,$6,$6)`, a.ID, workspace, account, requestID, a.Parameters, s.now())
	if err == nil {
		return &a, nil
	}
	existing, loadErr := s.cliLoadPendingAttempt(ctx, s.pool, workspace)
	if loadErr != nil {
		return nil, loadErr
	}
	if existing == nil {
		return nil, err
	}
	return existing, nil
}

// cliCreateSetupSession sends the persisted create parameters once under the
// attempt's idempotency key, after an exact metadata lookup proves no session
// already exists. A lost or evicted idempotency record never causes a blind
// second create.
func (h *HTTPServer) cliCreateSetupSession(ctx context.Context, customer string, a cliSetupAttempt) (*cliSetupSession, error) {
	b := h.config.Billing
	session, err := b.cliFindSetupSession(ctx, customer, a)
	if err != nil {
		return nil, err
	}
	if session != nil {
		return session, nil
	}
	// Stripe evicts idempotency records within a day; outside the replay
	// window a create whose response was lost must not be blindly repeated.
	if time.Since(a.CreatedAt) > cliSetupReplayWindow {
		return nil, errCLISetupLost
	}
	params, err := url.ParseQuery(a.Parameters)
	if err != nil || len(params) == 0 {
		return nil, fmt.Errorf("%w: card setup needs reconciliation", ErrConflict)
	}
	params.Set("customer", customer)
	var created cliSetupSession
	if err = b.request(ctx, http.MethodPost, "/v1/checkout/sessions", params, "canter-cli-setup-"+a.ID, &created); err != nil {
		return nil, err
	}
	if !a.matches(created, customer) || !b.cliLivemodeMatches(created.Livemode) {
		return nil, fmt.Errorf("%w: card-setup session does not match this attempt", ErrConflict)
	}
	if created.Status != "open" || !validCLICheckoutURL(created.URL) {
		return nil, fmt.Errorf("%w: payment provider returned an invalid checkout link", ErrConflict)
	}
	return &created, nil
}

// cliCardStep evaluates the card requirement for a bound request outside the
// request row lock. The result is durable: provider outages leave the pending
// attempt recoverable and the response pending, never a denial.
func (h *HTTPServer) cliCardStep(ctx context.Context, workspace, account, requestID, email string) (cliSetupResult, error) {
	b := h.config.Billing
	if !cliBillingReady(b) {
		return cliSetupResult{}, errCLIBillingUnavailable
	}
	store := h.service.Store
	// Before any provider-side effect, the durable binding is rechecked: the
	// account must still own this personal workspace.
	var bound bool
	if err := store.pool.QueryRow(ctx, `SELECT apw.workspace_id=$2 AND EXISTS(SELECT 1 FROM memberships m WHERE m.account_id=$1 AND m.workspace_id=$2 AND m.role='owner') FROM account_personal_workspaces apw WHERE apw.account_id=$1`, account, workspace).Scan(&bound); err != nil || !bound {
		if err == nil || errors.Is(err, pgx.ErrNoRows) {
			return cliSetupResult{}, errCLIAssociation
		}
		return cliSetupResult{}, err
	}
	customer, err := h.cliEnsureCustomer(ctx, workspace, email)
	if err != nil {
		return cliSetupResult{}, err
	}
	attempt, err := store.cliLoadPendingAttempt(ctx, store.pool, workspace)
	if err != nil {
		return cliSetupResult{}, err
	}
	if attempt != nil && attempt.AccountID != account {
		return cliSetupResult{}, errCLISetupForeign
	}
	if attempt != nil {
		var session *cliSetupSession
		if attempt.StripeSessionID != "" {
			var known cliSetupSession
			if err = b.request(ctx, http.MethodGet, "/v1/checkout/sessions/"+url.PathEscape(attempt.StripeSessionID), nil, "", &known); err != nil {
				return cliSetupResult{}, err
			}
			session = &known
		} else {
			if session, err = b.cliFindSetupSession(ctx, customer, *attempt); err != nil {
				return cliSetupResult{}, err
			}
			if session == nil {
				if session, err = h.cliCreateSetupSession(ctx, customer, *attempt); err != nil {
					return cliSetupResult{}, err
				}
			}
			if session != nil && attempt.StripeSessionID != session.ID {
				if err = store.cliPersistSetupSession(ctx, attempt.ID, *session); err != nil {
					return cliSetupResult{}, err
				}
				attempt.StripeSessionID, attempt.CheckoutURL = session.ID, session.URL
			}
		}
		if session != nil && (!attempt.matches(*session, customer) || !b.cliLivemodeMatches(session.Livemode)) {
			return cliSetupResult{}, fmt.Errorf("%w: card-setup session does not match this attempt", ErrConflict)
		}
		if session != nil {
			switch session.Status {
			case "complete":
				pm, err := b.cliVerifySetupSession(ctx, customer, *attempt, *session)
				if err != nil {
					return cliSetupResult{}, err
				}
				if pm != "" {
					if err = store.cliCompleteSetup(ctx, attempt.ID, pm); err != nil {
						return cliSetupResult{}, err
					}
					return cliSetupResult{Ready: true}, nil
				}
			case "open":
				if !validCLICheckoutURL(session.URL) {
					return cliSetupResult{}, fmt.Errorf("%w: payment provider returned an invalid checkout link", ErrConflict)
				}
				return cliSetupResult{CheckoutURL: session.URL}, nil
			case "expired":
				if err = store.cliFailSetup(ctx, attempt.ID); err != nil {
					return cliSetupResult{}, err
				}
				attempt = nil
			default:
				return cliSetupResult{}, nil
			}
		}
	}
	card, err := b.cliEligibleCard(ctx, customer, store.now())
	if err != nil {
		return cliSetupResult{}, err
	}
	if card != nil {
		return cliSetupResult{Ready: true}, nil
	}
	if attempt == nil {
		if attempt, err = store.cliNewSetupAttempt(ctx, workspace, account, requestID, h.config.PublicURL); err != nil {
			return cliSetupResult{}, err
		}
		if attempt.AccountID != account {
			return cliSetupResult{}, errCLISetupForeign
		}
	}
	// A brand-new attempt cannot already have a Stripe session; recovery above
	// handled the persisted-session cases, so create or adopt one now.
	session, err := h.cliCreateSetupSession(ctx, customer, *attempt)
	if err != nil {
		return cliSetupResult{}, err
	}
	if session == nil {
		return cliSetupResult{}, nil
	}
	if session.Status == "complete" {
		pm, err := b.cliVerifySetupSession(ctx, customer, *attempt, *session)
		if err != nil {
			return cliSetupResult{}, err
		}
		if pm != "" {
			if err = store.cliCompleteSetup(ctx, attempt.ID, pm); err != nil {
				return cliSetupResult{}, err
			}
			return cliSetupResult{Ready: true}, nil
		}
	}
	if session.Status != "open" || !validCLICheckoutURL(session.URL) {
		return cliSetupResult{}, fmt.Errorf("%w: payment provider returned an invalid checkout link", ErrConflict)
	}
	if err = store.cliPersistSetupSession(ctx, attempt.ID, *session); err != nil {
		return cliSetupResult{}, err
	}
	return cliSetupResult{CheckoutURL: session.URL}, nil
}
