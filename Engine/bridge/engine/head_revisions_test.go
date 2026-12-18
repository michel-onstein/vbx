package engine

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// head_revisions is what lets the app ignore a `.git` event that did not
// move a HEAD (vbx-s58): equal before and after anything but a commit,
// different after one.

type headRevisionsShape struct {
	Heads []string `json:"heads"`
}

func headRevisionsOf(t *testing.T, s *Session) []string {
	t.Helper()
	return call[headRevisionsShape](t, s, "head_revisions", nil).Heads
}

func TestHeadRevisionsMoveOnlyWithACommit(t *testing.T) {
	b := newRepo(t)
	b.write(".beads/issues.jsonl", bead("proj-1", "First", "open")+"\n")
	first := b.commit("Add beads", "ada")

	s, err := Open(OpenConfig{Path: b.dir, SkipPhase2: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	before := headRevisionsOf(t, s)
	if len(before) == 0 {
		t.Fatal("head_revisions named no HEAD for a committed repository")
	}
	for _, head := range before {
		if !strings.HasSuffix(head, "="+first) {
			t.Fatalf("head %q does not name the commit %s", head, first)
		}
	}

	// Staging a change rewrites the index and moves no HEAD.
	b.write("notes.txt", "staged, not committed\n")
	if again := headRevisionsOf(t, s); !reflect.DeepEqual(again, before) {
		t.Fatalf("an index-only change moved the heads: %v -> %v", before, again)
	}

	second := b.commit("Add notes", "ada")
	after := headRevisionsOf(t, s)
	if reflect.DeepEqual(after, before) {
		t.Fatalf("a commit left the heads at %v", before)
	}
	for _, head := range after {
		if !strings.HasSuffix(head, "="+second) {
			t.Fatalf("head %q does not name the new commit %s", head, second)
		}
	}
}

// A repository with no commit yet has a HEAD that resolves to nothing; its
// first commit is a change like any other.
func TestHeadRevisionsReportAnUnbornHead(t *testing.T) {
	b := newRepo(t)
	b.write(".beads/issues.jsonl", bead("proj-1", "First", "open")+"\n")

	s, err := Open(OpenConfig{Path: b.dir, SkipPhase2: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	before := headRevisionsOf(t, s)
	for _, head := range before {
		if !strings.HasSuffix(head, "=unborn") {
			t.Fatalf("head %q of an empty repository is not unborn", head)
		}
	}
	b.commit("Add beads", "ada")
	if after := headRevisionsOf(t, s); reflect.DeepEqual(after, before) {
		t.Fatalf("the first commit left the heads at %v", before)
	}
}

// In a multi-repository workspace each member's HEAD is named, so a commit in
// either one is a change.
func TestHeadRevisionsNameEachMember(t *testing.T) {
	root, _, web := twoRepoWorkspace(t)
	s, err := Open(OpenConfig{Path: root, SkipPhase2: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	before := headRevisionsOf(t, s)
	for _, member := range []string{"api", "web"} {
		prefix := "member:" + filepath.Join(root, member) + string(filepath.Separator)
		found := false
		for _, head := range before {
			found = found || strings.HasPrefix(head, prefix)
		}
		if !found {
			t.Fatalf("no head for member %s in %v", member, before)
		}
	}

	writeBeads(t, web.dir, webOne, bead("2", "Web docs", "open"))
	web.commitBeads("more web beads")
	if after := headRevisionsOf(t, s); reflect.DeepEqual(after, before) {
		t.Fatalf("a commit in a member left the heads at %v", before)
	}
}
