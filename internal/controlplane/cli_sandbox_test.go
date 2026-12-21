package controlplane

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/canter0/canter/internal/wrencomputer"
)

type cliSandboxCredential struct {
	token   string
	tokenID string
	grantID string
}

func cliSandboxHTTP(t *testing.T, h http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	return res
}

func cliSandboxFixture(t *testing.T) *sandboxFixtureT {
	t.Helper()
	f := sandboxFixture(t)
	f.h.config.CLIAuthEnabled = true
	if _, err := f.s.pool.Exec(context.Background(), `UPDATE accounts SET email_verified_at=now() WHERE id=$1`, f.account.ID); err != nil {
		t.Fatal(err)
	}
	f.enable(t)
	return f
}

func cliSandboxToken(t *testing.T, f *sandboxFixtureT, suffix string, grant bool) cliSandboxCredential {
	t.Helper()
	ctx := context.Background()
	var authVersion int64
	if err := f.s.pool.QueryRow(ctx, `SELECT auth_version FROM accounts WHERE id=$1`, f.account.ID).Scan(&authVersion); err != nil {
		t.Fatal(err)
	}
	secretMaterial := sha256.Sum256([]byte("cli sandbox fixture " + suffix))
	secretBody := base64.RawURLEncoding.EncodeToString(secretMaterial[:])
	token := cliTokenPrefix + secretBody
	requestID := "clr_test_" + suffix
	tokenID := "clt_test_" + suffix
	if len(requestID) > 128 || len(tokenID) > 128 {
		t.Fatal("test id too long")
	}
	if _, err := f.s.pool.Exec(ctx, `INSERT INTO cli_device_requests(id,device_secret_hash,user_code,state,account_id,workspace_id,auth_version,approved_at,redeemed_at,created_at,expires_at) VALUES($1,$2,$3,'redeemed',$4,$5,$6,now(),now(),now(),now()+interval '1 day')`, requestID, secretHash("device-"+suffix), "CODE"+suffix, f.account.ID, f.space.ID, authVersion); err != nil {
		t.Fatal(err)
	}
	var grantID any
	credential := cliSandboxCredential{token: token, tokenID: tokenID}
	if grant {
		credential.grantID = "csg_test_" + suffix
		grantID = credential.grantID
	}
	if _, err := f.s.pool.Exec(ctx, `INSERT INTO cli_tokens(id,account_id,request_id,label,token_hash,prefix,auth_version,created_at,expires_at,sandbox_grant_id) VALUES($1,$2,$3,'test device',$4,$5,$6,now(),now()+interval '1 day',$7)`, tokenID, f.account.ID, requestID, secretHash(token), token[:cliTokenDisplayLen], authVersion, grantID); err != nil {
		t.Fatal(err)
	}
	return credential
}

func cliSandboxCreate(t *testing.T, f *sandboxFixtureT, cred cliSandboxCredential, key string, status int) Sandbox {
	t.Helper()
	path := "/v1/workspaces/" + f.space.ID + "/sandboxes"
	res := cliSandboxHTTP(t, f.h, http.MethodPost, path, cred.token, map[string]any{"name": "cli-test", "size": "free-1x1", "idempotencyKey": key, "enableIfNeeded": true})
	requireStatus(t, res, status)
	var v Sandbox
	if status < 300 {
		if err := json.Unmarshal(res.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
	}
	return v
}

func TestCLISandboxAccessApproval(t *testing.T) {
	f := cliSandboxFixture(t)
	cred := cliSandboxToken(t, f, "A", false)
	path := "/v1/cli/devices/" + cred.tokenID + "/sandbox-access"
	if _, err := f.s.pool.Exec(context.Background(), `UPDATE human_sessions SET authenticated_at=now()-interval '1 hour' WHERE account_id=$1`, f.account.ID); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, requestJSON(t, f.h, http.MethodPatch, path, map[string]bool{"enabled": true}, f.cookie), http.StatusPreconditionRequired)
	recentSession(t, f.s, f.cookie.Value)
	for _, invalid := range []any{map[string]any{}, map[string]any{"enabled": nil}, map[string]any{"enabled": true, "workspaceId": f.space.ID}} {
		requireStatus(t, requestJSON(t, f.h, http.MethodPatch, path, invalid, f.cookie), http.StatusBadRequest)
	}
	crossOrigin := httptest.NewRequest(http.MethodPatch, path, strings.NewReader(`{"enabled":true}`))
	crossOrigin.Header.Set("Origin", "https://untrusted.invalid")
	crossOrigin.Header.Set("Content-Type", "application/json")
	crossOrigin.AddCookie(f.cookie)
	blocked := httptest.NewRecorder()
	f.h.ServeHTTP(blocked, crossOrigin)
	requireStatus(t, blocked, http.StatusForbidden)
	res := requestJSON(t, f.h, http.MethodPatch, path, map[string]any{"enabled": true}, f.cookie)
	requireStatus(t, res, http.StatusOK)
	if !strings.Contains(res.Body.String(), `"sandboxAccess":true`) || strings.Contains(res.Body.String(), "csg_") {
		t.Fatalf("approval response: %s", res.Body)
	}
	readGrant := func() string {
		t.Helper()
		var id string
		if err := f.s.pool.QueryRow(context.Background(), `SELECT sandbox_grant_id FROM cli_tokens WHERE id=$1`, cred.tokenID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	first := readGrant()
	// Re-approval is idempotent and preserves the same grant.
	res = requestJSON(t, f.h, http.MethodPatch, path, map[string]any{"enabled": true}, f.cookie)
	requireStatus(t, res, http.StatusOK)
	if !strings.HasPrefix(first, "csg_") || readGrant() != first {
		t.Fatal("repeat approval rotated the active device grant")
	}
	list := requestJSON(t, f.h, http.MethodGet, "/v1/cli/devices", nil, f.cookie)
	requireStatus(t, list, http.StatusOK)
	if !strings.Contains(list.Body.String(), `"sandboxAccess":true`) || !strings.Contains(list.Body.String(), `"sandboxGrantsEnabled":true`) {
		t.Fatalf("device list omits capability state: %s", list.Body)
	}
	// The PATCH is browser-owner-only: the CLI credential itself cannot manage devices.
	denied := cliSandboxHTTP(t, f.h, http.MethodPatch, path, cred.token, map[string]any{"enabled": true})
	requireStatus(t, denied, http.StatusForbidden)
	// Disable clears the grant and subsequent sandbox mutation is denied.
	f.h.config.Sandboxes.Enabled = false
	res = requestJSON(t, f.h, http.MethodPatch, path, map[string]any{"enabled": false}, f.cookie)
	requireStatus(t, res, http.StatusOK)
	requireStatus(t, requestJSON(t, f.h, http.MethodPatch, path, map[string]any{"enabled": true}, f.cookie), http.StatusForbidden)
	f.h.config.Sandboxes.Enabled = true
	create := cliSandboxHTTP(t, f.h, http.MethodPost, "/v1/workspaces/"+f.space.ID+"/sandboxes", cred.token, map[string]any{"name": "denied", "size": "free-1x1", "idempotencyKey": "denied-create", "enableIfNeeded": true})
	requireStatus(t, create, http.StatusForbidden)
}

func TestCLISandboxCreateScopeAndReplay(t *testing.T) {
	f := cliSandboxFixture(t)
	cred := cliSandboxToken(t, f, "B", true)
	base := "/v1/workspaces/" + f.space.ID + "/sandboxes"

	ungranted := cliSandboxToken(t, f, "C", false)
	res := cliSandboxHTTP(t, f.h, http.MethodPost, base, ungranted.token, map[string]any{"name": "no", "size": "free-1x1", "idempotencyKey": "ungranted-create", "enableIfNeeded": true})
	requireStatus(t, res, http.StatusForbidden)

	created := cliSandboxCreate(t, f, cred, "create-key-1", http.StatusAccepted)
	if created.ID == "" || created.Size != "free-1x1" || created.Tier != "free" || strings.Contains(res.Body.String(), cred.token) {
		t.Fatalf("unexpected create receipt: %+v", created)
	}
	var bound string
	if err := f.s.pool.QueryRow(context.Background(), `SELECT cli_grant_id FROM sandboxes WHERE id=$1`, created.ID).Scan(&bound); err != nil || bound != cred.grantID {
		t.Fatalf("stored grant %q err %v", bound, err)
	}
	replay := cliSandboxCreate(t, f, cred, "create-key-1", http.StatusAccepted)
	if replay.ID != created.ID {
		t.Fatalf("replay created %s instead of %s", replay.ID, created.ID)
	}
	var count int
	if err := f.s.pool.QueryRow(context.Background(), `SELECT count(*) FROM sandboxes WHERE workspace_id=$1 AND name='cli-test'`, f.space.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("created sandbox count %d err %v", count, err)
	}
	res = cliSandboxHTTP(t, f.h, http.MethodPost, base, cred.token, map[string]any{"name": "changed", "size": "free-1x1", "idempotencyKey": "create-key-1", "enableIfNeeded": true})
	requireStatus(t, res, http.StatusConflict)

	denials := []struct {
		name string
		body map[string]any
	}{
		{"paid", map[string]any{"name": "x", "size": "s-1x2", "idempotencyKey": "deny-paid-1"}},
		{"unkeyed", map[string]any{"name": "x", "size": "free-1x1"}},
		{"environment", map[string]any{"name": "x", "size": "free-1x1", "idempotencyKey": "deny-env-1", "environment": map[string]any{"env": map[string]string{"A": "B"}}}},
		{"desktop", map[string]any{"name": "x", "size": "free-1x1", "idempotencyKey": "deny-desktop", "desktop": true}},
		{"idle", map[string]any{"name": "x", "size": "free-1x1", "idempotencyKey": "deny-idle-1", "idleTimeoutSeconds": 120}},
		{"snapshot", map[string]any{"name": "x", "size": "free-1x1", "idempotencyKey": "deny-snap-1", "snapshotId": "snp_test"}},
		{"template", map[string]any{"name": "x", "size": "free-1x1", "idempotencyKey": "deny-tmpl-1", "templateId": "tpl_test"}},
	}
	for _, tc := range denials {
		t.Run(tc.name, func(t *testing.T) {
			before := 0
			_ = f.s.pool.QueryRow(context.Background(), `SELECT count(*) FROM sandboxes WHERE workspace_id=$1`, f.space.ID).Scan(&before)
			res := cliSandboxHTTP(t, f.h, http.MethodPost, base, cred.token, tc.body)
			if res.Code != http.StatusForbidden && res.Code != http.StatusConflict {
				t.Fatalf("status %d body %s", res.Code, res.Body)
			}
			after := 0
			_ = f.s.pool.QueryRow(context.Background(), `SELECT count(*) FROM sandboxes WHERE workspace_id=$1`, f.space.ID).Scan(&after)
			if after != before {
				t.Fatalf("denied create mutated sandboxes: before=%d after=%d", before, after)
			}
		})
	}
}

func cliSubmitJob(t *testing.T, f *sandboxFixtureT, v Sandbox, token string, key, command string, status int) map[string]any {
	t.Helper()
	path := fmt.Sprintf("/v1/workspaces/%s/sandboxes/%s/jobs", v.WorkspaceID, v.ID)
	res := cliSandboxHTTP(t, f.h, http.MethodPost, path, token, map[string]any{"command": command, "idempotencyKey": key})
	requireStatus(t, res, status)
	var out map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil && status < 300 {
		t.Fatal(err)
	}
	return out
}

func TestCLISandboxKeyedJobsReplayStopAndGeneration(t *testing.T) {
	ctx := context.Background()
	f := cliSandboxFixture(t)
	cred := cliSandboxToken(t, f, "D", true)
	v := cliSandboxCreate(t, f, cred, "job-machine-key", http.StatusAccepted)
	jobPath := fmt.Sprintf("/v1/workspaces/%s/sandboxes/%s/jobs", v.WorkspaceID, v.ID)

	// CLI jobs must be keyed; key format is validated before any queue mutation.
	res := cliSandboxHTTP(t, f.h, http.MethodPost, jobPath, cred.token, map[string]any{"command": "echo no"})
	requireStatus(t, res, http.StatusForbidden)
	res = cliSandboxHTTP(t, f.h, http.MethodPost, jobPath, cred.token, map[string]any{"command": "echo no", "idempotencyKey": "bad key"})
	requireStatus(t, res, http.StatusConflict)
	var queuedCount int
	if err := f.s.pool.QueryRow(ctx, `SELECT count(*) FROM sandbox_command_queue`).Scan(&queuedCount); err != nil || queuedCount != 0 {
		t.Fatalf("invalid key queued %d rows err=%v", queuedCount, err)
	}

	first := cliSubmitJob(t, f, v, cred.token, "job-key-one", "printf own", http.StatusAccepted)
	jobID, _ := first["jobId"].(string)
	if jobID == "" || first["status"] != "queued" {
		t.Fatalf("first receipt %#v", first)
	}
	replay := cliSubmitJob(t, f, v, cred.token, "job-key-one", "printf own", http.StatusAccepted)
	if replay["jobId"] != jobID || replay["replayed"] != true || replay["status"] != "queued" {
		t.Fatalf("replay receipt %#v", replay)
	}
	if err := f.s.pool.QueryRow(ctx, `SELECT count(*) FROM sandbox_command_queue`).Scan(&queuedCount); err != nil || queuedCount != 1 {
		t.Fatalf("replay duplicated job count=%d err=%v", queuedCount, err)
	}
	res = cliSandboxHTTP(t, f.h, http.MethodPost, jobPath, cred.token, map[string]any{"command": "printf changed", "idempotencyKey": "job-key-one"})
	requireStatus(t, res, http.StatusConflict)

	// Keyed CLI jobs may not carry explicit or inherited secret references.
	res = cliSandboxHTTP(t, f.h, http.MethodPost, jobPath, cred.token, map[string]any{"command": "echo secret", "idempotencyKey": "job-key-secret", "secretRefs": map[string]string{"TOKEN": "sec_test"}})
	requireStatus(t, res, http.StatusConflict)

	// A keyed human job on the same machine is foreign to the CLI grant even
	// though the sandbox is the same. The grant can neither inspect nor stop it.
	humanJob := cliSandboxHTTP(t, f.h, http.MethodPost, jobPath, "", map[string]any{"command": "printf foreign", "idempotencyKey": "job-key-foreign"})
	// No cookie means this request is unauthenticated, not the intended human fixture.
	requireStatus(t, humanJob, http.StatusUnauthorized)
	foreignRes := requestJSON(t, f.h, http.MethodPost, jobPath, map[string]any{"command": "printf foreign", "idempotencyKey": "job-key-foreign"}, f.cookie)
	requireStatus(t, foreignRes, http.StatusAccepted)
	var foreignReceipt map[string]any
	if err := json.Unmarshal(foreignRes.Body.Bytes(), &foreignReceipt); err != nil {
		t.Fatal(err)
	}
	foreignID := foreignReceipt["jobId"].(string)
	for _, suffix := range []string{"", "/stop"} {
		method := http.MethodGet
		if suffix == "/stop" {
			method = http.MethodPost
		}
		res = cliSandboxHTTP(t, f.h, method, jobPath+"/"+foreignID+suffix, cred.token, nil)
		requireStatus(t, res, http.StatusForbidden)
	}

	// The grant can inspect and stop only its own queued keyed job.
	res = cliSandboxHTTP(t, f.h, http.MethodGet, jobPath+"/"+jobID, cred.token, nil)
	requireStatus(t, res, http.StatusOK)
	res = cliSandboxHTTP(t, f.h, http.MethodPost, jobPath+"/"+jobID+"/stop", cred.token, nil)
	requireStatus(t, res, http.StatusOK)
	if !strings.Contains(res.Body.String(), `"status":"cancelled"`) {
		t.Fatalf("stop receipt: %s", res.Body)
	}

	// Changing machine generation fences both key replay and durable job access.
	if _, err := f.s.pool.Exec(ctx, `UPDATE sandboxes SET generation=generation+1 WHERE id=$1`, v.ID); err != nil {
		t.Fatal(err)
	}
	res = cliSandboxHTTP(t, f.h, http.MethodGet, jobPath+"/"+jobID, cred.token, nil)
	requireStatus(t, res, http.StatusForbidden)
	res = cliSandboxHTTP(t, f.h, http.MethodPost, jobPath, cred.token, map[string]any{"command": "printf own", "idempotencyKey": "job-key-one"})
	requireStatus(t, res, http.StatusConflict)
}

func TestCLISandboxQueuedRevocationAndDispatch(t *testing.T) {
	ctx := context.Background()
	f := cliSandboxFixture(t)
	cred := cliSandboxToken(t, f, "E", true)
	v := cliSandboxCreate(t, f, cred, "queued-machine-key", http.StatusAccepted)
	job := cliSubmitJob(t, f, v, cred.token, "queued-job-key", "printf launch", http.StatusAccepted)
	jobID := job["jobId"].(string)

	// Revocation before launch leaves the durable replay row but cancels the
	// queued command at dispatch. Re-approval creates a different grant and does
	// not resurrect the old request.
	for _, enabled := range []bool{false, true} {
		requireStatus(t, requestJSON(t, f.h, http.MethodPatch, "/v1/cli/devices/"+cred.tokenID+"/sandbox-access", map[string]bool{"enabled": enabled}, f.cookie), http.StatusOK)
	}
	v = f.ready(t, v)
	if _, err := f.s.pool.Exec(ctx, `UPDATE sandboxes SET setup='{"status":"succeeded"}' WHERE id=$1`, v.ID); err != nil {
		t.Fatal(err)
	}
	if ok, err := f.h.dispatchSandboxCommand(ctx); err != nil || !ok {
		t.Fatalf("dispatch ok=%v err=%v", ok, err)
	}
	if len(f.jobs) != 0 {
		t.Fatal("revoked queued command reached the guest")
	}
	if row, found, err := f.s.queuedSandboxJob(ctx, v, jobID); err != nil || !found || row.Status != "cancelled" {
		t.Fatalf("revoked queue entry: status=%s found=%t err=%v", row.Status, found, err)
	}
	res := cliSandboxHTTP(t, f.h, http.MethodGet, fmt.Sprintf("/v1/workspaces/%s/sandboxes/%s/jobs/%s", v.WorkspaceID, v.ID, jobID), cred.token, nil)
	requireStatus(t, res, http.StatusForbidden)
}

func TestCLISandboxConcurrentAdmissionAndHeaders(t *testing.T) {
	f := cliSandboxFixture(t)
	cred := cliSandboxToken(t, f, "J", true)
	v := f.ready(t, cliSandboxCreate(t, f, cred, "machine-concurrent", 202))
	path := "/v1/workspaces/" + v.WorkspaceID + "/sandboxes/" + v.ID + "/jobs"
	send := func(body string, keys ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+cred.token)
		for _, key := range keys {
			r.Header.Add("Idempotency-Key", key)
		}
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		return w
	}
	const payload = `{"command":"printf ok","idempotencyKey":"one-key-123"}`
	for _, keys := range [][]string{{""}, {"another-key"}, {"one-key-123", "one-key-123"}} {
		requireStatus(t, send(payload, keys...), 409)
	}
	requireStatus(t, send(`{"command":"printf ok","env":{"A":"B"},"idempotencyKey":"other-key-123"}`), 403)
	results := make(chan *httptest.ResponseRecorder, 6)
	var wg sync.WaitGroup
	for range cap(results) {
		wg.Add(1)
		go func() { defer wg.Done(); results <- send(payload, "one-key-123") }()
	}
	wg.Wait()
	close(results)
	var id string
	committed := 0
	for res := range results {
		requireStatus(t, res, 202)
		var job struct {
			JobID, Status string
			Replayed      bool
		}
		if err := json.Unmarshal(res.Body.Bytes(), &job); err != nil || job.Status != "queued" || job.JobID == "" || (id != "" && id != job.JobID) {
			t.Fatal("divergent admissions for the same job")
		}
		id = job.JobID
		if !job.Replayed {
			committed++
		}
	}
	if committed != 1 {
		t.Fatalf("committed %d jobs", committed)
	}
	ctx := context.Background()
	if ok, err := f.h.dispatchSandboxCommand(ctx); err != nil || !ok || f.jobs[id].Output != "ran: printf ok" {
		t.Fatalf("dispatch failed: %v", err)
	}
	res := send(`{"command":"printf ok"}`, "one-key-123")
	requireStatus(t, res, 202)
	if !strings.Contains(res.Body.String(), id) || !strings.Contains(res.Body.String(), `"replayed":true`) {
		t.Fatal("receipt not recoverable after dispatch")
	}
	if ok, err := f.h.dispatchSandboxCommand(ctx); ok || err != nil {
		t.Fatal("duplicate POST queued another launch")
	}
	requireStatus(t, cliSandboxHTTP(t, f.h, "GET", path+"/"+id+"/logs", cred.token, nil), 200)
}

type countingWorkflowClient struct {
	*sandboxFakeClient
	probes  atomic.Int64
	onProbe func()
}

func (c *countingWorkflowClient) Probe(ctx context.Context) (wrencomputer.Capabilities, error) {
	c.probes.Add(1)
	if c.onProbe != nil {
		c.onProbe()
	}
	return c.sandboxFakeClient.Probe(ctx)
}

func TestCLISandboxRevokedDuringNegotiation(t *testing.T) {
	f := cliSandboxFixture(t)
	cred := cliSandboxToken(t, f, "K", true)
	v := f.ready(t, cliSandboxCreate(t, f, cred, "revoke-during-probe", 202))
	job := cliSubmitJob(t, f, v, cred.token, "blocked-command", "printf blocked", 202)
	client := &countingWorkflowClient{sandboxFakeClient: &sandboxFakeClient{capabilities: wrencomputer.Capabilities{WorkflowProtocol: 1}, jobs: f.jobs}}
	client.onProbe = func() {
		requireStatus(t, requestJSON(t, f.h, http.MethodPatch, "/v1/cli/devices/"+cred.tokenID+"/sandbox-access", map[string]bool{"enabled": false}, f.cookie), 200)
	}
	f.h.sandboxDial = func(wrencomputer.Config) (sandboxAgentClient, error) { return client, nil }
	ctx := context.Background()
	if ok, err := f.h.dispatchSandboxCommand(ctx); !ok || err != nil || client.probes.Load() != 1 || len(f.jobs) != 0 {
		t.Fatalf("unexpected dispatch after revocation: claimed=%t probes=%d jobs=%d err=%v", ok, client.probes.Load(), len(f.jobs), err)
	}
	if row, found, err := f.s.queuedSandboxJob(ctx, v, job["jobId"].(string)); err != nil || !found || row.Status != "cancelled" {
		t.Fatalf("expected cancellation after revocation: %+v %v", row, err)
	}
}

func TestSandboxDirectMCPKeyedAdmission(t *testing.T) {
	f := cliSandboxFixture(t)
	v := f.ready(t, f.create(t, "mcp", "free-1x1", 202))
	key := createTestAPIKey(t, f.h, f.s, f.cookie.Value, "direct mcp", 1)
	p, err := f.s.ResolvePersonalAPIKey(context.Background(), key.Secret)
	if err != nil {
		t.Fatal(err)
	}
	const start = "canter_sandbox_start"
	for _, tools := range []struct {
		list   []mcpTool
		direct bool
	}{{mcpTools(), true}, {sandboxToolDefs, false}} {
		found := false
		for _, tool := range tools.list {
			if tool.Name == start {
				found = true
				_, hasKey := tool.InputSchema["properties"].(map[string]any)["idempotencyKey"]
				if hasKey != tools.direct {
					t.Fatal("idempotency schema leaked across tool surfaces")
				}
			}
		}
		if !found {
			t.Fatal("missing start tool")
		}
	}
	req := httptest.NewRequest("POST", "/mcp", nil)
	call := func(key any) (any, error) {
		body, err := json.Marshal(map[string]any{"workspaceId": v.WorkspaceID, "id": v.ID, "command": "printf mcp", "idempotencyKey": key})
		if err != nil {
			t.Fatal(err)
		}
		return f.h.callMCPTool(req, p, start, body)
	}
	for _, invalid := range []any{nil, "", false, "short", "has spaces"} {
		if _, err := call(invalid); !errors.Is(err, ErrConflict) {
			t.Fatalf("malformed MCP key downgraded to unkeyed request: %v", err)
		}
	}
	first, err := call("mcp-job-001")
	if err != nil {
		t.Fatal(err)
	}
	second, err := call("mcp-job-001")
	if err != nil {
		t.Fatal(err)
	}
	receipt, replay := first.(map[string]any), second.(map[string]any)
	if receipt["status"] != "queued" || replay["replayed"] != true || replay["jobId"] != receipt["jobId"] {
		t.Fatal("MCP replay lost the original admission")
	}
	if ok, err := f.h.dispatchSandboxCommand(req.Context()); !ok || err != nil || len(f.jobs) != 1 {
		t.Fatalf("expected exactly one MCP launch: %v", err)
	}
}

func TestSandboxWorkflowReadinessGeneration(t *testing.T) {
	f := sandboxFixture(t)
	f.enable(t)
	v := f.create(t, "negotiation", "free-1x1", http.StatusAccepted)
	ctx := context.Background()
	client := &countingWorkflowClient{sandboxFakeClient: &sandboxFakeClient{
		capabilities: wrencomputer.Capabilities{WorkflowProtocol: 1, PersistentFiles: true, DurableJobs: true},
		jobs:         f.jobs,
	}}
	f.h.sandboxDial = func(wrencomputer.Config) (sandboxAgentClient, error) { return client, nil }
	d := &SandboxDispatcher{Server: f.h}
	if err := d.Reconcile(ctx, v.WorkspaceID, v.ID); err != nil {
		t.Fatal(err)
	}
	path := "/v1/workspaces/" + v.WorkspaceID + "/sandboxes/" + v.ID + "/jobs"
	start := func(status int) {
		t.Helper()
		requireStatus(t, requestJSON(t, f.h, "POST", path, map[string]string{"command": "true"}, f.cookie), status)
	}
	start(http.StatusAccepted)
	if client.probes.Load() != 1 || len(f.jobs) != 1 {
		t.Fatalf("expected a single readiness probe and one job, got %d and %d", client.probes.Load(), len(f.jobs))
	}
	if _, err := f.s.pool.Exec(ctx, `UPDATE sandboxes SET generation=generation+1 WHERE id=$1`, v.ID); err != nil {
		t.Fatal(err)
	}
	client.capabilities.WorkflowProtocol = 0
	start(http.StatusConflict)
	if client.probes.Load() != 2 || len(f.jobs) != 1 {
		t.Fatal("a new generation reused the previous workflow negotiation")
	}
}

func TestSandboxLogWorkflowNegotiation(t *testing.T) {
	f := sandboxFixture(t)
	f.enable(t)
	v := f.ready(t, f.create(t, "probe", "free-1x1", 202))
	client := &countingWorkflowClient{sandboxFakeClient: &sandboxFakeClient{capabilities: wrencomputer.Capabilities{WorkflowProtocol: 1}}}
	client.logsHook = func(_ context.Context, id, stream string, offset int64, _ int) (wrencomputer.JobLogChunk, error) {
		return wrencomputer.JobLogChunk{JobID: id, Stream: stream, Status: "completed", EOF: true, ExitCode: new(int), Data: []byte("ok"), Offset: offset, NextOffset: offset + 2}, nil
	}
	f.h.sandboxDial = func(wrencomputer.Config) (sandboxAgentClient, error) { return client, nil }
	base := "/v1/workspaces/" + v.WorkspaceID + "/sandboxes/" + v.ID + "/jobs"
	res := requestJSON(t, f.h, "POST", base, map[string]string{"command": "printf ok"}, f.cookie)
	requireStatus(t, res, 202)
	var job struct{ JobID string }
	if err := json.Unmarshal(res.Body.Bytes(), &job); err != nil || job.JobID == "" || client.probes.Load() != 1 {
		t.Fatal("missing initial negotiation")
	}
	path := base + "/" + job.JobID
	for _, suffix := range []string{"/logs?stream=stdout", "/logs?stream=stderr", "/events"} {
		res := requestJSON(t, f.h, "GET", path+suffix, nil, f.cookie)
		requireStatus(t, res, 200)
		if !strings.Contains(res.Body.String(), `"dataBase64":"b2s="`) || !strings.Contains(res.Body.String(), `"exitCode":0`) {
			t.Fatalf("bad log %s", res.Body)
		}
	}
	logArgs, err := json.Marshal(map[string]string{"id": v.ID, "jobId": job.JobID})
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.h.callSandboxToolAs(context.Background(), v.WorkspaceID, f.account.ID, Principal{}, false, "canter_sandbox_logs", logArgs, nil)
	if err != nil || got.(map[string]any)["exitCode"] != 0 || got.(map[string]any)["text"] != "ok" {
		t.Fatalf("MCP log receipt: %v %v", got, err)
	}
	if client.probes.Load() != 1 {
		t.Fatal("repeated guest negotiation for current generation")
	}
	ctx := context.Background()
	if _, err := f.s.pool.Exec(ctx, `UPDATE sandbox_jobs SET workflow_negotiated=false WHERE job_id=$1`, job.JobID); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, requestJSON(t, f.h, "GET", path+"/logs", nil, f.cookie), 200)
	if client.probes.Load() != 2 {
		t.Fatal("legacy capability negotiation missing")
	}
	if _, err := f.s.pool.Exec(ctx, `UPDATE sandboxes SET generation=generation+1 WHERE id=$1`, v.ID); err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{path + "/logs", path + "/events", base + "/job_missing/logs"} {
		requireStatus(t, requestJSON(t, f.h, "GET", route, nil, f.cookie), 404)
	}
	if client.probes.Load() != 2 {
		t.Fatal("stale job reached guest")
	}
}

func TestCLISandboxRouteDenialsAndLifecycle(t *testing.T) {
	f := cliSandboxFixture(t)
	cred := cliSandboxToken(t, f, "F", true)
	own := cliSandboxCreate(t, f, cred, "lifecycle-key", http.StatusAccepted)
	base := "/v1/workspaces/" + f.space.ID + "/sandboxes"

	// Existing machines do not become accessible merely because the same device
	// has a grant. This machine is human-created and unbound.
	foreign := f.create(t, "foreign", "free-1x1", http.StatusAccepted)
	for _, path := range []string{
		base + "/" + foreign.ID,
		base + "/" + own.ID + "/exec",
		base + "/" + own.ID + "/terminals",
		base + "/" + own.ID + "/files",
		base + "/" + own.ID + "/previews",
		base + "/" + own.ID + "/jobs/job_extra/stop/extra",
	} {
		method := http.MethodGet
		if strings.HasSuffix(path, "/exec") || strings.HasSuffix(path, "/previews") {
			method = http.MethodPost
		}
		res := cliSandboxHTTP(t, f.h, method, path, cred.token, nil)
		if res.Code != http.StatusForbidden && res.Code != http.StatusNotFound {
			t.Fatalf("%s unexpectedly reached handler: %d %s", path, res.Code, res.Body)
		}
	}

	// The machine grant is live-validated for every ordinary lifecycle route.
	res := cliSandboxHTTP(t, f.h, http.MethodGet, base+"/"+own.ID, cred.token, nil)
	requireStatus(t, res, http.StatusOK)
	res = cliSandboxHTTP(t, f.h, http.MethodPost, base+"/"+own.ID+"/sleep", cred.token, nil)
	requireStatus(t, res, http.StatusOK)
	res = cliSandboxHTTP(t, f.h, http.MethodDelete, base+"/"+own.ID, cred.token, nil)
	requireStatus(t, res, http.StatusOK)

	// Clearing the grant (the same authority transition used when a save is
	// explicitly selected for restore) immediately denies the old device.
	if _, err := f.s.pool.Exec(context.Background(), `UPDATE sandboxes SET cli_grant_id=NULL WHERE id=$1`, own.ID); err != nil {
		t.Fatal(err)
	}
	res = cliSandboxHTTP(t, f.h, http.MethodGet, base+"/"+own.ID, cred.token, nil)
	requireStatus(t, res, http.StatusForbidden)
}

func TestCLISandboxStoreGrantRequiresPlainEnvironment(t *testing.T) {
	f := cliSandboxFixture(t)
	cred := cliSandboxToken(t, f, "G", true)
	v := cliSandboxCreate(t, f, cred, "plain-env-key", http.StatusAccepted)
	if _, err := f.s.cliSandboxGrant(context.Background(), f.s.pool, f.account.ID, "", f.space.ID, v.ID, cred.grantID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.pool.Exec(context.Background(), `UPDATE sandboxes SET environment='{"env":{"A":"B"}}' WHERE id=$1`, v.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.cliSandboxGrant(context.Background(), f.s.pool, f.account.ID, "", f.space.ID, v.ID, cred.grantID); err == nil {
		t.Fatal("changed stored environment retained CLI authority")
	}
}

// TestCLISandboxInstalled is the opt-in public wire exercise. It uses only a
// loopback httptest control plane and a synthetic CLI credential; the token is
// passed through the child's environment/config and must never be printed.
func TestCLISandboxInstalled(t *testing.T) {
	binary := os.Getenv("CANTER_TEST_CLI_BIN")
	if binary == "" {
		t.Skip("CANTER_TEST_CLI_BIN is not set")
	}
	f := cliSandboxFixture(t)
	server := httptest.NewServer(f.h)
	defer server.Close()
	cred := cliSandboxToken(t, f, "H", true)
	work := t.TempDir()
	home := filepath.Join(work, "home")
	config := filepath.Join(work, "config")
	if err := os.MkdirAll(config, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(config, 0o700); err != nil {
		t.Fatal(err)
	}
	login := fmt.Sprintf(`{"apiUrl":%q,"token":%q,"expiresAt":%q}`, server.URL, cred.token, time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano))
	if err := os.WriteFile(filepath.Join(config, "cli-login.json"), []byte(login), 0o600); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "CANTER_CLI_CONFIG_DIR=" + config, "CANTER_WORKSPACE_ID=" + f.space.ID}
	runCLI := func(args ...string) (string, string, int) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, args...)
		cmd.Dir = work
		cmd.Env = env
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		code := 0
		if err != nil {
			if exit, ok := err.(*exec.ExitError); ok {
				code = exit.ExitCode()
			} else {
				t.Fatalf("canter %s: %v", strings.Join(args, " "), err)
			}
		}
		if strings.Contains(stdout.String(), cred.token) || strings.Contains(stderr.String(), cred.token) {
			t.Fatalf("CLI printed the credential for %s", strings.Join(args, " "))
		}
		return stdout.String(), stderr.String(), code
	}

	key := "wire-create-key"
	stdout, stderr, code := runCLI("sandbox", "create", "--api-url", server.URL, "--idempotency-key", key)
	if code != 0 {
		t.Fatalf("create stderr=%s", stderr)
	}
	var created struct {
		ID    string `json:"id"`
		Phase string `json:"phase"`
	}
	if err := json.Unmarshal([]byte(stdout), &created); err != nil || !strings.HasPrefix(created.ID, "sbx_") {
		t.Fatalf("create output %q err=%v", stdout, err)
	}
	replay, stderr, code := runCLI("sandbox", "create", "--api-url", server.URL, "--idempotency-key", key)
	if code != 0 || !strings.Contains(replay, created.ID) {
		t.Fatalf("replay code=%d output=%q stderr=%s", code, replay, stderr)
	}

	stdout, stderr, code = runCLI("sandbox", "run", "--api-url", server.URL, "--detach", created.ID, "--", "printf", "wire ok")
	if code != 0 {
		t.Fatalf("run stderr=%s", stderr)
	}
	var job struct {
		JobID  string `json:"jobId"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal([]byte(stdout), &job); err != nil || !strings.HasPrefix(job.JobID, "job_") || job.Status != "queued" {
		t.Fatalf("job receipt %q err=%v", stdout, err)
	}
	stdout, stderr, code = runCLI("sandbox", "job", "--api-url", server.URL, created.ID, job.JobID)
	if code != 0 || !strings.Contains(stdout, job.JobID) {
		t.Fatalf("job code=%d stdout=%q stderr=%s", code, stdout, stderr)
	}
	stdout, stderr, code = runCLI("sandbox", "stop", "--api-url", server.URL, created.ID, job.JobID)
	if code != 0 || !strings.Contains(stdout, `"status": "cancelled"`) {
		t.Fatalf("stop code=%d stdout=%q stderr=%s", code, stdout, stderr)
	}
	ctx := context.Background()
	d := &SandboxDispatcher{Server: f.h}
	reconcile := func(phase string) {
		t.Helper()
		if err := d.Reconcile(ctx, f.space.ID, created.ID); err != nil {
			t.Fatal(err)
		}
		out, diag, status := runCLI("sandbox", "get", created.ID)
		if status != 0 || !strings.Contains(out, `"phase": "`+phase+`"`) {
			t.Fatalf("wanted %s: exit=%d stdout=%q stderr=%q", phase, status, out, diag)
		}
	}
	reconcile("ready")
	dial := f.h.sandboxDial
	f.h.sandboxDial = func(config wrencomputer.Config) (sandboxAgentClient, error) {
		client, err := dial(config)
		if err != nil {
			return nil, err
		}
		client.(*sandboxFakeClient).logsHook = func(_ context.Context, id, stream string, offset int64, _ int) (wrencomputer.JobLogChunk, error) {
			data := []byte("wire output\n")
			if offset > int64(len(data)) {
				return wrencomputer.JobLogChunk{}, ErrConflict
			}
			exit := 7
			return wrencomputer.JobLogChunk{JobID: id, Stream: stream, Offset: offset, NextOffset: int64(len(data)), Data: data[offset:], EOF: true, Status: "failed", ExitCode: &exit}, nil
		}
		return client, nil
	}
	stdout, stderr, code = runCLI("sandbox", "run", created.ID, "--detach", "--idempotency-key", "wire-run-again", "--", "sh", "-c", "exit 7")
	if code != 0 || json.Unmarshal([]byte(stdout), &job) != nil || job.Status != "queued" {
		t.Fatalf("admission exit=%d: %s", code, stderr)
	}
	if ok, err := f.h.dispatchSandboxCommand(ctx); err != nil || !ok || f.jobs[job.JobID].Output != `ran: 'sh' '-c' 'exit 7'` {
		t.Fatalf("guest launch: %v", err)
	}
	stdout, stderr, code = runCLI("sandbox", "job", created.ID, job.JobID, "--follow", "--offset", "5")
	if code != 7 || stdout != "output\n" || strings.Contains(stderr, "exit 7") {
		t.Fatalf("follow exit=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	for _, step := range []struct{ action, phase string }{{"sleep", "asleep"}, {"wake", "ready"}} {
		stdout, stderr, code = runCLI("sandbox", step.action, created.ID)
		if code != 0 || !strings.Contains(stdout, `"accepted": true`) {
			t.Fatalf("%s exit=%d stdout=%q stderr=%q", step.action, code, stdout, stderr)
		}
		reconcile(step.phase)
	}
	stdout, stderr, code = runCLI("sandbox", "delete", "--api-url", server.URL, "--yes", created.ID)
	if code != 0 {
		t.Fatalf("delete stderr=%s", stderr)
	}
	reconcile("deleted")

	// A synthetic unapproved device cannot use the same machine. No real user
	// action or external credential is involved.
	other := cliSandboxToken(t, f, "I", false)
	login = fmt.Sprintf(`{"apiUrl":%q,"token":%q,"expiresAt":%q}`, server.URL, other.token, time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano))
	if err := os.WriteFile(filepath.Join(config, "cli-login.json"), []byte(login), 0o600); err != nil {
		t.Fatal(err)
	}
	_, stderr, code = runCLI("sandbox", "get", "--api-url", server.URL, created.ID)
	if code == 0 || stderr == "" {
		t.Fatalf("unapproved device succeeded or produced no error: code=%d stderr=%q", code, stderr)
	}
}
