package controlplane

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/canter0/canter/sdk"
)

func onboardingRun(t *testing.T, f *sandboxFixtureT, prompt string) (Conversation, OperatorRun) {
	t.Helper()
	ctx := context.Background()
	id, err := newID("conv_")
	if err != nil {
		t.Fatal(err)
	}
	c, err := f.s.CreateConversation(ctx, f.space.ID, f.account.ID, id, prompt)
	if err != nil {
		t.Fatal(err)
	}
	r, err := f.s.EnqueueOperator(ctx, c, "request_starter", prompt, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	claimed, ok, err := f.s.claimOperator(ctx)
	if err != nil || !ok || claimed.ID != r.ID {
		t.Fatalf("claim: %v %v", ok, err)
	}
	return c, claimed
}

func TestFreeSandboxPersonalOnboarding(t *testing.T) {
	ctx := context.Background()
	f := sandboxFixture(t)
	base := "/v1/workspaces/" + f.space.ID + "/sandboxes"
	offer := func() sandboxOffer {
		res := requestJSON(t, f.h, http.MethodGet, base+"/free-offer", nil, f.cookie)
		requireStatus(t, res, http.StatusOK)
		var value sandboxOffer
		if err := json.Unmarshal(res.Body.Bytes(), &value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	first := offer()
	if !first.Available || first.Usage.LimitSeconds != 50*3600 || first.IdleSeconds != 900 {
		t.Fatalf("default offer: %+v", first)
	}
	if _, err := f.s.pool.Exec(ctx, `INSERT INTO sandbox_unlimited_hours(workspace_id) VALUES ($1)`, f.space.ID); err != nil {
		t.Fatal(err)
	}
	if v := offer(); !v.Available || !v.Usage.Unlimited || v.Usage.LimitSeconds != 0 {
		t.Fatalf("grant: %+v", v)
	}
	if on, err := f.s.productEnabled(ctx, f.s.pool, f.space.ID, "sandboxes"); err != nil || on {
		t.Fatal("reading offer enabled product", err)
	}
	c, r := onboardingRun(t, f, freeSandboxPrompt)
	runtime := OperatorRuntime{Server: f.h}
	if err := runtime.work(ctx, &r); err != nil {
		t.Fatal(err)
	}
	boxes, err := f.s.Sandboxes(ctx, f.space.ID)
	if err != nil || len(boxes) != 1 || boxes[0].Tier != "free" || boxes[0].Size != "free-1x1" || boxes[0].Phase != "queued" {
		t.Fatalf("starter: %+v %v", boxes, err)
	}
	if v := offer(); v.Available || v.Existing != nil {
		t.Fatal("queued sandbox offered for creation or reuse")
	}
	page, err := f.s.OperatorMessages(ctx, c.ID, "")
	if err != nil || len(page.Messages) != 2 || !strings.Contains(page.Messages[0].Content, "Send a command") {
		t.Fatalf("starter reply: %+v %v", page, err)
	}
	var enables, charges int
	if err = f.s.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM audit_events WHERE workspace_id=$1 AND action='product.enabled'),(SELECT count(*) FROM usage_reservations WHERE workspace_id=$1)`, f.space.ID).Scan(&enables, &charges); err != nil || enables != 1 || charges != 0 {
		t.Fatalf("enables=%d charges=%d %v", enables, charges, err)
	}
}

func TestFreeSandboxChatContext(t *testing.T) {
	ctx := context.Background()
	f := sandboxFixture(t)
	f.enable(t)
	box := f.create(t, "my-sandbox", "free-1x1", http.StatusAccepted)
	d := &SandboxDispatcher{Server: f.h}
	check := func(phase string) {
		t.Helper()
		if err := d.Reconcile(ctx, f.space.ID, box.ID); err != nil {
			t.Fatal(err)
		}
		offer, err := f.h.personalSandboxOffer(ctx, f.space.ID, f.account.ID)
		if err != nil || offer.Available || offer.Existing == nil || offer.Existing.ID != box.ID || offer.Existing.Phase != phase {
			t.Fatalf("expected %s sandbox to be reusable, got %+v (%v)", phase, offer.Existing, err)
		}
		current, err := f.s.Sandbox(ctx, f.space.ID, box.ID)
		if err != nil || current.Phase != phase || (phase == "asleep" && current.CurrentSnapshotID == "") {
			t.Fatalf("unexpected state after checking context: %s (%v)", current.Phase, err)
		}
	}
	check("ready")
	if _, err := f.s.pool.Exec(ctx, `UPDATE sandboxes SET awake_since=now()-interval '30 minutes' WHERE id=$1`, box.ID); err != nil {
		t.Fatal(err)
	}
	check("asleep")
	other, _, _ := workspaceSession(t, f.s, "other-owner@example.com")
	if offer, err := f.h.personalSandboxOffer(ctx, f.space.ID, other.ID); err != nil || offer.Available || offer.Existing != nil {
		t.Fatalf("another account received a personal sandbox suggestion: %+v (%v)", offer, err)
	}
}

func TestFreeSandboxActivationIsScopedAndAtomic(t *testing.T) {
	f := sandboxFixture(t)
	ctx := context.Background()
	base := "/v1/workspaces/" + f.space.ID + "/sandboxes"
	in := SandboxCreateInput{Name: "free", Size: "free-1x1", EnableIfNeeded: true}
	checkOff := func() {
		t.Helper()
		if on, err := f.s.productEnabled(ctx, f.s.pool, f.space.ID, "sandboxes"); err != nil || on {
			t.Fatal("unexpected activation", err)
		}
	}
	if _, err := f.s.pool.Exec(ctx, `INSERT INTO sandbox_free_usage(workspace_id,month,awake_seconds) VALUES ($1,$2,180000)`, f.space.ID, sandboxMonth(f.s.now())); err != nil {
		t.Fatal(err)
	}
	if offer, err := f.h.personalSandboxOffer(ctx, f.space.ID, f.account.ID); err != nil || offer.Available {
		t.Fatalf("exhausted offer: %v %v", offer, err)
	}
	if _, err := f.h.CreateSandbox(ctx, f.space.ID, f.account.ID, sdk.ActorRef{Kind: "human", ID: f.account.ID}, in); err == nil {
		t.Fatal("exhausted creation succeeded")
	}
	checkOff()
	if _, err := f.s.pool.Exec(ctx, `DELETE FROM sandbox_free_usage WHERE workspace_id=$1`, f.space.ID); err != nil {
		t.Fatal(err)
	}
	in.Size = "s-1x2"
	requireStatus(t, requestJSON(t, f.h, http.MethodPost, base, in, f.cookie), http.StatusConflict)
	in.Size = "free-1x1"
	if _, err := f.h.CreateSandbox(ctx, f.space.ID, "", sdk.ActorRef{Kind: "agent", ID: "unbound"}, in); err == nil {
		t.Fatal("unbound agent enabled product")
	}
	checkOff()
	if _, err := f.s.pool.Exec(ctx, `DELETE FROM account_personal_workspaces WHERE workspace_id=$1`, f.space.ID); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, requestJSON(t, f.h, http.MethodPost, base, in, f.cookie), http.StatusConflict)
	checkOff()
}

func TestFreeSandboxBudgetGuard(t *testing.T) {
	f := sandboxFixture(t)
	ctx := context.Background()
	for i, msg := range []string{"free", "no free?", "where is the free vps", "start a free sandbox", "I need a free VPS", "what does it cost to run a free sandbox?", "don't start a free sandbox", "how do I create a free machine?", "can I use a free VPS?"} {
		_, r := onboardingRun(t, f, msg)
		if err := f.s.guardFreeCompute(ctx, r, "canter_prepare_vps", nil); err == nil {
			t.Fatal("paid VPS allowed for", msg)
		}
		if err := f.s.guardFreeCompute(ctx, r, "canter_sandbox_create", map[string]any{"size": "s-2x4"}); err == nil {
			t.Fatal("paid sandbox allowed for", msg)
		}
		if i != 3 && f.s.guardFreeCompute(ctx, r, "canter_sandbox_create", map[string]any{"size": "free-1x1"}) == nil {
			t.Fatal("budget question authorized compute", msg)
		}
		if i != 3 && f.s.guardFreeCompute(ctx, r, "canter_enable_product", map[string]any{"product": "sandboxes"}) == nil {
			t.Fatal("informational prompt activated product", msg)
		}
		if i == 3 && f.s.guardFreeCompute(ctx, r, "canter_sandbox_create", map[string]any{"size": "free-1x1"}) != nil {
			t.Fatal("explicit free start rejected")
		}
		if err := f.s.finishOperator(ctx, r, "completed", "ok"); err != nil {
			t.Fatal(err)
		}
	}
}

func parkSandboxTurn(t *testing.T, f *sandboxFixtureT, v Sandbox) (OperatorRun, modelToolCall) {
	t.Helper()
	ctx := context.Background()
	_, r := onboardingRun(t, f, "fastfetch")
	call := operatorTestCall("canter_sandbox_run", fmt.Sprintf(`{"id":%q,"command":"fastfetch"}`, v.ID))
	r.Checkpoint = []modelMessage{{Role: "user", Content: "fastfetch"}, {Role: "assistant", ToolCalls: []modelToolCall{call}}}
	if err := f.s.operatorCheckpoint(ctx, r, r.Checkpoint); err != nil {
		t.Fatal(err)
	}
	o := OperatorRuntime{Server: f.h}
	if err := o.work(ctx, &r); err != nil {
		t.Fatal(err)
	}
	var state string
	if err := f.s.pool.QueryRow(ctx, `SELECT status FROM operator_runs WHERE id=$1 AND lease_token IS NULL AND sandbox_wait_id=$2`, r.ID, v.ID).Scan(&state); err != nil || state != "queued" {
		t.Fatalf("not parked: %q %v", state, err)
	}
	if _, ok, err := f.s.claimOperator(ctx); err != nil || ok {
		t.Fatalf("premature claim %v %v", ok, err)
	}
	if len(f.jobs) > 0 {
		t.Fatal("contacted a starting sandbox")
	}
	return r, call
}

func TestFreeSandboxChatResumesOnce(t *testing.T) {
	f := sandboxFixture(t)
	f.enable(t)
	ctx := context.Background()
	v := f.create(t, "chat", "free-1x1", http.StatusAccepted)
	parked, _ := parkSandboxTurn(t, f, v)
	f.ready(t, v)
	r, ok, err := f.s.claimOperator(ctx)
	if err != nil || !ok || r.ID != parked.ID {
		t.Fatal("did not resume", err)
	}
	// No model configured. The real tool must still run, store its output,
	// and finish the turn at the next model boundary.
	o := OperatorRuntime{Server: f.h}
	if err = o.work(ctx, &r); err != nil {
		t.Fatal(err)
	}
	var out string
	if err = f.s.pool.QueryRow(ctx, `SELECT result->>'output' FROM operator_tool_calls WHERE run_id=$1 AND name='canter_sandbox_run'`, r.ID).Scan(&out); err != nil || out != "ran: fastfetch" || len(f.jobs) != 1 {
		t.Fatalf("output %q jobs %d %v", out, len(f.jobs), err)
	}
	if _, ok, err = f.s.claimOperator(ctx); err != nil || ok {
		t.Fatalf("duplicate claim %v %v", ok, err)
	}
}

func TestFreeSandboxChatCancellation(t *testing.T) {
	for _, mode := range []string{"stop", "delete", "revoked", "replaced", "expired", "setup-failed"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			f := sandboxFixture(t)
			f.enable(t)
			v := f.create(t, "chat", "free-1x1", http.StatusAccepted)
			r, _ := parkSandboxTurn(t, f, v)
			var err error
			switch mode {
			case "stop":
				err = f.s.cancelOperatorRequest(ctx, f.space.ID, f.account.ID, r.ConversationID, r.ID)
				f.ready(t, v)
			case "delete":
				err = f.h.RequestSandboxDelete(ctx, v.WorkspaceID, v.ID, sdk.ActorRef{Kind: "human", ID: f.account.ID})
			case "revoked":
				_, err = f.s.pool.Exec(ctx, `UPDATE agent_installations SET revoked_at=now() WHERE workspace_id=$1`, v.WorkspaceID)
				f.ready(t, v)
			case "replaced":
				_, err = f.s.pool.Exec(ctx, `UPDATE sandboxes SET generation=generation+1 WHERE id=$1`, v.ID)
				f.ready(t, v)
			case "expired":
				_, err = f.s.pool.Exec(ctx, `UPDATE operator_runs SET sandbox_wait_until=now()-interval '1 second' WHERE id=$1`, r.ID)
			case "setup-failed":
				_, err = f.s.pool.Exec(ctx, `UPDATE sandboxes SET setup='{"status":"failed"}' WHERE id=$1`, v.ID)
				f.ready(t, v)
			}
			if err != nil {
				t.Fatal(err)
			}
			resumed, ok, err := f.s.claimOperator(ctx)
			if err != nil || ok != (mode != "stop") {
				t.Fatalf("claim %v %v", ok, err)
			}
			if ok {
				o := OperatorRuntime{Server: f.h}
				o.execute(ctx, resumed)
			}
			if len(f.jobs) != 0 {
				t.Fatal("queued command executed")
			}
		})
	}
}

func TestFreeSandboxChatQueuesFollowups(t *testing.T) {
	for _, interrupt := range []bool{false, true} {
		t.Run(fmt.Sprintf("interrupt=%t", interrupt), func(t *testing.T) {
			ctx := context.Background()
			f := sandboxFixture(t)
			f.enable(t)
			v := f.create(t, "chat", "free-1x1", http.StatusAccepted)
			parked, _ := parkSandboxTurn(t, f, v)
			c, err := f.s.Conversation(ctx, f.space.ID, f.account.ID, parked.ConversationID)
			if err != nil {
				t.Fatal(err)
			}
			next := "uname -s"
			if interrupt {
				next = "Cancel that command"
			}
			second, err := f.s.EnqueueOperator(ctx, c, "followup_1", next, "test", nil)
			if err != nil {
				t.Fatal(err)
			}
			if !interrupt {
				if _, err = f.s.EnqueueOperator(ctx, c, "followup_2", "pwd", "test", nil); err != nil {
					t.Fatal(err)
				}
				if _, ok, err := f.s.claimOperator(ctx); err != nil || ok {
					t.Fatal("follow-up displaced a waiting command", err)
				}
				f.ready(t, v)
			}
			r, ok, err := f.s.claimOperator(ctx)
			if err != nil || !ok || r.ID != parked.ID {
				t.Fatal("waiting command did not resume first", err)
			}
			o := OperatorRuntime{Server: f.h}
			if err = o.work(ctx, &r); err != nil {
				t.Fatal(err)
			}
			if interrupt != (len(f.jobs) == 0) {
				t.Fatalf("unexpected guest submissions %d", len(f.jobs))
			}
			r, ok, err = f.s.claimOperator(ctx)
			if err != nil || !ok || r.ID != second.ID {
				t.Fatal("follow-up lost its place", err)
			}
			if superseded, err := f.s.operatorHasFollowup(ctx, r); err != nil || superseded {
				t.Fatal("follow-up was skipped", err)
			}
		})
	}
}

func TestFreeSandboxPersonalAgentScope(t *testing.T) {
	f := sandboxFixture(t)
	ctx := context.Background()
	c, r := onboardingRun(t, f, "What is my account ID?")
	o := OperatorRuntime{Server: f.h}
	read := func() map[string]any {
		out, handled, err := o.localTool(ctx, r, c, Principal{}, "canter_list_products", json.RawMessage(`{}`))
		if !handled || err != nil {
			t.Fatal(err)
		}
		return out.(map[string]any)
	}
	if v := read(); v["personal"] != true || v["workspaceId"] != f.space.ID || v["accountId"] != f.account.ID {
		t.Fatal("incorrect personal context")
	}
	if _, err := f.s.pool.Exec(ctx, `INSERT INTO conversation_shares(conversation_id,workspace_id,shared_by) VALUES($1,$2,$3)`, c.ID, c.WorkspaceID, c.AccountID); err != nil {
		t.Fatal(err)
	}
	if _, ok := read()["accountId"]; ok {
		t.Fatal("account ID returned to a shared conversation")
	}
	if _, err := f.s.pool.Exec(ctx, `DELETE FROM account_personal_workspaces WHERE workspace_id=$1`, c.WorkspaceID); err != nil {
		t.Fatal(err)
	}
	if v := read(); v["personal"] != false || v["accountId"] != nil {
		t.Fatal("organization treated as personal")
	}
}

func TestFreeSandboxNoDuplicateStarter(t *testing.T) {
	f := sandboxFixture(t)
	ctx := context.Background()
	o := OperatorRuntime{Server: f.h}
	for range 2 {
		_, r := onboardingRun(t, f, freeSandboxPrompt)
		if err := o.work(ctx, &r); err != nil {
			t.Fatal(err)
		}
	}
	if boxes, err := f.s.Sandboxes(ctx, f.space.ID); err != nil || len(boxes) != 1 {
		t.Fatal("duplicate starter", len(boxes), err)
	}
}

func TestFreeSandboxRapidCommandsBeforeFirstTool(t *testing.T) {
	ctx := context.Background()
	f := sandboxFixture(t)
	o := OperatorRuntime{Server: f.h}
	c, r := onboardingRun(t, f, freeSandboxPrompt)
	if err := o.work(ctx, &r); err != nil {
		t.Fatal(err)
	}
	first, err := f.s.EnqueueOperator(ctx, c, "request_first", "uname -s", "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.EnqueueOperator(ctx, c, "request_next", "sleep 2", "test", nil); err != nil {
		t.Fatal(err)
	}
	if pending, err := f.s.operatorHasFollowup(ctx, first); err != nil || pending {
		t.Fatal("second command displaced the first before its model call", err)
	}
	if _, err = f.s.EnqueueOperator(ctx, c, "request_cancel", "I want to delete this sandbox", "test", nil); err != nil {
		t.Fatal(err)
	}
	if pending, err := f.s.operatorHasFollowup(ctx, first); err != nil || !pending {
		t.Fatal("explicit interruption did not take priority", err)
	}
}
