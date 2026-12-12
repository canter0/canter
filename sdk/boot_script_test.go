package sdk

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
)

func TestSandboxReceiptSurvivesResolverChange(t *testing.T) {
	dir := t.TempDir()
	// Model DNS working until bootstrap switches to the sandbox resolver.
	for name, body := range map[string]string{
		"timeout": `shift; exec "$@"`,
		"getent":  `test ! -e switched && echo '192.0.2.4 STREAM receipts.test'`,
		"curl": `test -e switched || exit 1
case "$*" in
  *"--resolve receipts.test:443:192.0.2.4 --url https://receipts.test/object?url=signed") cmp first "$canter_proof" ;;
  *) cp "$canter_proof" first; exit 6 ;;
esac`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	spec := testSpec()
	spec.Spec.Intent = "Canter sandbox for test"
	spec.Spec.Compute.Bootstrap = "touch switched; echo ready"
	cmd := exec.Command("/bin/sh", "-c", bootScript(spec, "https://receipts.test/object?url=signed"))
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "canter_proof=")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
}

// TestBootScriptUploadsIdenticalProofAcrossRetries executes the rendered guest
// script with the real /bin/sh and curl: a transient 503 must retry the exact
// same bytes, and the guest's own exit code must survive the upload path.
func TestBootScriptUploadsIdenticalProofAcrossRetries(t *testing.T) {
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("curl is required for the rendered boot script")
	}
	var mu sync.Mutex
	var bodies [][]byte
	var attempts int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read proof body: %v", err)
			return
		}
		mu.Lock()
		bodies = append(bodies, body)
		attempts++
		current := attempts
		mu.Unlock()
		if current == 1 {
			http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	for _, tc := range []struct {
		name       string
		bootstrap  string
		wantStatus string
		wantCode   int
		wantExit   int
	}{
		{"success", "echo guest-ok", "booted", 0, 0},
		{"failure", "echo guest-failed; exit 7", "failed", 7, 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mu.Lock()
			bodies = nil
			attempts = 0
			mu.Unlock()
			spec := testSpec()
			spec.Spec.Compute.Bootstrap = tc.bootstrap
			scriptPath := filepath.Join(t.TempDir(), "boot.sh")
			if err := os.WriteFile(scriptPath, []byte(bootScript(spec, server.URL+"/proof")), 0o700); err != nil {
				t.Fatal(err)
			}
			output, err := exec.Command("/bin/sh", scriptPath).CombinedOutput()
			if tc.wantExit == 0 {
				if err != nil {
					t.Fatalf("boot script failed: %v\n%s", err, output)
				}
			} else {
				var exitErr *exec.ExitError
				if !errors.As(err, &exitErr) || exitErr.ExitCode() != tc.wantExit {
					t.Fatalf("exit=%v want %d\n%s", err, tc.wantExit, output)
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if len(bodies) != 2 || !bytes.Equal(bodies[0], bodies[1]) {
				t.Fatalf("retry uploaded different bytes: bodies=%d", len(bodies))
			}
			var proof BootProof
			if err := json.Unmarshal(bodies[0], &proof); err != nil {
				t.Fatalf("proof body is not valid JSON: %v", err)
			}
			if proof.Sandbox != spec.Metadata.Name || proof.Status != tc.wantStatus || proof.ExitCode != tc.wantCode {
				t.Fatalf("proof=%+v", proof)
			}
			if proof.MessageBase64 == "" {
				t.Fatal("proof lost the guest log tail")
			}
		})
	}
}
