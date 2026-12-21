package controlplane

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/canter0/canter/internal/wrencomputer"
	"github.com/canter0/canter/sdk"
)

func (h *HTTPServer) dispatchSandboxCommand(ctx context.Context) (bool, error) {
	q, ok, err := h.service.Store.claimSandboxCommand(ctx)
	if !ok || err != nil {
		return ok, err
	}
	return true, h.runClaimedSandboxCommand(ctx, q)
}

func submitWaitingJob(t *testing.T, f *sandboxFixtureT, v Sandbox, path, command string) string {
	t.Helper()
	res := requestJSON(t, f.h, http.MethodPost, "/v1/workspaces/"+v.WorkspaceID+"/sandboxes/"+v.ID+"/"+path, SandboxExecInput{Command: command, Env: map[string]string{"SAMPLE": "queue-private-env"}}, f.cookie)
	requireStatus(t, res, http.StatusAccepted)
	var job struct {
		JobID  string `json:"jobId"`
		Status string `json:"status"`
	}
	if json.Unmarshal(res.Body.Bytes(), &job) != nil || job.JobID == "" || job.Status != "queued" || strings.Contains(res.Body.String(), command) || strings.Contains(res.Body.String(), "queue-private-env") {
		t.Fatalf("unsafe queue receipt: %s", res.Body)
	}
	return job.JobID
}

func startCommandQueueLoop(t *testing.T, f *sandboxFixtureT) (context.CancelFunc, <-chan struct{}) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		(&SandboxDispatcher{Server: f.h}).runQueuedSandboxCommands(ctx)
		close(done)
	}()
	signalSandboxWorker(f.h.sandboxCommandsWake)
	t.Cleanup(func() { joinCommandQueueLoop(t, cancel, done) })
	return cancel, done
}

func joinCommandQueueLoop(t *testing.T, cancel context.CancelFunc, done <-chan struct{}) {
	t.Helper()
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("command dispatcher did not join")
	}
}

func waitForQueueState(t *testing.T, f *sandboxFixtureT, id, want string) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		var state string
		if err := f.s.pool.QueryRow(context.Background(), `SELECT state FROM sandbox_command_queue WHERE job_id=$1`, id).Scan(&state); err == nil && state == want {
			return
		}
		select {
		case <-deadline:
			t.Fatalf("job %s did not reach state %s", id, want)
		case <-tick.C:
		}
	}
}

func drainSandboxSignal(ch chan struct{}) {
	for {
		select {
		case <-ch:
		default:
			return
		}
	}
}

func TestSandboxCommandQueueAPI(t *testing.T) {
	ctx := context.Background()
	f := sandboxFixture(t)
	f.enable(t)
	v := f.create(t, "queue", "free-1x1", http.StatusAccepted)
	base := "/v1/workspaces/" + v.WorkspaceID + "/sandboxes/" + v.ID + "/jobs/"
	first := submitWaitingJob(t, f, v, "exec", "echo private-first")
	second := submitWaitingJob(t, f, v, "jobs", "echo private-second")
	cancel := submitWaitingJob(t, f, v, "jobs", "echo cancelled")
	check := func(id, status string) {
		t.Helper()
		res := requestJSON(t, f.h, http.MethodGet, base+id, nil, f.cookie)
		requireStatus(t, res, http.StatusOK)
		var body struct{ Status string }
		if json.Unmarshal(res.Body.Bytes(), &body) != nil || body.Status != status {
			t.Fatalf("job status: %s", res.Body)
		}
	}
	check(first, "queued")
	if sandboxJobDone("queued") {
		t.Fatal("queue state treated as terminal")
	}
	for _, suffix := range []string{"/logs", "/events"} {
		res := requestJSON(t, f.h, http.MethodGet, base+first+suffix, nil, f.cookie)
		requireStatus(t, res, http.StatusOK)
		if !strings.Contains(res.Body.String(), `"status":"queued"`) || strings.Contains(res.Body.String(), "private-first") {
			t.Fatalf("queued status not observable: %s", res.Body)
		}
	}
	var secrets int
	if err := f.s.pool.QueryRow(ctx, `SELECT count(*) FROM sandbox_command_queue WHERE position('private'::bytea in payload)>0`).Scan(&secrets); err != nil || secrets != 0 {
		t.Fatalf("plaintext payload %d %v", secrets, err)
	}
	requireStatus(t, requestJSON(t, f.h, http.MethodPost, base+cancel+"/stop", nil, f.cookie), http.StatusOK)
	check(cancel, "cancelled")
	dispatch := func(want bool) {
		t.Helper()
		if ok, err := f.h.dispatchSandboxCommand(ctx); err != nil || ok != want {
			t.Fatalf("dispatch %v: %v, wanted %v", ok, err, want)
		}
	}
	dispatch(false)
	if _, err := f.s.pool.Exec(ctx, `UPDATE sandboxes SET setup='{"status":"running"}' WHERE id=$1`, v.ID); err != nil {
		t.Fatal(err)
	}
	f.ready(t, v)
	dispatch(false)
	if _, err := f.s.pool.Exec(ctx, `UPDATE sandboxes SET setup='{"status":"succeeded"}' WHERE id=$1`, v.ID); err != nil {
		t.Fatal(err)
	}
	dispatch(true)
	check(first, "completed")
	check(second, "queued")
	if len(f.jobs) != 1 || f.jobs[first].Output != "ran: echo private-first" {
		t.Fatal("wrong first job")
	}
	dispatch(true)
	check(second, "completed")
	dispatch(false)
	if len(f.jobs) != 2 || f.jobs[second].Output != "ran: echo private-second" {
		t.Fatal("duplicate or missing job")
	}
}

func TestSandboxCommandQueueGuards(t *testing.T) {
	for _, mode := range []string{"revoked", "sleep", "delete", "replacement", "bad-ciphertext", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			f := sandboxFixture(t)
			f.enable(t)
			v := f.create(t, "guard", "free-1x1", http.StatusAccepted)
			id := submitWaitingJob(t, f, v, "jobs", "echo guard")
			f.ready(t, v)
			var err error
			switch mode {
			case "revoked":
				_, err = f.s.pool.Exec(ctx, `UPDATE human_sessions SET revoked_at=now() WHERE account_id=$1`, f.account.ID)
			case "sleep":
				_, err = f.s.pool.Exec(ctx, `UPDATE sandboxes SET sleep_requested=true WHERE id=$1`, v.ID)
			case "delete":
				_, err = f.s.pool.Exec(ctx, `UPDATE sandboxes SET delete_requested=true WHERE id=$1`, v.ID)
			case "replacement":
				_, err = f.s.pool.Exec(ctx, `UPDATE sandboxes SET generation=generation+1 WHERE id=$1`, v.ID)
			case "bad-ciphertext":
				_, err = f.s.pool.Exec(ctx, `UPDATE sandbox_command_queue SET payload='broken' WHERE job_id=$1`, id)
			case "timeout":
				_, err = f.s.pool.Exec(ctx, `UPDATE sandbox_command_queue SET created_at=now()-interval '16 minutes' WHERE job_id=$1`, id)
			}
			if err != nil {
				t.Fatal(err)
			}
			ok, err := f.h.dispatchSandboxCommand(ctx)
			if err != nil || !ok || len(f.jobs) > 0 {
				t.Fatalf("dispatch %v %v jobs=%d", ok, err, len(f.jobs))
			}
			job, found, err := f.s.queuedSandboxJob(ctx, v, id)
			if err != nil || !found || (job.Status != "cancelled" && job.Status != "failed") {
				t.Fatalf("job %+v err %v", job, err)
			}
			if again, err := f.h.dispatchSandboxCommand(ctx); err != nil || again {
				t.Fatal("retried a rejected command", err)
			}
		})
	}
}

func TestSandboxCommandQueueCredentials(t *testing.T) {
	ctx := context.Background()
	f := sandboxFixture(t)
	key := createTestAPIKey(t, f.h, f.s, f.cookie.Value, "queue", 1)
	base := "/workspaces/" + f.space.ID + "/sandboxes"
	res := apiKeyHTTP(t, f.h, http.MethodPost, base, "", key.Secret, "", SandboxCreateInput{Name: "api", Size: "free-1x1", EnableIfNeeded: true})
	requireStatus(t, res, http.StatusAccepted)
	var v Sandbox
	if err := json.Unmarshal(res.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	pair := workspaceTestAgent(t, f.s, f.account, f.space.ID, "agent")
	p, err := f.s.ResolveAgent(ctx, pair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	submit := func() {
		res = apiKeyHTTP(t, f.h, http.MethodPost, base+"/"+v.ID+"/exec", "", key.Secret, "", SandboxExecInput{Command: "echo key"})
		requireStatus(t, res, http.StatusAccepted)
		args, _ := json.Marshal(map[string]string{"id": v.ID, "command": "echo agent"})
		got, err := f.h.callSandboxToolAs(ctx, v.WorkspaceID, "", p, true, "canter_sandbox_run", args, nil)
		if err != nil || got.(map[string]any)["status"] != "queued" {
			t.Fatalf("agent receipt %v %v", got, err)
		}
	}
	launch := func() {
		f.ready(t, v)
		for range 2 {
			if ok, err := f.h.dispatchSandboxCommand(ctx); err != nil || !ok {
				t.Fatal(ok, err)
			}
		}
	}
	submit()
	launch()
	if len(f.jobs) != 2 {
		t.Fatalf("expected authorized command launches, got %d", len(f.jobs))
	}
	if _, err = f.s.pool.Exec(ctx, `UPDATE sandboxes SET phase='waking',generation=generation+1 WHERE id=$1`, v.ID); err != nil {
		t.Fatal(err)
	}
	submit()
	if err = f.s.RevokePersonalAPIKey(ctx, f.account.ID, key.Key.ID); err != nil {
		t.Fatal(err)
	}
	if err = f.s.RevokeInstallation(ctx, f.space.ID, p.Installation.ID); err != nil {
		t.Fatal(err)
	}
	launch()
	if len(f.jobs) != 2 {
		t.Fatal("revoked authority still launched commands")
	}
}

func TestSandboxDispatchHintsFollowCommit(t *testing.T) {
	ctx := context.Background()
	f := sandboxFixture(t)
	f.enable(t)
	v := f.create(t, "wake", "free-1x1", http.StatusAccepted)
	check := func(ch <-chan struct{}) {
		t.Helper()
		select {
		case <-ch:
		default:
			t.Fatal("missing dispatcher signal")
		}
	}
	check(f.h.sandboxWake)
	lifecycle := f.create(t, "wake-lifecycle", "free-1x1", http.StatusAccepted)
	drainSandboxSignal(f.h.sandboxWake)
	drainSandboxSignal(f.h.sandboxCommandsWake)
	if err := f.h.RequestSandboxSleep(ctx, lifecycle.WorkspaceID, lifecycle.ID, sdk.ActorRef{Kind: "human", ID: f.account.ID}); err != nil {
		t.Fatal(err)
	}
	check(f.h.sandboxWake)
	check(f.h.sandboxCommandsWake)
	drainSandboxSignal(f.h.sandboxWake)
	drainSandboxSignal(f.h.sandboxCommandsWake)
	if err := f.h.RequestSandboxDelete(ctx, lifecycle.WorkspaceID, lifecycle.ID, sdk.ActorRef{Kind: "human", ID: f.account.ID}); err != nil {
		t.Fatal(err)
	}
	check(f.h.sandboxWake)
	check(f.h.sandboxCommandsWake)
	drainSandboxSignal(f.h.sandboxWake)
	drainSandboxSignal(f.h.sandboxCommandsWake)
	if _, err := f.s.Sandbox(ctx, v.WorkspaceID, v.ID); err != nil {
		t.Fatal(err)
	}
	submitWaitingJob(t, f, v, "jobs", "echo first")
	submitWaitingJob(t, f, v, "jobs", "echo second")
	check(f.h.sandboxCommandsWake)
	if len(f.h.sandboxCommandsWake) != 0 {
		t.Fatal("queue hints did not coalesce")
	}
	d := SandboxDispatcher{Server: f.h}
	if err := d.Reconcile(ctx, v.WorkspaceID, v.ID); err != nil {
		t.Fatal(err)
	}
	check(f.h.sandboxCommandsWake)
	if ran, err := f.h.dispatchSandboxCommand(ctx); err != nil || !ran {
		t.Fatalf("queued command did not run after readiness: %v", err)
	}
}

func readyQueuedCommandSandbox(t *testing.T, f *sandboxFixtureT, v Sandbox) {
	t.Helper()
	f.ready(t, v)
	if _, err := f.s.pool.Exec(context.Background(), `UPDATE sandboxes SET setup='{"status":"succeeded"}' WHERE id=$1`, v.ID); err != nil {
		t.Fatal(err)
	}
}

func TestSandboxCommandDispatchIndependentSandboxes(t *testing.T) {
	ctx := context.Background()
	f := sandboxFixture(t)
	f.enable(t)
	va := f.create(t, "independent-a", "free-1x1", http.StatusAccepted)
	vb := f.create(t, "independent-b", "free-1x1", http.StatusAccepted)
	a1 := submitWaitingJob(t, f, va, "jobs", "echo a1")
	a2 := submitWaitingJob(t, f, va, "jobs", "echo a2")
	b1 := submitWaitingJob(t, f, vb, "jobs", "echo b1")
	readyQueuedCommandSandbox(t, f, va)
	readyQueuedCommandSandbox(t, f, vb)

	started := make(chan string, 8)
	releaseA := make(chan struct{})
	f.h.sandboxDial = func(wrencomputer.Config) (sandboxAgentClient, error) {
		return &sandboxFakeClient{
			capabilities: wrencomputer.Capabilities{WorkflowProtocol: 1, DurableJobs: true},
			startHook: func(ctx context.Context, request wrencomputer.JobRequest) (wrencomputer.Job, error) {
				started <- request.ID
				if request.ID == a1 {
					select {
					case <-releaseA:
					case <-ctx.Done():
						return wrencomputer.Job{ID: request.ID, Status: "unknown"}, ctx.Err()
					}
				}
				return wrencomputer.Job{ID: request.ID, Status: "completed", Output: "ran"}, nil
			},
		}, nil
	}
	cancel, done := startCommandQueueLoop(t, f)

	seen := map[string]bool{}
	wait := time.After(3 * time.Second)
	for !seen[a1] || !seen[b1] {
		select {
		case id := <-started:
			if id == a2 {
				t.Fatal("second command overtook the blocked command on its sandbox")
			}
			seen[id] = true
		case <-wait:
			t.Fatalf("blocked sandbox prevented independent start: seen %v", seen)
		}
	}
	var state string
	if err := f.s.pool.QueryRow(ctx, `SELECT state FROM sandbox_command_queue WHERE job_id=$1`, a2).Scan(&state); err != nil || state != "queued" {
		t.Fatalf("same-sandbox follower state=%q err=%v", state, err)
	}
	close(releaseA)

	wait = time.After(3 * time.Second)
	for {
		select {
		case id := <-started:
			if id == a2 {
				joinCommandQueueLoop(t, cancel, done)
				return
			}
		case <-wait:
			t.Fatal("same-sandbox follower did not start after the blocked command finished")
		}
	}
}

func TestSandboxCommandDispatchBoundedAndShutdown(t *testing.T) {
	ctx := context.Background()
	f := sandboxFixture(t)
	f.enable(t)
	for index := range 5 {
		v := f.create(t, "bounded-"+string(rune('a'+index)), "free-1x1", http.StatusAccepted)
		submitWaitingJob(t, f, v, "jobs", "echo bounded")
		readyQueuedCommandSandbox(t, f, v)
	}

	started := make(chan string, 10)
	f.h.sandboxDial = func(wrencomputer.Config) (sandboxAgentClient, error) {
		return &sandboxFakeClient{
			capabilities: wrencomputer.Capabilities{WorkflowProtocol: 1, DurableJobs: true},
			startHook: func(ctx context.Context, request wrencomputer.JobRequest) (wrencomputer.Job, error) {
				started <- request.ID
				<-ctx.Done()
				return wrencomputer.Job{ID: request.ID, Status: "unknown"}, ctx.Err()
			},
		}, nil
	}
	cancel, done := startCommandQueueLoop(t, f)

	seen := map[string]bool{}
	received := 0
	wait := time.After(3 * time.Second)
	for received < 4 {
		select {
		case id := <-started:
			seen[id] = true
			received++
		case <-wait:
			t.Fatalf("only %d commands started", received)
		}
	}
	if len(seen) != 4 {
		t.Fatalf("starts were not distinct: %v", seen)
	}
	var queued int
	if err := f.s.pool.QueryRow(ctx, `SELECT count(*) FROM sandbox_command_queue WHERE state='queued'`).Scan(&queued); err != nil || queued != 1 {
		t.Fatalf("unclaimed queued count=%d err=%v", queued, err)
	}
	joinCommandQueueLoop(t, cancel, done)
	if n := len(started); n != 0 {
		t.Fatalf("unexpected additional launches: %d", n)
	}
}

func TestSandboxCommandDispatchInterruptionRecovery(t *testing.T) {
	ctx := context.Background()
	f := sandboxFixture(t)
	f.enable(t)
	v := f.create(t, "interrupted", "free-1x1", http.StatusAccepted)
	id := submitWaitingJob(t, f, v, "jobs", "echo interrupted")
	readyQueuedCommandSandbox(t, f, v)

	q, found, err := f.s.claimSandboxCommand(ctx)
	if err != nil || !found || q.id != id {
		t.Fatalf("claim found=%v id=%q err=%v", found, q.id, err)
	}
	if _, err = f.s.pool.Exec(ctx, `UPDATE sandbox_command_queue SET updated_at=now()-interval '3 minutes' WHERE job_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	started := make(chan string, 1)
	f.h.sandboxDial = func(wrencomputer.Config) (sandboxAgentClient, error) {
		return &sandboxFakeClient{
			capabilities: wrencomputer.Capabilities{WorkflowProtocol: 1, DurableJobs: true},
			startHook: func(_ context.Context, request wrencomputer.JobRequest) (wrencomputer.Job, error) {
				started <- request.ID
				return wrencomputer.Job{ID: request.ID, Status: "completed"}, nil
			},
		}, nil
	}
	cancel, done := startCommandQueueLoop(t, f)
	waitForQueueState(t, f, id, "unknown")
	joinCommandQueueLoop(t, cancel, done)

	var failure string
	var payloadNull bool
	if err = f.s.pool.QueryRow(ctx, `SELECT COALESCE(failure,''),payload IS NULL FROM sandbox_command_queue WHERE job_id=$1`, id).Scan(&failure, &payloadNull); err != nil {
		t.Fatal(err)
	}
	if !payloadNull || !strings.Contains(failure, "Dispatch interrupted") {
		t.Fatalf("interrupted row payloadNull=%v failure=%q", payloadNull, failure)
	}
	select {
	case launched := <-started:
		t.Fatalf("interrupted command launched or replayed as %s", launched)
	default:
	}
}
