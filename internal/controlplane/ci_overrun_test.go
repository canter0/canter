package controlplane

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/canter0/canter/pricing"
	"github.com/canter0/canter/sdk"
)

func ciOverrunSettingsBody(enabled bool, limit int64, accepted string) string {
	payload := map[string]any{
		"paidOverrunEnabled":     enabled,
		"monthlySpendLimitCents": limit,
		"cacheEnabled":           true,
		"retainFailedMinutes":    0,
		"defaultSize":            "linux-x64-4",
	}
	if accepted != "" {
		payload["acceptedRateVersion"] = accepted
	}
	raw, _ := json.Marshal(payload)
	return string(raw)
}

func ciPatchSettings(t *testing.T, h http.Handler, workspace, token, body string) (int, string) {
	t.Helper()
	req := ciAuthedRequest(t, http.MethodPatch, "/v1/workspaces/"+workspace+"/ci/settings", token, body)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestCIOverrunSettings(t *testing.T) {
	ctx := context.Background()
	s, c, token := operatorFixture(t)
	gateway, stripe := billingTestGateway(t)
	s.ConfigureBilling(gateway)
	s.SetCIRateV2Enabled(true)
	ciEnableProduct(t, s, ctx, c.WorkspaceID, c.AccountID)
	installation := ciSeedInstallation(t, s, ctx, c.WorkspaceID, 7001)
	ciSeedRepo(t, s, ctx, c.WorkspaceID, installation, 9201, "octo/testrepo", true)
	h := ciTestServer(s, CIConfig{AppID: 42, AppSlug: "canter-ci", PrivateKeyPEM: ciTestKey(t), WebhookSecret: []byte(ciTestWebhookSecret)})
	upsertBilling := func(status string, start, end time.Time) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, `INSERT INTO workspace_billing(workspace_id,customer_id,subscription_id,status,period_start,period_end) VALUES($1,'cus_test','sub_test',$2,$3,$4) ON CONFLICT(workspace_id) DO UPDATE SET customer_id=EXCLUDED.customer_id,subscription_id=EXCLUDED.subscription_id,status=EXCLUDED.status,period_start=EXCLUDED.period_start,period_end=EXCLUDED.period_end`, c.WorkspaceID, status, start, end); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	upsertBilling("active", now.Add(-time.Hour), now.Add(24*time.Hour))

	settings, err := s.CISettings(ctx, c.WorkspaceID)
	if err != nil || settings.PaidOverrunEnabled {
		t.Fatalf("paid overrun default: %+v %v", settings, err)
	}
	enabledBody := ciOverrunSettingsBody(true, 2, pricing.CIRateVersion)
	if code, body := ciPatchSettings(t, h, c.WorkspaceID, token, enabledBody); code != http.StatusConflict {
		t.Fatalf("default rollout allowed paid CI: %d %s", code, body)
	}
	s.SetCIPaidRolloutEnabled(true)
	s.SetCIPaidWorkspace("wrk_wrong")
	if code, body := ciPatchSettings(t, h, c.WorkspaceID, token, enabledBody); code != http.StatusConflict {
		t.Fatalf("wrong rollout workspace allowed paid CI: %d %s", code, body)
	}
	s.SetCIPaidWorkspace("")
	if st, err := s.CISettings(ctx, c.WorkspaceID); err != nil || st.PaidOverrunEnabled || s.ciPaidAvailable("") {
		t.Fatalf("rollout granted consent or accepted an empty workspace: %+v %v", st, err)
	}
	s.SetCIRateV2Enabled(false)
	if code, body := ciPatchSettings(t, h, c.WorkspaceID, token, enabledBody); code != http.StatusConflict {
		t.Fatalf("legacy contract allowed paid CI: %d %s", code, body)
	}
	s.SetCIRateV2Enabled(true)
	for _, test := range []struct {
		name   string
		mutate func(*Principal)
	}{
		{"personal API key", func(p *Principal) { p.APIKey = &PersonalAPIKey{} }},
		{"CLI token", func(p *Principal) { p.CLI = &CLIToken{} }},
		{"missing human session", func(p *Principal) { p.Actor.SessionID = "" }},
	} {
		t.Run("bearer cannot authorize/"+test.name, func(t *testing.T) {
			principal := Principal{Account: &Account{ID: c.AccountID}, Actor: sdk.ActorRef{Kind: "human", ID: c.AccountID, SessionID: "browser-session"}}
			test.mutate(&principal)
			req := ciAuthedRequest(t, http.MethodPatch, "/v1/workspaces/"+c.WorkspaceID+"/ci/settings", token, enabledBody)
			rec := httptest.NewRecorder()
			h.ciSettingsPatch(rec, req, principal, c.WorkspaceID)
			if rec.Code != http.StatusConflict {
				t.Fatalf("bearer opt-in status=%d body=%s", rec.Code, rec.Body.String())
			}
		})
	}
	if code, body := ciPatchSettings(t, h, c.WorkspaceID, token, enabledBody); code != http.StatusOK {
		t.Fatalf("owner opt-in: %d %s", code, body)
	}
	var saved bool
	var customer, subscription string
	if err := s.pool.QueryRow(ctx, `SELECT paid_overrun_enabled,paid_customer_id,paid_subscription_id FROM ci_settings WHERE workspace_id=$1`, c.WorkspaceID).Scan(&saved, &customer, &subscription); err != nil {
		t.Fatal(err)
	}
	if !saved || customer != "cus_test" || subscription != "sub_test" {
		t.Fatalf("saved consent: enabled=%v customer=%q subscription=%q", saved, customer, subscription)
	}
	req := ciAuthedRequest(t, http.MethodGet, "/v1/workspaces/"+c.WorkspaceID+"/ci", token, "")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("overview: %d %s", rec.Code, rec.Body.String())
	}
	var overview CIOverview
	if err := json.Unmarshal(rec.Body.Bytes(), &overview); err != nil {
		t.Fatal(err)
	}
	if !overview.PaidOverrunActive {
		t.Fatal("active bound consent is not reported")
	}

	disableBody := ciOverrunSettingsBody(false, 2, "")
	if code, body := ciPatchSettings(t, h, c.WorkspaceID, token, disableBody); code != http.StatusOK {
		t.Fatalf("disable before negative cases: %d %s", code, body)
	}
	assertDenied := func(name string) {
		t.Helper()
		if code, body := ciPatchSettings(t, h, c.WorkspaceID, token, enabledBody); code == http.StatusOK {
			t.Fatalf("%s enabled paid CI: %d %s", name, code, body)
		}
		if err := s.pool.QueryRow(ctx, `SELECT paid_overrun_enabled FROM ci_settings WHERE workspace_id=$1`, c.WorkspaceID).Scan(&saved); err != nil {
			t.Fatal(err)
		}
		if saved {
			t.Fatalf("%s persisted paid approval", name)
		}
	}

	if code, _ := ciPatchSettings(t, h, c.WorkspaceID, token, ciOverrunSettingsBody(true, 2, pricing.CIRateVersionV1)); code != http.StatusConflict {
		t.Fatalf("wrong accepted rate: %d", code)
	}
	if err := s.pool.QueryRow(ctx, `SELECT paid_overrun_enabled FROM ci_settings WHERE workspace_id=$1`, c.WorkspaceID).Scan(&saved); err != nil || saved {
		t.Fatalf("wrong rate persisted approval: %v %v", saved, err)
	}
	if code, _ := ciPatchSettings(t, h, c.WorkspaceID, token, ciOverrunSettingsBody(true, 0, pricing.CIRateVersion)); code != http.StatusBadRequest {
		t.Fatalf("zero cap: %d", code)
	}

	operator, _, operatorToken, err := s.Signup(ctx, "ci-operator@example.com", "correct horse battery staple", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.pool.Exec(ctx, `INSERT INTO memberships(account_id,workspace_id,role) VALUES($1,$2,'operator')`, operator.ID, c.WorkspaceID); err != nil {
		t.Fatal(err)
	}
	if code, _ := ciPatchSettings(t, h, c.WorkspaceID, operatorToken, enabledBody); code != http.StatusForbidden {
		t.Fatalf("non-owner HTTP save: %d", code)
	}
	if err := s.SaveCISettings(ctx, c.WorkspaceID, operator.ID, CISettings{PaidOverrunEnabled: true, MonthlySpendLimitCents: 2, CacheEnabled: true, DefaultSize: "linux-x64-4"}); err != ErrForbidden {
		t.Fatalf("non-owner store save: %v", err)
	}

	if _, err := s.pool.Exec(ctx, `UPDATE workspace_billing SET status='canceled' WHERE workspace_id=$1`, c.WorkspaceID); err != nil {
		t.Fatal(err)
	}
	assertDenied("inactive billing")
	upsertBilling("active", now.Add(-2*time.Hour), now.Add(-time.Hour))
	assertDenied("expired billing")
	if _, err := s.pool.Exec(ctx, `DELETE FROM workspace_billing WHERE workspace_id=$1`, c.WorkspaceID); err != nil {
		t.Fatal(err)
	}
	assertDenied("missing billing")
	upsertBilling("active", now.Add(-time.Hour), now.Add(24*time.Hour))

	stripe.paid = false
	assertDenied("unverified card")
	stripe.paid = true

	if _, err := s.pool.Exec(ctx, `UPDATE ci_github_installations SET account_type='Organization' WHERE workspace_id=$1`, c.WorkspaceID); err != nil {
		t.Fatal(err)
	}
	assertDenied("organization-only installation")
	if _, err := s.pool.Exec(ctx, `UPDATE ci_github_installations SET account_type='User' WHERE workspace_id=$1`, c.WorkspaceID); err != nil {
		t.Fatal(err)
	}

	if code, body := ciPatchSettings(t, h, c.WorkspaceID, token, enabledBody); code != http.StatusOK {
		t.Fatalf("owner re-opt-in: %d %s", code, body)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE workspace_billing SET subscription_id='sub_changed' WHERE workspace_id=$1`, c.WorkspaceID); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, ciAuthedRequest(t, http.MethodGet, "/v1/workspaces/"+c.WorkspaceID+"/ci", token, ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("paused overview: %d %s", rec.Code, rec.Body.String())
	}
	overview = CIOverview{}
	if err := json.Unmarshal(rec.Body.Bytes(), &overview); err != nil {
		t.Fatal(err)
	}
	if !overview.Settings.PaidOverrunEnabled || overview.PaidOverrunActive {
		t.Fatalf("paused consent misrepresented: %+v", overview)
	}
	paused := false
	for _, feature := range overview.Features {
		if feature.ID == "paid-overrun" && strings.Contains(feature.Description, "paused") {
			paused = true
		}
	}
	if !paused {
		t.Fatal("paused consent has no owner-safe explanation")
	}
	if code, body := ciPatchSettings(t, h, c.WorkspaceID, token, enabledBody); code == http.StatusOK || !strings.Contains(body, "Turn paid overrun off and save before approving a new billing account.") {
		t.Fatalf("stale consent response: %d %s", code, body)
	}
	if err := s.pool.QueryRow(ctx, `SELECT paid_overrun_enabled,paid_customer_id,paid_subscription_id FROM ci_settings WHERE workspace_id=$1`, c.WorkspaceID).Scan(&saved, &customer, &subscription); err != nil {
		t.Fatal(err)
	}
	if !saved || customer != "cus_test" || subscription != "sub_test" {
		t.Fatalf("stale consent overwritten: enabled=%v customer=%q subscription=%q", saved, customer, subscription)
	}

	gateway.Config.Enabled = false
	if code, body := ciPatchSettings(t, h, c.WorkspaceID, token, disableBody); code != http.StatusOK {
		t.Fatalf("disable after billing gateway stopped: %d %s", code, body)
	}
	if err := s.pool.QueryRow(ctx, `SELECT paid_overrun_enabled,paid_customer_id,paid_subscription_id FROM ci_settings WHERE workspace_id=$1`, c.WorkspaceID).Scan(&saved, &customer, &subscription); err != nil {
		t.Fatal(err)
	}
	if saved || customer != "" || subscription != "" {
		t.Fatalf("disable did not clear durable consent: %v %q %q", saved, customer, subscription)
	}

	var metadata string
	if err := s.pool.QueryRow(ctx, `SELECT COALESCE(string_agg(metadata::text,' '),' ') FROM audit_events WHERE workspace_id=$1 AND action='ci.settings.updated'`, c.WorkspaceID).Scan(&metadata); err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{"paidOverrunEnabled", "monthlySpendLimitCents", "rateVersion"} {
		if !strings.Contains(metadata, required) {
			t.Fatalf("settings audit missing %s: %s", required, metadata)
		}
	}
	if strings.Contains(metadata, "cus_test") || strings.Contains(metadata, "sub_test") {
		t.Fatal("settings audit exposed payment identifiers")
	}
}
