package controlplane

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
)

func TestBillingCheckoutRecoversLostProviderResponse(t *testing.T) {
	for _, cachedError := range []bool{false, true} {
		name := "truncated_success"
		if cachedError {
			name = "cached_500_after_provider_commit"
		}
		t.Run(name, func(t *testing.T) {
			s := integrationStore(t)
			ctx := context.Background()
			_, workspace, token, err := s.Signup(ctx, "recovery@example.com", "correct horse battery staple", "", false)
			if err != nil {
				t.Fatal(err)
			}
			_, other, otherToken, err := s.Signup(ctx, "other-recovery@example.com", "correct horse battery staple", "", false)
			if err != nil {
				t.Fatal(err)
			}
			gateway, stripe := billingTestGateway(t)
			stripe.failCheckout = cachedError
			stripe.acceptThenFail = true
			stripe.hideCheckout = true
			config := HTTPConfig{PublicURL: "http://canter.test", Billing: gateway}
			h := NewHTTPServer(&Service{Store: s}, config)
			cookie := &http.Cookie{Name: "canter_session", Value: token}
			path := "/v1/workspaces/" + workspace.ID + "/billing"

			response := requestJSON(t, h, http.MethodPost, path+"/checkout", map[string]string{"planId": "pro"}, cookie)
			if response.Code != http.StatusConflict || stripe.sessions != 1 {
				t.Fatalf("expected a committed provider request with a failed response: %d, sessions=%d", response.Code, stripe.sessions)
			}
			returnURL, err := url.Parse(stripe.checkoutForm.Get("success_url"))
			if err != nil || returnURL.Path != "/billing/return" || returnURL.Query().Get("checkout") != "complete" {
				t.Fatalf("wrong return URL %v: %v", returnURL, err)
			}
			intent := returnURL.Query().Get("attempt")
			cancelURL, err := url.Parse(stripe.checkoutForm.Get("cancel_url"))
			if err != nil || cancelURL.Query().Get("attempt") != intent || cancelURL.Query().Get("checkout") != "canceled" {
				t.Fatal("the success and cancel URLs must name the same attempt")
			}
			// A new HTTP server has no in-memory knowledge of the first request.
			h = NewHTTPServer(&Service{Store: s}, config)
			response = requestJSON(t, h, http.MethodPost, path+"/checkout", map[string]string{"planId": "payg"}, cookie)
			if response.Code != http.StatusConflict || len(stripe.checkoutKeys) != 1 {
				t.Fatalf("an unresolved create allowed a different checkout: %d, keys=%v", response.Code, stripe.checkoutKeys)
			}
			stripe.hideCheckout = false
			response = requestJSON(t, h, http.MethodGet, path, nil, cookie)
			var state BillingState
			if err := json.Unmarshal(response.Body.Bytes(), &state); err != nil {
				t.Fatal(err)
			}
			if response.Code != 200 || state.Checkout == nil || state.Checkout.ID != intent || state.Checkout.PlanID != "pro" || state.Checkout.Status != "open" || strings.Contains(response.Body.String(), "checkout.stripe.com") {
				t.Fatalf("billing did not recover the original attempt safely: %d %s", response.Code, response.Body)
			}
			response = requestJSON(t, h, http.MethodPost, path+"/checkout", map[string]string{"planId": "pro", "attemptId": intent}, cookie)
			if response.Code != 200 || !strings.Contains(response.Body.String(), stripe.checkoutSession.URL) || len(stripe.checkoutKeys) != 1 {
				t.Fatalf("resume did not return the same session: %d %s", response.Code, response.Body)
			}
			callback := "/v1/billing/checkout-return/" + intent
			response = requestJSON(t, h, http.MethodGet, callback, nil, cookie)
			if response.Code != 200 || !strings.Contains(response.Body.String(), workspace.ID) || strings.Contains(response.Body.String(), other.ID) {
				t.Fatalf("callback was not scoped to the original workspace: %d %s", response.Code, response.Body)
			}
			response = requestJSON(t, h, http.MethodGet, callback, nil, &http.Cookie{Name: "canter_session", Value: otherToken})
			if response.Code != http.StatusNotFound {
				t.Fatalf("callback disclosed a different owner's attempt: %d", response.Code)
			}

			stripe.checkoutStatus = "complete"
			response = requestJSON(t, h, http.MethodGet, path, nil, cookie)
			if err := json.Unmarshal(response.Body.Bytes(), &state); err != nil || state.Checkout == nil || state.Checkout.Status != "confirming" {
				t.Fatalf("missing verification state while subscription is unavailable: %d %s", response.Code, response.Body)
			}
			stripe.active = true
			stripe.paid = false
			response = requestJSON(t, h, http.MethodGet, path, nil, cookie)
			state = BillingState{}
			if err := json.Unmarshal(response.Body.Bytes(), &state); err != nil || state.Status != "payment_pending" || state.PaymentReady {
				t.Fatalf("unpaid Pro became ready: %s", response.Body)
			}
			stripe.paid = true
			response = requestJSON(t, h, http.MethodGet, path, nil, cookie)
			state = BillingState{}
			if err := json.Unmarshal(response.Body.Bytes(), &state); err != nil || state.Checkout != nil || state.Status != "active" || state.PlanID != "pro" || !state.PaymentReady {
				t.Fatalf("billing failed to recover without a webhook or browser return: %d %s", response.Code, response.Body)
			}
		})
	}
}

func TestBillingCheckoutConcurrentRequestsUseOneSession(t *testing.T) {
	s := integrationStore(t)
	ctx := context.Background()
	_, workspace, _, err := s.Signup(ctx, "concurrent-checkout@example.com", "correct horse battery staple", "", false)
	if err != nil {
		t.Fatal(err)
	}
	gateway, stripe := billingTestGateway(t)
	h := &HTTPServer{service: &Service{Store: s}, config: HTTPConfig{PublicURL: "http://canter.test", Billing: gateway}}
	type result struct {
		url string
		err error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	var requests sync.WaitGroup
	for range 2 {
		requests.Go(func() {
			<-start
			link, err := h.startBillingCheckout(ctx, workspace.ID, "concurrent-checkout@example.com", billingCheckoutRequest{PlanID: "pro"})
			results <- result{link, err}
		})
	}
	close(start)
	requests.Wait()
	close(results)
	for res := range results {
		if res.err != nil || res.url != stripe.checkoutSession.URL {
			t.Fatalf("checkout did not reuse the open Stripe session: %+v", res)
		}
	}
	if stripe.customers != 1 || stripe.sessions != 1 {
		t.Fatalf("duplicated checkout: customers=%d sessions=%d", stripe.customers, stripe.sessions)
	}

	if _, err = h.startBillingCheckout(ctx, workspace.ID, "concurrent-checkout@example.com", billingCheckoutRequest{PlanID: "payg"}); !errors.Is(err, ErrConflict) || stripe.checkoutStatus != "" {
		t.Fatalf("a stale tab switched plans without naming the current attempt: %v", err)
	}
	stripe.completeOnExpire = true
	stripe.active = true
	if _, err = h.startBillingCheckout(ctx, workspace.ID, "concurrent-checkout@example.com", billingCheckoutRequest{PlanID: "payg", ReplaceID: stripe.checkoutSession.Metadata["canter_checkout_intent"]}); !errors.Is(err, ErrConflict) {
		t.Fatalf("checkout switch must stop when payment wins the expiration race: %v", err)
	}
	if stripe.sessions != 1 {
		t.Fatal("a second checkout opened after the original checkout completed")
	}
}

func TestBillingCheckoutNeverReplaysOldUnresolvedAttempt(t *testing.T) {
	s := integrationStore(t)
	ctx := context.Background()
	_, workspace, _, err := s.Signup(ctx, "stale-checkout@example.com", "correct horse battery staple", "", false)
	if err != nil {
		t.Fatal(err)
	}
	gateway, stripe := billingTestGateway(t)
	stripe.failCheckout = true
	h := &HTTPServer{service: &Service{Store: s}, config: HTTPConfig{PublicURL: "http://canter.test", Billing: gateway}}
	if _, err = h.startBillingCheckout(ctx, workspace.ID, "stale-checkout@example.com", billingCheckoutRequest{PlanID: "payg"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected an ambiguous checkout result: %v", err)
	}
	if _, err = s.pool.Exec(ctx, `UPDATE workspace_billing SET checkout_started_at=now()-interval '25 hours' WHERE workspace_id=$1`, workspace.ID); err != nil {
		t.Fatal(err)
	}
	attempt, err := h.readBillingCheckout(ctx, workspace.ID)
	if err != nil || attempt == nil || attempt.Status != "needs_review" {
		t.Fatalf("expected manual review after the replay window: %+v %v", attempt, err)
	}
	for _, plan := range []string{"payg", "pro"} {
		if _, err = h.startBillingCheckout(ctx, workspace.ID, "stale-checkout@example.com", billingCheckoutRequest{PlanID: plan}); !errors.Is(err, ErrConflict) {
			t.Fatalf("expected a conflict for unresolved late retry of %s: %v", plan, err)
		}
	}
	if len(stripe.checkoutKeys) != 1 || stripe.sessions != 0 {
		t.Fatal("an uncertain attempt was replayed or replaced after the retention window")
	}
}

func TestBillingCheckoutSwitchExpiresOnlyTheChosenAttempt(t *testing.T) {
	s := integrationStore(t)
	ctx := context.Background()
	email := "switch-open-checkout@example.com"
	_, workspace, _, err := s.Signup(ctx, email, "correct horse battery staple", "", false)
	if err != nil {
		t.Fatal(err)
	}
	gateway, stripe := billingTestGateway(t)
	h := &HTTPServer{service: &Service{Store: s}, config: HTTPConfig{PublicURL: "https://canter.dev", Billing: gateway}}
	first, err := h.startBillingCheckout(ctx, workspace.ID, email, billingCheckoutRequest{PlanID: "payg"})
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := h.readBillingCheckout(ctx, workspace.ID)
	if err != nil || attempt == nil {
		t.Fatalf("no checkout to switch: %+v %v", attempt, err)
	}
	second, err := h.startBillingCheckout(ctx, workspace.ID, email, billingCheckoutRequest{PlanID: "pro", ReplaceID: attempt.ID})
	if err != nil || second == first || stripe.sessions != 2 || stripe.checkoutSession.Metadata["canter_plan"] != "pro" {
		t.Fatalf("switch did not open the replacement: %v", err)
	}
	if _, err = h.startBillingCheckout(ctx, workspace.ID, email, billingCheckoutRequest{PlanID: "payg", ResumeID: attempt.ID}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expired checkout was resumable with its old intent: %v", err)
	}
}
