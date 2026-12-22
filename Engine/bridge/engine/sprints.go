package engine

import (
	"fmt"
	"math"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/drift"
	"github.com/Dicklesworthstone/beads_viewer/pkg/loader"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
)

// Sprints and burndown. Capacity is in capacity.go.
//
// Ported from bv v0.26.0. `loader.LoadSprints` reads the sprint file and
// `analysis.DetectAtRisk` flags at-risk sprint beads; both are bv's own,
// called rather than copied. Everything else — the burndown maths
// (`calculateBurndownAt`, `generateDailyBurndown`, `generateIdealLine`,
// `generateIdealLineScoped`) and the scope-change walk
// (`computeSprintScopeChanges`, see sprint_scope.go) — is still unexported in
// v0.26.0's `cmd/bv` (main.go and robot_registry.go) and is reproduced here.

// workspaceRoot is the directory sprints are loaded relative to.
func (s *Session) workspaceRoot() string {
	return s.projectDir()
}

// loadSprints is bv's loadSprintsForContext: the sprint file beside the
// beads, or — in a multi-repository workspace — every loaded member's, their
// bead ids qualified to the workspace's (workspaceSprints). Every sprint
// reader goes through it, as every one of bv's goes through
// loadSprintsForContext. repo is the request's --repo: over a workspace it
// skips the members it does not match, and the umbrella root's own sprints
// (vbx-i066); a single repository ignores it, as bv does.
func (s *Session) loadSprints(repo string) ([]model.Sprint, error) {
	root := s.workspaceRoot()
	if root == "" {
		return nil, errNoProjectDir
	}
	s.mu.RLock()
	kind, members, issues := s.kind, s.sourceLoads, s.issues
	s.mu.RUnlock()
	var (
		sprints []model.Sprint
		err     error
	)
	if kind == "workspace" {
		sprints, err = s.workspaceSprints(members, issues, root, repo)
	} else {
		sprints, err = loader.LoadSprints(root)
	}
	if err != nil {
		return nil, err
	}
	if sprints == nil {
		sprints = []model.Sprint{}
	}
	return sprints, nil
}

// inScope reports whether a bead is inside the view's label or recipe scope:
// among the scoped beads and, for a label, a core bead of it — bv's
// CandidateIDs.
func (v robotView) inScope() func(id string) bool {
	if !v.scoped() {
		return func(string) bool { return true }
	}
	member := make(map[string]bool, len(v.issues))
	for _, issue := range v.issues {
		member[issue.ID] = true
	}
	return func(id string) bool {
		return member[id] && (v.candidates == nil || v.candidates[id])
	}
}

// sprintListItem is one entry of bv's --robot-sprint-list since v0.30.0: the
// sprint exactly as stored, with its computed standing alongside.
type sprintListItem struct {
	model.Sprint
	Status          string  `json:"status"`
	IsActive        bool    `json:"is_active"`
	TotalIssues     int     `json:"total_issues"`
	CompletedIssues int     `json:"completed_issues"`
	RemainingIssues int     `json:"remaining_issues"`
	PercentComplete float64 `json:"percent_complete"`
	OnTrack         bool    `json:"on_track"`
	AtRiskCount     int     `json:"at_risk_count"`
}

// sprintStatus is bv's label for where a sprint stands against the clock.
func sprintStatus(sprint *model.Sprint, now time.Time) string {
	switch {
	case sprint.StartDate.IsZero() || sprint.EndDate.IsZero():
		return "unscheduled"
	case now.Before(sprint.StartDate):
		return "upcoming"
	case now.After(sprint.EndDate):
		return "completed"
	}
	return "active"
}

// atRiskThresholds is the project's drift-configured at-risk thresholds, or
// bv's defaults.
func (s *Session) atRiskThresholds() analysis.AtRiskThresholds {
	thresholds := analysis.DefaultAtRiskThresholds()
	if dir := s.projectDir(); dir != "" {
		if cfg, err := drift.LoadConfig(dir); err == nil && cfg != nil {
			thresholds = cfg.AtRiskThresholds()
		}
	}
	return thresholds
}

// atRiskWithReadiness is bv v0.30.0's burndown at_risk list: the detector run
// with the session's readiness index (not-ready labels added), each flagged
// bead then annotated with whether it is claimable, whether a label withholds
// it, and its actions. A bead the view does not hold keeps the detector's
// own (false) answer.
func (s *Session) atRiskWithReadiness(
	sprint *model.Sprint, v robotView, notReadyLabelsRaw string, now time.Time,
) []analysis.AtRiskItem {
	readiness := s.readinessWithLabels(notReadyLabelsRaw)
	items := analysis.DetectAtRiskWithReadiness(v.issues, sprint, readiness, now, s.atRiskThresholds())
	byID := make(map[string]model.Issue, len(v.issues))
	for _, issue := range v.issues {
		byID[issue.ID] = issue
	}
	historical, claimsProven := v.asOf != nil, s.claimsProven()
	for i := range items {
		if issue, ok := byID[items[i].ID]; ok {
			items[i].Claimable, items[i].NotReady, items[i].Actions =
				annotateReadiness(issue, readiness, now, historical, claimsProven)
		}
	}
	return items
}

// sprintBead is bv's sprint-show bead row, less the ETA and risk telemetry
// vbx's sprint view does not carry: the bead beside its readiness.
type sprintBead struct {
	ID               string              `json:"id"`
	Title            string              `json:"title"`
	Status           string              `json:"status"`
	Priority         int                 `json:"priority"`
	IssueType        string              `json:"issue_type"`
	Assignee         string              `json:"assignee,omitempty"`
	EstimatedMinutes *int                `json:"estimated_minutes,omitempty"`
	IsBlocked        bool                `json:"is_blocked"`
	Claimable        bool                `json:"claimable"`
	NotReady         bool                `json:"not_ready,omitempty"`
	Actions          *model.IssueActions `json:"actions,omitempty"`
}

// sprintBeads annotates the sprint's beads in the view as bv v0.30.0's sprint
// show does: blocked by status or by an open blocker, claimable, not ready.
func (s *Session) sprintBeads(
	ids []string, v robotView, notReadyLabelsRaw string, now time.Time,
) []sprintBead {
	readiness := s.readinessWithLabels(notReadyLabelsRaw)
	byID := make(map[string]model.Issue, len(v.issues))
	for _, issue := range v.issues {
		byID[issue.ID] = issue
	}
	historical, claimsProven := v.asOf != nil, s.claimsProven()
	beads := make([]sprintBead, 0, len(ids))
	for _, id := range ids {
		issue, ok := byID[id]
		if !ok {
			continue
		}
		closed := issue.Status.IsClosed() || issue.Status.IsTombstone()
		claimable, notReady, actions := annotateReadiness(issue, readiness, now, historical, claimsProven)
		beads = append(beads, sprintBead{
			ID: issue.ID, Title: issue.Title, Status: string(issue.Status),
			Priority: issue.Priority, IssueType: string(issue.IssueType),
			Assignee: issue.Assignee, EstimatedMinutes: issue.EstimatedMinutes,
			IsBlocked: !closed && (issue.Status == model.StatusBlocked || len(readiness.Blockers(issue.ID)) > 0),
			Claimable: claimable, NotReady: notReady, Actions: actions,
		})
	}
	return beads
}

// sprintListItems enriches each sprint as bv v0.30.0 does. A --label or
// --recipe scope narrows each sprint's beads to the candidates, while the
// standing is computed over the unscoped beads, so a blocker outside the scope
// still counts (bv's GraphIssues).
func (s *Session) sprintListItems(sprints []model.Sprint, v robotView, now time.Time) []sprintListItem {
	issues, _, _ := s.snapshot()
	readiness := s.readinessIndex()
	thresholds := s.atRiskThresholds()
	byID := make(map[string]model.Issue, len(issues))
	for _, issue := range issues {
		byID[issue.ID] = issue
	}

	inScope := v.inScope()
	items := make([]sprintListItem, 0, len(sprints))
	for _, sp := range sprints {
		scoped := sp
		seen := make(map[string]bool, len(sp.BeadIDs))
		beads := make([]string, 0, len(sp.BeadIDs))
		for _, id := range sp.BeadIDs {
			if seen[id] || !inScope(id) {
				continue
			}
			seen[id] = true
			beads = append(beads, id)
		}
		scoped.BeadIDs = beads

		members := make([]model.Issue, 0, len(beads))
		for _, id := range beads {
			if issue, ok := byID[id]; ok {
				members = append(members, issue)
			}
		}
		bd := analysis.ComputeSprintBurndown(&scoped, members, now)
		pct := 0.0
		if bd.TotalIssues > 0 {
			pct = math.Round(float64(bd.CompletedIssues)/float64(bd.TotalIssues)*1000) / 10
		}
		atRisk := analysis.DetectAtRiskWithReadiness(issues, &scoped, readiness, now, thresholds)
		items = append(items, sprintListItem{
			Sprint:          scoped,
			Status:          sprintStatus(&scoped, now),
			IsActive:        scoped.IsActiveAt(now),
			TotalIssues:     bd.TotalIssues,
			CompletedIssues: bd.CompletedIssues,
			RemainingIssues: bd.RemainingIssues,
			PercentComplete: pct,
			OnTrack:         bd.OnTrack,
			AtRiskCount:     len(atRisk),
		})
	}
	return items
}

// sprintList lists every sprint with its computed standing. The sprints come
// from their own file; a --label or --recipe scope narrows each sprint's
// beads, as bv v0.30.0 does.
func (s *Session) sprintList(req []byte) ([]byte, error) {
	v, err := s.scopedView(req)
	if err != nil {
		return nil, err
	}
	sprints, err := s.loadSprints(v.scope.repo)
	if err != nil {
		return nil, err
	}
	items := s.sprintListItems(sprints, v, robotNow())
	return s.envelope(map[string]any{
		"sprints":      items,
		"sprint_count": len(items),
	}, v.dataHash, v.scope, envelopeFull)
}

type sprintRequest struct {
	// ID names a sprint, or "current" for the active one.
	ID string `json:"id"`
	// NotReadyLabels is bv's opt-in not-ready label-class
	// (--robot-not-ready-labels), which marks beads on the at-risk list and
	// in sprint show's beads.
	NotReadyLabels string `json:"not_ready_labels"`
	scopeRequest
}

func decodeSprintRequest(req []byte) (sprintRequest, error) {
	return decode[sprintRequest](req)
}

// resolveSprint finds a sprint by id, or the active one for "current".
func resolveSprint(sprints []model.Sprint, id string) (*model.Sprint, error) {
	if id == "" || id == "current" {
		for i := range sprints {
			if sprints[i].IsActive() {
				return &sprints[i], nil
			}
		}
		return nil, fmt.Errorf("no sprint is currently active")
	}
	for i := range sprints {
		if sprints[i].ID == id {
			return &sprints[i], nil
		}
	}
	return nil, fmt.Errorf("no sprint named %q", id)
}

func (s *Session) sprintShow(req []byte) ([]byte, error) {
	r, err := decodeSprintRequest(req)
	if err != nil {
		return nil, err
	}
	sprints, err := s.loadSprints(r.repo())
	if err != nil {
		return nil, err
	}
	found, err := resolveSprint(sprints, r.ID)
	if err != nil {
		return nil, err
	}

	v, err := s.view(r.scopeRequest)
	if err != nil {
		return nil, err
	}

	// The beads themselves travel with it, so the UI does not have to
	// re-resolve ids that may no longer exist. Under a scope only the
	// sprint's beads inside it are listed; `missing` still means a bead the
	// workspace no longer has, never one the scope left out.
	issues, _, _ := s.snapshot()
	exists := make(map[string]bool, len(issues))
	for _, issue := range issues {
		exists[issue.ID] = true
	}
	inScope := make(map[string]model.Issue, len(v.issues))
	for _, issue := range v.issues {
		inScope[issue.ID] = issue
	}
	// bv v0.30.0 narrows the sprint's own bead list to the scope as well,
	// dropping repeats.
	visible := v.inScope()
	shown := *found
	shown.BeadIDs = nil
	seen := make(map[string]bool, len(found.BeadIDs))
	members := make([]model.Issue, 0, len(found.BeadIDs))
	missing := []string{}
	for _, id := range found.BeadIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		if visible(id) {
			shown.BeadIDs = append(shown.BeadIDs, id)
		}
		if issue, ok := inScope[id]; ok {
			members = append(members, issue)
		} else if !exists[id] {
			// A sprint outliving one of its beads is worth reporting rather
			// than quietly shrinking the sprint.
			missing = append(missing, id)
		}
	}

	return s.envelope(map[string]any{
		"sprint":  &shown,
		"issues":  members,
		"missing": missing,
		"active":  found.IsActive(),
		// bv v0.30.0's readiness on the sprint: the at-risk beads and every
		// bead of the sprint, each with claimable and not_ready.
		"at_risk": s.atRiskWithReadiness(&shown, v, r.NotReadyLabels, robotNow()),
		"beads":   s.sprintBeads(shown.BeadIDs, v, r.NotReadyLabels, robotNow()),
	}, v.dataHash, v.scope, envelopeFull)
}

// burndown computes one sprint's burndown, ideal line, projection, scope
// changes and at-risk beads — bv's `--robot-burndown`.
func (s *Session) burndown(req []byte) ([]byte, error) {
	r, err := decodeSprintRequest(req)
	if err != nil {
		return nil, err
	}
	sprints, err := s.loadSprints(r.repo())
	if err != nil {
		return nil, err
	}
	sprint, err := resolveSprint(sprints, r.ID)
	if err != nil {
		return nil, err
	}

	// Under a scope the burndown counts only the sprint's beads inside it.
	v, err := s.view(r.scopeRequest)
	if err != nil {
		return nil, err
	}
	issues := v.issues
	now := robotNow()
	payload, total := burndownPayload(sprint, issues, now)
	// bv v0.30.0 runs the detector with the full readiness index and marks
	// each flagged bead's readiness.
	payload["at_risk"] = s.atRiskWithReadiness(sprint, v, r.NotReadyLabels, now)

	// Scope changes come from the sprint file's git history. As in bv, a
	// workspace that is not itself a repository root has none, and an
	// unreadable history is not a reason to fail the burndown.
	byID := make(map[string]model.Issue, len(issues))
	for _, issue := range issues {
		byID[issue.ID] = issue
	}
	if changes, err := sprintScopeChanges(s.workspaceRoot(), sprint, byID, now); err == nil && len(changes) > 0 {
		payload["scope_changes"] = changes
		payload["ideal_line"] = idealLineScoped(sprint, total, changes)
	}

	// bv v0.30.0 adds Graham's capacity bounds over the sprint's open beads.
	if capacity, err := s.sprintCapacity(sprint, r.scopeRequest, now); err != nil {
		return nil, err
	} else if capacity != nil {
		payload["capacity"] = capacity
	}

	// bv inlines the burndown under its robot envelope, so vbx does too. Its
	// data_hash is the unscoped one, as in every robot envelope since bv
	// v0.27.0.
	return s.envelope(payload, v.dataHash, v.scope, envelopeFull)
}

// burndownPayload is bv's calculateBurndownAt: everything except the scope
// changes, which need the repository. It returns the sprint's bead count too,
// which the scope-aware ideal line starts from.
func burndownPayload(sprint *model.Sprint, issues []model.Issue, now time.Time) (map[string]any, int) {
	byID := make(map[string]model.Issue, len(issues))
	for _, issue := range issues {
		byID[issue.ID] = issue
	}

	members := make([]model.Issue, 0, len(sprint.BeadIDs))
	for _, id := range sprint.BeadIDs {
		if issue, ok := byID[id]; ok {
			members = append(members, issue)
		}
	}

	total := len(members)
	completed := 0
	for _, issue := range members {
		if issue.Status == model.StatusClosed {
			completed++
		}
	}
	remaining := total - completed

	// A sprint without both dates has no days to count, rather than the
	// nonsense span between the zero time and a real date.
	totalDays, elapsedDays, remainingDays := 0, 0, 0
	if !sprint.StartDate.IsZero() && !sprint.EndDate.IsZero() {
		totalDays = sprintDays(sprint)
		elapsedDays, remainingDays = sprintProgress(sprint, now, totalDays)
	}

	idealRate := 0.0
	if totalDays > 0 {
		idealRate = float64(total) / float64(totalDays)
	}
	actualRate := 0.0
	if elapsedDays > 0 {
		actualRate = float64(completed) / float64(elapsedDays)
	}

	projected, onTrack := project(sprint, now, remaining, completed, elapsedDays, actualRate)

	payload := map[string]any{
		"sprint_id":        sprint.ID,
		"sprint_name":      sprint.Name,
		"start_date":       sprint.StartDate,
		"end_date":         sprint.EndDate,
		"total_days":       totalDays,
		"elapsed_days":     elapsedDays,
		"remaining_days":   remainingDays,
		"total_issues":     total,
		"completed_issues": completed,
		"remaining_issues": remaining,
		"ideal_burn_rate":  idealRate,
		"actual_burn_rate": actualRate,
		"on_track":         onTrack,
		"daily_points":     dailyBurndown(members, sprint, now, total),
		"ideal_line":       idealLine(sprint, total),
		// bv's own detector, over the whole bead set so a blocker outside the
		// sprint still counts. Always present: an empty list is a real answer
		// — nothing is at risk — not a missing one.
		"at_risk": analysis.DetectAtRisk(issues, sprint, now, analysis.DefaultAtRiskThresholds()),
	}
	// Absent rather than zero: with no progress there is no date to project,
	// and the epoch would read as a real prediction.
	if projected != nil {
		payload["projected_complete"] = projected
	}
	return payload, total
}

// sprintDays is the sprint's length in days, both ends inclusive.
func sprintDays(sprint *model.Sprint) int {
	return int(sprint.EndDate.Sub(sprint.StartDate).Hours()/24) + 1
}

// sprintProgress reports days elapsed and remaining, clamped to the sprint.
func sprintProgress(sprint *model.Sprint, now time.Time, totalDays int) (int, int) {
	switch {
	case now.Before(sprint.StartDate):
		return 0, totalDays
	case now.After(sprint.EndDate):
		return totalDays, 0
	default:
		elapsed := int(now.Sub(sprint.StartDate).Hours()/24) + 1
		return elapsed, totalDays - elapsed
	}
}

// project estimates the completion date at the observed rate.
func project(
	sprint *model.Sprint, now time.Time, remaining, completed, elapsedDays int, rate float64,
) (*time.Time, bool) {
	if rate > 0 && remaining > 0 {
		date := now.AddDate(0, 0, int(float64(remaining)/rate)+1)
		return &date, !date.After(sprint.EndDate)
	}
	if remaining == 0 {
		return nil, true
	}
	if elapsedDays > 0 && completed == 0 {
		// Time has passed and nothing has closed: there is no rate to
		// extrapolate, and claiming "on track" would be the wrong default.
		return nil, false
	}
	return nil, true
}

// dailyBurndown walks the sprint day by day up to today.
func dailyBurndown(
	members []model.Issue, sprint *model.Sprint, now time.Time, total int,
) []model.BurndownPoint {
	points := []model.BurndownPoint{}
	if sprint.StartDate.IsZero() || sprint.EndDate.IsZero() {
		return points
	}
	for day := sprint.StartDate; !day.After(sprint.EndDate) && !day.After(now); day = day.AddDate(0, 0, 1) {
		// Inclusive end-of-day, so a bead closed at 23:30 counts that day.
		dayEnd := day.Add(24*time.Hour - time.Second)
		done := 0
		for _, issue := range members {
			// Closed now *and* closed by then: a reopened bead keeps a stale
			// closed_at, and counting it would burn down work still open.
			if issue.Status == model.StatusClosed && issue.ClosedAt != nil && !issue.ClosedAt.After(dayEnd) {
				done++
			}
		}
		points = append(points, model.BurndownPoint{
			Date:      day,
			Remaining: total - done,
			Completed: done,
		})
	}
	return points
}

// idealLine is the straight run from the full backlog down to zero.
//
// No line is nil, which encodes as null, as bv's generateIdealLine returns
// it: an empty sprint — or a scope that leaves none of its beads — has no
// line to draw, and a flat zero would look like a sprint that finished
// before it began. The app decodes null as no points.
func idealLine(sprint *model.Sprint, total int) []model.BurndownPoint {
	if total == 0 {
		return nil
	}
	return idealLineScoped(sprint, total, nil)
}

// idealLineScoped is bv's generateIdealLineScoped: the ideal line made
// scope-aware. At each scope-change date the remaining count moves by the
// beads added or removed, and the trajectory re-linearises from that day's
// remaining count to zero at the sprint end — so a mid-sprint addition shows
// as a change of slope rather than as a misleading "behind schedule" gap.
// Without events it is the plain straight line, exactly as bv draws it.
func idealLineScoped(sprint *model.Sprint, total int, events []scopeChange) []model.BurndownPoint {
	// An undated sprint has no line either: nil, as bv's is.
	if sprint.StartDate.IsZero() || sprint.EndDate.IsZero() {
		return nil
	}
	totalDays := sprintDays(sprint)
	if totalDays <= 0 {
		return nil
	}
	points := []model.BurndownPoint{}
	dayOf := func(t time.Time) int {
		return int(t.Sub(sprint.StartDate).Hours() / 24)
	}
	// Net scope change per sprint day. A change on or before the first day
	// is part of the starting scope; one after the end is not part of the
	// plan at all.
	delta := map[int]int{}
	initial := total
	for _, event := range events {
		change := 0
		switch event.Action {
		case scopeAdded:
			change = 1
		case scopeRemoved:
			change = -1
		}
		day := dayOf(event.Date)
		if day <= 0 || day > totalDays {
			continue
		}
		delta[day] += change
		initial -= change
	}
	if initial < 0 {
		initial = 0
	}

	// Each segment burns linearly from segRemaining at segStart to zero at
	// the sprint end, with the same truncating arithmetic as the plain line,
	// so a sprint whose events all fall outside the window draws the
	// identical line.
	segStart, segRemaining := 0, initial
	idealAt := func(day int) int {
		daysLeft := totalDays - segStart
		if daysLeft <= 0 {
			return segRemaining
		}
		perDay := float64(segRemaining) / float64(daysLeft)
		remaining := segRemaining - int(float64(day-segStart)*perDay)
		if remaining < 0 {
			remaining = 0
		}
		return remaining
	}
	for i := 0; i <= totalDays; i++ {
		if d, ok := delta[i]; ok && d != 0 && i > 0 {
			segRemaining = idealAt(i) + d
			if segRemaining < 0 {
				segRemaining = 0
			}
			segStart = i
		}
		remaining := idealAt(i)
		points = append(points, model.BurndownPoint{
			Date:      sprint.StartDate.AddDate(0, 0, i),
			Remaining: remaining,
			Completed: total - remaining,
		})
	}
	return points
}

// sprintCapacity is the `capacity` block bv v0.30.0 puts on --robot-burndown:
// Graham's bounds over the sprint's open beads, analysed over the graph the
// scope selected from with the scope's candidates as the only sprint members,
// as the plan's is. Nil — the field absent — when no member is open work.
func (s *Session) sprintCapacity(sprint *model.Sprint, sc scopeRequest, now time.Time) (*analysis.PlanCapacity, error) {
	g, err := s.graphScopeFor(sc)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]model.Issue, len(g.issues))
	for _, issue := range g.issues {
		byID[issue.ID] = issue
	}
	open := make([]model.Issue, 0, len(sprint.BeadIDs))
	seen := make(map[string]bool, len(sprint.BeadIDs))
	for _, id := range sprint.BeadIDs {
		if seen[id] || (g.candidates != nil && !g.candidates[id]) {
			continue
		}
		seen[id] = true
		if issue, ok := byID[id]; ok && isPlannable(issue) {
			open = append(open, issue)
		}
	}
	if len(open) == 0 {
		return nil, nil
	}
	an := g.analyzer(s.readinessIndex())
	defer s.pinClock(an)()
	return planCapacity(open, g.velocityOrIssues(), planStats(an, g.issues), g.candidates, now), nil
}
