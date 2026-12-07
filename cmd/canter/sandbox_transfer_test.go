package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/canter0/canter/sdk"
)

func TestSandboxTransferManifestGitAndSensitivePaths(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("Git unavailable")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, data string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), mode); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) {
		t.Helper()
		result, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, result)
		}
	}
	git("init", "-q")
	write(".gitignore", "*.ignored\nexcluded/\nforced/\n", 0600)
	write("tracked.ignored", "tracked despite ignore rule", 0600)
	write("drop.ignored", "leave behind", 0600)
	write(".env", "test marker", 0600)
	write("é file.sh", "echo test", 0755)
	if err := os.MkdirAll(filepath.Join(dir, "forced", "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	write("forced/nested/keep", "tracked below an ignored directory", 0600)
	write("forced/drop", "ignored sibling", 0600)
	write("excluded-other", "not matched by the excluded/ rule", 0600)
	if err := os.Mkdir(filepath.Join(dir, "excluded"), 0700); err != nil {
		t.Fatal(err)
	}
	git("add", "-f", "--", "tracked.ignored", ".env", "forced/nested/keep")
	if err := os.Mkdir(filepath.Join(dir, "empty"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("é file.sh", filepath.Join(dir, "alias")); err != nil {
		t.Fatal(err)
	}
	root, err := openTransferRoot(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	limits := sdk.SandboxTransferLimits{Files: 100, Bytes: 4096, MetadataBytes: 65536}
	manifest, err := localTransferManifest(context.Background(), root, limits, false)
	if err != nil {
		t.Fatal(err)
	}
	selected := map[string]sdk.SandboxTransferEntry{}
	for _, entry := range manifest.Entries {
		selected[entry.Path] = entry
	}
	if len(selected) != 8 || !selected["empty"].Directory || !selected["forced"].Directory || !selected["forced/nested"].Directory ||
		!selected["é file.sh"].Executable || selected["tracked.ignored"].SHA256 == "" || selected["forced/nested/keep"].SHA256 == "" ||
		selected["excluded-other"].SHA256 == "" {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}
	for _, name := range []string{"excluded", "forced/drop"} {
		if _, ok := selected[name]; ok {
			t.Fatalf("ignored path selected: %s in %+v", name, manifest)
		}
	}
	excludedReasons := map[string]string{}
	for _, item := range manifest.Exclusions {
		excludedReasons[item.Path] = item.Reason
	}
	if excludedReasons["excluded"] != "ignored by Git" || excludedReasons["forced/drop"] != "ignored by Git" {
		t.Fatalf("unexpected exclusions: %+v", manifest.Exclusions)
	}
	explicit, err := localTransferManifest(context.Background(), root, limits, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(explicit.Entries) != 9 || explicit.Entries[0].Path != ".env" {
		t.Fatalf("sensitive override did not include tracked .env: %+v", explicit)
	}
}
