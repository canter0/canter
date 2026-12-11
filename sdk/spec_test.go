package sdk

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

func validSpec() Spec {
	return Spec{
		APIVersion: APIVersion,
		Kind:       "Sandbox",
		Metadata:   Metadata{Name: "test-sandbox"},
		Spec: Desired{
			Intent:  "prove a real sandbox booted",
			Compute: ComputeSpec{Class: "c1", Image: "ubuntu-24.04", Replicas: 1},
			M1:      M1Spec{Prefix: "sandboxes/test-sandbox"},
			Policy:  Policy{MaxReplicas: 1},
		},
	}
}

func TestSpecValidate(t *testing.T) {
	if err := validSpec().Validate(); err != nil {
		t.Fatalf("valid spec rejected: %v", err)
	}
}

func TestSpecPolicyRejectsReplicaEscalation(t *testing.T) {
	s := validSpec()
	s.Spec.Compute.Replicas = 2
	if err := s.Validate(); err == nil {
		t.Fatal("replica escalation was accepted")
	}
}

func TestValidateM1PrefixRejectsUnsafeSegments(t *testing.T) {
	invalid := []string{
		"", "/systems/app", "systems/app/", "systems//app", "systems/./app", "systems/../app",
		"systems/app name", "systems/app\nEnvironment=oops", `systems/app\name`, "systems/app%2fescape",
	}
	for _, prefix := range invalid {
		if err := ValidateM1Prefix(prefix); err == nil {
			t.Errorf("unsafe m1 prefix %q was accepted", prefix)
		}
	}
	for _, prefix := range []string{"systems/app", "workspaces/wrk_123/systems/api-v2", "a/b.c_d-e"} {
		if err := ValidateM1Prefix(prefix); err != nil {
			t.Errorf("safe m1 prefix %q rejected: %v", prefix, err)
		}
	}
}

func TestCompileSandboxPlanIsDeterministic(t *testing.T) {
	s := validSpec()
	s.Spec.Compute.FlavorID = "flavor-9"
	s.Spec.Compute.ImageID = "image-7"
	first, err := (&Client{}).Plan(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	second, err := (&Client{}).Plan(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatal("plan is not deterministic")
	}
	want := Plan{SchemaVersion: "v1", Summary: s.Spec.Intent, Operations: []Operation{
		{Kind: "m1.ensure", Name: s.Metadata.Name, Prefix: s.Spec.M1.Prefix},
		{Kind: "compute.ensure", Name: s.Metadata.Name, Class: s.Spec.Compute.Class, Image: s.Spec.Compute.Image, FlavorID: "flavor-9", ImageID: "image-7", Replicas: 1},
	}}
	if !reflect.DeepEqual(first, want) {
		t.Fatalf("plan=%+v want=%+v", first, want)
	}
}

func TestSpecValidateRequiresPairedAllocationPins(t *testing.T) {
	s := validSpec()
	s.Spec.Compute.FlavorID = "flavor-9"
	if err := s.Validate(); err == nil {
		t.Fatal("unpaired flavor pin was accepted")
	}
	s.Spec.Compute.ImageID = "image-7"
	if err := s.Validate(); err != nil {
		t.Fatalf("paired pins rejected: %v", err)
	}
	s.Spec.Compute.FlavorID = "bad/id"
	if err := s.Validate(); err == nil {
		t.Fatal("unsafe allocation id was accepted")
	}
	s.Spec.Compute.FlavorID = "flavor-9"
	s.Spec.Compute.ImageID = ""
	if err := s.Validate(); err == nil {
		t.Fatal("unpaired image pin was accepted")
	}
}

func TestSpecValidateRejectsUnknownBootFailurePolicy(t *testing.T) {
	s := validSpec()
	s.Spec.Policy.OnBootFailure = "wipe"
	if err := s.Validate(); err == nil {
		t.Fatal("unknown onBootFailure policy was accepted")
	}
	s.Spec.Policy.OnBootFailure = OnBootFailureDestroy
	if err := s.Validate(); err != nil {
		t.Fatalf("destroy policy rejected: %v", err)
	}
}

func TestBootScriptRequiresBootstrapSuccessBeforeProof(t *testing.T) {
	s := validSpec()
	s.Spec.Compute.Bootstrap = "false"
	script := bootScript(s, "https://m1.invalid/proof")
	if !strings.HasPrefix(script, "#!/bin/sh\nset +e\ncanter_dir=$(umask 077; mktemp -d)") || !strings.Contains(script, "set -eu\nfalse") {
		t.Fatalf("boot script does not isolate bootstrap failure: %q", script[:28])
	}
	if !strings.Contains(script, "canter_status=failed") {
		t.Fatal("boot script does not report failure")
	}
	if !strings.Contains(script, `--data-binary "@$canter_proof"`) {
		t.Fatal("boot proof upload does not retry identical bytes from a file")
	}
}

func TestSpecValidateNetworkIDPin(t *testing.T) {
	s := validSpec()
	s.Spec.Compute.NetworkID = "bad/id"
	if err := s.Validate(); err == nil {
		t.Fatal("unsafe network id was accepted")
	}
	s.Spec.Compute.NetworkID = "network-a"
	if err := s.Validate(); err != nil {
		t.Fatalf("valid network id rejected: %v", err)
	}
}

func TestClassifyProofSanitizesTerminalControlSequences(t *testing.T) {
	proof := BootProof{Sandbox: "test-sandbox", Status: "failed", ExitCode: 1, Hostname: "vm\x1b[2J", MessageBase64: "G1s/MTA0OWohb1xmYWtl"}
	err := classifyProof(proof, "test-sandbox")
	if err == nil {
		t.Fatal("failure proof was not classified")
	}
	if strings.ContainsRune(err.Error(), '\x1b') {
		t.Fatalf("terminal escape survived error rendering: %q", err.Error())
	}
}
