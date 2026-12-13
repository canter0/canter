package sdk

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeCASUnitFile(t *testing.T, root, name, content string, mode os.FileMode) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func sha256HexForTest(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func TestBuildArtifactManifestDeterministicAndSorted(t *testing.T) {
	root := t.TempDir()
	writeCASUnitFile(t, root, "z.txt", "z", 0o640)
	writeCASUnitFile(t, root, "a/run", "#!/bin/sh\n", 0o750)
	writeCASUnitFile(t, root, "a/data/blob", "same", 0o600)

	manifest1, canonical1, digest1, byDigest1, err := BuildArtifactManifest(root)
	if err != nil {
		t.Fatal(err)
	}
	manifest2, canonical2, digest2, byDigest2, err := BuildArtifactManifest(root)
	if err != nil {
		t.Fatal(err)
	}
	if string(canonical1) != string(canonical2) || digest1 != digest2 || !reflect.DeepEqual(manifest1, manifest2) {
		t.Fatalf("manifest is not deterministic")
	}
	if len(byDigest1) != len(byDigest2) || len(byDigest1) != 3 {
		t.Fatalf("unexpected digest map: %#v", byDigest1)
	}
	got := []string{manifest1.Files[0].Path, manifest1.Files[1].Path, manifest1.Files[2].Path}
	want := []string{"a/data/blob", "a/run", "z.txt"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("sorted paths = %v, want %v", got, want)
		}
	}
	if manifest1.Files[1].Mode != 0o750 || manifest1.Files[1].SHA256 != sha256HexForTest("#!/bin/sh\n") {
		t.Fatalf("unexpected executable entry: %+v", manifest1.Files[1])
	}
}

func validArtifactManifestForTest() ArtifactManifest {
	return ArtifactManifest{SchemaVersion: "v1", Format: ArtifactFormatCASFilesV1, Files: []ArtifactFileEntry{{Path: "app", Mode: 0o750, Size: 1, SHA256: strings.Repeat("a", 64)}}}
}

func TestArtifactManifestValidation(t *testing.T) {
	validSHA := strings.Repeat("a", 64)
	tests := []struct {
		name   string
		mutate func(*ArtifactManifest)
	}{
		{"absolute path", func(m *ArtifactManifest) { m.Files[0].Path = "/app" }},
		{"traversal", func(m *ArtifactManifest) { m.Files[0].Path = "../app" }},
		{"embedded traversal", func(m *ArtifactManifest) { m.Files[0].Path = "x/../app" }},
		{"nul", func(m *ArtifactManifest) { m.Files[0].Path = "a\x00b" }},
		{"backslash", func(m *ArtifactManifest) { m.Files[0].Path = `a\\app` }},
		{"long path", func(m *ArtifactManifest) { m.Files[0].Path = strings.Repeat("a", 513) }},
		{"duplicate", func(m *ArtifactManifest) { m.Files = append(m.Files, m.Files[0]) }},
		{"unsorted", func(m *ArtifactManifest) {
			m.Files = []ArtifactFileEntry{{Path: "z", Mode: 0o640, Size: 1, SHA256: validSHA}, {Path: "a", Mode: 0o640, Size: 1, SHA256: validSHA}}
		}},
		{"uppercase digest", func(m *ArtifactManifest) { m.Files[0].SHA256 = strings.ToUpper(validSHA) }},
		{"short digest", func(m *ArtifactManifest) { m.Files[0].SHA256 = "abc" }},
		{"mode outside bits", func(m *ArtifactManifest) { m.Files[0].Mode = 0o1000 }},
		{"negative size", func(m *ArtifactManifest) { m.Files[0].Size = -1 }},
		{"file parent conflict", func(m *ArtifactManifest) {
			m.Files = []ArtifactFileEntry{{Path: "a", Mode: 0o640, Size: 1, SHA256: validSHA}, {Path: "a/b", Mode: 0o640, Size: 1, SHA256: validSHA}}
		}},
		{"too many entries", func(m *ArtifactManifest) {
			m.Files = make([]ArtifactFileEntry, 4097)
			for i := range m.Files {
				m.Files[i] = ArtifactFileEntry{Path: fmt.Sprintf("file-%04d", i), Mode: 0o640, Size: 0, SHA256: validSHA}
			}
		}},
		{"total too large", func(m *ArtifactManifest) { m.Files[0].Size = 512<<20 + 1 }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			manifest := validArtifactManifestForTest()
			test.mutate(&manifest)
			if err := manifest.Validate(); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
	if err := validArtifactManifestForTest().Validate(); err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}
}

func TestStageArtifactDirectoryDeltaUpload(t *testing.T) {
	root := t.TempDir()
	writeCASUnitFile(t, root, "app", "binary-v1", 0o750)
	writeCASUnitFile(t, root, "assets/a.txt", "asset-a", 0o640)
	writeCASUnitFile(t, root, "assets/b.txt", "asset-b", 0o640)
	store := newFakeStore()
	client := &Client{m1: store}

	first, err := client.StageArtifactDirectory(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if first.FileCount != 3 || first.UploadedBlobs != 3 || first.ReusedBlobs != 0 || first.UploadedBytes != int64(len("binary-v1")+len("asset-a")+len("asset-b")) {
		t.Fatalf("unexpected first staged metrics: %+v", first)
	}
	firstManifestKey, err := ControlPlaneManifestKey(first.ManifestSHA256)
	if err != nil {
		t.Fatal(err)
	}
	if !store.Exists(context.Background(), firstManifestKey) {
		t.Fatal("manifest object was not staged")
	}

	writeCASUnitFile(t, root, "app", "binary-v2", 0o750)
	second, err := client.StageArtifactDirectory(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if second.FileCount != 3 || second.UploadedBlobs != 1 || second.ReusedBlobs != 2 {
		t.Fatalf("unexpected delta staged metrics: %+v", second)
	}
	if second.UploadedBytes != int64(len("binary-v2")) {
		t.Fatalf("uploaded bytes = %d, want %d", second.UploadedBytes, len("binary-v2"))
	}
	changedKey, err := ControlPlaneBlobKey(sha256HexForTest("binary-v2"))
	if err != nil {
		t.Fatal(err)
	}
	if !store.Exists(context.Background(), changedKey) {
		t.Fatal("changed blob was not staged")
	}
}

func TestNodeManifestAndBlobVerifyContentDigests(t *testing.T) {
	client, _, system, _, _ := stagedReleaseFixture(t)
	root := t.TempDir()
	writeCASUnitFile(t, root, "app", "cas-app", 0o750)
	staged, err := client.StageArtifactDirectory(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	manifestBytes, err := client.NodeManifest(context.Background(), system, staged.ManifestSHA256)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(manifestBytes)
	if hex.EncodeToString(sum[:]) != staged.ManifestSHA256 {
		t.Fatal("returned manifest does not match its digest")
	}
	blobDigest := sha256HexForTest("cas-app")
	blob, err := client.NodeBlob(context.Background(), system, blobDigest)
	if err != nil || string(blob) != "cas-app" {
		t.Fatalf("blob=%q err=%v", blob, err)
	}
	if _, err := client.NodeBlob(context.Background(), system, strings.Repeat("0", 64)); err == nil {
		t.Fatal("missing blob was served")
	}
}
