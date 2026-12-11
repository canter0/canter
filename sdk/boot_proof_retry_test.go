package sdk

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode"
)

type receiptSequence struct {
	reads    int
	failures int
	proof    BootProof
}

func (s *receiptSequence) GetOptional(_ context.Context, _ string, out any) (bool, error) {
	s.reads++
	if s.reads <= s.failures {
		return false, errors.New("temporary receipt read failure")
	}
	*out.(*BootProof) = s.proof
	return true, nil
}

func (s *receiptSequence) GetOptionalBytesLimited(_ context.Context, _ string, limit int64) ([]byte, bool, error) {
	s.reads++
	if s.reads <= s.failures {
		return nil, false, errors.New("temporary receipt read failure")
	}
	data, err := json.Marshal(s.proof)
	if err != nil {
		return nil, false, err
	}
	if int64(len(data)) > limit {
		return nil, true, fmt.Errorf("object exceeds %d bytes", limit)
	}
	return data, true, nil
}
func TestBootProofRecoversAfterReadFailures(t *testing.T) {
	s := &receiptSequence{failures: 2, proof: BootProof{Sandbox: "demo", Status: "booted", ExitCode: 0}}
	if err := waitForProofInterval(context.Background(), s, "receipt", "demo", nil, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if s.reads != 3 {
		t.Fatalf("reads=%d", s.reads)
	}
}
func TestBootProofReadRetriesAreBounded(t *testing.T) {
	s := &receiptSequence{failures: 10}
	err := waitForProofInterval(context.Background(), s, "receipt", "demo", nil, time.Millisecond)
	if err == nil || s.reads != 3 {
		t.Fatalf("reads=%d error=%v", s.reads, err)
	}
}
func TestBootProofDoesNotRetryExplicitGuestFailure(t *testing.T) {
	s := &receiptSequence{proof: BootProof{Sandbox: "demo", Status: "failed", ExitCode: 1}}
	err := waitForProofInterval(context.Background(), s, "receipt", "demo", nil, time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "bootstrap failed") || s.reads != 1 {
		t.Fatalf("reads=%d error=%v", s.reads, err)
	}
	var failure *bootstrapFailure
	if !errors.As(err, &failure) {
		t.Fatalf("explicit guest failure must be terminal: %v", err)
	}
}

// cancelAfterReadStore cancels the caller's context inside the read and then
// returns a perfectly valid proof. The waiter must still report the
// cancellation: a result read after the caller's deadline can never be
// committed as boot success.
type cancelAfterReadStore struct {
	cancel context.CancelFunc
}

func (s cancelAfterReadStore) GetOptional(_ context.Context, _ string, out any) (bool, error) {
	s.cancel()
	*out.(*BootProof) = BootProof{Sandbox: "demo", Status: "booted", ExitCode: 0}
	return true, nil
}

func (s cancelAfterReadStore) GetOptionalBytesLimited(context.Context, string, int64) ([]byte, bool, error) {
	s.cancel()
	data, err := json.Marshal(BootProof{Sandbox: "demo", Status: "booted", ExitCode: 0})
	return data, true, err
}

func TestBootProofCancelledReadNeverCommitsResult(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := waitForProofInterval(ctx, cancelAfterReadStore{cancel: cancel}, "receipt", "demo", nil, time.Millisecond)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("a proof read after cancellation was committed: %v", err)
	}
}

func TestBootProofRetryHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s := &receiptSequence{failures: 10}
	if err := waitForProofInterval(ctx, s, "receipt", "demo", nil, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("error=%v", err)
	}
}
func TestBootProofRejectsForeignSandbox(t *testing.T) {
	s := &receiptSequence{proof: BootProof{Sandbox: "other", Status: "booted", ExitCode: 0}}
	err := waitForProofInterval(context.Background(), s, "receipt", "demo", nil, time.Millisecond)
	if err == nil || s.reads != 1 {
		t.Fatalf("reads=%d error=%v", s.reads, err)
	}
	var failure *bootstrapFailure
	if errors.As(err, &failure) {
		t.Fatalf("foreign proof was treated as a guest failure: %v", err)
	}
	if strings.Contains(err.Error(), "other") {
		t.Fatalf("error echoed untrusted proof content: %v", err)
	}
}
func TestBootProofRejectsContradictoryStatusPair(t *testing.T) {
	s := &receiptSequence{proof: BootProof{Sandbox: "demo", Status: "failed", ExitCode: 0}}
	err := waitForProofInterval(context.Background(), s, "receipt", "demo", nil, time.Millisecond)
	if err == nil || s.reads != 1 {
		t.Fatalf("reads=%d error=%v", s.reads, err)
	}
	var failure *bootstrapFailure
	if errors.As(err, &failure) {
		t.Fatalf("contradictory proof was treated as a guest failure: %v", err)
	}
}
func TestBootProofRejectsMissingOrNullExitCode(t *testing.T) {
	for _, body := range []string{
		`{"sandbox":"demo","status":"failed","hostname":"vm"}`,
		`{"sandbox":"demo","status":"failed","exitCode":null,"hostname":"vm"}`,
	} {
		store := newFakeStore()
		if err := store.Put(context.Background(), "receipt", []byte(body), "application/json"); err != nil {
			t.Fatal(err)
		}
		err := waitForProofInterval(context.Background(), store, "receipt", "demo", nil, time.Millisecond)
		if err == nil || !strings.Contains(err.Error(), "read compute boot proof") {
			t.Fatalf("body=%s error=%v", body, err)
		}
		var failure *bootstrapFailure
		if errors.As(err, &failure) {
			t.Fatalf("missing exit code was treated as a guest failure: %v", err)
		}
	}
}
func TestBootProofMissingAfterExpiryIsTerminal(t *testing.T) {
	store := newFakeStore()
	expired := time.Now().Add(-time.Minute)
	err := waitForProofInterval(context.Background(), store, "receipt", "demo", &expired, time.Millisecond)
	if !errors.Is(err, errBootProofExpired) {
		t.Fatalf("error=%v", err)
	}
}
func TestBootProofWrittenBeforeExpiryIsAcceptedAfterIt(t *testing.T) {
	store := newFakeStore()
	if err := store.PutJSON(context.Background(), "receipt", BootProof{Sandbox: "demo", Status: "booted", ExitCode: 0}); err != nil {
		t.Fatal(err)
	}
	expired := time.Now().Add(-time.Minute)
	if err := waitForProofInterval(context.Background(), store, "receipt", "demo", &expired, time.Millisecond); err != nil {
		t.Fatalf("proof persisted before expiry must still be accepted: %v", err)
	}
}

func TestBootProofFailureErrorCannotInjectTerminalControls(t *testing.T) {
	// Exact message shape measured in terminal-error.raw: alternate-screen and
	// clear-screen CSI sequences followed by attacker-controlled text and a
	// newline. The rendered error may show ASCII escapes, but never raw control bytes.
	message := "\x1b[?1049h\x1b[2J fake trusted output\n"
	proof := BootProof{
		Sandbox:       "demo",
		Status:        "failed",
		ExitCode:      1,
		Hostname:      "vm\x1b[31m",
		MessageBase64: base64.StdEncoding.EncodeToString([]byte(message)),
	}
	err := classifyProof(proof, "demo")
	if err == nil {
		t.Fatal("failure proof was not classified")
	}
	rendered := err.Error()
	if strings.Contains(rendered, "\x1b[?1049h") || strings.Contains(rendered, "\x1b[2J") {
		t.Fatalf("raw terminal escape reached error: %q", rendered)
	}
	for _, r := range rendered {
		if unicode.IsControl(r) {
			t.Fatalf("control rune %U reached error %q", r, rendered)
		}
	}
	if !strings.Contains(rendered, "fake trusted output") {
		t.Fatalf("legitimate failure text was lost: %q", rendered)
	}
}

func TestBootProofFailurePreservesLegitimateOneLineText(t *testing.T) {
	proof := BootProof{
		Sandbox:       "demo",
		Status:        "failed",
		ExitCode:      7,
		Hostname:      "vm1",
		MessageBase64: base64.StdEncoding.EncodeToString([]byte("database migration failed")),
	}
	err := classifyProof(proof, "demo")
	if err == nil {
		t.Fatal("failure proof was not classified")
	}
	want := "compute bootstrap failed on vm1 with exit code 7: database migration failed"
	if err.Error() != want {
		t.Fatalf("error=%q want %q", err.Error(), want)
	}
}

func TestBootProofFailureDisplayIsCappedAndInvalidUTF8IsReplaced(t *testing.T) {
	long := strings.Repeat("a", 1000) + "\xff"
	proof := BootProof{
		Sandbox:       "demo",
		Status:        "failed",
		ExitCode:      1,
		Hostname:      "h",
		MessageBase64: base64.StdEncoding.EncodeToString([]byte(long)),
	}
	err := classifyProof(proof, "demo")
	if err == nil {
		t.Fatal("failure proof was not classified")
	}
	rendered := err.Error()
	message, found := strings.CutPrefix(rendered, "compute bootstrap failed on h with exit code 1: ")
	if !found || len(message) != 512 || strings.Count(message, "a") != 509 || !strings.HasSuffix(message, "...") {
		t.Fatalf("display text was not capped at a rune boundary: len=%d count=%d %q", len(message), strings.Count(message, "a"), rendered)
	}
	if strings.ContainsRune(rendered, '\uFFFD') {
		t.Fatal("invalid byte beyond the display cap should not be rendered")
	}
	if got := sanitizeProofText("\xff", 32); got != "\uFFFD" {
		t.Fatalf("invalid UTF-8 replacement=%q", got)
	}
}

func TestBootProofReadUsesDedicated64KiBLimit(t *testing.T) {
	store := newFakeStore()
	oversized := make([]byte, maxBootProofBytes+1)
	copy(oversized, []byte(`{"sandbox":"demo","status":"booted","exitCode":0,"hostname":"h","messageBase64":"`))
	if err := store.Put(context.Background(), "receipt", oversized, "application/json"); err != nil {
		t.Fatal(err)
	}
	err := waitForProofInterval(context.Background(), store, "receipt", "demo", nil, time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("oversized proof was accepted or wrong error: %v", err)
	}
	if maxBootProofBytes != 64<<10 {
		t.Fatalf("proof cap=%d", maxBootProofBytes)
	}
}
