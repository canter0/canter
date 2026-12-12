package sdk

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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
	if state.BootEvidence != BootEvidenceSelfReported {
		t.Fatalf("boot evidence=%q", state.BootEvidence)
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

func testSSHHostKeySigner(t *testing.T) ssh.Signer {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

func testSSHHostKeyBounds() sshHostKeyProbeBounds {
	return sshHostKeyProbeBounds{total: 3 * time.Second, attempt: time.Second, initialBackoff: time.Millisecond, maxBackoff: 5 * time.Millisecond, consistent: 2}
}

// serveSSHHostKeySequence accepts real SSH handshakes one at a time. Each
// connection presents the next signer in the sequence and always rejects the
// client's ephemeral public key, matching the control-plane probe's expected
// unauthenticated path.
func serveSSHHostKeySequence(t *testing.T, signers ...ssh.Signer) (string, int, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	if len(signers) == 0 {
		t.Fatal("at least one host signer is required")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	connections := &atomic.Int32{}
	authAttempts := &atomic.Int32{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			func() {
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
				connection := int(connections.Add(1))
				config := &ssh.ServerConfig{PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) {
					authAttempts.Add(1)
					return nil, ssh.ErrNoAuth
				}}
				config.AddHostKey(signers[(connection-1)%len(signers)])
				server, _, _, err := ssh.NewServerConn(conn, config)
				if err == nil {
					_ = server.Close()
				}
			}()
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		<-done
	})
	host, portText, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	return host, port, connections, authAttempts
}

func TestProbeSSHHostKeyPortCapturesKeyBeforeAuthFailure(t *testing.T) {
	hostSigner := testSSHHostKeySigner(t)
	host, port, connections, authAttempts := serveSSHHostKeySequence(t, hostSigner)
	fingerprint, err := probeSSHHostKeyPortWithBounds(context.Background(), host, port, testSSHHostKeyBounds())
	if err != nil {
		t.Fatal(err)
	}
	if fingerprint != ssh.FingerprintSHA256(hostSigner.PublicKey()) {
		t.Fatalf("fingerprint %q, want %q", fingerprint, ssh.FingerprintSHA256(hostSigner.PublicKey()))
	}
	if connections.Load() != 2 || authAttempts.Load() != 2 {
		t.Fatalf("connections=%d authAttempts=%d; want two independent auth-rejected probes", connections.Load(), authAttempts.Load())
	}
}

func TestProbeSSHHostKeyRejectsRotatingHostKeys(t *testing.T) {
	first := testSSHHostKeySigner(t)
	second := testSSHHostKeySigner(t)
	host, port, connections, _ := serveSSHHostKeySequence(t, first, second)
	_, err := probeSSHHostKeyPortWithBounds(context.Background(), host, port, testSSHHostKeyBounds())
	if !errors.Is(err, errSSHHostKeyChanged) {
		t.Fatalf("err=%v, want changing-key ambiguity", err)
	}
	if connections.Load() != 2 {
		t.Fatalf("connections=%d, want key comparison on the second probe", connections.Load())
	}
}

func TestProbeSSHHostKeyRejectsNonEd25519Host(t *testing.T) {
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	host, port, _, _ := serveSSHHostKeySequence(t, hostSigner)
	_, err = probeSSHHostKeyPortWithBounds(context.Background(), host, port, testSSHHostKeyBounds())
	if !errors.Is(err, errSSHHostKeyUnsupported) {
		t.Fatalf("err=%v, want Ed25519-only rejection", err)
	}
}

func TestProbeSSHHostKeyCancellationIsPrompt(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	_, err := probeSSHHostKeyPortWithBounds(ctx, "127.0.0.1", 22, testSSHHostKeyBounds())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v, want context cancellation", err)
	}
	if time.Since(start) > 200*time.Millisecond {
		t.Fatalf("pre-cancelled probe was not prompt: %v", time.Since(start))
	}
}

func TestProbeSSHHostKeyHandshakeDeadlineIsBounded(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			// Hold without writing an SSH banner. The client-side connection
			// deadline, not the peer, must end every attempt.
			_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
			defer conn.Close()
		}
	}()
	defer func() {
		_ = listener.Close()
		<-done
	}()
	host, portText, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	bounds := testSSHHostKeyBounds()
	bounds.total = 180 * time.Millisecond
	bounds.attempt = 40 * time.Millisecond
	start := time.Now()
	_, err = probeSSHHostKeyPortWithBounds(context.Background(), host, port, bounds)
	if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, errSSHHostKeyUnavailable) {
		t.Fatalf("err=%v, want bounded probe deadline", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("silent SSH peer held probe for %v", elapsed)
	}
}

func TestVPSHostFingerprintUsesDirectProbeInsteadOfProof(t *testing.T) {
	spec := testSpec()
	client, store, _, _ := testClient(spec)
	plan := VPSPlan{Spec: spec, Shape: compute.Shape{ID: "shape-1", VCPU: 2, Memory: 4096, GB: 80}, ImageID: "image-1"}
	state := readyState(spec, "op-direct", "server-1")
	state.BootEvidence = BootEvidenceSelfReported
	if err := store.PutJSON(context.Background(), stateKey(spec), state); err != nil {
		t.Fatal(err)
	}
	forged := base64.StdEncoding.EncodeToString([]byte("SHA256:attackerControlled"))
	if err := store.PutJSON(context.Background(), state.ProofKeys[0], BootProof{Sandbox: spec.Metadata.Name, Status: "booted", ExitCode: 0, Hostname: "attacker-controlled", MessageBase64: forged}); err != nil {
		t.Fatal(err)
	}
	hostSigner := testSSHHostKeySigner(t)
	want := ssh.FingerprintSHA256(hostSigner.PublicKey())
	probed := ""
	client.sshHostKeyProbe = func(_ context.Context, address string) (string, error) {
		probed = address
		return want, nil
	}
	got, err := client.VPSHostFingerprint(context.Background(), plan)
	if err != nil {
		t.Fatal(err)
	}
	if got != want || got == "SHA256:attackerControlled" || probed != state.Resources[0].Address {
		t.Fatalf("fingerprint=%q probed=%q want=%q address=%q", got, probed, want, state.Resources[0].Address)
	}
	// An overwrite of the guest-controlled object after the legitimate boot
	// signal cannot alter either the independently probed fingerprint or the
	// persisted self-reported evidence class.
	if err := store.PutJSON(context.Background(), state.ProofKeys[0], BootProof{Sandbox: spec.Metadata.Name, Status: "booted", ExitCode: 0, Hostname: "overwritten", MessageBase64: base64.StdEncoding.EncodeToString([]byte("SHA256:overwritten"))}); err != nil {
		t.Fatal(err)
	}
	again, err := client.VPSHostFingerprint(context.Background(), plan)
	if err != nil || again != want {
		t.Fatalf("overwritten proof altered direct fingerprint: %q err=%v", again, err)
	}
	var stored State
	if err := store.Get(context.Background(), stateKey(spec), &stored); err != nil {
		t.Fatal(err)
	}
	if stored.BootEvidence != BootEvidenceSelfReported {
		t.Fatalf("boot evidence=%q", stored.BootEvidence)
	}
}

func TestVPSHostFingerprintDoesNotProbeProofOnlyState(t *testing.T) {
	spec := testSpec()
	client, store, _, _ := testClient(spec)
	plan := VPSPlan{Spec: spec, Shape: compute.Shape{ID: "shape-1"}, ImageID: "image-1"}
	state := State{Sandbox: spec.Metadata.Name, Phase: "ready", ProofKeys: []string{"proof"}, Resources: []Resource{{ID: "server-1", Name: "canter-demo-1", Status: "ACTIVE", Address: "192.0.2.10"}}}
	if err := store.PutJSON(context.Background(), stateKey(spec), state); err != nil {
		t.Fatal(err)
	}
	called := false
	client.sshHostKeyProbe = func(context.Context, string) (string, error) {
		called = true
		return "SHA256:unexpected", nil
	}
	if _, err := client.VPSHostFingerprint(context.Background(), plan); err == nil {
		t.Fatal("proof-only state was accepted as server-generation evidence")
	}
	if called {
		t.Fatal("probe ran without an approved ready server generation")
	}
}
