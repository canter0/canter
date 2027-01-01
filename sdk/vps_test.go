package sdk

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/canter0/canter/internal/provider/compute"
	"golang.org/x/crypto/ssh"
)

func validVPSRequest(t *testing.T) VPSRequest {
	t.Helper()
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	key, _ := ssh.NewPublicKey(pub)
	return VPSRequest{Name: "one-hour", VCPUs: 2, MemoryMiB: 4096, DiskGiB: 80, SSHPublicKey: string(ssh.MarshalAuthorizedKey(key)), SSHCIDR: "192.0.2.10/32", ForSeconds: 3600}
}
func TestVPSRequestRejectsUnsafeAccess(t *testing.T) {
	for _, change := range []func(*VPSRequest){func(r *VPSRequest) { r.SSHPublicKey = "-----BEGIN PRIVATE KEY-----" }, func(r *VPSRequest) { r.SSHPublicKey = `command="curl evil" ` + r.SSHPublicKey }, func(r *VPSRequest) { r.SSHCIDR = "192.0.2.1/32; touch /tmp/evil" }, func(r *VPSRequest) { r.ForSeconds = -1 }, func(r *VPSRequest) { r.SSHPublicKey += r.SSHPublicKey }} {
		r := validVPSRequest(t)
		change(&r)
		if err := r.Validate(); err == nil {
			t.Fatal("accepted unsafe request")
		}
	}
	r := validVPSRequest(t)
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	script := vpsBootstrap(r)
	if !strings.Contains(script, "PasswordAuthentication no") || !strings.Contains(script, "ufw allow from 192.0.2.10/32") || !strings.Contains(script, "ssh-keygen -lf") {
		t.Fatal("missing access protection/proof")
	}
}
func TestVPSApplyUsesPinnedAllocationAndResumes(t *testing.T) {
	spec := testSpec()
	client, _, provider, model := testClient(spec)
	plan := VPSPlan{Spec: spec, Shape: compute.Shape{ID: "approved-shape", VCPU: 2, Memory: 4096, GB: 80}, ImageID: "approved-image", Networks: []string{"approved-network"}}
	provider.assertIntentOnCreate = func(state State, input compute.ManagedServerRequest) error {
		if input.FlavorID != plan.Shape.ID || input.ImageID != plan.ImageID || input.NetworkID != plan.Networks[0] {
			t.Fatal("substituted approved allocation")
		}
		return nil
	}
	state, err := client.ApplyVPS(context.Background(), plan)
	if err != nil {
		t.Fatal(err)
	}
	if state.Phase != "ready" || len(state.NetworkPolicies) != 1 || state.NetworkPolicies[0].Port != 22 {
		t.Fatal("SSH exposure missing")
	}
	if _, err = client.ApplyVPS(context.Background(), plan); err != nil {
		t.Fatal(err)
	}
	if provider.createCalls != 1 || provider.resolveCalls != 0 || model.compileCalls != 0 {
		t.Fatal("recovery re-created/re-priced/replanned")
	}
	plan.Shape.ID = "different"
	if _, err = client.ApplyVPS(context.Background(), plan); err == nil {
		t.Fatal("accepted changed allocation")
	}
}

func TestVPSApplyConfigDrive(t *testing.T) {
	for _, tc := range []struct {
		name    string
		enabled bool
	}{{"disabled", false}, {"enabled", true}} {
		t.Run(tc.name, func(t *testing.T) {
			spec := testSpec()
			const marker = "echo vps-bootstrap-marker"
			spec.Spec.Compute.Bootstrap = marker
			client, _, provider, _ := testClient(spec)
			plan := VPSPlan{Spec: spec, Shape: compute.Shape{ID: "approved-shape", VCPU: 2, Memory: 4096, GB: 80}, ImageID: "approved-image", Networks: []string{"approved-network"}, ConfigDrive: tc.enabled}
			provider.assertIntentOnCreate = func(state State, input compute.ManagedServerRequest) error {
				if input.ConfigDrive != tc.enabled || !strings.Contains(input.UserData, "canter_upload") || !strings.Contains(input.UserData, "https://signed.invalid/") || !strings.Contains(input.UserData, marker) {
					t.Fatal("missing config drive or signed bootstrap")
				}
				return nil
			}
			state, err := client.ApplyVPS(context.Background(), plan)
			if err != nil || state.Phase != "ready" {
				t.Fatalf("first apply: phase=%s err=%v", state.Phase, err)
			}
			state, err = client.ApplyVPS(context.Background(), plan)
			if err != nil || state.Phase != "ready" || provider.createCalls != 1 {
				t.Fatalf("resumed apply: phase=%s creates=%d err=%v", state.Phase, provider.createCalls, err)
			}
		})
	}
}

func TestVPSCancelledBeforeCreateCannotReappear(t *testing.T) {
	spec := testSpec()
	client, _, provider, _ := testClient(spec)
	plan := VPSPlan{Spec: spec, Shape: compute.Shape{ID: "shape"}, ImageID: "image", Networks: []string{"network"}}
	if _, err := client.DestroyVPS(context.Background(), plan); err != nil {
		t.Fatal(err)
	}
	if _, err := client.ApplyVPS(context.Background(), plan); err == nil {
		t.Fatal("expired VM recreated")
	}
	if provider.createCalls != 0 {
		t.Fatal("late create escaped deletion fence")
	}
}

type pinnedSizeCompute struct{ *fakeCompute }

func (p pinnedSizeCompute) ResolveSizePinned(_ context.Context, cpu, mem, disk int, image string) (compute.Shape, string, []string, error) {
	return compute.Shape{ID: "small", VCPU: cpu, Memory: mem, GB: disk}, image, []string{"network"}, nil
}

func TestPlanVPSPinnedWithoutAliasResolver(t *testing.T) {
	c, _, provider, _ := testClient(testSpec())
	c.compute = pinnedSizeCompute{provider}
	req := validVPSRequest(t)
	req.ImageID = "only-image"
	plan, err := c.PlanVPS(context.Background(), "workspace", "sandbox", req)
	if err != nil || plan.ImageID != req.ImageID || plan.Spec.Spec.Compute.Image != req.ImageID || plan.Shape.Memory != req.MemoryMiB {
		t.Fatalf("pinned lookup: %v %+v", err, plan.Shape)
	}
}

type preparingCompute struct {
	*fakeCompute
	prepare      func(State) error
	preparations int
}

func (p *preparingCompute) PrepareManagedTCP(ctx context.Context, req compute.ManagedTCPExposureRequest) (compute.SecurityPolicy, error) {
	p.preparations++
	var state State
	if err := p.store.Get(ctx, p.stateKey, &state); err != nil {
		return compute.SecurityPolicy{}, err
	}
	if state.Phase != "creating" || state.CreationIntent.Resources[0].Phase != "active" || state.ExposureIntent == nil ||
		state.ExposureIntent.Phase != "preparing" || !state.ExposureIntent.MutationUnresolved || state.ExposureIntent.ServerID != req.ServerID ||
		state.ExposureIntent.Ownership != req.Ownership || req.Port != 22 || p.exposeCalls != 0 {
		return compute.SecurityPolicy{}, errors.New("preparation was not fenced")
	}
	if err := p.prepare(state); err != nil {
		return compute.SecurityPolicy{}, err
	}
	return compute.SecurityPolicy{ID: "policy-1", RuleID: "rule-1", PortID: "port-1", Port: 22}, nil
}
func TestVPSPrepareDetachedPolicyAndReuseReceipt(t *testing.T) {
	ctx := context.Background()
	for _, mode := range []string{"ok", "foreign", "guest failure", "destroyed", "ambiguous"} {
		t.Run(mode, func(t *testing.T) {
			spec := testSpec()
			c, store, provider, _ := testClient(spec)
			store.autoProof = false
			plan := recoveryTestPlan(spec)
			plan.ConfigDrive = true
			p := &preparingCompute{fakeCompute: provider}
			c.compute = p
			p.prepare = func(state State) error {
				const fingerprint = "SHA256:guest"
				proof := BootProof{Sandbox: spec.Metadata.Name, Status: "booted", MessageBase64: base64.StdEncoding.EncodeToString([]byte(fingerprint))}
				switch mode {
				case "foreign":
					proof.Sandbox = "foreign"
				case "guest failure":
					proof.Status = "failed"
					proof.ExitCode = 2
				case "destroyed":
					state.Phase = "destroyed"
					return store.PutJSON(ctx, stateKey(spec), state)
				case "ambiguous":
					return errors.New("lost provider response")
				}
				return store.PutJSON(ctx, state.ProofKeys[0], proof)
			}
			p.assertExposure = func(s State) error {
				if s.Phase != "ready" || s.CreationIntent.Phase != "ready" || s.CreationIntent.Resources[0].Phase != "ready" || s.ExposureIntent.Phase != "creating" || !s.ExposureIntent.MutationUnresolved {
					return fmt.Errorf("attachment preceded proof or claim")
				}
				return nil
			}
			got, err := c.ApplyVPS(ctx, plan)
			if p.preparations != 1 {
				t.Fatalf("preparations=%d: %v", p.preparations, err)
			}
			if mode != "ok" {
				if err == nil || p.exposeCalls != 0 || got.VerifiedVPSHostFingerprint(plan) != "" {
					t.Fatal("failed boot exposed an endpoint or a receipt")
				}
				if mode == "ambiguous" {
					if _, retryErr := c.ApplyVPS(ctx, plan); retryErr == nil || p.preparations != 1 || p.exposeCalls != 0 {
						t.Fatal("replayed unresolved policy creation")
					}
				}
				return
			}
			if err != nil || got.VerifiedVPSHostFingerprint(plan) != "SHA256:guest" || p.exposeCalls != 1 {
				t.Fatalf("verified receipt: %q, %v", got.VerifiedVPSHostFingerprint(plan), err)
			}
			var durable State
			if err := store.Get(ctx, stateKey(spec), &durable); err != nil || durable.VerifiedVPSHostFingerprint(plan) != "" {
				t.Fatal("receipt cache was persisted")
			}
			if fingerprint, err := c.VPSHostFingerprint(ctx, plan); err != nil || fingerprint != "SHA256:guest" {
				t.Fatal("durable fingerprint recovery failed")
			}
			got.Resources[0].ID = "replacement"
			if got.VerifiedVPSHostFingerprint(plan) != "" {
				t.Fatal("cached receipt crossed VM replacement")
			}
			if _, err := c.ApplyVPS(ctx, plan); err != nil || p.preparations != 1 || p.exposeCalls != 1 {
				t.Fatalf("prepared policy replayed: %v", err)
			}
		})
	}
}

func TestVPSProofReadyIsOneFencedWrite(t *testing.T) {
	spec := testSpec()
	c, store, _, _ := testClient(spec)
	ctx := context.Background()
	key := stateKey(spec)
	state := readyState(spec, "operation", "vm")
	state.Phase = "creating"
	state.Failure = "interrupted"
	state.CreationIntent.Phase = "creating"
	r := &state.CreationIntent.Resources[0]
	r.Phase = "active"
	r.AttemptID = "current"
	if err := store.PutJSON(ctx, key, state); err != nil {
		t.Fatal(err)
	}
	for _, test := range [][2]string{{"old", "current"}, {"operation", "previous"}} {
		if _, err := c.persistResourceReady(ctx, key, test[0], 0, test[1]); !isLifecycleFenceError(err) {
			t.Fatalf("accepted a stale proof: %v", err)
		}
	}
	ready, err := c.persistResourceReady(ctx, key, "operation", 0, "current")
	if err != nil || ready.Phase != "ready" || ready.CreationIntent.Phase != "ready" || ready.CreationIntent.Resources[0].Phase != "ready" || ready.Failure != "" || store.versions[key] != 2 {
		t.Fatalf("ready transition: %v, version %d, %v", ready.Phase, store.versions[key], err)
	}
	// A worker from a previous release may have written only resource readiness.
	r.Phase = "ready"
	if err := store.PutJSON(ctx, key, state); err != nil {
		t.Fatal(err)
	}
	if err := c.reconcileCreation(ctx, spec, key, &state, true); err != nil || state.Phase != "ready" {
		t.Fatalf("cannot resume old state: %v", err)
	}
}

func TestVPSPreparedPolicyIsRemovedOnBadBoot(t *testing.T) {
	spec := testSpec()
	ctx := context.Background()
	c, store, provider, _ := testClient(spec)
	plan := recoveryTestPlan(spec)
	plan.ConfigDrive = true
	p := &preparingCompute{fakeCompute: provider, prepare: func(s State) error {
		return store.PutJSON(ctx, s.ProofKeys[0], BootProof{Sandbox: spec.Metadata.Name, Status: "failed", ExitCode: 1})
	}}
	c.compute = p
	if _, err := c.ApplyVPS(ctx, plan); err == nil || p.exposeCalls != 0 {
		t.Fatal("unverified VM became accessible")
	}
	c.compute = &recoveryCompute{fakeCompute: provider, findErr: ownedPartialPolicyErr()}
	got, err := c.DestroyVPS(ctx, plan)
	if err != nil || got.Phase != "destroyed" || len(provider.deletedServers) != 1 || len(provider.deletedPolicies) != 1 || provider.deletedPolicies[0] != "policy-1" {
		t.Fatalf("failed boot cleanup: %s, %v", got.Phase, err)
	}
}

func TestVPSRegionIsolation(t *testing.T) {
	original := &compute.Client{}
	client := &Client{compute: original}
	if legacy, err := client.forVPSRegion(""); err != nil || legacy != client {
		t.Fatal("unscoped VPS did not retain the original client")
	}
	first, err := client.forVPSRegion("one")
	if err != nil {
		t.Fatal(err)
	}
	second, err := client.forVPSRegion("two")
	if err != nil || first.compute == second.compute || first.compute == original || second.compute == original || client.compute != original {
		t.Fatal("VPS clients shared a mutable region")
	}

	// No configured regional compute implementation must never fall back to
	// a default-region create, deletion or usage measurement.
	other, _, _, _ := testClient(testSpec())
	ctx := context.Background()
	request := validVPSRequest(t)
	request.ComputeRegion = "other"
	plan := VPSPlan{ComputeRegion: "other", Spec: testSpec()}
	_, planErr := other.PlanVPS(ctx, "ws", "id", request)
	_, applyErr := other.ApplyVPS(ctx, plan)
	_, destroyErr := other.DestroyVPS(ctx, plan)
	_, billErr := other.VPSBillingResources(ctx, plan)
	for _, err := range []error{planErr, applyErr, destroyErr, billErr} {
		if err == nil || !strings.Contains(err.Error(), "regional VPS") {
			t.Fatalf("expected a regional compute error, got %v", err)
		}
	}
}
