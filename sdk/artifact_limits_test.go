package sdk

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

type boundedArtifactStore struct {
	*fakeStore
	data  []byte
	limit int64
}

func (s *boundedArtifactStore) GetBytesLimited(_ context.Context, _ string, limit int64) ([]byte, error) {
	s.limit = limit
	if int64(len(s.data)) > limit {
		return nil, fmt.Errorf("object exceeds %d bytes", limit)
	}
	return s.data, nil
}

func TestStagedArtifactRejectsInvalidSizeBeforeStorageRead(t *testing.T) {
	client := &Client{}
	for _, size := range []int64{0, -1, maxStagedArtifactBytes + 1, 1<<63 - 1} {
		if err := client.VerifyStagedArtifact(context.Background(), StagedArtifact{Size: size}); err == nil {
			t.Fatalf("accepted artifact size %d", size)
		}
	}
}

func TestStagedArtifactUsesRecordedSizeAsReadBudget(t *testing.T) {
	data := []byte("fixture artifact")
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	key, err := ControlPlaneArtifactKey(digest)
	if err != nil {
		t.Fatal(err)
	}
	store := &boundedArtifactStore{fakeStore: newFakeStore(), data: data}
	client := &Client{m1: store}
	artifact := StagedArtifact{Key: key, SHA256: digest, Size: int64(len(data))}
	if err := client.VerifyStagedArtifact(context.Background(), artifact); err != nil {
		t.Fatal(err)
	}
	if store.limit != artifact.Size {
		t.Fatalf("read budget=%d, recorded size=%d", store.limit, artifact.Size)
	}
	store.data = append(store.data, 'x')
	if err := client.VerifyStagedArtifact(context.Background(), artifact); err == nil {
		t.Fatal("accepted an object larger than the recorded artifact")
	}
}

func TestControlPlaneArtifactRejectsOversizedUploadBeforeStorageWrite(t *testing.T) {
	client := &Client{}
	if _, err := client.StageControlPlaneArtifact(context.Background(), make([]byte, maxStagedArtifactBytes+1), "fixture", ""); err == nil {
		t.Fatal("accepted oversized artifact")
	}
}

func TestReleaseArtifactRejectsOversizedEmptyAndNonRegularFiles(t *testing.T) {
	root := t.TempDir()
	for _, fixture := range []struct {
		name string
		size int64
	}{{"empty", 0}, {"oversized", maxReleaseArtifactBytes + 1}, {"valid", 3}} {
		path := filepath.Join(root, fixture.name)
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := file.Truncate(fixture.size); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		data, err := readReleaseArtifact(path)
		if fixture.name == "valid" {
			if err != nil || len(data) != 3 {
				t.Fatalf("valid file: len=%d err=%v", len(data), err)
			}
		} else if err == nil || data != nil {
			t.Fatalf("invalid file %s: len=%d err=%v", fixture.name, len(data), err)
		}
	}
	if _, err := readReleaseArtifact(root); err == nil {
		t.Fatal("accepted a directory as a release artifact")
	}
}

type digestArtifactStore struct {
	*boundedArtifactStore
	digest [sha256.Size]byte
	size   int64
	err    error
	key    string
	budget int64
}

func (s *digestArtifactStore) ObjectSHA256(_ context.Context, key string, limit int64) ([sha256.Size]byte, int64, error) {
	s.key, s.budget = key, limit
	return s.digest, s.size, s.err
}

func TestStagedArtifactStreamingVerification(t *testing.T) {
	data := []byte("artifact")
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	key, err := ControlPlaneArtifactKey(digest)
	if err != nil {
		t.Fatal(err)
	}
	size := int64(len(data))
	artifact := StagedArtifact{Key: key, SHA256: digest, Size: size}
	for _, tc := range []struct {
		name string
		sum  [sha256.Size]byte
		n    int64
		err  error
	}{
		{"verified", sum, size, nil},
		{"wrong digest", sha256.Sum256([]byte("modified")), size, nil},
		{"short", sum, size - 1, nil},
		{"long", sum, size + 1, nil},
		{"read failure", sum, size, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &digestArtifactStore{
				boundedArtifactStore: &boundedArtifactStore{fakeStore: newFakeStore(), data: data},
				digest:               tc.sum, size: tc.n, err: tc.err,
			}
			client := &Client{m1: store}
			err := client.VerifyStagedArtifact(context.Background(), artifact)
			if (err == nil) != (tc.name == "verified") {
				t.Fatalf("unexpected verification result: %v", err)
			}
			if store.key != key || store.budget != size || store.limit != 0 {
				t.Fatalf("key=%q budget=%d fallback budget=%d", store.key, store.budget, store.limit)
			}
		})
	}
}
