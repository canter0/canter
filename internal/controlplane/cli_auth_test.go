package controlplane

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// cliAuthFixture builds on superSandboxFixture's private schema: it promotes
// the owner account to a verified session with a bound personal workspace.
type cliAuthFixture struct {
	h       *HTTPServer
	store   *Store
	cookie  *http.Cookie
	cookie2 *http.Cookie
}

type cliStripeFixture struct {
	mu           sync.Mutex
	cardMethods  []stripeCardMethod
	sessions     map[string]*cliSetupSession
	intents      map[string]*cliSetupIntent
	sessionSeq   int
	createForms  []url.Values
	createKeys   []string
	customers    int
	failCreate   bool
	failList     bool
	failSession  bool
	tamperCreate func(*cliSetupSession)
}

func newCLIStripeFixture(t *testing.T) (*BillingGateway, *cliStripeFixture) {
	t.Helper()
	f := &cliStripeFixture{sessions: map[string]*cliSetupSession{}, intents: map[string]*cliSetupIntent{}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		respond := func(v any) {
			if err := json.NewEncoder(w).Encode(v); err != nil {
				t.Error(err)
			}
		}
		switch {
		case r.URL.Path == "/v1/customers" && r.Method == http.MethodPost:
			f.customers++
			respond(map[string]string{"id": "cus_cli"})
		case strings.HasPrefix(r.URL.Path, "/v1/customers/") && strings.HasSuffix(r.URL.Path, "/payment_methods"):
			respond(map[string]any{"data": f.cardMethods, "has_more": false})
		case r.URL.Path == "/v1/checkout/sessions" && r.Method == http.MethodGet:
			if f.failList {
				http.Error(w, "provider list interrupted", 503)
				return
			}
			data := []cliSetupSession{}
			for _, session := range f.sessions {
				if session.Customer == r.URL.Query().Get("customer") {
					data = append(data, *session)
				}
			}
			respond(map[string]any{"data": data, "has_more": false})
		case r.URL.Path == "/v1/checkout/sessions" && r.Method == http.MethodPost:
			if f.failCreate {
				http.Error(w, "uncertain create result", 500)
				return
			}
			if err := r.ParseForm(); err != nil {
				t.Error(err)
			}
			f.createForms = append(f.createForms, r.Form)
			f.createKeys = append(f.createKeys, r.Header.Get("Idempotency-Key"))
			f.sessionSeq++
			session := &cliSetupSession{
				ID: fmt.Sprintf("cs_cli_%d", f.sessionSeq), URL: "https://checkout.stripe.com/c/pay/cs_cli_" + fmt.Sprint(f.sessionSeq),
				Status: "open", Mode: "setup", Customer: r.Form.Get("customer"), Reference: r.Form.Get("client_reference_id"),
				Metadata: map[string]string{"canter_cli_setup_id": r.Form.Get("metadata[canter_cli_setup_id]")},
			}
			if f.tamperCreate != nil {
				f.tamperCreate(session)
			}
			f.sessions[session.ID] = session
			respond(session)
		case strings.HasPrefix(r.URL.Path, "/v1/checkout/sessions/"):
			if f.failSession {
				http.Error(w, "provider read interrupted", 503)
				return
			}
			id := strings.TrimPrefix(r.URL.Path, "/v1/checkout/sessions/")
			session, ok := f.sessions[id]
			if !ok {
				http.Error(w, "no such session", 404)
				return
			}
			respond(session)
		case strings.HasPrefix(r.URL.Path, "/v1/setup_intents/"):
			id := strings.TrimPrefix(r.URL.Path, "/v1/setup_intents/")
			intent, ok := f.intents[id]
			if !ok {
				http.Error(w, "no such setup intent", 404)
				return
			}
			respond(intent)
		default:
			t.Errorf("unexpected Stripe request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	gateway := NewBillingGateway(BillingConfig{Enabled: true, SecretKey: "sk_test_cli", WebhookSecret: "whsec_cli", IngestToken: strings.Repeat("x", 32), PaygPriceID: "price_payg", MeterID: "mtr_test", MeterEventName: "canter_usage_cents_v1", PortalConfigurationID: "bpc_test"})
	gateway.baseURL = server.URL
	return gateway, f
}

func cliCard(last4 string, year int) stripeCardMethod {
	var pm stripeCardMethod
	pm.ID = "pm_cli_" + last4
	pm.Type = "card"
	pm.Customer = "cus_cli"
	pm.Card.Brand = "visa"
	pm.Card.Last4 = last4
	pm.Card.ExpMonth = 12
	pm.Card.ExpYear = year
	return pm
}

func cliAuthTestFixture(t *testing.T, billing *BillingGateway) *cliAuthFixture {
	t.Helper()
	h, _ := superSandboxFixture(t)
	ctx := context.Background()
	for _, stmt := range []struct {
		query string
		args  []any
	}{
		{`UPDATE accounts SET email_verified_at=now()`, nil},
		{`INSERT INTO account_personal_workspaces(account_id,workspace_id) VALUES ('owner','ws'),('outsider','other')`, nil},
		{`INSERT INTO human_sessions(id,account_id,token_hash,created_at,last_seen_at,expires_at,auth_version,authenticated_at) VALUES
		('hss_owner','owner',$1,now(),now(),now()+interval '7 days',0,now()),
		('hss_owner_second','owner',$2,now(),now(),now()+interval '7 days',0,now()),
		('hss_outsider','outsider',$3,now(),now(),now()+interval '7 days',0,now())`,
			[]any{secretHash("cli-owner-cookie"), secretHash("cli-owner-cookie-2"), secretHash("cli-outsider-cookie")}},
	} {
		if _, err := h.service.Store.pool.Exec(ctx, stmt.query, stmt.args...); err != nil {
			t.Fatal(err)
		}
	}
	h.config.CLIAuthEnabled = true
	h.config.PublicURL = "http://canter.test"
	h.config.Billing = billing
	// The hand-built fixture server has no rate limiter; the public signup
	// path requires one.
	h.limits = newRequestLimiter()
	return &cliAuthFixture{
		h: h, store: h.service.Store,
		cookie:  &http.Cookie{Name: "canter_session", Value: "cli-owner-cookie"},
		cookie2: &http.Cookie{Name: "canter_session", Value: "cli-owner-cookie-2"},
	}
}

func (f *cliAuthFixture) start(t *testing.T) (deviceCode, userCode string) {
	t.Helper()
	rec := requestJSON(t, f.h, http.MethodPost, "/v1/cli/device/start", map[string]any{}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("device start: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		DeviceCode      string    `json:"deviceCode"`
		UserCode        string    `json:"userCode"`
		VerificationURI string    `json:"verificationUri"`
		ExpiresAt       time.Time `json:"expiresAt"`
		Interval        int       `json:"intervalSeconds"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.DeviceCode == "" || out.UserCode == "" || out.VerificationURI != "http://canter.test/cli/activate" || out.Interval != 3 {
		t.Fatalf("unexpected start payload: %+v", out)
	}
	return out.DeviceCode, strings.ReplaceAll(out.UserCode, "-", "")
}

func (f *cliAuthFixture) poll(t *testing.T, deviceCode string) (int, map[string]any) {
	t.Helper()
	rec := requestJSON(t, f.h, http.MethodPost, "/v1/cli/device/token", map[string]string{"deviceCode": deviceCode}, nil)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (f *cliAuthFixture) approve(t *testing.T, cookie *http.Cookie, code string) (int, map[string]any) {
	t.Helper()
	rec := requestJSON(t, f.h, http.MethodPost, "/v1/cli/activation/approve", map[string]string{"userCode": code}, cookie)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (f *cliAuthFixture) status(t *testing.T, cookie *http.Cookie, requestID string) (int, map[string]any) {
	t.Helper()
	rec := requestJSON(t, f.h, http.MethodPost, "/v1/cli/activation/status", map[string]string{"requestId": requestID}, cookie)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (f *cliStripeFixture) completeSession(t *testing.T, requestID string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, session := range f.sessions {
		if session.Status == "open" {
			session.Status = "complete"
			session.SetupIntent = "seti_cli"
			f.intents["seti_cli"] = &cliSetupIntent{
				ID: "seti_cli", Status: "succeeded", Customer: session.Customer,
				PaymentMethod: &stripeCardMethod{ID: "pm_cli_saved", Type: "card", Customer: session.Customer},
			}
			pm := f.intents["seti_cli"].PaymentMethod
			pm.Card.Brand = "visa"
			pm.Card.Last4 = "4242"
			pm.Card.ExpMonth = 12
			pm.Card.ExpYear = time.Now().Year() + 2
		}
	}
}

func TestCLIAuthDeviceFlowWithExistingCard(t *testing.T) {
	gateway, stripe := newCLIStripeFixture(t)
	fx := cliAuthTestFixture(t, gateway)
	stripe.cardMethods = []stripeCardMethod{cliCard("4242", time.Now().Year()+2)}
	ctx := context.Background()
	if _, err := fx.store.pool.Exec(ctx, `INSERT INTO workspace_billing(workspace_id,customer_id) VALUES('ws','cus_cli')`); err != nil {
		t.Fatal(err)
	}

	deviceCode, userCode := fx.start(t)
	code, out := fx.poll(t, deviceCode)
	if code != 200 || out["status"] != "pending_identity" || out["token"] != nil {
		t.Fatalf("initial poll: %d %+v", code, out)
	}
	// The activation read is browser-only and has no provider side effects.
	rec := requestJSON(t, fx.h, http.MethodGet, "/v1/cli/activation", nil, fx.cookie)
	if rec.Code != 200 {
		t.Fatalf("activation: %d %s", rec.Code, rec.Body.String())
	}
	var activation struct {
		Email      string `json:"email"`
		RecentAuth bool   `json:"recentAuth"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &activation); err != nil {
		t.Fatal(err)
	}
	if activation.Email != "owner@example.test" || !activation.RecentAuth {
		t.Fatalf("unexpected activation: %+v", activation)
	}
	if stripe.customers != 0 || len(stripe.createForms) != 0 {
		t.Fatal("activation read touched the provider")
	}

	code, out = fx.approve(t, fx.cookie, userCode)
	if code != 200 || out["status"] != "ready" || out["requestId"] == "" {
		t.Fatalf("approve: %d %+v", code, out)
	}
	requestID := out["requestId"].(string)
	if len(stripe.createForms) != 0 {
		t.Fatal("existing card still opened a checkout session")
	}

	// Idempotent re-approval by the bound session returns the same request.
	code, out = fx.approve(t, fx.cookie, userCode)
	if code != 200 || out["requestId"] != requestID {
		t.Fatalf("repeat approve: %d %+v", code, out)
	}

	code, out = fx.status(t, fx.cookie, requestID)
	if code != 200 || out["status"] != "ready" {
		t.Fatalf("status: %d %+v", code, out)
	}

	code, out = fx.poll(t, deviceCode)
	if code != 200 || out["status"] != "ready" || out["token"] == "" || out["email"] != "owner@example.test" {
		t.Fatalf("redeem: %d %+v", code, out)
	}
	token := out["token"].(string)
	if !strings.HasPrefix(token, cliTokenPrefix) {
		t.Fatal("issued credential missing CLI prefix")
	}
	// One-time redemption: a second poll can never issue again.
	code, out = fx.poll(t, deviceCode)
	if code != 200 || out["status"] != "expired" || out["token"] != nil {
		t.Fatalf("replay poll: %d %+v", code, out)
	}
	code, out = fx.status(t, fx.cookie, requestID)
	if code != 200 || out["status"] != "completed" {
		t.Fatalf("post-redeem status: %d %+v", code, out)
	}

	// The credential reads only its scoped surface.
	bearer := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		fx.h.ServeHTTP(rec, req)
		return rec
	}
	if rec := bearer("/v1/me"); rec.Code != 200 {
		t.Fatalf("me with CLI token: %d %s", rec.Code, rec.Body.String())
	}
	if rec := bearer("/v1/workspaces/ws/sandboxes"); rec.Code != 200 {
		t.Fatalf("sandboxes with CLI token: %d %s", rec.Code, rec.Body.String())
	}
	if rec := bearer("/v1/workspaces/ws/ci"); rec.Code != 200 {
		t.Fatalf("ci overview with CLI token: %d %s", rec.Code, rec.Body.String())
	}
	if rec := bearer("/v1/workspaces/ws/ci/jobs/job_missing"); rec.Code == 403 {
		t.Fatal("job detail did not reach the handler")
	}
	for _, denied := range []string{
		"/v1/workspaces/ws/systems", "/v1/me/api-keys", "/v1/workspaces/ws/ci/jobs/job/logs",
		"/v1/workspaces/ws/ci/settings", "/v1/workspaces/ws/billing",
	} {
		// 403 from the route allowlist or 401 from browser-only handlers; the
		// credential must never be authorized on these surfaces.
		if rec := bearer(denied); rec.Code != 403 && rec.Code != 401 {
			t.Fatalf("CLI token reached %s: %d", denied, rec.Code)
		}
	}
	post := httptest.NewRequest(http.MethodPost, "/v1/workspaces/ws/sandboxes", strings.NewReader(`{"name":"x"}`))
	post.Header.Set("Authorization", "Bearer "+token)
	post.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	fx.h.ServeHTTP(rec, post)
	if rec.Code != 403 {
		t.Fatalf("CLI token write: %d", rec.Code)
	}
	// Encoded separators are rejected on the restricted surface.
	if rec := bearer("/v1/%6de"); rec.Code != 403 {
		t.Fatalf("encoded path accepted: %d", rec.Code)
	}
	// The credential is not a cookie and cannot reach browser-only routes.
	if rec := bearer("/v1/cli/devices"); rec.Code != 403 {
		t.Fatalf("CLI token reached device list: %d", rec.Code)
	}
	// Browser device list shows the issued credential.
	rec = requestJSON(t, fx.h, http.MethodGet, "/v1/cli/devices", nil, fx.cookie)
	if rec.Code != 200 {
		t.Fatalf("devices: %d", rec.Code)
	}
	var devices struct {
		Devices []CLIToken `json:"devices"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &devices); err != nil || len(devices.Devices) != 1 {
		t.Fatalf("devices payload: %v %s", err, rec.Body.String())
	}
	if devices.Devices[0].Label != cliDeviceLabel || devices.Devices[0].Prefix != token[:cliTokenDisplayLen] {
		t.Fatalf("unexpected device record: %+v", devices.Devices[0])
	}
	// Logout accepts only the CLI bearer, revokes, and is idempotent.
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodDelete, "/v1/cli/session", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec = httptest.NewRecorder()
		fx.h.ServeHTTP(rec, req)
		if rec.Code != 204 {
			t.Fatalf("logout %d: %d", i, rec.Code)
		}
	}
	if rec := bearer("/v1/me"); rec.Code != 401 {
		t.Fatalf("revoked token still works: %d", rec.Code)
	}
	// A cookie is never accepted as the CLI credential on its own logout.
	req := httptest.NewRequest(http.MethodDelete, "/v1/cli/session", nil)
	req.AddCookie(fx.cookie)
	req.Header.Set("Origin", "http://canter.test")
	rec = httptest.NewRecorder()
	fx.h.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatalf("cookie accepted on CLI logout: %d", rec.Code)
	}
}

func TestCLIAuthStripeSetupFlow(t *testing.T) {
	gateway, stripe := newCLIStripeFixture(t)
	fx := cliAuthTestFixture(t, gateway)

	deviceCode, userCode := fx.start(t)
	code, out := fx.approve(t, fx.cookie, userCode)
	if code != 200 || out["status"] != "pending_card" {
		t.Fatalf("approve without card: %d %+v", code, out)
	}
	checkout, _ := out["checkoutUrl"].(string)
	requestID := out["requestId"].(string)
	if !strings.HasPrefix(checkout, "https://checkout.stripe.com/") {
		t.Fatalf("missing or invalid checkout URL: %q", checkout)
	}
	if len(stripe.createForms) != 1 || stripe.customers != 1 {
		t.Fatalf("unexpected provider calls: forms=%d customers=%d", len(stripe.createForms), stripe.customers)
	}
	form := stripe.createForms[0]
	if form.Get("mode") != "setup" || form.Get("customer") != "cus_cli" || form.Get("payment_method_types[0]") != "card" ||
		form.Get("client_reference_id") == "" || form.Get("metadata[canter_cli_setup_id]") != form.Get("client_reference_id") ||
		form.Get("success_url") != "http://canter.test/cli/activate?flow="+requestID+"&checkout=return" ||
		form.Get("cancel_url") != "http://canter.test/cli/activate?flow="+requestID+"&checkout=cancel" ||
		len(form["line_items[0][price]"]) != 0 || form.Get("subscription_data[metadata][canter_plan]") != "" {
		t.Fatalf("setup params wrong: %v", form)
	}
	if !strings.HasPrefix(stripe.createKeys[0], "canter-cli-setup-") {
		t.Fatalf("idempotency key: %q", stripe.createKeys[0])
	}
	code, out = fx.poll(t, deviceCode)
	if code != 200 || out["status"] != "pending_card" {
		t.Fatalf("poll during card: %d %+v", code, out)
	}
	// A second device for the same account recovers the same pending attempt
	// and URL instead of duplicating the provider session.
	_, userCode2 := fx.start(t)
	code, out = fx.approve(t, fx.cookie2, userCode2)
	if code != 200 || out["status"] != "pending_card" || out["checkoutUrl"] != checkout {
		t.Fatalf("recovery approve: %d %+v", code, out)
	}
	if len(stripe.createForms) != 1 {
		t.Fatalf("duplicate checkout sessions created: %d", len(stripe.createForms))
	}
	stripe.completeSession(t, requestID)
	code, out = fx.status(t, fx.cookie, requestID)
	if code != 200 || out["status"] != "ready" {
		t.Fatalf("status after completion: %d %+v", code, out)
	}
	code, out = fx.poll(t, deviceCode)
	if code != 200 || out["status"] != "ready" || out["token"] == "" {
		t.Fatalf("redeem after card: %d %+v", code, out)
	}
	// The saved card survives request redemption: a fresh login skips Stripe.
	deviceCode3, userCode3 := fx.start(t)
	stripe.cardMethods = []stripeCardMethod{cliCard("4242", time.Now().Year()+2)}
	code, out = fx.approve(t, fx.cookie, userCode3)
	if code != 200 || out["status"] != "ready" {
		t.Fatalf("fresh login after card: %d %+v", code, out)
	}
	if len(stripe.createForms) != 1 {
		t.Fatal("saved card still opened another setup session")
	}
	code, out = fx.poll(t, deviceCode3)
	if code != 200 || out["token"] == "" {
		t.Fatalf("fresh redeem: %d %+v", code, out)
	}
}

func TestCLIAuthRejectsMismatchedSetup(t *testing.T) {
	gateway, stripe := newCLIStripeFixture(t)
	fx := cliAuthTestFixture(t, gateway)
	stripe.tamperCreate = func(session *cliSetupSession) {
		session.Customer = "cus_other"
	}
	deviceCode, userCode := fx.start(t)
	// A provider object that does not match the attempt is a permanent
	// mismatch: it fails closed rather than pending forever.
	code, out := fx.approve(t, fx.cookie, userCode)
	if code != http.StatusConflict {
		t.Fatalf("mismatched approve: %d %+v", code, out)
	}
	var requestID string
	if err := fx.store.pool.QueryRow(context.Background(), `SELECT id FROM cli_device_requests LIMIT 1`).Scan(&requestID); err != nil {
		t.Fatal(err)
	}
	code, out = fx.status(t, fx.cookie, requestID)
	if code != http.StatusConflict {
		t.Fatalf("mismatched status: %d %+v", code, out)
	}
	code, out = fx.poll(t, deviceCode)
	if code != 200 || out["status"] != "pending_card" || out["token"] != nil {
		t.Fatalf("mismatched poll: %d %+v", code, out)
	}
}

func TestCLIAuthApprovalGuards(t *testing.T) {
	gateway, _ := newCLIStripeFixture(t)
	fx := cliAuthTestFixture(t, gateway)
	deviceCode, userCode := fx.start(t)

	// Signed-out approval is rejected.
	code, _ := fx.approve(t, nil, userCode)
	if code != 401 {
		t.Fatalf("signed-out approve: %d", code)
	}
	// Wrong code is a plain validation error, not a denial of the request.
	code, _ = fx.approve(t, fx.cookie, "ZZZZ-ZZZZ")
	if code != 400 {
		t.Fatalf("wrong code: %d", code)
	}
	// A different account's approval binds the request to itself.
	code, out := fx.approve(t, &http.Cookie{Name: "canter_session", Value: "cli-outsider-cookie"}, userCode)
	if code != 200 {
		t.Fatalf("outsider approve: %d %v", code, out)
	}
	requestID := out["requestId"].(string)
	// The original owner's session cannot see or cancel a foreign request.
	code, _ = fx.status(t, fx.cookie, requestID)
	if code != 404 {
		t.Fatalf("foreign status: %d", code)
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/cli/activation/cancel", strings.NewReader(`{"requestId":`+fmt.Sprintf("%q", requestID)+`}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(fx.cookie)
	req.Header.Set("Origin", "http://canter.test")
	rec := httptest.NewRecorder()
	fx.h.ServeHTTP(rec, req)
	if rec.Code != 404 {
		t.Fatalf("foreign cancel: %d", rec.Code)
	}
	// A different session of the bound account gets a stale-approval signal.
	deviceCode3, userCode3 := fx.start(t)
	code, out = fx.approve(t, fx.cookie, userCode3)
	if code != 200 {
		t.Fatalf("owner approve: %d %v", code, out)
	}
	ownerRequest := out["requestId"].(string)
	code, _ = fx.status(t, fx.cookie2, ownerRequest)
	if code != http.StatusPreconditionRequired {
		t.Fatalf("stale session status: %d", code)
	}
	code, out = fx.poll(t, deviceCode3)
	if code != 200 || out["status"] != "pending_card" {
		t.Fatalf("poll after stale status: %d %+v", code, out)
	}
	code, out = fx.poll(t, deviceCode)
	if code != 200 || (out["status"] != "pending_card" && out["status"] != "ready") {
		t.Fatalf("poll after foreign approve: %d %+v", code, out)
	}

	// A stale (non-recent) session cannot approve at all.
	deviceCode2, userCode2 := fx.start(t)
	ctx := context.Background()
	if _, err := fx.store.pool.Exec(ctx, `UPDATE human_sessions SET authenticated_at=now()-interval '1 hour' WHERE id='hss_owner'`); err != nil {
		t.Fatal(err)
	}
	code, _ = fx.approve(t, fx.cookie, userCode2)
	if code != http.StatusPreconditionRequired {
		t.Fatalf("non-recent approve: %d", code)
	}
	if _, err := fx.store.pool.Exec(ctx, `UPDATE human_sessions SET authenticated_at=now() WHERE id='hss_owner'`); err != nil {
		t.Fatal(err)
	}
	code, out = fx.poll(t, deviceCode2)
	if code != 200 || out["status"] != "pending_identity" {
		t.Fatalf("poll after stale approve: %d %+v", code, out)
	}
	// An account with no provable personal workspace gets a clear conflict.
	if _, err := fx.store.pool.Exec(ctx, `DELETE FROM account_personal_workspaces WHERE account_id='owner'`); err != nil {
		t.Fatal(err)
	}
	code, _ = fx.approve(t, fx.cookie, userCode2)
	if code != 409 {
		t.Fatalf("missing personal workspace: %d", code)
	}
	if _, err := fx.store.pool.Exec(ctx, `INSERT INTO account_personal_workspaces(account_id,workspace_id) VALUES('owner','ws')`); err != nil {
		t.Fatal(err)
	}
	// Expired requests cannot be approved or redeemed.
	if _, err := fx.store.pool.Exec(ctx, `UPDATE cli_device_requests SET created_at=now()-interval '20 minutes',expires_at=now()-interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	code, _ = fx.approve(t, fx.cookie, userCode2)
	if code == 200 {
		t.Fatal("expired request approved")
	}
	code, out = fx.poll(t, deviceCode2)
	if code != 200 || out["status"] != "expired" {
		t.Fatalf("poll expired: %d %+v", code, out)
	}
}

func TestCLIAuthExistingAccountCreatesPersonalWorkspaceWithConsent(t *testing.T) {
	gateway, stripe := newCLIStripeFixture(t)
	fx := cliAuthTestFixture(t, gateway)
	ctx := context.Background()
	for _, stmt := range []string{
		`DELETE FROM account_personal_workspaces WHERE account_id='owner'`,
		`INSERT INTO workspace_billing(workspace_id, customer_id) VALUES('ws','cus_existing')`,
	} {
		if _, err := fx.store.pool.Exec(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	getActivation := func(want bool) {
		t.Helper()
		rec := requestJSON(t, fx.h, http.MethodGet, "/v1/cli/activation", nil, fx.cookie)
		var out struct {
			NeedsPersonalWorkspace *bool `json:"needsPersonalWorkspace"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK ||
			out.NeedsPersonalWorkspace == nil || *out.NeedsPersonalWorkspace != want {
			t.Fatalf("activation needsPersonalWorkspace=%t: %d %s", want, rec.Code, rec.Body.String())
		}
	}
	getActivation(true)
	manualSecret, manualCode := fx.start(t)
	if status, _ := fx.approve(t, fx.cookie, manualCode); status != http.StatusConflict {
		t.Fatalf("approval without consent: %d", status)
	}

	// A rejected request must not create a workspace even with consent.
	rec := requestJSON(t, fx.h, http.MethodPost, "/v1/cli/activation/approve",
		map[string]any{"userCode": "ZZZZ-ZZZZ", "createPersonalWorkspace": true}, fx.cookie)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid request with consent: %d %s", rec.Code, rec.Body.String())
	}
	getActivation(true)

	deviceCode, requestID := fx.startAuto(t, 12345, cliTestBrowserState)
	rec = requestJSON(t, fx.h, http.MethodPost, "/v1/cli/activation/approve",
		map[string]any{"requestId": requestID, "createPersonalWorkspace": true}, fx.cookie)
	var approval map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &approval); err != nil || rec.Code != http.StatusOK ||
		approval["status"] != "pending_card" || approval["requestId"] != requestID {
		t.Fatalf("automatic approval with consent: %d %s", rec.Code, rec.Body.String())
	}
	if checkoutURL, ok := approval["checkoutUrl"].(string); !ok || checkoutURL == "" {
		t.Fatal("automatic approval did not return a Stripe setup URL")
	}
	if status, pending := fx.poll(t, manualSecret); status != http.StatusOK || pending["status"] != "pending_identity" {
		t.Fatalf("unrelated manual request was changed: %d %+v", status, pending)
	}
	getActivation(false)

	// A later approval may carry stale consent. It must use the same
	// association instead of creating another workspace.
	rec = requestJSON(t, fx.h, http.MethodPost, "/v1/cli/activation/approve",
		map[string]any{"userCode": manualCode, "createPersonalWorkspace": true}, fx.cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("approval with stale consent: %d %s", rec.Code, rec.Body.String())
	}
	var workspace, role, customer string
	var owned int
	if err := fx.store.pool.QueryRow(ctx, `
		SELECT p.workspace_id,m.role,b.customer_id,
		       (SELECT count(*) FROM memberships WHERE account_id='owner' AND role='owner')
		FROM account_personal_workspaces p
		JOIN memberships m ON m.account_id=p.account_id AND m.workspace_id=p.workspace_id
		JOIN workspace_billing b ON b.workspace_id='ws'
		WHERE p.account_id='owner'`).Scan(&workspace, &role, &customer, &owned); err != nil {
		t.Fatal(err)
	}
	if workspace == "ws" || workspace == "other" || role != "owner" || customer != "cus_existing" || owned != 2 {
		t.Fatalf("workspace=%q role=%q prior billing=%q owned=%d", workspace, role, customer, owned)
	}
	stripe.mu.Lock()
	setupOnNewCustomer := len(stripe.createForms) > 0
	for _, form := range stripe.createForms {
		if form.Get("mode") != "setup" || form.Get("customer") == "cus_existing" {
			setupOnNewCustomer = false
		}
	}
	stripe.mu.Unlock()
	if !setupOnNewCustomer {
		t.Fatal("checkout must save a card on the new personal workspace's customer")
	}

	stripe.completeSession(t, requestID)
	status, ready := fx.status(t, fx.cookie, requestID)
	callback, ok := ready["callbackUrl"].(string)
	if status != http.StatusOK || ready["status"] != "ready" || !ok {
		t.Fatalf("approved existing account did not reach ready: %d %+v", status, ready)
	}
	status, redeemed := fx.pollWithCode(t, deviceCode, cliParseCallbackURL(t, callback, 12345, cliTestBrowserState))
	if token, ok := redeemed["token"].(string); status != http.StatusOK || !ok || !strings.HasPrefix(token, cliTokenPrefix) {
		t.Fatalf("existing account did not redeem a CLI token: status %d", status)
	}
}

func TestCLIAuthCancelAndConcurrentRedeem(t *testing.T) {
	gateway, stripe := newCLIStripeFixture(t)
	fx := cliAuthTestFixture(t, gateway)
	stripe.cardMethods = []stripeCardMethod{cliCard("4242", time.Now().Year()+2)}
	ctx := context.Background()
	if _, err := fx.store.pool.Exec(ctx, `INSERT INTO workspace_billing(workspace_id,customer_id) VALUES('ws','cus_cli')`); err != nil {
		t.Fatal(err)
	}

	// Cancel ends the request; the device secret still resolves to denied.
	deviceCode, userCode := fx.start(t)
	code, out := fx.approve(t, fx.cookie, userCode)
	if code != 200 {
		t.Fatalf("approve: %d %v", code, out)
	}
	requestID := out["requestId"].(string)
	req := httptest.NewRequest(http.MethodPost, "/v1/cli/activation/cancel", strings.NewReader(fmt.Sprintf(`{"requestId":%q}`, requestID)))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(fx.cookie)
	req.Header.Set("Origin", "http://canter.test")
	rec := httptest.NewRecorder()
	fx.h.ServeHTTP(rec, req)
	if rec.Code != 204 {
		t.Fatalf("cancel: %d", rec.Code)
	}
	code, out = fx.poll(t, deviceCode)
	if code != 200 || out["status"] != "denied" {
		t.Fatalf("poll denied: %d %+v", code, out)
	}

	// Concurrent redeems issue exactly one credential.
	deviceCode2, userCode2 := fx.start(t)
	code, out = fx.approve(t, fx.cookie, userCode2)
	if code != 200 || out["status"] != "ready" {
		t.Fatalf("approve 2: %d %v", code, out)
	}
	var tokens atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code, out := fx.poll(t, deviceCode2)
			if code == 200 && out["token"] != nil {
				tokens.Add(1)
			}
		}()
	}
	wg.Wait()
	if tokens.Load() != 1 {
		t.Fatalf("redeem issued %d tokens", tokens.Load())
	}
}

func TestCLIAuthDisabledFlag(t *testing.T) {
	h, _ := superSandboxFixture(t)
	h.config.CLIAuthEnabled = false
	for _, path := range []string{"/v1/cli/device/start", "/v1/cli/device/token", "/v1/cli/activation", "/v1/cli/devices", "/v1/cli/session"} {
		rec := requestJSON(t, h, http.MethodPost, path, map[string]any{}, nil)
		if rec.Code != 404 {
			t.Fatalf("%s with flag off: %d", path, rec.Code)
		}
	}
}

func TestCLIAuthSetupModeWebhookIgnored(t *testing.T) {
	gateway, _ := newCLIStripeFixture(t)
	fx := cliAuthTestFixture(t, gateway)
	body := `{"id":"evt_cli_setup","type":"checkout.session.completed","data":{"object":{"mode":"setup","customer":"cus_cli"}}}`
	req := httptest.NewRequest(http.MethodPost, "/v1/billing/webhook", strings.NewReader(body))
	req.Header.Set("Stripe-Signature", billingSignature(body, gateway.Config.WebhookSecret, time.Now()))
	rec := httptest.NewRecorder()
	fx.h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("setup webhook: %d %s", rec.Code, rec.Body.String())
	}
	// No subscription processing ran for the setup session.
	var subscription string
	err := fx.store.pool.QueryRow(context.Background(), `SELECT COALESCE(subscription_id,'') FROM workspace_billing WHERE workspace_id='ws'`).Scan(&subscription)
	if err == nil && subscription != "" {
		t.Fatal("setup-mode webhook created billing state")
	}
}

func TestCLIAuthEdgeGateAndLogoutWhenDisabled(t *testing.T) {
	gateway, stripe := newCLIStripeFixture(t)
	fx := cliAuthTestFixture(t, gateway)
	stripe.cardMethods = []stripeCardMethod{cliCard("4242", time.Now().Year()+2)}
	if _, err := fx.store.pool.Exec(context.Background(), `INSERT INTO workspace_billing(workspace_id,customer_id) VALUES('ws','cus_cli')`); err != nil {
		t.Fatal(err)
	}
	deviceCode, userCode := fx.start(t)
	code, out := fx.approve(t, fx.cookie, userCode)
	if code != 200 || out["status"] != "ready" {
		t.Fatalf("approve: %d %+v", code, out)
	}
	code, out = fx.poll(t, deviceCode)
	token, _ := out["token"].(string)
	if token == "" {
		t.Fatalf("redeem: %d %+v", code, out)
	}
	bearer := func(path, method string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		fx.h.ServeHTTP(rec, r)
		return rec
	}
	// The edge gate denies the scoped credential even on routes that never
	// consult the principal, including otherwise-public surfaces.
	if rec := bearer("/v1/device/start", http.MethodPost); rec.Code != 403 {
		t.Fatalf("CLI token reached public route: %d", rec.Code)
	}
	if rec := bearer("/v1/workspaces/ws/systems", http.MethodGet); rec.Code != 403 {
		t.Fatalf("CLI token reached /v1/workspaces/ws/systems: %d", rec.Code)
	}
	if rec := bearer("/v1/%6de", http.MethodGet); rec.Code != 403 {
		t.Fatalf("CLI token reached encoded path: %d", rec.Code)
	}
	// Reads still work, and logout stays available after the feature is
	// rolled back so issued credentials remain revocable.
	if rec := bearer("/v1/me", http.MethodGet); rec.Code != 200 {
		t.Fatalf("CLI read denied: %d", rec.Code)
	}
	fx.h.config.CLIAuthEnabled = false
	if rec := bearer("/v1/me", http.MethodGet); rec.Code != 403 {
		t.Fatalf("disabled flag still allowed reads: %d", rec.Code)
	}
	if rec := bearer("/v1/cli/session", http.MethodDelete); rec.Code != 204 {
		t.Fatalf("disabled flag blocked logout: %d", rec.Code)
	}
}

func TestCLIAuthMismatchedOpenSessionRejected(t *testing.T) {
	gateway, stripe := newCLIStripeFixture(t)
	fx := cliAuthTestFixture(t, gateway)
	if _, err := fx.store.pool.Exec(context.Background(), `INSERT INTO workspace_billing(workspace_id,customer_id) VALUES('ws','cus_cli')`); err != nil {
		t.Fatal(err)
	}
	_, userCode := fx.start(t)
	code, out := fx.approve(t, fx.cookie, userCode)
	if code != 200 || out["status"] != "pending_card" || out["checkoutUrl"] == "" {
		t.Fatalf("approve: %d %+v", code, out)
	}
	requestID := out["requestId"].(string)
	// Corrupt the known session's binding: the next reconcile must refuse
	// rather than trust the open URL or mutate the attempt.
	stripe.mu.Lock()
	for _, session := range stripe.sessions {
		session.Customer = "cus_foreign"
	}
	stripe.mu.Unlock()
	code, out = fx.status(t, fx.cookie, requestID)
	if code != http.StatusConflict {
		t.Fatalf("mismatched session accepted: %d %+v", code, out)
	}
	var state string
	if err := fx.store.pool.QueryRow(context.Background(), `SELECT state FROM cli_setup_attempts LIMIT 1`).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "pending" {
		t.Fatalf("mismatched session altered attempt: %s", state)
	}
}

func TestCLIAuthStaleReplayDoesNotRecreate(t *testing.T) {
	gateway, stripe := newCLIStripeFixture(t)
	fx := cliAuthTestFixture(t, gateway)
	if _, err := fx.store.pool.Exec(context.Background(), `INSERT INTO workspace_billing(workspace_id,customer_id) VALUES('ws','cus_cli')`); err != nil {
		t.Fatal(err)
	}
	_, userCode := fx.start(t)
	code, out := fx.approve(t, fx.cookie, userCode)
	if code != 200 || out["status"] != "pending_card" {
		t.Fatalf("approve: %d %+v", code, out)
	}
	requestID := out["requestId"].(string)
	creates := len(stripe.createForms)
	// The persisted session evidence is gone and the attempt is older than
	// the provider idempotency window: recovery must fail closed, not create.
	stripe.mu.Lock()
	stripe.sessions = map[string]*cliSetupSession{}
	stripe.mu.Unlock()
	if _, err := fx.store.pool.Exec(context.Background(), `UPDATE cli_setup_attempts SET stripe_session_id='',checkout_url='',created_at=now()-interval '30 hours'`); err != nil {
		t.Fatal(err)
	}
	code, out = fx.status(t, fx.cookie, requestID)
	if code != http.StatusConflict {
		t.Fatalf("stale replay recreated: %d %+v", code, out)
	}
	if len(stripe.createForms) != creates {
		t.Fatal("provider create repeated outside the replay window")
	}
}

func TestCLIAuthExpiryAfterCardAndCancelRaces(t *testing.T) {
	gateway, _ := newCLIStripeFixture(t)
	fx := cliAuthTestFixture(t, gateway)
	if _, err := fx.store.pool.Exec(context.Background(), `INSERT INTO workspace_billing(workspace_id,customer_id) VALUES('ws','cus_cli')`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	// A pending_card request that outlives its window reports expired on both
	// the browser status and the device poll.
	deviceCode, userCode := fx.start(t)
	code, out := fx.approve(t, fx.cookie, userCode)
	if code != 200 || out["status"] != "pending_card" {
		t.Fatalf("approve: %d %+v", code, out)
	}
	requestID := out["requestId"].(string)
	if _, err := fx.store.pool.Exec(ctx, `UPDATE cli_device_requests SET created_at=now()-interval '20 minutes',expires_at=now()-interval '1 minute' WHERE id=$1`, requestID); err != nil {
		t.Fatal(err)
	}
	if code, out = fx.status(t, fx.cookie, requestID); code != 200 || out["status"] != "expired" {
		t.Fatalf("expired status: %d %+v", code, out)
	}
	if code, out = fx.poll(t, deviceCode); code != 200 || out["status"] != "expired" {
		t.Fatalf("expired poll: %d %+v", code, out)
	}
}

func TestCLIAuthCancelAfterRedeemConflict(t *testing.T) {
	gateway, stripe := newCLIStripeFixture(t)
	fx := cliAuthTestFixture(t, gateway)
	stripe.cardMethods = []stripeCardMethod{cliCard("4242", time.Now().Year()+2)}
	if _, err := fx.store.pool.Exec(context.Background(), `INSERT INTO workspace_billing(workspace_id,customer_id) VALUES('ws','cus_cli')`); err != nil {
		t.Fatal(err)
	}
	deviceCode, userCode := fx.start(t)
	code, out := fx.approve(t, fx.cookie, userCode)
	if code != 200 || out["status"] != "ready" {
		t.Fatalf("approve: %d %+v", code, out)
	}
	requestID := out["requestId"].(string)
	if code, out = fx.poll(t, deviceCode); code != 200 || out["status"] != "ready" {
		t.Fatalf("redeem: %d %+v", code, out)
	}
	rec := requestJSON(t, fx.h, http.MethodPost, "/v1/cli/activation/cancel", map[string]string{"requestId": requestID}, fx.cookie)
	if rec.Code != http.StatusConflict {
		t.Fatalf("cancel after redeem: %d %s", rec.Code, rec.Body.String())
	}
}

func TestCLIAuthApproveRequiresBilling(t *testing.T) {
	fx := cliAuthTestFixture(t, NewBillingGateway(BillingConfig{}))
	_, userCode := fx.start(t)
	code, out := fx.approve(t, fx.cookie, userCode)
	if code != http.StatusServiceUnavailable {
		t.Fatalf("approve without billing: %d %+v", code, out)
	}
	var state string
	if err := fx.store.pool.QueryRow(context.Background(), `SELECT state FROM cli_device_requests`).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "pending_identity" {
		t.Fatalf("unavailable billing still bound the request: %s", state)
	}
}

// cliTestBrowserState is a canonical 32-byte raw-base64url callback state
// fixture (43 'A' characters decode to 32 bytes).
const cliTestBrowserState = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

// startAuto opens an automatic same-machine request and returns the device
// secret plus the public request ID parsed out of the verification URI.
func (f *cliAuthFixture) startAuto(t *testing.T, port int, state string) (deviceCode, requestID string) {
	t.Helper()
	rec := requestJSON(t, f.h, http.MethodPost, "/v1/cli/device/start", map[string]any{"callbackPort": port, "callbackState": state}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("auto device start: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		DeviceCode      string `json:"deviceCode"`
		UserCode        string `json:"userCode"`
		VerificationURI string `json:"verificationUri"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.DeviceCode == "" || out.UserCode != "" {
		t.Fatalf("auto start carried a typed code: %+v", out)
	}
	uri, err := url.Parse(out.VerificationURI)
	if err != nil || uri.Scheme+"://"+uri.Host+"/cli/activate" != "http://canter.test/cli/activate" {
		t.Fatalf("unexpected verification URI: %q", out.VerificationURI)
	}
	query := uri.Query()
	if len(query) != 1 || !cliRequestIDPattern.MatchString(query.Get("request")) {
		t.Fatalf("verification URI must carry exactly one clr_ request: %q", out.VerificationURI)
	}
	if strings.Contains(out.VerificationURI, out.DeviceCode) {
		t.Fatal("verification URI leaked the device secret")
	}
	return out.DeviceCode, query.Get("request")
}

func (f *cliAuthFixture) pollWithCode(t *testing.T, deviceCode, browserCode string) (int, map[string]any) {
	t.Helper()
	body := map[string]string{"deviceCode": deviceCode}
	if browserCode != "" {
		body["browserCode"] = browserCode
	}
	rec := requestJSON(t, f.h, http.MethodPost, "/v1/cli/device/token", body, nil)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (f *cliAuthFixture) approveRequest(t *testing.T, cookie *http.Cookie, requestID string) (int, map[string]any) {
	t.Helper()
	rec := requestJSON(t, f.h, http.MethodPost, "/v1/cli/activation/approve", map[string]string{"requestId": requestID}, cookie)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// cliParseCallbackURL validates the emitted loopback callback shape and
// returns the delivered browser code.
func cliParseCallbackURL(t *testing.T, raw string, port int, state string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("callback URL malformed: %v", err)
	}
	if u.Scheme != "http" || u.Host != "127.0.0.1:"+strconv.Itoa(port) || u.Path != "/cli/callback" || u.User != nil || u.Fragment != "" {
		t.Fatalf("callback URL is not the literal loopback callback: %q", raw)
	}
	query := u.Query()
	if len(query) != 2 || query.Get("state") != state || !validCLISecretBody(query.Get("code")) {
		t.Fatalf("callback URL carried unexpected parameters: %q", raw)
	}
	return query.Get("code")
}

func TestCLIAuthAutomaticLoopback(t *testing.T) {
	gateway, stripe := newCLIStripeFixture(t)
	fx := cliAuthTestFixture(t, gateway)
	stripe.cardMethods = []stripeCardMethod{cliCard("4242", time.Now().Year()+2)}
	ctx := context.Background()
	if _, err := fx.store.pool.Exec(ctx, `INSERT INTO workspace_billing(workspace_id,customer_id) VALUES('ws','cus_cli')`); err != nil {
		t.Fatal(err)
	}

	deviceCode, requestID := fx.startAuto(t, 12345, cliTestBrowserState)

	// Neither selector crosses the flows: a typed code cannot approve an
	// automatic request, a request ID cannot approve a manual one.
	var autoUserCode string
	if err := fx.store.pool.QueryRow(ctx, `SELECT user_code FROM cli_device_requests WHERE id=$1`, requestID).Scan(&autoUserCode); err != nil {
		t.Fatal(err)
	}
	code, _ := fx.approve(t, fx.cookie, autoUserCode)
	if code != http.StatusBadRequest {
		t.Fatalf("typed code approving an automatic request: %d", code)
	}
	manualCode, manualUserCode := fx.start(t)
	var manualRequestID string
	if err := fx.store.pool.QueryRow(ctx, `SELECT id FROM cli_device_requests WHERE user_code=$1`, manualUserCode).Scan(&manualRequestID); err != nil {
		t.Fatal(err)
	}
	code, _ = fx.approveRequest(t, fx.cookie, manualRequestID)
	if code != http.StatusNotFound {
		t.Fatalf("request ID approving a manual request: %d", code)
	}
	// A start with an invalid callback tuple is refused outright.
	for _, body := range []map[string]any{
		{"callbackPort": 80, "callbackState": cliTestBrowserState},
		{"callbackState": cliTestBrowserState},
		{"callbackPort": 12345, "callbackState": "not-a-secret"},
	} {
		rec := requestJSON(t, fx.h, http.MethodPost, "/v1/cli/device/start", body, nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("start %v: %d %s", body, rec.Code, rec.Body.String())
		}
	}
	_ = manualCode

	// Approval returns ready plus the literal loopback callback. The browser
	// code inside is the only copy ever returned.
	code, out := fx.approveRequest(t, fx.cookie, requestID)
	if code != 200 || out["status"] != "ready" || out["requestId"] != requestID {
		t.Fatalf("auto approve: %d %+v", code, out)
	}
	rawCallback, ok := out["callbackUrl"].(string)
	if !ok || rawCallback == "" {
		t.Fatalf("auto ready response missing callbackUrl: %+v", out)
	}
	browserCode := cliParseCallbackURL(t, rawCallback, 12345, cliTestBrowserState)

	// Forwarded flow: the request alone (or the device secret without the
	// browser proof) never redeems.
	code, out = fx.pollWithCode(t, deviceCode, "")
	if code != 200 || out["status"] != "pending_browser" || out["token"] != nil {
		t.Fatalf("poll without proof: %d %+v", code, out)
	}
	code, _ = fx.pollWithCode(t, deviceCode, strings.Repeat("B", 42)+"A")
	if code != http.StatusForbidden {
		t.Fatalf("poll with wrong proof: %d", code)
	}
	code, _ = fx.pollWithCode(t, deviceCode, "not-a-secret")
	if code != http.StatusBadRequest {
		t.Fatalf("poll with malformed proof: %d", code)
	}
	// The wrong proofs consumed nothing: the correct code redeems exactly once.
	code, out = fx.pollWithCode(t, deviceCode, browserCode)
	if code != 200 || out["status"] != "ready" || out["token"] == "" || out["email"] != "owner@example.test" {
		t.Fatalf("redeem with proof: %d %+v", code, out)
	}
	code, out = fx.pollWithCode(t, deviceCode, browserCode)
	if code != 200 || out["status"] != "expired" || out["token"] != nil {
		t.Fatalf("proof replay: %d %+v", code, out)
	}
	var storedCode string
	if err := fx.store.pool.QueryRow(ctx, `SELECT callback_code FROM cli_device_requests WHERE id=$1`, requestID).Scan(&storedCode); err != nil {
		t.Fatal(err)
	}
	if storedCode != "" {
		t.Fatal("browser code survived redemption")
	}
	code, out = fx.status(t, fx.cookie, requestID)
	if code != 200 || out["status"] != "completed" || out["callbackUrl"] != nil {
		t.Fatalf("post-redeem status: %d %+v", code, out)
	}
}

// TestCLIAuthVerifiedSignupThroughCardSetup proves the full customer path: a
// brand-new account completed through the real public email challenge can
// approve an automatic request, finish card setup and hand the CLI a scoped
// credential — all against the private fixture, no seeded session shortcuts.
func TestCLIAuthVerifiedSignupThroughCardSetup(t *testing.T) {
	gateway, stripe := newCLIStripeFixture(t)
	fx := cliAuthTestFixture(t, gateway)

	// A fresh automatic request is anonymous; approving it without a browser
	// session is unauthorized.
	deviceCode, requestID := fx.startAuto(t, 12345, cliTestBrowserState)
	rec := requestJSON(t, fx.h, http.MethodPost, "/v1/cli/activation/approve", map[string]string{"requestId": requestID}, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("approve without a session: %d %s", rec.Code, rec.Body.String())
	}

	// The real public signup: email challenge through the local outbox, a
	// fresh verified account with a freshly authenticated session.
	finish := signupHTTP(t, fx.h, "cli-new-signup@example.test")
	requireStatus(t, finish, http.StatusCreated)
	var session *http.Cookie
	for _, c := range finish.Result().Cookies() {
		if c.Name == fx.h.humanCookieName() && c.MaxAge != 0 {
			session = c
		}
	}
	if session == nil {
		t.Fatal("signup did not issue a session cookie")
	}
	rec = requestJSON(t, fx.h, http.MethodGet, "/v1/cli/activation", nil, session)
	if rec.Code != 200 {
		t.Fatalf("activation for the new account: %d %s", rec.Code, rec.Body.String())
	}
	var activation struct {
		Email      string `json:"email"`
		RecentAuth bool   `json:"recentAuth"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &activation); err != nil {
		t.Fatal(err)
	}
	if activation.Email != "cli-new-signup@example.test" || !activation.RecentAuth {
		t.Fatalf("fresh signup activation: %+v", activation)
	}

	// The new signer approves the opaque request; with no card on file the
	// request advances to the card step — pending, no callback yet.
	code, out := fx.approveRequest(t, session, requestID)
	if code != 200 || out["status"] != "pending_card" || out["checkoutUrl"] == "" || out["callbackUrl"] != nil {
		t.Fatalf("signup approve: %d %+v", code, out)
	}
	code, out = fx.pollWithCode(t, deviceCode, "")
	if code != 200 || out["status"] != "pending_card" || out["token"] != nil {
		t.Fatalf("poll during card step: %d %+v", code, out)
	}

	// Completing the provider session reconciles to ready with the loopback
	// callback carrying the one-time browser proof.
	stripe.completeSession(t, requestID)
	code, out = fx.status(t, session, requestID)
	if code != 200 || out["status"] != "ready" || out["callbackUrl"] == "" {
		t.Fatalf("status after card: %d %+v", code, out)
	}
	browserCode := cliParseCallbackURL(t, out["callbackUrl"].(string), 12345, cliTestBrowserState)
	code, out = fx.pollWithCode(t, deviceCode, browserCode)
	if code != 200 || out["status"] != "ready" || out["token"] == "" || out["email"] != "cli-new-signup@example.test" {
		t.Fatalf("redeem for new signup: %d %+v", code, out)
	}
	token := out["token"].(string)

	req := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	fx.h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "cli-new-signup@example.test") {
		t.Fatalf("me with the signup credential: %d %s", rec.Code, rec.Body.String())
	}
}
