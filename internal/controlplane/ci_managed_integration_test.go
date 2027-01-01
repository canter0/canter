package controlplane

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/canter0/canter/pricing"
)

// Exercise the real control-plane handoffs together. Only provider and
// GitHub HTTP are fixtures; no VM, external credential or paid capacity exists.
func TestCIManagedProvisioningAdmissionCleanup(t *testing.T) {
	t.Run("free", func(t *testing.T) { runCIManagedProvisioningAdmissionCleanup(t, false) })
	t.Run("paid", func(t *testing.T) { runCIManagedProvisioningAdmissionCleanup(t, true) })
}

func runCIManagedProvisioningAdmissionCleanup(t *testing.T, paidArm bool) {
	s, workspace, _ := ciFinancialFixture(t)
	ciBudgetReset(t, s)
	ciAdmissionEnable(t, s, workspace)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	clock := &fakeClock{wall: s.now(), mono: s.now()}
	wall, _ := clock.pair()
	var gateway *BillingGateway
	var stripe *billingFixture
	s.SetCIPaidRolloutEnabled(true)
	if paidArm {
		gateway, stripe = billingTestGateway(t)
		s.ConfigureBilling(gateway)
		s.SetCIRateV2Enabled(true)
		s.now = wall
		now := s.now()
		if _, err := s.pool.Exec(ctx, `UPDATE ci_github_installations SET account_type='User' WHERE workspace_id=$1 AND id='ci_financial_installation'`, workspace); err != nil {
			t.Fatal(err)
		}
		if _, err := s.pool.Exec(ctx, `INSERT INTO workspace_billing(workspace_id,customer_id,subscription_id,status,period_start,period_end) VALUES($1,'cus_test','sub_test','active',$2,$3) ON CONFLICT(workspace_id) DO UPDATE SET customer_id=EXCLUDED.customer_id,subscription_id=EXCLUDED.subscription_id,status=EXCLUDED.status,period_start=EXCLUDED.period_start,period_end=EXCLUDED.period_end`, workspace, now.Add(-time.Hour), now.Add(7*time.Hour)); err != nil {
			t.Fatal(err)
		}
		if _, err := s.pool.Exec(ctx, `UPDATE ci_settings SET paid_overrun_enabled=false,paid_customer_id='',paid_subscription_id='' WHERE workspace_id=$1`, workspace); err != nil {
			t.Fatal(err)
		}
		var owner string
		if err := s.pool.QueryRow(ctx, `SELECT created_by FROM ci_github_installations WHERE workspace_id=$1 AND id='ci_financial_installation'`, workspace).Scan(&owner); err != nil {
			t.Fatal(err)
		}
		settings := defaultCISettings()
		settings.PaidOverrunEnabled = true
		settings.MonthlySpendLimitCents = 2
		if err := s.SaveCISettings(ctx, workspace, owner, settings); err != nil {
			t.Fatal(err)
		}
	} else if _, err := s.pool.Exec(ctx, `UPDATE ci_settings SET paid_overrun_enabled=false WHERE workspace_id=$1`, workspace); err != nil {
		t.Fatal(err)
	}

	profile := ciManagedClaimProfile()
	policy := ciBudgetPolicy(s.now())
	policy.ProfileDigest, _ = profile.digest()
	ciBudgetGrant(t, s, "credit_integrated", 1000, policy)
	trigger := ciManagedQueuedJob(t, s, workspace, "linux-x64-2", 1)
	claim, err := s.claimCIManagedRunner(ctx, profile)
	if err != nil {
		t.Fatal(err)
	}
	var version string
	var rate int64
	err = s.pool.QueryRow(ctx, `SELECT rate_version, rate_micros_per_minute FROM ci_runners
		WHERE workspace_id=$1 AND id=$2`, workspace, claim.Runner).Scan(&version, &rate)
	if err != nil || version != pricing.CIRateVersion || rate != 900 {
		t.Fatalf("incorrect admission price %q, %d micros/min: %v", version, rate, err)
	}
	gh, _, ghClient := newGitHubFixtureRepo(t, 123, 789, "financial-tests", "repo")
	compute := newFakeCIManagedCompute(claim.Spec.Plan.OperationID)
	engine, _ := newTestEngineAt(t, compute, ghClient, clock)
	operatorToken := bytes.Repeat([]byte("o"), 40)
	daemon := &CIEnforcerServer{engine: engine, token: operatorToken}
	daemon.handler = daemon.routes()
	daemonHTTP := httptest.NewServer(daemon)
	defer daemonHTTP.Close()
	enforcer, err := newCIEnforcerClient(daemonHTTP.URL, operatorToken, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	key := bytes.Repeat([]byte("s"), 32)
	provisioner, err := newCIManagedProvisioner(s, profile, key, enforcer, compute)
	if err != nil {
		t.Fatal(err)
	}
	if err := provisioner.Provision(ctx, workspace, claim.Runner, claim.Spec); err != nil {
		t.Fatal("integrated creation did not reach registration")
	}
	userdata, _, _, _, _, _, _ := compute.captured()
	capability := ciManagedUserdataToken(t, userdata)
	startedAt := s.now().Add(-30 * time.Second)
	completedAt := startedAt.Add(80 * time.Minute)
	var actualRunner atomic.Int64
	mux := http.NewServeMux()
	mux.HandleFunc("/app/installations/123/access_tokens", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"token": "source-token-0123456789abcdef", "expires_at": "2099-01-01T00:00:00Z"})
	})
	mux.HandleFunc("/repositories/789", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"id": 789, "full_name": "financial-tests/repo", "private": true})
	})
	mux.HandleFunc("/repos/financial-tests/repo/actions/runs/4242/attempts/2/jobs", func(w http.ResponseWriter, r *http.Request) {
		id := actualRunner.Load()
		if id <= 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		job := map[string]any{
			"id": 5001, "run_id": 4242, "run_attempt": 2,
			"runner_id": id, "runner_name": claim.Spec.Plan.ServerName,
			"status": "in_progress", "started_at": startedAt.Format(time.RFC3339Nano),
			"completed_at": nil, "conclusion": nil,
			"labels": []string{"canter-2vcpu-ubuntu-2404"},
		}
		json.NewEncoder(w).Encode(map[string]any{"total_count": 1, "jobs": []any{job}})
	})
	mux.HandleFunc("/repos/financial-tests/repo/actions/jobs/5001", func(w http.ResponseWriter, r *http.Request) {
		id := actualRunner.Load()
		if id <= 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{
			"id": 5001, "run_id": 4242, "run_attempt": 2,
			"runner_id": id, "runner_name": claim.Spec.Plan.ServerName,
			"status": "completed", "started_at": startedAt.Format(time.RFC3339Nano),
			"completed_at": completedAt.Format(time.RFC3339Nano), "conclusion": "success",
			"labels": []string{"canter-2vcpu-ubuntu-2404"},
		})
	})
	source := httptest.NewServer(mux)
	defer source.Close()
	h := &HTTPServer{
		service: &Service{Store: s},
		config: HTTPConfig{CI: CIConfig{
			AppID: 4321, AppSlug: "canter-ci", PrivateKeyPEM: ciTestKey(t),
			WebhookSecret: bytes.Repeat([]byte("w"), 32), APIBaseURL: source.URL,
			Admission: &CIAdmissionConfig{
				SigningKey: key, EnforcerURL: daemonHTTP.URL,
				EnforcerToken: operatorToken, AllowLoopbackHTTP: true,
			},
			Bootstrap: &CIBootstrapConfig{ProfileDigest: policy.ProfileDigest},
		}},
	}
	request := httptest.NewRequest(http.MethodPost, "/v1/ci/runner-bootstrap", strings.NewReader(`{"version":1}`)).WithContext(ctx)
	request.Header.Set("Authorization", "Bearer "+capability)
	bootstrap := httptest.NewRecorder()
	h.ciGitHubPublic(bootstrap, request, []string{"runner-bootstrap"})
	if bootstrap.Code != http.StatusOK {
		t.Fatalf("integrated bootstrap status=%d", bootstrap.Code)
	}
	var response ciBootstrapResponse
	if json.Unmarshal(bootstrap.Body.Bytes(), &response) != nil {
		t.Fatal("integrated bootstrap response does not decode")
	}
	actualRunner.Store(response.GitHubRunnerID)
	ciBudgetTotalsZero(t, s, workspace)
	admission := ciAdmissionRequest{
		SchemaVersion: 1, AdmissionID: response.AdmissionID,
		GitHubRunnerID: response.GitHubRunnerID, GitHubRepositoryID: 789,
		Repository: "financial-tests/repo", GitHubRunID: 4242, RunAttempt: 2,
		JobKey: "build", RunnerName: claim.Spec.Plan.ServerName,
	}
	raw, err := json.Marshal(admission)
	if err != nil {
		t.Fatal(err)
	}
	request = httptest.NewRequest(http.MethodPost, "/v1/ci/runner-admissions", bytes.NewReader(raw)).WithContext(ctx)
	request.Header.Set("Authorization", "Bearer "+response.AdmissionCapability)
	approved := httptest.NewRecorder()
	h.ciGitHubPublic(approved, request, []string{"runner-admissions"})
	if approved.Code != http.StatusOK {
		t.Fatalf("integrated admission status=%d", approved.Code)
	}
	wantDeadline := startedAt.Add(time.Hour)
	wantGrantMaximum := pricing.CIFreeSeconds
	if paidArm {
		// A two-cent cap at 900 microdollars/minute buys 1,333 whole seconds.
		wantDeadline = startedAt.Add(time.Hour + 1333*time.Second)
		wantGrantMaximum = pricing.CIMaxRuntimeSeconds
	}
	var receipt ciAdmissionReceipt
	if json.Unmarshal(approved.Body.Bytes(), &receipt) != nil ||
		receipt.Decision != "allow" || receipt.ExecutionDeadlineUnixMs != wantDeadline.UnixMilli() {
		t.Fatalf("actual adoption deadline=%d want=%d receipt=%+v", receipt.ExecutionDeadlineUnixMs, wantDeadline.UnixMilli(), receipt)
	}
	var grantMaximum int64
	if err := s.pool.QueryRow(ctx, `SELECT maximum_seconds FROM ci_runner_bootstrap_grants WHERE operation_id=$1`, claim.Spec.Plan.OperationID).Scan(&grantMaximum); err != nil {
		t.Fatal(err)
	}
	if grantMaximum != wantGrantMaximum {
		t.Fatalf("bootstrap maximum=%d want=%d", grantMaximum, wantGrantMaximum)
	}
	var reservedAtAdmission int64
	if err := s.pool.QueryRow(ctx, `SELECT COALESCE(SUM(reserved_units),0) FROM ci_budget_reservations WHERE workspace_id=$1 AND runner_id=$2`, workspace, claim.Runner).Scan(&reservedAtAdmission); err != nil {
		t.Fatal(err)
	}
	if paidArm && reservedAtAdmission != 1_199_700 {
		t.Fatalf("paid admission reserved %d charge units, want 1199700", reservedAtAdmission)
	}
	if !paidArm && reservedAtAdmission != 0 {
		t.Fatalf("free admission reserved %d charge units", reservedAtAdmission)
	}
	// A rollout change after admission must not reprice the job.
	s.SetCIRateV3Enabled(false)
	var original string
	var assigned *string
	if err := s.pool.QueryRow(ctx, `SELECT trigger_job_id,assigned_job_id FROM ci_runners WHERE workspace_id=$1 AND id=$2`,
		workspace, claim.Runner).Scan(&original, &assigned); err != nil ||
		original != trigger || assigned == nil || *assigned == original {
		t.Fatal("trigger job was mistaken for the job GitHub actually assigned")
	}
	detail, _, err := s.CIJobRow(ctx, workspace, *assigned)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := s.listCIJobRows(ctx, workspace, 20)
	if err != nil {
		t.Fatal(err)
	}
	var listed *CIJob
	for i := range rows {
		if rows[i].Job.ID == *assigned {
			listed = &rows[i].Job
		}
	}
	if listed == nil {
		t.Fatal("assigned job missing from list")
	}
	if detail.Job.BillingPending != paidArm || listed.BillingPending != paidArm || detail.Job.BillableSeconds != 0 || detail.Job.CostMicros != 0 || listed.BillableSeconds != 0 || listed.CostMicros != 0 {
		t.Fatalf("pending row cost state detail=%+v list=%+v", detail.Job, listed)
	}
	if compute.createCount() != 1 || atomic.LoadInt32(&gh.jitCalls) != 1 {
		t.Fatal("creation or GitHub registration replayed")
	}

	worker := &ciRunnerLifecycleWorker{Store: s, Backend: &ciLifecycleProviderBackend{Compute: compute, Enforcer: enforcer}}
	if paidArm {
		sourceGitHub, err := h.ciGitHub()
		if err != nil {
			t.Fatal(err)
		}
		worker.GitHub = sourceGitHub
		if advance := completedAt.Add(2 * time.Second).Sub(s.now()); advance > 0 {
			clock.advance(advance)
		}
		var decisionRaw []byte
		if err := s.pool.QueryRow(ctx, `SELECT decision FROM ci_runner_admissions WHERE workspace_id=$1 AND runner_id=$2`, workspace, claim.Runner).Scan(&decisionRaw); err != nil {
			t.Fatal(err)
		}
		var decision ciAdmissionDecision
		if err := json.Unmarshal(decisionRaw, &decision); err != nil {
			t.Fatal(err)
		}
		token, err := sourceGitHub.runnerSourceToken(ctx, 123, 789)
		if err != nil {
			t.Fatal(err)
		}
		proofAt, err := sourceGitHub.completedRunnerJob(ctx, token, decision.Proof, s.now())
		if err != nil || !proofAt.Equal(completedAt) {
			t.Fatalf("completion proof at=%v completed=%v err=%v", proofAt, completedAt, err)
		}
		if err := worker.Reconcile(ctx, workspace, claim.Runner); err != nil && !errors.Is(err, errCILifecycleSettlementPending) {
			t.Fatalf("completion reconciliation did not start verified cleanup: %v", err)
		}
		driveCleanup(t, engine, claim.Spec.Plan.EnforcerLease, 2)
	} else {
		if _, err := s.requestCIRunnerStop(ctx, workspace, claim.Runner, "cancelled", nil); err != nil {
			t.Fatal(err)
		}
		if _, err := enforcer.Stop(ctx, claim.Spec.Plan); err != nil {
			t.Fatal(err)
		}
		driveCleanup(t, engine, claim.Spec.Plan.EnforcerLease, 2)
	}
	if err := worker.Reconcile(ctx, workspace, claim.Runner); err != nil {
		t.Fatal("integrated cleanup did not verify absence")
	}
	snap, err := s.loadCIRunnerLifecycle(ctx, workspace, claim.Runner)
	if err != nil || snap.Phase != "deleted" || snap.CleanupVerifiedAt == nil || snap.ExecutionStoppedAt == nil {
		t.Fatal("cleanup claimed success without durable stop and absence proofs")
	}
	if err := s.releaseCIProvisioningCapacity(ctx, workspace, claim.Runner); err != nil {
		t.Fatal(err)
	}
	state := ciBudgetPeek(t, s, "credit_integrated", 1000, policy)
	if state.Active != 0 || state.CommittedMicros != 100 || state.AuthorizedMicros != 1000 {
		t.Fatal("verified cleanup lost funding history or failed to release capacity")
	}

	units, cents, reserved := ciFinancialTotals(t, s, workspace)
	if !paidArm {
		if units != 0 || cents != 0 || reserved != 0 {
			t.Fatalf("free customer financials moved: units=%d cents=%d reserved=%d", units, cents, reserved)
		}
		return
	}
	if units != 1_080_000 || cents != 1 || reserved != 0 {
		t.Fatalf("paid settlement units=%d cents=%d reserved=%d", units, cents, reserved)
	}
	stoppedAt := snap.ExecutionStoppedAt.UTC().Truncate(time.Microsecond)
	if err := s.settleCIBudget(ctx, workspace, claim.Runner, stoppedAt); err != nil {
		t.Fatal(err)
	}
	units, cents, reserved = ciFinancialTotals(t, s, workspace)
	if units != 1_080_000 || cents != 1 || reserved != 0 {
		t.Fatalf("repeated settlement changed financials: units=%d cents=%d reserved=%d", units, cents, reserved)
	}
	detail, _, err = s.CIJobRow(ctx, workspace, *assigned)
	if err != nil {
		t.Fatal(err)
	}
	rows, err = s.listCIJobRows(ctx, workspace, 20)
	if err != nil {
		t.Fatal(err)
	}
	listed = nil
	var triggerRow *CIJob
	for i := range rows {
		if rows[i].Job.ID == *assigned {
			listed = &rows[i].Job
		}
		if rows[i].Job.ID == trigger {
			triggerRow = &rows[i].Job
		}
	}
	if listed == nil || triggerRow == nil {
		t.Fatal("settled jobs missing from list")
	}
	for name, job := range map[string]CIJob{"detail": detail.Job, "list": *listed} {
		if job.BillableSeconds != 1200 || job.CostMicros != 18000 || job.BillingPending {
			t.Fatalf("%s assigned cost=%+v", name, job)
		}
	}
	if triggerRow.BillableSeconds != 0 || triggerRow.CostMicros != 0 || triggerRow.BillingPending {
		t.Fatalf("trigger inherited assigned cost: %+v", triggerRow)
	}
	stripe.expectedMeterValue = "1"
	if err := gateway.DispatchUsage(ctx, s); err != nil {
		t.Fatal(err)
	}
	if err := gateway.DispatchUsage(ctx, s); err != nil {
		t.Fatal(err)
	}
	if stripe.meterCalls != 1 {
		t.Fatalf("meter calls=%d want 1", stripe.meterCalls)
	}
}
