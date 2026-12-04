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
