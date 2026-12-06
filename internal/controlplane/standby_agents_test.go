package controlplane

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/canter0/canter/internal/wrencomputer"
	"github.com/canter0/canter/sdk"
)

// standbyBearer issues a request authenticated only by the cst_ setup token —
// the setup protocol never sees a session cookie.
func standbyBearer(t *testing.T, handler http.Handler, method, path string, body any, token string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	request := httptest.NewRequest(method, path, reader)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

// standbyScriptedDial makes every guest job resolve instantly with the given
// output and exit code, so install, verify, and run jobs are deterministic.
func standbyScriptedDial(f *sandboxFixtureT, output string, exitCode int) {
	inner := f.h.sandboxDial
	f.h.sandboxDial = func(config wrencomputer.Config) (sandboxAgentClient, error) {
		client, err := inner(config)
		if err != nil {
			return nil, err
		}
		if fake, ok := client.(*sandboxFakeClient); ok {
			fake.startHook = func(_ context.Context, r wrencomputer.JobRequest) (wrencomputer.Job, error) {
				code := exitCode
				return wrencomputer.Job{ID: r.ID, Status: "completed", Output: output, ExitCode: &code}, nil
			}
		}
		return client, nil
	}
}

// standbySetup creates a standby agent and burns its one-time code into a
// setup token, asserting the create response carries the code exactly once
// and never a hash.
func standbySetup(t *testing.T, f *sandboxFixtureT) (StandbyAgent, string, string) {
	t.Helper()
	create := requestJSON(t, f.h, http.MethodPost, "/v1/workspaces/"+f.space.ID+"/standby-agents", map[string]any{"provider": "claude"}, f.cookie)
	requireStatus(t, create, http.StatusCreated)
	var created struct {
		Agent     StandbyAgent `json:"agent"`
		SetupCode string       `json:"setupCode"`
		ExpiresAt string       `json:"expiresAt"`
	}
	if err := json.Unmarshal(create.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.SetupCode == "" || !strings.Contains(created.SetupCode, "-") {
		t.Fatalf("no human setup code: %s", create.Body)
	}
	if created.Agent.Status != "pending_cli" || created.Agent.ID == "" {
		t.Fatalf("unexpected agent: %s", create.Body)
	}
	if strings.Contains(create.Body.String(), "Hash") {
		t.Fatal("secret hash leaked into create response")
	}
	// Codes are case-insensitive to the human typing them.
	exchange := standbyBearer(t, f.h, http.MethodPost, "/v1/standby-setups/exchange", map[string]any{"code": strings.ToLower(created.SetupCode)}, "")
	requireStatus(t, exchange, http.StatusOK)
	var exchanged struct {
		SetupToken string       `json:"setupToken"`
		Agent      StandbyAgent `json:"agent"`
	}
	if err := json.Unmarshal(exchange.Body.Bytes(), &exchanged); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(exchanged.SetupToken, "cst_") {
		t.Fatalf("setup token missing cst_ prefix: %s", exchange.Body)
	}
	if exchanged.Agent.SandboxID == "" || exchanged.Agent.Status != "provisioning" {
		t.Fatalf("exchange did not bind a provisioning sandbox: %s", exchange.Body)
	}
	if strings.Contains(exchange.Body.String(), "Hash") {
		t.Fatal("secret hash leaked into exchange response")
	}
	return exchanged.Agent, exchanged.SetupToken, created.SetupCode
}

// standbyAwaitingLogin drives a freshly exchanged agent through sandbox-ready
// and the scripted install into awaiting_login.
func standbyAwaitingLogin(t *testing.T, f *sandboxFixtureT, agent StandbyAgent, token string) {
	t.Helper()
	ctx := context.Background()
	v, err := f.s.Sandbox(ctx, f.space.ID, agent.SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	f.ready(t, v)
	status := standbyBearer(t, f.h, http.MethodGet, "/v1/standby-setups/"+agent.ID, nil, token)
	requireStatus(t, status, http.StatusOK)
	deadline := time.Now().Add(5 * time.Second)
	for {
		fresh, err := f.s.StandbyAgent(ctx, f.space.ID, f.account.ID, agent.ID)
		if err != nil {
			t.Fatal(err)
		}
		if fresh.Status == "awaiting_login" {
			return
		}
		if fresh.Status == "failed" {
			t.Fatalf("install failed: %s", fresh.StatusDetail)
		}
		if time.Now().After(deadline) {
			t.Fatalf("install never reached awaiting_login; status=%s detail=%s", fresh.Status, fresh.StatusDetail)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func TestStandbyAgentSetupLifecycle(t *testing.T) {
	f := sandboxFixture(t)
	ctx := context.Background()
	standbyScriptedDial(f, "AUTH_OK", 0)

	// Mutations need a human session; providers other than claude are refused.
	if r := requestJSON(t, f.h, http.MethodPost, "/v1/workspaces/"+f.space.ID+"/standby-agents", map[string]any{"provider": "claude"}, nil); r.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous create: %d", r.Code)
	}
	if r := requestJSON(t, f.h, http.MethodPost, "/v1/workspaces/"+f.space.ID+"/standby-agents", map[string]any{"provider": "devin"}, f.cookie); r.Code != http.StatusConflict {
		t.Fatalf("non-claude provider: %d %s", r.Code, r.Body)
	}

	agent, token, code := standbySetup(t, f)

	// A burned code is gone — replay and garbage both resolve to not-found.
	if r := standbyBearer(t, f.h, http.MethodPost, "/v1/standby-setups/exchange", map[string]any{"code": code}, ""); r.Code != http.StatusNotFound {
		t.Fatalf("code replay: %d %s", r.Code, r.Body)
	}
	if r := standbyBearer(t, f.h, http.MethodPost, "/v1/standby-setups/exchange", map[string]any{"code": "ZZZZ-ZZZZ"}, ""); r.Code != http.StatusNotFound {
		t.Fatalf("unknown code: %d", r.Code)
	}

	// Owner isolation: even a workspace member cannot read, list, or delete a
	// peer's standby setup.
	other, _, otherCookie := workspaceSession(t, f.s, "standby-peer@example.com")
	if _, err := f.s.pool.Exec(ctx, `INSERT INTO memberships(account_id,workspace_id,role) VALUES($1,$2,'viewer')`, other.ID, f.space.ID); err != nil {
		t.Fatal(err)
	}
	base := "/v1/workspaces/" + f.space.ID + "/standby-agents"
	list := requestJSON(t, f.h, http.MethodGet, base, nil, otherCookie)
	requireStatus(t, list, http.StatusOK)
	if !strings.Contains(list.Body.String(), `"standbyAgents":[]`) {
		t.Fatalf("peer saw owner's standby agents: %s", list.Body)
	}
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		if r := requestJSON(t, f.h, method, base+"/"+agent.ID, nil, otherCookie); r.Code != http.StatusNotFound {
			t.Fatalf("peer %s: %d", method, r.Code)
		}
	}
	// The owner sees exactly their own agent and no secrets.
	own := requestJSON(t, f.h, http.MethodGet, base+"/"+agent.ID, nil, f.cookie)
	requireStatus(t, own, http.StatusOK)
	if strings.Contains(own.Body.String(), token) || strings.Contains(own.Body.String(), "Hash") {
		t.Fatal("owner read leaked setup material")
	}

	// Setup-token authentication: nothing, a non-cst bearer, or a bogus cst_
	// all fail before the route body runs.
	if r := standbyBearer(t, f.h, http.MethodGet, "/v1/standby-setups/"+agent.ID, nil, ""); r.Code != http.StatusUnauthorized {
		t.Fatalf("missing bearer: %d", r.Code)
	}
	if r := standbyBearer(t, f.h, http.MethodGet, "/v1/standby-setups/"+agent.ID, nil, "not-a-setup-token"); r.Code != http.StatusUnauthorized {
		t.Fatalf("non-cst bearer: %d", r.Code)
	}
	if r := standbyBearer(t, f.h, http.MethodGet, "/v1/standby-setups/"+agent.ID, nil, "cst_bogus"); r.Code != http.StatusNotFound {
		t.Fatalf("bogus cst bearer: %d", r.Code)
	}
	// A different agent's token is forbidden on this setup's routes.
	second, secondToken, _ := standbySetup(t, f)
	if r := standbyBearer(t, f.h, http.MethodGet, "/v1/standby-setups/"+agent.ID, nil, secondToken); r.Code != http.StatusForbidden {
		t.Fatalf("cross-setup token: %d", r.Code)
	}

	// The terminal only opens once the guest is ready and the CLI installed.
	if r := standbyBearer(t, f.h, http.MethodPost, "/v1/standby-setups/"+agent.ID+"/terminal", map[string]any{}, token); r.Code != http.StatusConflict {
		t.Fatalf("early terminal: %d %s", r.Code, r.Body)
	}
	standbyAwaitingLogin(t, f, agent, token)

	terminal := standbyBearer(t, f.h, http.MethodPost, "/v1/standby-setups/"+agent.ID+"/terminal", map[string]any{}, token)
	requireStatus(t, terminal, http.StatusCreated)
	var session struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(terminal.Body.Bytes(), &session); err != nil || session.ID == "" {
		t.Fatalf("no terminal session: %s", terminal.Body)
	}
	// Input and resize ride the same token scope; a peer setup's token sees
	// nothing of this session.
	if r := standbyBearer(t, f.h, http.MethodPost, "/v1/standby-setups/"+agent.ID+"/terminal/"+session.ID+"/input", map[string]any{"d": base64.StdEncoding.EncodeToString([]byte("ls\n"))}, secondToken); r.Code != http.StatusForbidden {
		t.Fatalf("cross-setup terminal input: %d", r.Code)
	}
	response := standbyBearer(t, f.h, http.MethodPost, "/v1/standby-setups/"+agent.ID+"/terminal/"+session.ID+"/input", map[string]any{"d": base64.StdEncoding.EncodeToString([]byte("ls\n"))}, token)
	requireStatus(t, response, http.StatusOK)
	response = standbyBearer(t, f.h, http.MethodPost, "/v1/standby-setups/"+agent.ID+"/terminal/"+session.ID+"/resize", map[string]any{"cols": 100, "rows": 40}, token)
	requireStatus(t, response, http.StatusOK)

	// Output is a live NDJSON stream; the fake pty echoes writes.
	req := httptest.NewRequest(http.MethodGet, "/v1/standby-setups/"+agent.ID+"/terminal/"+session.ID+"/output", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	recorder := httptest.NewRecorder()
	var bodyMu sync.Mutex
	guarded := &guardedResponseWriter{ResponseWriter: recorder, mu: &bodyMu}
	streamDone := make(chan struct{})
	go func() { defer close(streamDone); f.h.ServeHTTP(guarded, req) }()
	deadline := time.After(5 * time.Second)
	for {
		bodyMu.Lock()
		body := recorder.Body.String()
		bodyMu.Unlock()
		if strings.Contains(body, "\"d\"") {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("no terminal output chunk; body=%q", body)
		case <-time.After(20 * time.Millisecond):
		}
	}
	_ = streamDone

	// Finish verifies the scripted sign-in and parks the sandbox for sleep.
	finish := standbyBearer(t, f.h, http.MethodPost, "/v1/standby-setups/"+agent.ID+"/finish", map[string]any{}, token)
	requireStatus(t, finish, http.StatusOK)
	if !strings.Contains(finish.Body.String(), `"verified":true`) {
		t.Fatalf("verify rejected scripted AUTH_OK: %s", finish.Body)
	}
	fresh, err := f.s.StandbyAgent(ctx, f.space.ID, f.account.ID, agent.ID)
	if err != nil || fresh.VerifiedAt == nil || fresh.Status != "freezing" {
		t.Fatalf("verified agent: %+v %v", fresh, err)
	}
	v, err := f.s.Sandbox(ctx, f.space.ID, agent.SandboxID)
	if err != nil || !v.SleepRequested {
		t.Fatalf("freeze was not requested: %+v %v", v, err)
	}
	// Once the guest reports asleep the owner-facing status folds to frozen.
	if _, err := f.s.pool.Exec(ctx, `UPDATE sandboxes SET phase='asleep',sleep_requested=false WHERE id=$1`, agent.SandboxID); err != nil {
		t.Fatal(err)
	}
	frozen := requestJSON(t, f.h, http.MethodGet, base+"/"+agent.ID, nil, f.cookie)
	requireStatus(t, frozen, http.StatusOK)
	if !strings.Contains(frozen.Body.String(), `"status":"frozen"`) {
		t.Fatalf("agent did not reconcile to frozen: %s", frozen.Body)
	}

	// Discard burns the token and drops the guest.
	discard := standbyBearer(t, f.h, http.MethodDelete, "/v1/standby-setups/"+second.ID, nil, secondToken)
	requireStatus(t, discard, http.StatusOK)
	if r := standbyBearer(t, f.h, http.MethodGet, "/v1/standby-setups/"+second.ID, nil, secondToken); r.Code != http.StatusNotFound {
		t.Fatalf("discarded setup still resolves: %d", r.Code)
	}
}

func TestStandbyAgentSetupTokenExpiry(t *testing.T) {
	f := sandboxFixture(t)
	standbyScriptedDial(f, "AUTH_OK", 0)

	agent, token, _ := standbySetup(t, f)
	// Mint a second code before advancing the clock; it too dies at ten
	// minutes even though it was never exchanged.
	create := requestJSON(t, f.h, http.MethodPost, "/v1/workspaces/"+f.space.ID+"/standby-agents", map[string]any{"provider": "claude"}, f.cookie)
	requireStatus(t, create, http.StatusCreated)
	var created struct {
		SetupCode string `json:"setupCode"`
	}
	if err := json.Unmarshal(create.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	f.s.now = func() time.Time { return now.Add(31 * time.Minute) }
	if r := standbyBearer(t, f.h, http.MethodGet, "/v1/standby-setups/"+agent.ID, nil, token); r.Code != http.StatusNotFound {
		t.Fatalf("expired setup token: %d", r.Code)
	}
	if r := standbyBearer(t, f.h, http.MethodPost, "/v1/standby-setups/exchange", map[string]any{"code": created.SetupCode}, ""); r.Code != http.StatusNotFound {
		t.Fatalf("expired setup code exchanged: %d", r.Code)
	}
}

func TestStandbyAgentTools(t *testing.T) {
	f := sandboxFixture(t)
	ctx := context.Background()
	standbyScriptedDial(f, "AUTH_OK", 0)
	actor := sdk.ActorRef{Kind: "human", ID: f.account.ID}
	call := func(write bool, name string, args map[string]any) (any, error) {
		raw, _ := json.Marshal(args)
		return f.h.callSandboxTool(ctx, f.space.ID, f.account.ID, actor, write, name, raw)
	}

	t.Run("registered", func(t *testing.T) {
		for _, name := range []string{"canter_standby_agents_list", "canter_standby_agent_run"} {
			if _, ok := sandboxToolByName(name); !ok {
				t.Fatalf("%s missing from sandboxToolByName", name)
			}
		}
		if !sandboxMutatingTools["canter_standby_agent_run"] {
			t.Fatal("run tool is not marked mutating")
		}
		if sandboxMutatingTools["canter_standby_agents_list"] {
			t.Fatal("list tool wrongly requires write")
		}
	})

	agent, _, _ := standbySetup(t, f)
	v, err := f.s.Sandbox(ctx, f.space.ID, agent.SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	f.ready(t, v)

	// Runs require a verified CLI; an unfinished setup is refused honestly.
	if _, err := call(true, "canter_standby_agent_run", map[string]any{"id": agent.ID, "prompt": "hi"}); err == nil || !strings.Contains(err.Error(), "has not finished") {
		t.Fatalf("unverified run: %v", err)
	}
	// The mutating tool needs a write grant; the read tool does not.
	if _, err := call(false, "canter_standby_agent_run", map[string]any{"id": agent.ID, "prompt": "hi"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("read-grant run: %v", err)
	}
	if _, err := call(false, "canter_standby_agents_list", map[string]any{}); err != nil {
		t.Fatalf("list without write: %v", err)
	}
	// Bad inputs are refused before any guest work.
	for _, args := range []map[string]any{
		{"id": agent.ID, "prompt": ""},
		{"id": agent.ID, "prompt": "hi", "timeoutSeconds": 5},
		{"id": agent.ID, "prompt": "hi", "directory": "relative/path"},
	} {
		if _, err := call(true, "canter_standby_agent_run", args); err == nil {
			t.Fatalf("invalid input accepted: %v", args)
		}
	}
	// Another owner's run cannot reach this agent.
	other, _, _ := workspaceSession(t, f.s, "standby-runner@example.com")
	if _, err := f.h.callSandboxTool(ctx, f.space.ID, other.ID, sdk.ActorRef{Kind: "human", ID: other.ID}, true, "canter_standby_agent_run", json.RawMessage(`{"id":"`+agent.ID+`","prompt":"hi"}`)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner run: %v", err)
	}

	// Mark the setup verified and run the guest job end to end: the prompt
	// travels by file, the exit code comes back, and the sandbox re-parks.
	if err := f.s.markStandbyVerified(ctx, agent.ID, "frozen", ""); err != nil {
		t.Fatal(err)
	}
	sleepAfter := false
	result, err := call(true, "canter_standby_agent_run", map[string]any{"id": agent.ID, "prompt": "say hi", "sleepAfter": sleepAfter})
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(result)
	if !strings.Contains(string(payload), `"standbyAgentId":"`+agent.ID+`"`) || !strings.Contains(string(payload), `"freezing":false`) {
		t.Fatalf("run payload: %s", payload)
	}
	v, err = f.s.Sandbox(ctx, f.space.ID, agent.SandboxID)
	if err != nil || v.SleepRequested {
		t.Fatal("sleepAfter=false still parked the sandbox")
	}
	fresh, err := f.s.StandbyAgent(ctx, f.space.ID, f.account.ID, agent.ID)
	if err != nil || fresh.LastUsedAt == nil {
		t.Fatalf("last_used_at not stamped: %+v", fresh)
	}

	// The default parks the sandbox again so idle cost returns to zero.
	if _, err := call(true, "canter_standby_agent_run", map[string]any{"id": agent.ID, "prompt": "again"}); err != nil {
		t.Fatal(err)
	}
	v, err = f.s.Sandbox(ctx, f.space.ID, agent.SandboxID)
	if err != nil || !v.SleepRequested {
		t.Fatal("default run did not re-freeze the sandbox")
	}

	// List shows the caller's own standby fleet only.
	listed, err := call(false, "canter_standby_agents_list", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(listed)
	if !strings.Contains(string(body), agent.ID) || !strings.Contains(string(body), `"sandboxId":"`+agent.SandboxID+`"`) {
		t.Fatalf("list payload: %s", body)
	}
	otherList, err := f.h.callSandboxTool(ctx, f.space.ID, other.ID, sdk.ActorRef{Kind: "human", ID: other.ID}, false, "canter_standby_agents_list", nil)
	if err != nil {
		t.Fatal(err)
	}
	otherBody, _ := json.Marshal(otherList)
	if strings.Contains(string(otherBody), agent.ID) {
		t.Fatalf("peer saw owner's standby agents: %s", otherBody)
	}
}
