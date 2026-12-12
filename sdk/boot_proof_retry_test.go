package sdk

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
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
	if !errors.Is(err, ErrBootProofExpired) || !IsBootProofMissing(err) {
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
