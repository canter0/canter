// Package artifactpath checks path conflicts in deployment bundles at upload
// and again when a node extracts them.
package artifactpath

import (
	"archive/tar"
	"fmt"
	"strings"
)

// Index is a compressed tree of canonical relative slash paths. A chain of
// implicit directories takes one edge. Each header adds at most one branch
// point and one leaf, even if every path has hundreds of components.
type Index struct {
	children map[string]*entry
}

type entry struct {
	sample string // full member name, also used in conflict diagnostics
	end    int    // length of the path represented by this node in sample
	kind   byte   // zero for an implicit directory
	sub    Index
}

// Add is called after canonicalization. An explicit directory may appear
// after its children, once. Reject the archive if Add returns an error.
func (idx *Index) Add(name string, kind byte) error {
	for start := 0; ; {
		key, _, _ := strings.Cut(name[start:], "/")
		node := idx.children[key]
		if node == nil {
			if idx.children == nil {
				idx.children = make(map[string]*entry)
			}
			idx.children[key] = &entry{sample: name, end: len(name), kind: kind}
			return nil
		}

		// Match whole components, so "app" and "apple" remain siblings.
		end := start + len(key)
		for end < len(name) && end < node.end {
			a, _, _ := strings.Cut(name[end+1:], "/")
			b, _, _ := strings.Cut(node.sample[end+1:node.end], "/")
			if a != b {
				break
			}
			end += 1 + len(a)
		}
		if end < node.end {
			// The paths diverge inside a compressed edge. Preserve the old
			// subtree under their shared directory.
			old := node
			oldKey, _, _ := strings.Cut(old.sample[end+1:old.end], "/")
			node = &entry{sample: old.sample, end: end}
			node.sub.children = map[string]*entry{oldKey: old}
			idx.children[key] = node
		}
		if end == len(name) {
			if node.kind != 0 {
				return fmt.Errorf("artifact contains duplicate path %q", name)
			}
			if kind == tar.TypeReg {
				return fmt.Errorf("artifact regular file %q conflicts with child path %q", name, node.sample)
			}
			node.kind = kind
			return nil
		}
		if node.kind == tar.TypeReg {
			return fmt.Errorf("artifact path %q descends from regular file %q", name, name[:end])
		}
		idx = &node.sub
		start = end + 1
	}
}
