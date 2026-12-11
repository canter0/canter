package controlplane

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/canter0/canter/sdk"
)

func TestSecurityQoLRecoveryCodeNotice(t *testing.T) {
	h, _ := superSandboxFixture(t)
	ctx := context.Background()
	mailer := &authTestMailer{}
	h.config.PublicURL = "https://canter.test/"
	h.config.Secrets = testVault(t)
	h.config.Auth.Mailer = mailer
	now := time.Now()
	a := authAccount{ID: "owner", Email: "owner@example.test", Verified: &now}
	code := "synthetic-recovery-code"
	superSandboxExec(t, h, `INSERT INTO account_totp(account_id,key_id,ciphertext,enabled_at) VALUES('owner','test',decode('00','hex'),now())`)
	superSandboxExec(t, h, `INSERT INTO account_recovery_codes(account_id,code_hash) VALUES('owner',$1)`, recoveryHash(code))

	attempt := func(value string, commit bool) error {
		tx, err := h.service.Store.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if err = h.verifyFactorTx(ctx, tx, a, value); err != nil {
			return err
		}
		if commit {
			return tx.Commit(ctx)
		}
		return nil
	}
	if err := attempt("not-a-valid-code", true); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("invalid code: %v", err)
	}
	if err := attempt(code, false); err != nil {
		t.Fatalf("rolled back attempt: %v", err)
	}
	var count int
	if err := h.service.Store.pool.QueryRow(ctx, `SELECT count(*) FROM auth_email_outbox`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("rolled back outbox count=%d err=%v", count, err)
	}
	if err := attempt(code, true); err != nil {
		t.Fatal(err)
	}
	if err := attempt(code, true); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("replayed code: %v", err)
	}
	if err := h.service.Store.pool.QueryRow(ctx, `SELECT count(*) FROM auth_email_outbox`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("accepted outbox count=%d err=%v", count, err)
	}
	if len(mailer.messages) != 0 {
		t.Fatal("authentication must not send mail")
	}
	delivered, err := h.deliverAuthEmail(ctx)
	if err != nil || !delivered || len(mailer.messages) != 1 {
		t.Fatalf("fake delivery: delivered=%v messages=%d err=%v", delivered, len(mailer.messages), err)
	}
	mail := mailer.messages[0]
	wantText := "A recovery code was used on your Canter account. If this wasn't you, review your active sessions: https://canter.test/app/account/security#active-sessions"
	if mail.To != a.Email || mail.Subject != "Canter recovery code used" || mail.Text != wantText || strings.Contains(mail.Text, code) {
		t.Fatalf("unexpected notice: %+v", mail)
	}
	if err := h.service.Store.pool.QueryRow(ctx, `SELECT count(*) FROM account_security_events WHERE action='Recovery code used'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("event count=%d err=%v", count, err)
	}
	unverified := "synthetic-unverified-code"
	superSandboxExec(t, h, `INSERT INTO account_recovery_codes(account_id,code_hash) VALUES('owner',$1)`, recoveryHash(unverified))
	a.Verified = nil
	if err := attempt(unverified, true); err != nil {
		t.Fatal(err)
	}
	if err := h.service.Store.pool.QueryRow(ctx, `SELECT count(*) FROM auth_email_outbox`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("unverified account outbox count=%d err=%v", count, err)
	}
	a.Verified = &now
	failingMail := "synthetic-mail-failure-code"
	superSandboxExec(t, h, `INSERT INTO account_recovery_codes(account_id,code_hash) VALUES('owner',$1)`, recoveryHash(failingMail))
	superSandboxExec(t, h, `ALTER TABLE auth_email_outbox RENAME COLUMN ciphertext TO unavailable_ciphertext`)
	if err := attempt(failingMail, true); err != nil {
		t.Fatalf("mail failure must not block recovery: %v", err)
	}
	if err := h.service.Store.pool.QueryRow(ctx, `SELECT count(*) FROM account_security_events WHERE action='Recovery code used'`).Scan(&count); err != nil || count != 3 {
		t.Fatalf("savepoint event count=%d err=%v", count, err)
	}
}

func TestSecurityQoLRecoveryCodeReauth(t *testing.T) {
	fixture, _ := superSandboxFixture(t)
	mailer := &authTestMailer{}
	h := NewHTTPServer(fixture.service, HTTPConfig{PublicURL: "https://canter.test", Secrets: testVault(t), Auth: AuthConfig{Mailer: mailer}}).(*HTTPServer)
	ctx := context.Background()
	code := "synthetic-reauth-code"
	superSandboxExec(t, h, `UPDATE accounts SET email_verified_at=now() WHERE id='owner'`)
	superSandboxExec(t, h, `INSERT INTO account_totp(account_id,key_id,ciphertext,enabled_at) VALUES('owner','test',decode('00','hex'),now())`)
	superSandboxExec(t, h, `INSERT INTO account_recovery_codes(account_id,code_hash) VALUES('owner',$1)`, recoveryHash(code))
	tx, err := h.service.Store.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	a, err := authAccountTx(ctx, tx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	token, err := h.issueSessionTx(ctx, tx, a, true, httptest.NewRequest(http.MethodGet, "/", nil))
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: h.humanCookieName(), Value: token}
	w := authRequest(t, h, "security/reauth", map[string]string{"code": "invalid-code"}, cookie)
	requireStatus(t, w, http.StatusUnauthorized)
	w = authRequest(t, h, "security/reauth", map[string]string{"code": code}, cookie)
	requireStatus(t, w, http.StatusOK)
	var count int
	if err := h.service.Store.pool.QueryRow(ctx, `SELECT count(*) FROM auth_email_outbox`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("committed reauth outbox count=%d err=%v", count, err)
	}
	if len(mailer.messages) != 0 {
		t.Fatal("reauth must not send mail")
	}
}

func TestSecurityQoLAuditAccessFilter(t *testing.T) {
	h, actor := superSandboxFixture(t)
	ctx := context.Background()
	for i, action := range []string{"member.invited", "sandbox.created", "agent.revoked", "change.drafted", "app.access.installed"} {
		if err := h.service.Store.Audit(ctx, "ws", actor, action, "shared app", nil); err != nil {
			t.Fatal(err)
		}
		if _, err := h.service.Store.pool.Exec(ctx, `UPDATE audit_events SET occurred_at=$1 WHERE workspace_id='ws' AND action=$2`, time.Unix(int64(1000+i), 0), action); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.service.Store.Audit(ctx, "other", sdk.ActorRef{Kind: "human", ID: "outsider"}, "member.removed", "other", nil); err != nil {
		t.Fatal(err)
	}
	read := func(path string, principal Principal, workspace string) (int, []AuditEventView, string) {
		t.Helper()
		w := httptest.NewRecorder()
		h.workspaceAudit(w, httptest.NewRequest(http.MethodGet, path, nil), principal, workspace)
		var body struct {
			Events []AuditEventView `json:"events"`
			Next   string           `json:"nextCursor"`
		}
		if w.Code == http.StatusOK {
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
		}
		return w.Code, body.Events, body.Next
	}
	owner := Principal{Account: &Account{ID: "owner"}, Actor: actor}
	status, first, cursor := read("/audit?category=access&limit=2", owner, "ws")
	if status != 200 || len(first) != 2 || first[0].Action != "app.access.installed" || first[1].Action != "agent.revoked" || cursor == "" {
		t.Fatalf("first page status=%d events=%+v cursor=%q", status, first, cursor)
	}
	status, second, next := read("/audit?category=access&limit=2&before="+cursor, owner, "ws")
	if status != 200 || len(second) != 1 || second[0].Action != "member.invited" || next != "" {
		t.Fatalf("second page status=%d events=%+v cursor=%q", status, second, next)
	}
	status, all, _ := read("/audit", owner, "ws")
	if status != 200 || len(all) != 5 {
		t.Fatalf("all events status=%d count=%d", status, len(all))
	}
	for _, tc := range []struct {
		path      string
		principal Principal
		workspace string
		status    int
	}{
		{"/audit?category=unknown", owner, "ws", 400},
		{"/audit?category=access", owner, "other", 404},
		{"/audit?category=access", Principal{}, "ws", 403},
	} {
		status, _, _ := read(tc.path, tc.principal, tc.workspace)
		if status != tc.status {
			t.Fatalf("%s workspace=%s got=%d want=%d", tc.path, tc.workspace, status, tc.status)
		}
	}
}

func TestSecurityQoLDeploymentStaleCode(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code bool
	}{
		{fmt.Errorf("%w: workspace changed", errDeploymentApprovalStale), true},
		{ErrConflict, false},
		{fmt.Errorf("%w: deployment already running", ErrConflict), false},
	} {
		w := httptest.NewRecorder()
		writeStoreError(w, tc.err)
		var body struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if w.Code != 409 || (body.Error.Code == "deployment_approval_stale") != tc.code {
			t.Fatalf("err=%v status=%d body=%s", tc.err, w.Code, w.Body.String())
		}
	}
	for _, tc := range []struct {
		failure string
		want    string
	}{
		{"conflict: deployment_approval_stale: deployment plan no longer matches its immutable digest", "deployment_approval_stale"},
		{"conflict: workspace changed after the initial deployment was drafted", "deployment_approval_stale"},
		{"conflict: already running", "initial deployment failed; operator inspection required"},
	} {
		got := publicInitialDeployment(InitialDeployment{Failure: tc.failure}).Failure
		if got != tc.want {
			t.Fatalf("public failure %q: got %q want %q", tc.failure, got, tc.want)
		}
	}
	for _, tc := range []struct {
		failure string
		want    string
	}{
		{"conflict: deployment_approval_stale: change base revision is stale", "deployment_approval_stale"},
		{"conflict: change base revision is stale", "deployment_approval_stale"},
		{"provider error containing private details", "operation failed; operator inspection required"},
	} {
		if got := publicExecution(Execution{Failure: tc.failure}).Failure; got != tc.want {
			t.Fatalf("public execution failure %q: got %q want %q", tc.failure, got, tc.want)
		}
	}
	inspection := publicChangeInspection(ChangeInspection{Execution: &Execution{Phase: "failed", Failure: "conflict: change base revision is stale"}})
	if inspection.Execution == nil || inspection.Execution.Failure != "deployment_approval_stale" {
		t.Fatalf("change inspection did not expose stale marker: %+v", inspection.Execution)
	}
}

func TestSecurityQoLInitialDeploymentStaleRevision(t *testing.T) {
	h, actor := superSandboxFixture(t)
	ctx := context.Background()
	var revision int64
	if err := h.service.Store.pool.QueryRow(ctx, `SELECT revision FROM workspaces WHERE id='ws'`).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	plan := InitialDeploymentPlan{WorkspaceRevision: revision}
	digest, err := digestInitialDeployment(plan)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	deployment := InitialDeployment{SchemaVersion: "v1", ID: "dep_security_qol", WorkspaceID: "ws", System: "test", Phase: "drafted", Digest: digest, Plan: plan, CreatedAt: now, UpdatedAt: now}
	if err := h.service.Store.CreateInitialDeployment(ctx, deployment); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.Store.AuthorizeInitialDeployment(ctx, "ws", deployment.ID, "", actor); !errors.Is(err, ErrConflict) || errors.Is(err, errDeploymentApprovalStale) {
		t.Fatalf("empty digest should be generic conflict: %v", err)
	}
	superSandboxExec(t, h, `UPDATE workspaces SET revision=revision+1 WHERE id='ws'`)
	if _, err := h.service.Store.AuthorizeInitialDeployment(ctx, "ws", deployment.ID, digest, actor); !errors.Is(err, errDeploymentApprovalStale) {
		t.Fatalf("stale revision should reject approval: %v", err)
	}
	if replacement, err := h.service.Store.replacementInitialDeploymentID(ctx, deployment); err != nil || replacement != "" {
		t.Fatalf("unexpected replacement %q: %v", replacement, err)
	}
	deployment.Phase = "failed"
	deployment.Failure = "conflict: workspace changed after the initial deployment was drafted"
	raw, err := json.Marshal(deployment)
	if err != nil {
		t.Fatal(err)
	}
	superSandboxExec(t, h, `UPDATE initial_deployments SET phase='failed',document=$2 WHERE id=$1`, deployment.ID, raw)
	replacement := deployment
	replacement.ID = "dep_security_qol_replacement"
	replacement.Phase = "drafted"
	replacement.Failure = ""
	replacement.CreatedAt = now.Add(time.Second)
	replacement.Plan.WorkspaceRevision++
	replacement.Digest, err = digestInitialDeployment(replacement.Plan)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.service.Store.CreateInitialDeployment(ctx, replacement); err != nil {
		t.Fatal(err)
	}
	if got, err := h.service.Store.replacementInitialDeploymentID(ctx, deployment); err != nil || got != replacement.ID {
		t.Fatalf("newer replacement %q: %v", got, err)
	}
	otherWorkspace := deployment
	otherWorkspace.WorkspaceID = "other"
	if got, err := h.service.Store.replacementInitialDeploymentID(ctx, otherWorkspace); err != nil || got != "" {
		t.Fatalf("cross-workspace replacement %q: %v", got, err)
	}
	otherSystem := deployment
	otherSystem.System = "other-system"
	if got, err := h.service.Store.replacementInitialDeploymentID(ctx, otherSystem); err != nil || got != "" {
		t.Fatalf("cross-system replacement %q: %v", got, err)
	}
	recorder := httptest.NewRecorder()
	h.initialDeployments(recorder, httptest.NewRequest(http.MethodGet, "/", nil), Principal{}, "ws", []string{deployment.ID})
	var response struct {
		ReplacementID string `json:"replacementDeploymentId"`
		Failure       string `json:"failure"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil || recorder.Code != http.StatusOK || response.ReplacementID != replacement.ID || response.Failure != "deployment_approval_stale" {
		t.Fatalf("stale detail status=%d response=%s err=%v", recorder.Code, recorder.Body.String(), err)
	}
	superSandboxExec(t, h, `UPDATE initial_deployments SET phase='failed' WHERE id=$1`, replacement.ID)
	explicit := replacement
	explicit.ID = "dep_security_qol_explicit"
	explicit.CreatedAt = now.Add(-time.Second)
	explicit.Plan.ReplacesDeploymentID = deployment.ID
	explicit.Digest, err = digestInitialDeployment(explicit.Plan)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.service.Store.CreateInitialDeployment(ctx, explicit); err != nil {
		t.Fatal(err)
	}
	if got, err := h.service.Store.replacementInitialDeploymentID(ctx, deployment); err != nil || got != explicit.ID {
		t.Fatalf("explicit replacement %q: %v", got, err)
	}
}

func TestSharedAppAuditPrivateFixture(t *testing.T) {
	h, private, _, _, install := extensionFixture(t, "http://127.0.0.1:19876", "bearer")
	ctx := context.Background()
	store := h.service.Store
	read := func() []AuditEventView {
		t.Helper()
		events, _, err := store.auditEvents(ctx, private.WorkspaceID, private.AccountID, "", 50, auditAccessActions)
		if err != nil {
			t.Fatal(err)
		}
		return events
	}
	before := len(read())
	input := extensionInstallEdit(install)
	input.ExpectedRevision = 0
	if _, err := store.InstallWrenExtension(ctx, private.WorkspaceID, private.AccountID, input); err != nil {
		t.Fatal(err)
	}
	if _, err := h.ConfigureWrenExtensionCredential(ctx, private.WorkspaceID, private.AccountID, install.ID, WrenExtensionCredentialInput{Value: "synthetic-private-credential"}); err != nil {
		t.Fatal(err)
	}
	if len(read()) != before {
		t.Fatal("idempotent install or private credential generated organization audit")
	}
	input.ExpectedRevision = install.Revision
	input.Enabled = false
	updated, err := store.InstallWrenExtension(ctx, private.WorkspaceID, private.AccountID, input)
	if err != nil {
		t.Fatal(err)
	}
	input = extensionInstallEdit(updated)
	input.Revoke = true
	revoked, err := store.InstallWrenExtension(ctx, private.WorkspaceID, private.AccountID, input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.InstallWrenExtension(ctx, private.WorkspaceID, private.AccountID, input); err != nil {
		t.Fatalf("idempotent revoke: %v", err)
	}
	input = extensionInstallEdit(revoked)
	input.Enabled = true
	if _, err := store.InstallWrenExtension(ctx, private.WorkspaceID, private.AccountID, input); !errors.Is(err, ErrConflict) {
		t.Fatalf("revoked install unexpectedly resumed: %v", err)
	}
	events := read()
	found := map[string]int{}
	for _, event := range events {
		if strings.HasPrefix(event.Action, "app.access.") {
			found[event.Action]++
			raw, _ := json.Marshal(event)
			if event.Subject != "shared app" || strings.Contains(string(raw), "synthetic-private-credential") || strings.Contains(string(raw), "127.0.0.1") || strings.Contains(string(raw), install.ConversationID) {
				t.Fatalf("sensitive shared-app audit: %s", raw)
			}
		}
	}
	if found["app.access.installed"] != 1 || found["app.access.updated"] != 1 || found["app.access.revoked"] != 1 {
		t.Fatalf("unexpected access events: %v", found)
	}
}
