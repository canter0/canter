package artifactpath

import (
	"archive/tar"
	"fmt"
	"strings"
	"testing"
)

func TestIndex(t *testing.T) {
	for _, tt := range []struct {
		paths  []string
		reject string
	}{
		{[]string{"dist/a/b.js", "dist/a/", "dist/", "dist/a/c.js", "d", "distinct"}, ""},
		{[]string{"a", "ab/file", "a/b/c"}, "descends from regular file"},
		{[]string{"a/b/c", "a/b/d", "a"}, "conflicts with child path"},
		{[]string{"a/b/", "a"}, "conflicts with child path"},
		{[]string{"a/b/c", "a/b/", "a/b/"}, "duplicate path"},
		{[]string{"a/", "a"}, "duplicate path"},
		{[]string{"a", "a/"}, "duplicate path"},
		{[]string{"a", "a"}, "duplicate path"},
	} {
		var idx Index
		for i, entry := range tt.paths {
			kind := byte(tar.TypeReg)
			if strings.HasSuffix(entry, "/") {
				kind = tar.TypeDir
			}
			err := idx.Add(strings.TrimSuffix(entry, "/"), kind)
			if i == len(tt.paths)-1 && tt.reject != "" {
				if err == nil || !strings.Contains(err.Error(), tt.reject) {
					t.Fatalf("%v: want %s, got %v", tt.paths, tt.reject, err)
				}
			} else if err != nil {
				t.Fatalf("%v: %v", tt.paths, err)
			}
		}
	}
}

func BenchmarkBundlePaths(b *testing.B) {
	for _, n := range []int{16, 512, 4096} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			names := make([]string, n)
			for i := range names {
				names[i] = fmt.Sprintf("dist/static/chunks/%04d-0a290b29b0835254.js", i)
			}
			b.ReportAllocs()
			for b.Loop() {
				var idx Index
				for _, name := range names {
					if err := idx.Add(name, tar.TypeReg); err != nil {
						b.Fatal(err)
					}
				}
			}
		})
	}
}

// Exercise both insertion orders, including branching above an existing split
// and materializing a directory that was implicit through several levels.
func TestIndexMatchesPairwiseRules(t *testing.T) {
	names := []string{"a", "a/b", "a/b/c", "a/b/cc", "a/b/d/e", "a/bb", "a/c", "ab/c"}
	var visit func([]string, int)
	visit = func(seq []string, left int) {
		if left == 0 {
			return
		}
		for _, name := range names {
			for _, suffix := range []string{"", "/"} {
				candidate := name + suffix
				conflict := false
				for _, previous := range seq {
					path := strings.TrimSuffix(previous, "/")
					if path == name || (path == previous && strings.HasPrefix(name, path+"/")) ||
						(suffix == "" && strings.HasPrefix(path, name+"/")) {
						conflict = true
					}
				}
				var idx Index
				var err error
				for _, item := range append(seq, candidate) {
					kind := byte(tar.TypeReg)
					if strings.HasSuffix(item, "/") {
						kind = tar.TypeDir
					}
					err = idx.Add(strings.TrimSuffix(item, "/"), kind)
					if err != nil {
						break
					}
				}
				if (err != nil) != conflict {
					t.Fatalf("after %q adding %q: conflict=%t, got %v", seq, candidate, conflict, err)
				}
				if !conflict {
					visit(append(seq, candidate), left-1)
				}
			}
		}
	}
	visit(nil, 4)
}

func TestIndexSpaceBound(t *testing.T) {
	var idx Index
	const n = 4096
	for i := range n {
		name := fmt.Sprintf("d/%04d/%sfile", i, strings.Repeat("x/", 250))
		if err := idx.Add(name, tar.TypeReg); err != nil {
			t.Fatal(err)
		}
	}
	var count func(Index) int
	count = func(tree Index) int {
		total := len(tree.children)
		for _, child := range tree.children {
			total += count(child.sub)
		}
		return total
	}
	if got := count(idx); got != n+1 {
		t.Fatalf("stored %d nodes for %d deep paths with one branch", got, n)
	}
}
