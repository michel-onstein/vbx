package engine

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"github.com/qjam/vbx/engine/objgit"
)

// headRevisions answers `head_revisions`: every HEAD the app's git-derived
// state depends on, resolved, and nothing else read (vbx-s58).
//
// The app watches each `.git` directory recursively, and most of what
// happens there does not move a HEAD: `git status` rewriting the index, a
// fetch, gc, a commit in another worktree of the same repository. Each event
// used to re-walk the whole correlation history and re-decode every bead at
// HEAD. This is the cheap question asked first — the app compares the list
// with the one its last refresh was built for, and does nothing when they are
// equal.
//
// The list covers the repository the history walk reads (the workspace
// directory's, as historyArtifact resolves it) and, for a single source, the
// repository `snapshot_at` reads; for a multi-repository workspace, each
// member's. Each entry is "<path>=<sha>", with "unborn" for a HEAD that
// resolves to nothing — a repository gaining its first commit is a change.
// Sorted, so the app can compare two answers as values.
func (s *Session) headRevisions() ([]byte, error) {
	heads := []string{}
	if place, err := s.historyPlace(); err == nil {
		heads = append(heads, "history:"+place.workDir+"="+objgitHead(place.workDir))
	}

	s.mu.RLock()
	kind, source, loads := s.kind, s.source, s.repoLoads
	s.mu.RUnlock()

	if kind == "workspace" {
		for _, load := range loads {
			if load.disabled || load.sourcePath == "" {
				continue
			}
			heads = append(heads, "member:"+load.sourcePath+"="+storeHead(load.sourcePath))
		}
	} else if source != "" {
		heads = append(heads, "source:"+source+"="+storeHead(source))
	}

	sort.Strings(heads)
	return json.Marshal(map[string]any{"heads": heads})
}

// objgitHead is HEAD as the history walk resolves it.
func objgitHead(workDir string) string {
	var out strings.Builder
	if err := objgit.Run(context.Background(), workDir, []string{"rev-parse", "HEAD"}, nil, &out); err != nil {
		return "unborn"
	}
	return strings.TrimSpace(out.String())
}

// storeHead is HEAD as `snapshot_at` resolves it for a source file.
func storeHead(sourcePath string) string {
	extractor, err := openObjectStore(sourcePath)
	if err != nil {
		return "unborn"
	}
	hash, err := extractor.resolve("HEAD")
	if err != nil {
		return "unborn"
	}
	return hash.String()
}
