package controlplane

import (
	"context"
	"testing"
	"time"

	"github.com/canter0/canter/pricing"
)

func TestCIPaidV2LargeSettlementAndClippedCap(t *testing.T) {
	ctx := context.Background()
	t.Run("large eighty minutes settles four cents", func(t *testing.T) {
		s, workspace, start := ciFinancialFixture(t)
		runner := ciFinancialRunnerForVersion(t, s, workspace, "linux-x64-4", 1, true, start, pricing.CIRateVersionV2)
		quote, err := s.reserveCIBudget(ctx, workspace, runner, start, 4800)
		if err != nil || !quote.PaidOverrunEnabled || quote.MaxElapsedSeconds != 4800 {
			t.Fatalf("large quote: %+v %v", quote, err)
		}
		if err := s.settleCIBudget(ctx, workspace, runner, start.Add(80*time.Minute)); err != nil {
			t.Fatal(err)
		}
		units, cents, reserved := ciFinancialTotals(t, s, workspace)
		if units != 2400000 || cents != 4 || reserved != 0 {
			t.Fatalf("large settlement units=%d cents=%d reserved=%d", units, cents, reserved)
		}
	})
	t.Run("one cent clips large runner at sixty five minutes", func(t *testing.T) {
		s, workspace, start := ciFinancialFixture(t)
		if _, err := s.pool.Exec(ctx, `UPDATE ci_settings SET monthly_spend_limit_cents=1 WHERE workspace_id=$1`, workspace); err != nil {
			t.Fatal(err)
		}
		start = start.Add(2 * time.Hour)
		runner := ciFinancialRunnerForVersion(t, s, workspace, "linux-x64-4", 1, true, start, pricing.CIRateVersionV2)
		quote, err := s.reserveCIBudget(ctx, workspace, runner, start, pricing.CIMaxRuntimeSeconds)
		if err != nil || !quote.PaidOverrunEnabled || quote.MaxElapsedSeconds != 3900 || quote.MaxChargeUnits != pricing.CIChargeUnitsPerCent {
			t.Fatalf("clipped quote: %+v %v", quote, err)
		}
		if err := s.settleCIBudget(ctx, workspace, runner, start.Add(2*time.Hour)); err != nil {
			t.Fatal(err)
		}
		units, cents, reserved := ciFinancialTotals(t, s, workspace)
		if units != pricing.CIChargeUnitsPerCent || cents != 1 || reserved != 0 {
			t.Fatalf("clipped settlement units=%d cents=%d reserved=%d", units, cents, reserved)
		}
	})
}

func TestCIPaidManagedBillingChangeAfterClaimNeverCharges(t *testing.T) {
	ctx := context.Background()
	s, workspace, _ := ciFinancialFixture(t)
	ciBudgetReset(t, s)
	ciAdmissionEnable(t, s, workspace)
	gateway, _ := billingTestGateway(t)
	s.ConfigureBilling(gateway)
	s.SetCIRateV2Enabled(true)
	s.SetCIPaidWorkspace(workspace)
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
	settings.MonthlySpendLimitCents = 100
	if err := s.SaveCISettings(ctx, workspace, owner, settings); err != nil {
		t.Fatal(err)
	}
	profile := ciManagedClaimProfile()
	policy := ciBudgetPolicy(s.now())
	policy.ProfileDigest, _ = profile.digest()
	ciBudgetGrant(t, s, "credit_billing_change", 1000, policy)
	ciManagedQueuedJob(t, s, workspace, "linux-x64-2", 1)
	claim, err := s.claimCIManagedRunner(ctx, profile)
	if err != nil {
		t.Fatal(err)
	}
	var customer, subscription string
	var runnerPaid bool
	if err := s.pool.QueryRow(ctx, `SELECT paid_overrun_enabled,billing_customer_id,billing_subscription_id FROM ci_runners WHERE workspace_id=$1 AND id=$2`, workspace, claim.Runner).Scan(&runnerPaid, &customer, &subscription); err != nil {
		t.Fatal(err)
	}
	if !runnerPaid || customer != "cus_test" || subscription != "sub_test" {
		t.Fatalf("claim did not bind exact consent: %v %q %q", runnerPaid, customer, subscription)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE workspace_billing SET subscription_id='sub_changed' WHERE workspace_id=$1`, workspace); err != nil {
		t.Fatal(err)
	}
	startedAt := s.now().Add(-time.Second)
	quote, err := s.reserveCIBudget(ctx, workspace, claim.Runner, startedAt, pricing.CIMaxRuntimeSeconds)
	if err != nil {
		t.Fatal(err)
	}
	if quote.PaidOverrunEnabled || quote.MaxElapsedSeconds != pricing.CIFreeSeconds || quote.MaxChargeUnits != 0 {
		t.Fatalf("billing change retained paid authority: %+v", quote)
	}
	settledAt := startedAt.Add(80 * time.Minute)
	s.now = func() time.Time { return settledAt }
	if err := s.settleCIBudget(ctx, workspace, claim.Runner, settledAt); err != nil {
		t.Fatal(err)
	}
	units, cents, reserved := ciFinancialTotals(t, s, workspace)
	if units != 0 || cents != 0 || reserved != 0 {
		t.Fatalf("billing change was charged: units=%d cents=%d reserved=%d", units, cents, reserved)
	}
}

func TestCIPaidAdmissionDoesNotUpgradeUnboundManagedRunner(t *testing.T) {
	ctx := context.Background()
	for _, test := range []struct {
		name    string
		gateway bool
	}{
		{"ready gateway", true},
		{"missing gateway", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			s, workspace, runner, _, req, proof := ciAdmissionJobFixture(t)
			if !test.gateway {
				s.ConfigureBilling(nil)
			}
			if _, err := s.pool.Exec(ctx, `UPDATE ci_runners SET billing_customer_id='',billing_subscription_id='' WHERE workspace_id=$1 AND id=$2`, workspace, runner); err != nil {
				t.Fatal(err)
			}
			receipt, err := s.admitCIRunnerJob(ctx, workspace, runner, req, &proof, pricing.CIMaxRuntimeSeconds)
			if err != nil {
				t.Fatal(err)
			}
			want := proof.StartedAt.Add(time.Duration(pricing.CIFreeSeconds) * time.Second)
			if receipt.ExecutionDeadlineUnixMs != want.UnixMilli() {
				t.Fatalf("unbound runner received paid deadline: receipt=%v want=%v", receipt.ExecutionDeadlineUnixMs, want.UnixMilli())
			}
			if n := ciAdmissionReservedUnits(t, s, workspace, runner); n != 0 {
				t.Fatalf("unbound runner reserved paid budget: %d", n)
			}
			assigned, started, deadline, _ := ciAdmissionRunnerJobState(t, s, workspace, runner)
			if assigned == nil || started == nil || deadline == nil || !deadline.Equal(want) {
				t.Fatalf("unbound admission clock: assigned=%v started=%v deadline=%v", assigned, started, deadline)
			}
		})
	}
}

func TestCIPaidManagedClaimDeniedByDefaultAndWrongWorkspace(t *testing.T) {
	ctx := context.Background()
	for _, allowlist := range []string{"", "wrk_wrong"} {
		s, workspace, _ := ciFinancialFixture(t)
		ciBudgetReset(t, s)
		ciAdmissionEnable(t, s, workspace)
		gateway, _ := billingTestGateway(t)
		s.ConfigureBilling(gateway)
		s.SetCIRateV2Enabled(true)
		if allowlist != "" {
			s.SetCIPaidWorkspace(allowlist)
		}
		now := s.now()
		if _, err := s.pool.Exec(ctx, `UPDATE ci_github_installations SET account_type='User' WHERE workspace_id=$1 AND id='ci_financial_installation'`, workspace); err != nil {
			t.Fatal(err)
		}
		if _, err := s.pool.Exec(ctx, `INSERT INTO workspace_billing(workspace_id,customer_id,subscription_id,status,period_start,period_end) VALUES($1,'cus_test','sub_test','active',$2,$3) ON CONFLICT(workspace_id) DO UPDATE SET customer_id=EXCLUDED.customer_id,subscription_id=EXCLUDED.subscription_id,status=EXCLUDED.status,period_start=EXCLUDED.period_start,period_end=EXCLUDED.period_end`, workspace, now.Add(-time.Hour), now.Add(7*time.Hour)); err != nil {
			t.Fatal(err)
		}
		// Simulate an older stored approval. Even if it exists in the table,
		// a workspace outside the explicit rollout cannot bind new paid runners.
		if _, err := s.pool.Exec(ctx, `UPDATE ci_settings SET paid_overrun_enabled=true,paid_customer_id='cus_test',paid_subscription_id='sub_test' WHERE workspace_id=$1`, workspace); err != nil {
			t.Fatal(err)
		}
		profile := ciManagedClaimProfile()
		policy := ciBudgetPolicy(s.now())
		policy.ProfileDigest, _ = profile.digest()
		ciBudgetGrant(t, s, "credit_rollout_"+allowlist, 1000, policy)
		ciManagedQueuedJob(t, s, workspace, "linux-x64-2", 1)
		claim, err := s.claimCIManagedRunner(ctx, profile)
		if err != nil {
			t.Fatal(err)
		}
		var paid bool
		var customer string
		var maximum int64
		if err := s.pool.QueryRow(ctx, `SELECT r.paid_overrun_enabled,r.billing_customer_id,g.maximum_seconds FROM ci_runners r JOIN ci_runner_lifecycles l ON l.workspace_id=r.workspace_id AND l.runner_id=r.id JOIN ci_runner_bootstrap_grants g ON g.operation_id=l.operation_id WHERE r.workspace_id=$1 AND r.id=$2`, workspace, claim.Runner).Scan(&paid, &customer, &maximum); err != nil {
			t.Fatal(err)
		}
		if paid || customer != "" || maximum != pricing.CIFreeSeconds {
			t.Fatalf("rollout %q bound paid CI: paid=%v customer=%q maximum=%d", allowlist, paid, customer, maximum)
		}
	}
}

func TestCIPaidAdmissionRechecksPayment(t *testing.T) {
	s, workspace, runner, _, req, proof := ciAdmissionJobFixture(t)
	gateway, stripe := billingTestGateway(t)
	s.ConfigureBilling(gateway)
	stripe.mu.Lock()
	stripe.paid = false
	stripe.mu.Unlock()
	receipt, err := s.admitCIRunnerJob(context.Background(), workspace, runner, req, &proof, 7200)
	if err != nil || receipt.ExecutionDeadlineUnixMs != proof.StartedAt.Add(time.Hour).UnixMilli() || ciAdmissionReservedUnits(t, s, workspace, runner) != 0 {
		t.Fatalf("unpaid invoice granted overrun: %+v %v", receipt, err)
	}
}

func TestCIPaidRecoveryDoesNotReclampCommittedDeadline(t *testing.T) {
	ctx := context.Background()
	s, workspace, runner, _, req, proof := ciAdmissionJobFixture(t)
	receipt, err := s.admitCIRunnerJob(ctx, workspace, runner, req, &proof, 7200)
	if err != nil {
		t.Fatal(err)
	}
	s.ConfigureBilling(nil)
	s.SetCIPaidWorkspace("")
	wantDeadline := proof.StartedAt.Add(7200 * time.Second).UnixMilli()
	if receipt.ExecutionDeadlineUnixMs != wantDeadline {
		t.Fatalf("first admission deadline=%d want=%d", receipt.ExecutionDeadlineUnixMs, wantDeadline)
	}
	retry, err := s.admitCIRunnerJob(ctx, workspace, runner, req, nil, pricing.CIMaxRuntimeSeconds)
	if err != nil {
		t.Fatal(err)
	}
	if retry != receipt {
		t.Fatalf("recovery recomputed committed authority: %+v != %+v", retry, receipt)
	}
	proofRetry, err := s.admitCIRunnerJob(ctx, workspace, runner, req, &proof, pricing.CIMaxRuntimeSeconds)
	if err != nil {
		t.Fatal(err)
	}
	if proofRetry != receipt {
		t.Fatalf("proof recovery recomputed committed authority: %+v != %+v", proofRetry, receipt)
	}
}

func TestCIPaidRolloutDisabledBeforeAdmission(t *testing.T) {
	s, workspace, runner, _, req, proof := ciAdmissionJobFixture(t)
	s.SetCIPaidWorkspace("")
	s.SetCIPaidRolloutEnabled(true)
	if !s.ciPaidAvailable(workspace) {
		t.Fatal("expected rollout eligibility")
	}
	s.SetCIPaidRolloutEnabled(false)
	receipt, err := s.admitCIRunnerJob(context.Background(), workspace, runner, req, &proof, pricing.CIMaxRuntimeSeconds)
	if err != nil || receipt.ExecutionDeadlineUnixMs != proof.StartedAt.Add(time.Hour).UnixMilli() || ciAdmissionReservedUnits(t, s, workspace, runner) != 0 {
		t.Fatalf("disabled rollout admitted paid usage: %+v %v", receipt, err)
	}
}
