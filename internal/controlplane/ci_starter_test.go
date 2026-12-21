package controlplane

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestCIStarterWorkflowOverview(t *testing.T) {
	fx := newCIRuntimeFixture(t, 100000, 0, true, nil)
	rt := fx.newRuntime(t, fx.runtimeConfig(CIManagedRun), fx.ciConfig)
	rt.running.Store(true)
	defer rt.running.Store(false)
	ctx := context.Background()
	if _, err := fx.s.pool.Exec(ctx, `UPDATE ci_settings SET paid_overrun_enabled=false,default_size='linux-x64-2' WHERE workspace_id=$1`, fx.workspace); err != nil {
		t.Fatal(err)
	}
	h := NewHTTPServer(&Service{Store: fx.s}, HTTPConfig{CI: rt.CIConfig(fx.ciConfig)}).(*HTTPServer)

	view, err := h.ciOverviewView(fx.ctx, Principal{}, fx.workspace)
	if err != nil {
		t.Fatal(err)
	}
	if view.StarterWorkflow != "" {
		t.Fatalf("organization installation produced a starter: %q", view.StarterWorkflow)
	}
	if _, err = fx.s.pool.Exec(ctx, `UPDATE ci_github_installations SET account_type='User' WHERE workspace_id=$1`, fx.workspace); err != nil {
		t.Fatal(err)
	}

	view, err = h.ciOverviewView(fx.ctx, Principal{}, fx.workspace)
	if err != nil {
		t.Fatal(err)
	}
	const want = `name: Try Canter
on: workflow_dispatch
permissions: {}
jobs:
  try-canter:
    runs-on: canter-2vcpu-ubuntu-2404
    timeout-minutes: 5
    steps:
      - run: uname -s
`
	if view.StarterWorkflow != want {
		t.Fatalf("starter workflow:\n%s", view.StarterWorkflow)
	}
	conversation := Conversation{WorkspaceID: fx.workspace}
	args := `{"workspaceId":"` + fx.workspace + `"}`
	result, err := ciMCPCall(t, h, ciMCPAgent(conversation, true), "canter_inspect_ci", args)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := result.(CIOverview); !ok || got.StarterWorkflow != want || got.Pricing.FreeSecondsPerRun != 3600 {
		t.Fatal("MCP and HTTP starter contracts differ")
	}
	if _, err := ciMCPCall(t, h, ciMCPAgent(conversation, false), "canter_inspect_ci", args); !errors.Is(err, ErrForbidden) {
		t.Fatalf("no-inspect grant: %v", err)
	}
	if !view.Enabled || view.Pricing.FreeSecondsPerRun != 3600 {
		t.Fatalf("overview enablement/free period: enabled=%v free=%d", view.Enabled, view.Pricing.FreeSecondsPerRun)
	}
	if len(view.Jobs) != 0 {
		t.Fatalf("fixture unexpectedly has jobs: %+v", view.Jobs)
	}
	ciManagedClaimCounts(t, fx.s, fx.workspace, 0)

	t.Run("other default size uses its label", func(t *testing.T) {
		copy := view
		copy.Settings.DefaultSize = "linux-x64-4"
		got := ciStarterWorkflow(copy)
		if !strings.Contains(got, "runs-on: canter-4vcpu-ubuntu-2404") {
			t.Fatalf("wrong label: %q", got)
		}
	})

	cases := []struct {
		name   string
		mutate func(*CIOverview)
	}{
		{"outside profile", func(v *CIOverview) { v.Pool.SizeIDs = []string{"linux-x64-4"} }},
		{"invalid catalog size", func(v *CIOverview) { v.Settings.DefaultSize = "linux-x64-8" }},
		{"disabled", func(v *CIOverview) { v.Enabled = false }},
		{"unavailable pool", func(v *CIOverview) { v.Pool.Ready = false }},
		{"overrun enabled", func(v *CIOverview) { v.Settings.PaidOverrunEnabled = true }},
		{"no repository", func(v *CIOverview) { v.Installations[0].RepositoryCount = 0 }},
		{"only suspended", func(v *CIOverview) { v.Installations[0].Status = "suspended" }},
		{"organization only", func(v *CIOverview) { v.Installations[0].personal = false }},
		{"short free period", func(v *CIOverview) { v.Pricing.FreeSecondsPerRun = 299 }},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			copy := view
			copy.Installations = append([]CIInstallation(nil), view.Installations...)
			copy.Pool.SizeIDs = append([]string(nil), view.Pool.SizeIDs...)
			test.mutate(&copy)
			if got := ciStarterWorkflow(copy); got != "" {
				t.Fatalf("unexpected starter: %q", got)
			}
		})
	}
}
