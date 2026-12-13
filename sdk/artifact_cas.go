package sdk

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"golang.org/x/sync/errgroup"
)

const (
	ArtifactFormatCASFilesV1     = "cas-files-v1"
	artifactCASMaxEntries        = 4096
	artifactCASMaxPathBytes      = 512
	artifactCASMaxTotalBytes     = 512 << 20
	artifactCASUploadConcurrency = 8
)

// ArtifactFileEntry is one regular file in a content-addressed release.
type ArtifactFileEntry struct {
	Path   string `json:"path"`
	Mode   uint32 `json:"mode"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// ArtifactManifest is the immutable file-level release manifest stored in m1.
type ArtifactManifest struct {
	SchemaVersion string              `json:"schemaVersion"`
	Format        string              `json:"format"`
	Files         []ArtifactFileEntry `json:"files"`
}

func (m ArtifactManifest) Validate() error {
	if m.SchemaVersion != "v1" || m.Format != ArtifactFormatCASFilesV1 {
		return fmt.Errorf("invalid artifact manifest schema or format")
	}
	if len(m.Files) > artifactCASMaxEntries {
		return fmt.Errorf("artifact manifest contains more than %d files", artifactCASMaxEntries)
	}
	seen := make(map[string]struct{}, len(m.Files))
	var total int64
	previous := ""
	for index, file := range m.Files {
		if err := validateArtifactFilePath(file.Path); err != nil {
			return err
		}
		if file.Mode&^uint32(0o777) != 0 {
			return fmt.Errorf("artifact file %q has mode bits outside 0777", file.Path)
		}
		if file.Size < 0 {
			return fmt.Errorf("artifact file %q has a negative size", file.Path)
		}
		if len(file.SHA256) != sha256.Size*2 || file.SHA256 != strings.ToLower(file.SHA256) {
			return fmt.Errorf("artifact file %q has an invalid SHA-256 digest", file.Path)
		}
		if _, err := hex.DecodeString(file.SHA256); err != nil {
			return fmt.Errorf("artifact file %q has an invalid SHA-256 digest", file.Path)
		}
		if _, duplicate := seen[file.Path]; duplicate {
			return fmt.Errorf("artifact manifest contains duplicate path %q", file.Path)
		}
		seen[file.Path] = struct{}{}
		for ancestor := path.Dir(file.Path); ancestor != "." && ancestor != "/"; ancestor = path.Dir(ancestor) {
			if _, conflict := seen[ancestor]; conflict {
				return fmt.Errorf("artifact path %q descends from regular file %q", file.Path, ancestor)
			}
		}
		if index > 0 && previous >= file.Path {
			return fmt.Errorf("artifact manifest files must be sorted by path")
		}
		previous = file.Path
		if file.Size > artifactCASMaxTotalBytes-total {
			return fmt.Errorf("artifact manifest exceeds %d bytes", artifactCASMaxTotalBytes)
		}
		total += file.Size
	}
	return nil
}

func validateArtifactFilePath(name string) error {
	if name == "" || len(name) > artifactCASMaxPathBytes || strings.ContainsRune(name, 0) || strings.Contains(name, "\\") {
		return fmt.Errorf("unsafe artifact path %q", name)
	}
	clean := path.Clean(name)
	if clean != name || clean == "." || clean == ".." || path.IsAbs(name) || strings.HasPrefix(clean, "../") {
		return fmt.Errorf("unsafe artifact path %q", name)
	}
	return nil
}

func canonicalArtifactManifestBytes(manifest ArtifactManifest) ([]byte, error) {
	if err := manifest.Validate(); err != nil {
		return nil, err
	}
	return json.Marshal(manifest)
}

// BuildArtifactManifest walks rootDir and hashes every regular file. Paths in
// the returned manifest always use forward slashes, independent of host OS.
func BuildArtifactManifest(rootDir string) (ArtifactManifest, []byte, string, map[string]string, error) {
	info, err := os.Stat(rootDir)
	if err != nil {
		return ArtifactManifest{}, nil, "", nil, err
	}
	if !info.IsDir() {
		return ArtifactManifest{}, nil, "", nil, fmt.Errorf("artifact root is not a directory")
	}
	files := make([]ArtifactFileEntry, 0)
	byDigest := make(map[string]string)
	err = filepath.WalkDir(rootDir, func(current string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if current == rootDir {
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		entryInfo, err := entry.Info()
		if err != nil {
			return err
		}
		if !entryInfo.Mode().IsRegular() {
			return fmt.Errorf("artifact path %q is not a regular file", current)
		}
		if entryInfo.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
			return fmt.Errorf("artifact path %q has mode bits outside 0777", current)
		}
		relative, err := filepath.Rel(rootDir, current)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		file, err := os.Open(current)
		if err != nil {
			return err
		}
		h := sha256.New()
		size, copyErr := io.Copy(h, file)
		closeErr := file.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if size != entryInfo.Size() {
			return fmt.Errorf("artifact file %q changed while hashing", relative)
		}
		digest := hex.EncodeToString(h.Sum(nil))
		files = append(files, ArtifactFileEntry{Path: relative, Mode: uint32(entryInfo.Mode().Perm()), Size: size, SHA256: digest})
		if _, exists := byDigest[digest]; !exists {
			byDigest[digest] = current
		}
		return nil
	})
	if err != nil {
		return ArtifactManifest{}, nil, "", nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	manifest := ArtifactManifest{SchemaVersion: "v1", Format: ArtifactFormatCASFilesV1, Files: files}
	canonical, err := canonicalArtifactManifestBytes(manifest)
	if err != nil {
		return ArtifactManifest{}, nil, "", nil, err
	}
	sum := sha256.Sum256(canonical)
	return manifest, canonical, hex.EncodeToString(sum[:]), byDigest, nil
}

func validSHA256Digest(digest string) bool {
	if len(digest) != sha256.Size*2 || digest != strings.ToLower(digest) {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

// ControlPlaneBlobKey returns the canonical object key for a file blob digest.
func ControlPlaneBlobKey(digest string) (string, error) {
	if !validSHA256Digest(digest) {
		return "", fmt.Errorf("blob requires a lowercase SHA-256 digest")
	}
	return "control-plane/blobs/sha256/" + digest, nil
}

// ControlPlaneManifestKey returns the canonical object key for a CAS manifest.
func ControlPlaneManifestKey(digest string) (string, error) {
	if !validSHA256Digest(digest) {
		return "", fmt.Errorf("manifest requires a lowercase SHA-256 digest")
	}
	return "control-plane/manifests/sha256/" + digest + ".json", nil
}

type StagedCASArtifact struct {
	ManifestSHA256 string `json:"manifestSha256"`
	TotalBytes     int64  `json:"totalBytes"`
	UploadedBytes  int64  `json:"uploadedBytes"`
	UploadedBlobs  int    `json:"uploadedBlobs"`
	ReusedBlobs    int    `json:"reusedBlobs"`
	FileCount      int    `json:"fileCount"`
}

// StageArtifactDirectory stores dir as immutable content-addressed blobs and
// writes one canonical manifest. Existing blobs are reused by digest.
func (c *Client) StageArtifactDirectory(ctx context.Context, dir string) (StagedCASArtifact, error) {
	manifest, canonical, digest, byDigest, err := BuildArtifactManifest(dir)
	if err != nil {
		return StagedCASArtifact{}, err
	}
	seen := make(map[string]struct{}, len(byDigest))
	for _, file := range manifest.Files {
		seen[file.SHA256] = struct{}{}
	}
	digests := make([]string, 0, len(seen))
	for blobDigest := range seen {
		digests = append(digests, blobDigest)
	}
	sort.Strings(digests)

	var mu sync.Mutex
	staged := StagedCASArtifact{ManifestSHA256: digest, FileCount: len(manifest.Files)}
	for _, file := range manifest.Files {
		staged.TotalBytes += file.Size
	}
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(artifactCASUploadConcurrency)
	for _, blobDigest := range digests {
		blobDigest := blobDigest
		group.Go(func() error {
			key, err := ControlPlaneBlobKey(blobDigest)
			if err != nil {
				return err
			}
			exists := false
			if checker, ok := c.m1.(interface {
				Exists(context.Context, string) bool
			}); ok {
				exists = checker.Exists(groupCtx, key)
			} else if _, err := c.m1.GetBytes(groupCtx, key); err == nil {
				exists = true
			}
			if exists {
				mu.Lock()
				staged.ReusedBlobs++
				mu.Unlock()
				return nil
			}
			data, err := os.ReadFile(byDigest[blobDigest])
			if err != nil {
				return err
			}
			sum := sha256.Sum256(data)
			if actual := hex.EncodeToString(sum[:]); actual != blobDigest {
				return fmt.Errorf("artifact blob %s changed before upload", blobDigest)
			}
			if err := c.m1.Put(groupCtx, key, data, "application/octet-stream"); err != nil {
				return fmt.Errorf("upload artifact blob %s: %w", blobDigest, err)
			}
			mu.Lock()
			staged.UploadedBlobs++
			staged.UploadedBytes += int64(len(data))
			mu.Unlock()
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return StagedCASArtifact{}, err
	}
	manifestKey, err := ControlPlaneManifestKey(digest)
	if err != nil {
		return StagedCASArtifact{}, err
	}
	if err := c.m1.Put(ctx, manifestKey, canonical, "application/json"); err != nil {
		return StagedCASArtifact{}, fmt.Errorf("upload artifact manifest: %w", err)
	}
	return staged, nil
}
