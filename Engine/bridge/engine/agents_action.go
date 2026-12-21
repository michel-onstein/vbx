package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Dicklesworthstone/beads_viewer/pkg/agents"
)

// agentsActionRequest is bv's --agents-* family: one action over the
// AGENTS.md (or CLAUDE.md) found from the working directory up. Editing a file
// on disk is vbx-cli's alone — the sandboxed app only offers the blurb to
// paste (agents_blurb) — so nothing but the CLI sends this.
type agentsActionRequest struct {
	// Action is add, update, remove, check or reset; empty is check, as bv's
	// default when only --agents-dry-run or --agents-force is given.
	Action string `json:"action"`
	DryRun bool   `json:"dry_run"`
	// Force skips the confirmation, as --agents-force does. Robot mode skips
	// it as well.
	Force bool `json:"force"`
	// Robot is bv's robotMode || structuredFormatRequested: the outcome is a
	// JSON document on stdout instead of prose.
	Robot bool `json:"robot"`
	// WorkDir is where the file is looked for; empty is the process's working
	// directory, as bv's os.Getwd.
	WorkDir string `json:"work_dir"`
}

// agentsActionReply is what bv would have printed, and the status it would
// have exited with. A Prompt is bv's "[Y/n]" question: nothing has been
// changed, and the caller asks it and sends the same request again with Force
// set when the answer is yes.
type agentsActionReply struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int    `json:"exit_code"`
	Prompt   string `json:"prompt,omitempty"`
}

// agentsAction is bv's `--agents-*` block, line for line: the same checks in
// the same order, the same text on the same stream. It is a port of cmd/bv's
// handler, which is unexported.
func agentsAction(req []byte) ([]byte, error) {
	var r agentsActionRequest
	if err := decodeInto(req, &r); err != nil {
		return nil, err
	}
	workDir := r.WorkDir
	if workDir == "" {
		wd, err := os.Getwd()
		if err != nil {
			return json.Marshal(agentsActionReply{
				Stderr: fmt.Sprintf("Error getting working directory: %v\n", err), ExitCode: 1})
		}
		workDir = wd
	}
	var reply agentsActionReply
	var out, errOut bytes.Buffer
	run := agentsRun{r: r, workDir: workDir, out: &out, errOut: &errOut}
	reply.ExitCode, reply.Prompt = run.do()
	reply.Stdout, reply.Stderr = out.String(), errOut.String()
	return json.Marshal(reply)
}

type agentsRun struct {
	r       agentsActionRequest
	workDir string
	out     *bytes.Buffer
	errOut  *bytes.Buffer
}

func (a *agentsRun) printf(format string, args ...any) { fmt.Fprintf(a.out, format, args...) }
func (a *agentsRun) errf(format string, args ...any)   { fmt.Fprintf(a.errOut, format, args...) }

// robot writes bv's emitAgentsRobot document: a map, so its keys come out
// sorted, through an encoder with HTML escaping as bv's has.
func (a *agentsRun) robot(payload map[string]any) {
	_ = json.NewEncoder(a.out).Encode(payload)
}

// recordAccept notes the choice for the file's directory and the working one.
func (a *agentsRun) recordAccept(filePath string) {
	prefDir := filepath.Dir(filePath)
	_ = agents.RecordAccept(prefDir)
	if prefDir != a.workDir {
		_ = agents.RecordAccept(a.workDir)
	}
}

// diagErr is the stream bv prints a refusal to: stdout normally, stderr in
// robot mode, so a parser's stdout stays a document.
func (a *agentsRun) diagErr() *bytes.Buffer {
	if a.r.Robot {
		return a.errOut
	}
	return a.out
}

// do returns the exit status and, when a confirmation is wanted, the prompt.
func (a *agentsRun) do() (int, string) {
	r := a.r
	detection := agents.DetectAgentFileInParents(a.workDir, 3)

	switch r.Action {
	case "reset":
		return a.reset(detection), ""
	case "add":
		return a.add(detection)
	case "update":
		return a.update(detection)
	case "remove":
		return a.remove(detection)
	}
	return a.check(detection), ""
}

func (a *agentsRun) reset(detection agents.AgentFileDetection) int {
	prefDir := a.workDir
	if detection.Found() {
		prefDir = filepath.Dir(detection.FilePath)
	}
	if a.r.DryRun {
		if a.r.Robot {
			a.robot(map[string]any{"action": "reset", "dry_run": true, "work_dir": prefDir})
			return 0
		}
		a.printf("[dry-run] Would clear AGENTS.md prompt preference for %s\n", prefDir)
		return 0
	}
	if agents.SavedConfigDisabled() {
		if a.r.Robot {
			a.robot(map[string]any{
				"action": "reset", "cleared": false, "skipped_reason": "BV_NO_SAVED_CONFIG",
				"work_dir": prefDir,
			})
			return 0
		}
		a.printf("Skipped clearing AGENTS.md prompt preference for %s (BV_NO_SAVED_CONFIG is set)\n", prefDir)
		return 0
	}
	if err := agents.ClearPreference(prefDir); err != nil {
		if a.r.Robot {
			a.robot(map[string]any{"action": "reset", "error": err.Error(), "work_dir": prefDir})
			return 1
		}
		a.errf("Error clearing AGENTS.md prompt preference: %v\n", err)
		return 1
	}
	if prefDir != a.workDir {
		_ = agents.ClearPreference(a.workDir)
	}
	if a.r.Robot {
		a.robot(map[string]any{"action": "reset", "cleared": true, "work_dir": prefDir})
		return 0
	}
	a.printf("✓ Cleared AGENTS.md prompt preference for %s\n", prefDir)
	return 0
}

func (a *agentsRun) check(detection agents.AgentFileDetection) int {
	if a.r.Robot {
		a.robot(map[string]any{
			"action":                "check",
			"found":                 detection.Found(),
			"file_path":             detection.FilePath,
			"file_type":             detection.FileType,
			"has_blurb":             detection.HasBlurb,
			"has_legacy_blurb":      detection.HasLegacyBlurb,
			"blurb_version":         detection.BlurbVersion,
			"blurb_count":           detection.BlurbCount,
			"blurb_structure_error": detection.BlurbStructureError,
			"has_malformed_blurb":   detection.HasMalformedBlurb(),
			"has_duplicate_blurbs":  detection.HasDuplicateBlurbs(),
			"has_future_blurb":      detection.HasFutureBlurb(),
			"current_version":       agents.BlurbVersion,
			"needs_blurb":           detection.Found() && detection.NeedsBlurb(),
			"needs_upgrade":         detection.NeedsUpgrade(),
		})
		return 0
	}
	switch {
	case !detection.Found():
		a.printf("No agent file found (searched up to 3 parent directories from %s)\n", a.workDir)
		a.printf("Run 'bv --agents-add' to create AGENTS.md with beads workflow instructions.\n")
	case detection.HasMalformedBlurb():
		a.printf("Found %s at %s with malformed bv blurb markers: %s\n",
			detection.FileType, detection.FilePath, detection.BlurbStructureError)
		a.printf("Repair the marker structure before adding, updating, or removing the blurb.\n")
		return 1
	case detection.HasFutureBlurb():
		a.printf("Found %s at %s with bv blurb v%d, newer than this bv binary (v%d)\n",
			detection.FileType, detection.FilePath, detection.BlurbVersion, agents.BlurbVersion)
		a.printf("Use a matching or newer bv binary; this version will not modify the blurb.\n")
		return 1
	case detection.HasDuplicateBlurbs():
		a.printf("Found %s at %s with %d versioned blurbs — needs normalization\n",
			detection.FileType, detection.FilePath, detection.BlurbCount)
		a.printf("Run 'bv --agents-update' to consolidate them into one current blurb.\n")
	case detection.HasLegacyBlurb:
		a.printf("Found %s at %s (legacy blurb — needs upgrade)\n", detection.FileType, detection.FilePath)
		a.printf("Run 'bv --agents-update' to upgrade to the current format.\n")
	case detection.HasBlurb && detection.BlurbVersion < agents.BlurbVersion:
		a.printf("Found %s at %s (blurb v%d, current v%d — needs update)\n",
			detection.FileType, detection.FilePath, detection.BlurbVersion, agents.BlurbVersion)
		a.printf("Run 'bv --agents-update' to update to the latest version.\n")
	case detection.HasBlurb:
		a.printf("Found %s at %s (blurb v%d — up to date)\n",
			detection.FileType, detection.FilePath, detection.BlurbVersion)
	default:
		a.printf("Found %s at %s (no beads workflow instructions)\n", detection.FileType, detection.FilePath)
		a.printf("Run 'bv --agents-add' to add beads workflow instructions.\n")
	}
	return 0
}

// confirm reports whether bv would stop to ask: not with --agents-force, not
// in robot mode.
func (a *agentsRun) confirm(question string) (string, bool) {
	if a.r.Force || a.r.Robot {
		return "", false
	}
	return question, true
}

// verify is bv's check that the blurb reached the file.
func (a *agentsRun) verify(path string) bool {
	ok, err := agents.VerifyBlurbPresent(path)
	if err != nil {
		a.errf("Warning: verification failed: %v\n", err)
		return false
	}
	if !ok {
		a.errf("Warning: verification failed — blurb may not have been written correctly.\n")
		return false
	}
	return true
}

func (a *agentsRun) add(detection agents.AgentFileDetection) (int, string) {
	r := a.r
	if detection.Found() && detection.HasMalformedBlurb() {
		a.errf("%s has malformed bv blurb markers: %s\n", detection.FilePath, detection.BlurbStructureError)
		return 1, ""
	}
	if detection.Found() && detection.HasFutureBlurb() {
		a.errf("%s contains bv blurb v%d, newer than this bv binary (v%d); refusing to modify it.\n",
			detection.FilePath, detection.BlurbVersion, agents.BlurbVersion)
		return 1, ""
	}
	if detection.Found() && detection.NeedsUpgrade() {
		a.diagErr().WriteString("Existing blurb found but it needs update or normalization. Use --agents-update instead.\n")
		return 1, ""
	}
	if detection.Found() && detection.HasBlurb && detection.BlurbVersion >= agents.BlurbVersion {
		a.recordAccept(detection.FilePath)
		if r.Robot {
			a.robot(map[string]any{
				"action": "add", "file_path": detection.FilePath,
				"previous_version": detection.BlurbVersion, "new_version": detection.BlurbVersion,
				"modified": false, "created": false, "dry_run": r.DryRun,
			})
			return 0, ""
		}
		a.printf("%s already has current blurb (v%d) — no action needed.\n", detection.FilePath, detection.BlurbVersion)
		return 0, ""
	}

	targetPath := detection.FilePath
	creating := false
	if !detection.Found() {
		targetPath = agents.GetPreferredAgentFilePath(a.workDir)
		creating = true
	}

	if r.DryRun {
		if r.Robot {
			a.robot(map[string]any{
				"action": "add", "file_path": targetPath,
				"previous_version": detection.BlurbVersion, "new_version": agents.BlurbVersion,
				"modified": false, "would_modify": true, "created": false,
				"would_create": creating, "dry_run": true,
			})
			return 0, ""
		}
		if creating {
			a.printf("[dry-run] Would create %s with beads workflow instructions.\n", targetPath)
		} else {
			a.printf("[dry-run] Would append beads workflow instructions to %s.\n", targetPath)
		}
		return 0, ""
	}

	verb := "Append blurb to"
	if creating {
		verb = "Create"
	}
	if q, ask := a.confirm(fmt.Sprintf("%s %s? [Y/n]: ", verb, targetPath)); ask {
		return 0, q
	}

	if creating {
		if err := agents.CreateAgentFile(targetPath); err != nil {
			a.errf("Error creating agent file: %v\n", err)
			return 1, ""
		}
		if !r.Robot {
			a.printf("Created %s with beads workflow instructions.\n", targetPath)
		}
	} else {
		if err := agents.AppendBlurbToFile(targetPath); err != nil {
			a.errf("Error appending blurb: %v\n", err)
			return 1, ""
		}
		if !r.Robot {
			a.printf("Appended beads workflow instructions to %s.\n", targetPath)
		}
	}
	if !a.verify(targetPath) {
		return 1, ""
	}
	a.recordAccept(targetPath)
	if r.Robot {
		a.robot(map[string]any{
			"action": "add", "file_path": targetPath,
			"previous_version": detection.BlurbVersion, "new_version": agents.BlurbVersion,
			"modified": true, "created": creating, "dry_run": false,
		})
	}
	return 0, ""
}

func (a *agentsRun) update(detection agents.AgentFileDetection) (int, string) {
	r := a.r
	if !detection.Found() {
		a.diagErr().WriteString("No agent file found. Use --agents-add to create one.\n")
		return 1, ""
	}
	if detection.HasMalformedBlurb() {
		a.errf("%s has malformed bv blurb markers: %s\n", detection.FilePath, detection.BlurbStructureError)
		return 1, ""
	}
	if detection.HasFutureBlurb() {
		a.errf("%s contains bv blurb v%d, newer than this bv binary (v%d); refusing to downgrade it.\n",
			detection.FilePath, detection.BlurbVersion, agents.BlurbVersion)
		return 1, ""
	}
	if !detection.HasBlurb && !detection.HasLegacyBlurb {
		fmt.Fprintf(a.diagErr(), "%s has no blurb to update. Use --agents-add to add one.\n", detection.FilePath)
		return 1, ""
	}
	if !detection.NeedsUpgrade() {
		a.recordAccept(detection.FilePath)
		if r.Robot {
			a.robot(map[string]any{
				"action": "update", "file_path": detection.FilePath,
				"previous_version": detection.BlurbVersion, "new_version": detection.BlurbVersion,
				"modified": false, "dry_run": r.DryRun,
			})
			return 0, ""
		}
		a.printf("%s already has current blurb (v%d) — no update needed.\n", detection.FilePath, detection.BlurbVersion)
		return 0, ""
	}

	if r.DryRun {
		if r.Robot {
			a.robot(map[string]any{
				"action": "update", "file_path": detection.FilePath,
				"previous_version": detection.BlurbVersion, "new_version": agents.BlurbVersion,
				"modified": false, "would_modify": true, "dry_run": true,
			})
			return 0, ""
		}
		switch {
		case detection.HasDuplicateBlurbs():
			a.printf("[dry-run] Would consolidate %d versioned blurbs into v%d in %s.\n",
				detection.BlurbCount, agents.BlurbVersion, detection.FilePath)
		case detection.HasLegacyBlurb:
			a.printf("[dry-run] Would upgrade legacy blurb to v%d in %s.\n", agents.BlurbVersion, detection.FilePath)
		default:
			a.printf("[dry-run] Would update blurb from v%d to v%d in %s.\n",
				detection.BlurbVersion, agents.BlurbVersion, detection.FilePath)
		}
		return 0, ""
	}

	if q, ask := a.confirm(fmt.Sprintf("Update blurb in %s? [Y/n]: ", detection.FilePath)); ask {
		return 0, q
	}
	if err := agents.UpdateBlurbInFile(detection.FilePath); err != nil {
		a.errf("Error updating blurb: %v\n", err)
		return 1, ""
	}
	if !r.Robot {
		a.printf("Updated blurb to v%d in %s.\n", agents.BlurbVersion, detection.FilePath)
	}
	if !a.verify(detection.FilePath) {
		return 1, ""
	}
	a.recordAccept(detection.FilePath)
	if r.Robot {
		a.robot(map[string]any{
			"action": "update", "file_path": detection.FilePath,
			"previous_version": detection.BlurbVersion, "new_version": agents.BlurbVersion,
			"modified": true, "dry_run": false,
		})
	}
	return 0, ""
}

func (a *agentsRun) remove(detection agents.AgentFileDetection) (int, string) {
	r := a.r
	if !detection.Found() {
		if r.Robot {
			a.robot(map[string]any{
				"action": "remove", "file_path": "", "previous_version": 0, "new_version": 0,
				"modified": false, "dry_run": r.DryRun,
			})
			return 0, ""
		}
		a.printf("No agent file found — nothing to remove.\n")
		return 0, ""
	}
	if detection.HasMalformedBlurb() {
		a.errf("%s has malformed bv blurb markers: %s\n", detection.FilePath, detection.BlurbStructureError)
		return 1, ""
	}
	if detection.HasFutureBlurb() {
		a.errf("%s contains bv blurb v%d, newer than this bv binary (v%d); refusing to remove it.\n",
			detection.FilePath, detection.BlurbVersion, agents.BlurbVersion)
		return 1, ""
	}
	if !detection.HasBlurb && !detection.HasLegacyBlurb {
		if r.Robot {
			a.robot(map[string]any{
				"action": "remove", "file_path": detection.FilePath, "previous_version": 0,
				"new_version": 0, "modified": false, "dry_run": r.DryRun,
			})
			return 0, ""
		}
		a.printf("%s has no blurb — nothing to remove.\n", detection.FilePath)
		return 0, ""
	}
	if r.DryRun {
		if r.Robot {
			a.robot(map[string]any{
				"action": "remove", "file_path": detection.FilePath,
				"previous_version": detection.BlurbVersion, "new_version": 0,
				"modified": false, "would_modify": true, "dry_run": true,
			})
			return 0, ""
		}
		a.printf("[dry-run] Would remove blurb from %s.\n", detection.FilePath)
		return 0, ""
	}
	if q, ask := a.confirm(fmt.Sprintf("Remove blurb from %s? [Y/n]: ", detection.FilePath)); ask {
		return 0, q
	}
	if err := agents.RemoveBlurbFromFile(detection.FilePath); err != nil {
		a.errf("Error removing blurb: %v\n", err)
		return 1, ""
	}
	prefDir := filepath.Dir(detection.FilePath)
	_ = agents.RecordDecline(prefDir, true)
	if prefDir != a.workDir {
		_ = agents.RecordDecline(a.workDir, true)
	}
	if r.Robot {
		a.robot(map[string]any{
			"action": "remove", "file_path": detection.FilePath,
			"previous_version": detection.BlurbVersion, "new_version": 0,
			"modified": true, "dry_run": false,
		})
		return 0, ""
	}
	a.printf("Removed blurb from %s.\n", detection.FilePath)
	return 0, ""
}
