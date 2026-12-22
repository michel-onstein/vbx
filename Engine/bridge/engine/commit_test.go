package engine

import (
	"strings"
	"testing"

	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
	"github.com/go-git/go-git/v5"
)

// --robot-commit (vbx-x857): bv v0.30.0 puts reject_command and ignore_command
// on the beads a commit is linked to, and only on those. The parity check
// compares the payload with bv's; these pin the behaviour without a bv binary.

type commitPayload struct {
	CommitSHA    string `json:"commit_sha"`
	ShortSHA     string `json:"short_sha"`
	Message      string `json:"message"`
	IsOrphan     bool   `json:"is_orphan"`
	BeadsOnly    bool   `json:"beads_only"`
	RelatedBeads []struct {
		BeadID        string  `json:"bead_id"`
		Method        string  `json:"method"`
		Confidence    float64 `json:"confidence"`
		Claimable     bool    `json:"claimable"`
		RejectCommand string  `json:"reject_command"`
		IgnoreCommand string  `json:"ignore_command"`
	} `json:"related_beads"`
	OrphanCandidates []struct {
		BeadID         string `json:"bead_id"`
		ConfirmCommand string `json:"confirm_command"`
		RejectCommand  string `json:"reject_command"`
	} `json:"orphan_candidates"`
}

// commitsByMessage maps each commit subject of the history repository to its sha.
func commitsByMessage(t *testing.T, dir string) map[string]string {
	t.Helper()
	repo, err := git.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	log, err := repo.Log(&git.LogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for {
		c, err := log.Next()
		if err != nil {
			break
		}
		out[strings.TrimSpace(c.Message)] = c.Hash.String()
	}
	return out
}

func TestRobotCommitOffersRejectAndIgnoreOnLinkedBeadsOnly(t *testing.T) {
	dir := historyRepo(t)
	s, err := Open(OpenConfig{Path: dir, SkipPhase2: true})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	shas := commitsByMessage(t, dir)

	linked := call[commitPayload](t, s, "commit", map[string]any{"ref": shas["Closes proj-1: loader returns an error"]})
	if linked.IsOrphan || len(linked.RelatedBeads) == 0 {
		t.Fatalf("a commit naming proj-1 is not linked to it: %+v", linked)
	}
	for _, rb := range linked.RelatedBeads {
		want := "bv --robot-reject-correlation " + linked.CommitSHA + ":" + rb.BeadID
		if rb.RejectCommand != want {
			t.Errorf("%s reject_command = %q, want %q", rb.BeadID, rb.RejectCommand, want)
		}
		if !strings.HasPrefix(rb.IgnoreCommand, "bv --robot-ignore-correlation ") {
			t.Errorf("%s ignore_command = %q", rb.BeadID, rb.IgnoreCommand)
		}
	}

	// An orphan's candidates can only be confirmed: no reject command.
	orphan := call[commitPayload](t, s, "commit", map[string]any{"ref": shas["Tweak an unrelated helper"]})
	if !orphan.IsOrphan || len(orphan.RelatedBeads) != 0 {
		t.Fatalf("an unrelated commit is linked: %+v", orphan)
	}
	for _, c := range orphan.OrphanCandidates {
		if c.RejectCommand != "" {
			t.Errorf("orphan candidate %s carries reject_command %q", c.BeadID, c.RejectCommand)
		}
	}
}

func TestRobotCommitResolvesARevisionAndRefusesWhatItCannot(t *testing.T) {
	dir := historyRepo(t)
	s, err := Open(OpenConfig{Path: dir, SkipPhase2: true})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	shas := commitsByMessage(t, dir)

	head := call[commitPayload](t, s, "commit", map[string]any{"ref": "HEAD"})
	if head.CommitSHA != shas["Mark the loader rewrite done"] {
		t.Errorf("HEAD resolved to %s", head.CommitSHA)
	}
	short := call[commitPayload](t, s, "commit", map[string]any{"ref": shas["Start the loader rewrite"][:10]})
	if short.CommitSHA != shas["Start the loader rewrite"] {
		t.Errorf("a short sha resolved to %s", short.CommitSHA)
	}

	for ref, want := range map[string]string{
		"":              "--robot-commit requires a commit SHA or git revision",
		"-x":            "--robot-commit requires a commit SHA or git revision",
		"no-such-thing": "Commit not found: no-such-thing",
	} {
		_, err := s.Call("commit", []byte(`{"ref":"`+ref+`"}`))
		if err == nil || err.Error() != want {
			t.Errorf("ref %q: error %v, want %q", ref, err, want)
		}
	}
}

// A commit past --history-limit is correlated directly, as bv does, rather
// than reported an orphan because the walk never reached it.
func TestRobotCommitOutsideTheWalkedWindowIsStillCorrelated(t *testing.T) {
	dir := historyRepo(t)
	s, err := Open(OpenConfig{Path: dir, SkipPhase2: true})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	sha := commitsByMessage(t, dir)["Closes proj-1: loader returns an error"]

	got := call[commitPayload](t, s, "commit", map[string]any{"ref": sha, "history_limit": 1})
	if got.IsOrphan || len(got.RelatedBeads) == 0 {
		t.Errorf("--history-limit 1 made a linked commit an orphan: %+v", got)
	}
}

// A deleted bead's commits still name it. bv correlates a commit against the
// analysis set plus the deleted beads by id alone, titled "(tombstoned)", so a
// commit that closed a since-deleted bead is linked to it, not an orphan.
func TestCommitCorrelationKeepsDeletedBeadsByID(t *testing.T) {
	live := []model.Issue{{ID: "a", Title: "Live", Status: model.StatusOpen}}
	got := withTombstoneIDs(live, []string{"gone", "a", "gone"}, nil)
	if len(got) != 2 || got[1].ID != "gone" || got[1].Title != "(tombstoned)" || !got[1].Status.IsTombstone() {
		t.Errorf("merged set %+v, want the live bead and one tombstoned id", got)
	}
	if len(live) != 1 {
		t.Error("the session's own slice was extended")
	}
}
