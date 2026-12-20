package engine

import (
	"sort"
	"strings"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
)

// Capacity: how long the open work takes with N agents.
//
// Ported from bv v0.26.0's handleRobotCapacity and longestCapacityChain
// (cmd/bv/robot_registry.go), which are unexported. The per-bead estimate is
// bv's own analysis.EstimateETAForIssue and readiness is the analyzer's
// ReadinessIndex, both called rather than copied.
//
// bv takes two labels, and so does the request:
//
//   - `label` is the global --label scope (Session.view): the label's subgraph
//     is analysed, and only its core beads are candidates.
//   - `capacity_label` is --capacity-label, a filter over those candidates:
//     an exact, case-sensitive match on one of the bead's labels. A blank one
//     filters nothing.

type capacityRequest struct {
	Agents int `json:"agents"`
	scopeRequest
	CapacityLabel string `json:"capacity_label"`
	// NotReadyLabels is bv's opt-in not-ready label-class (--robot-not-ready-labels).
	NotReadyLabels string `json:"not_ready_labels"`
	// IncludeInactive is bv's --robot-include-inactive: templates, pinned and
	// ephemeral beads count as work too.
	IncludeInactive bool `json:"include_inactive"`
}

// capacityBottleneck is bv's bottleneck row, field for field.
type capacityBottleneck struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	BlocksCount int      `json:"blocks_count"`
	Blocks      []string `json:"blocks,omitempty"`
	// Claimable, NotReady and Actions are bv v0.30.0's readiness fields.
	Claimable bool                `json:"claimable"`
	NotReady  bool                `json:"not_ready,omitempty"`
	Actions   *model.IssueActions `json:"actions,omitempty"`
}

// capacityPayload is bv's output struct without its envelope. The omitempty
// tags are bv's: an empty selection carries no critical path, actionable list
// or bottlenecks, and an unfiltered run no label.
type capacityPayload struct {
	Agents                int                  `json:"agents"`
	Label                 string               `json:"label,omitempty"`
	OpenIssueCount        int                  `json:"open_issue_count"`
	TotalMinutes          int                  `json:"total_minutes"`
	TotalDays             float64              `json:"total_days"`
	SerialMinutes         int                  `json:"serial_minutes"`
	ParallelMinutes       int                  `json:"parallel_minutes"`
	ParallelizablePct     float64              `json:"parallelizable_pct"`
	EstimatedDays         float64              `json:"estimated_days"`
	CriticalPathMinutes   int                  `json:"critical_path_minutes"`
	VelocityMinutesPerDay float64              `json:"velocity_minutes_per_day"`
	GrahamMinDays         float64              `json:"graham_min_days"`
	GrahamMaxDays         float64              `json:"graham_max_days"`
	CriticalPathLen       int                  `json:"critical_path_length"`
	CriticalPath          []string             `json:"critical_path"`
	ActionableCount       int                  `json:"actionable_count"`
	ClaimableCount        int                  `json:"claimable_count"`
	Actionable            []string             `json:"actionable"`
	Bottlenecks           []capacityBottleneck `json:"bottlenecks,omitempty"`
}

func (s *Session) capacity(req []byte) ([]byte, error) {
	var r capacityRequest
	if err := decodeInto(req, &r); err != nil {
		return nil, err
	}
	agents := 1
	if r.Agents > 0 {
		agents = r.Agents
	}
	filter := strings.TrimSpace(r.CapacityLabel)

	v, err := s.view(r.scopeRequest)
	if err != nil {
		return nil, err
	}
	// bv v0.27.0 analyses the graph the scope selected from, with the scope's
	// candidates reporting (GraphIssues, GraphAnalyzer), not the selection alone.
	g, err := s.graphScopeFor(r.scopeRequest)
	if err != nil {
		return nil, err
	}
	analyzer, stats := v.analyzer, v.stats
	if v.scoped() {
		analyzer, stats = s.analyseGraph(g)
	}
	// bv runs the full analysis here whatever else is configured, because the
	// estimate's depth factor reads the critical-path score, a Phase-2
	// metric. A session that skips Phase 2 has none, so it analyses afresh
	// rather than estimating every bead as if it had no depth.
	if s.config.SkipPhase2 {
		full := analysis.NewAnalyzer(g.issues).Analyze()
		stats = &full
	} else if stats != nil {
		stats.WaitForPhase2()
	}

	release := s.pinClock(analyzer)
	defer release()
	now := analyzer.Now()

	targets := make([]model.Issue, 0, len(g.issues))
	for _, issue := range g.issues {
		if !analyzer.IsCandidate(issue.ID) {
			continue
		}
		if filter != "" && !hasLabel(issue, filter) {
			continue
		}
		targets = append(targets, issue)
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].ID < targets[j].ID })

	// bv v0.27.0 leaves out the beads that are not work to do: templates and
	// pinned ones, unless --robot-include-inactive asks for them.
	open := make([]model.Issue, 0, len(targets))
	inScope := make(map[string]bool, len(targets))
	for _, issue := range targets {
		if issue.Status.IsClosed() || issue.Status.IsTombstone() {
			continue
		}
		if !r.IncludeInactive && (issue.IsTemplate || issue.Pinned || issue.Status == model.StatusPinned || issue.Ephemeral) {
			continue
		}
		inScope[issue.ID] = true
		open = append(open, issue)
	}

	// Readiness keeps the full-source gates; the bottlenecks use only
	// distinct blocking edges between open beads in the selection.
	blocks := map[string][]string{}
	for _, issue := range open {
		seen := map[string]bool{}
		for _, dep := range issue.Dependencies {
			if dep == nil || !dep.Type.IsBlocking() || dep.DependsOnID == issue.ID || seen[dep.DependsOnID] {
				continue
			}
			if inScope[dep.DependsOnID] {
				seen[dep.DependsOnID] = true
				blocks[dep.DependsOnID] = append(blocks[dep.DependsOnID], issue.ID)
			}
		}
	}

	readiness := analyzer.Readiness()
	if labels := notReadyLabels(r.NotReadyLabels); len(labels) > 0 && readiness != nil {
		readiness = readiness.WithNotReadyLabels(labels)
	}
	historical := v.asOf != nil
	claimsProven := s.claimsProven()
	actionable := []string{}
	claimable := 0
	for _, issue := range open {
		if readiness.Ready(issue.ID, now) {
			actionable = append(actionable, issue.ID)
		}
		if !historical && claimsProven && readiness.Claimable(issue.ID, now) {
			claimable++
		}
	}

	// Graham's bounds are bv v0.27.0's: the longest weighted chain, not the
	// longest in steps, and the estimate is clamped to the bounds.
	graham := analysis.ComputeGrahamBounds(open, g.velocityOrIssues(), stats, agents, now)
	totalMinutes := graham.TotalMinutes
	serialMinutes := graham.CriticalPathMinutes
	chain := graham.CriticalPathIDs
	if chain == nil {
		chain = []string{}
	}
	parallelMinutes := totalMinutes - serialMinutes
	parallelPct := 0.0
	if totalMinutes > 0 {
		parallelPct = float64(parallelMinutes) / float64(totalMinutes) * 100
	}
	velocity := graham.VelocityMinutesPerDay
	if velocity <= 0 {
		velocity = 60.0 * 8.0
	}
	estimatedDays := (float64(serialMinutes) + float64(parallelMinutes)/float64(agents)) / velocity
	if len(open) > 0 {
		estimatedDays = max(estimatedDays, graham.GrahamMinDays)
		estimatedDays = min(estimatedDays, graham.GrahamMaxDays)
	}

	bottlenecks := []capacityBottleneck{}
	for _, issue := range open {
		if len(blocks[issue.ID]) > 1 {
			isClaimable, isNotReady, actions := annotateReadiness(issue, readiness, now, historical, claimsProven)
			bottlenecks = append(bottlenecks, capacityBottleneck{
				ID: issue.ID, Title: issue.Title,
				BlocksCount: len(blocks[issue.ID]), Blocks: blocks[issue.ID],
				Claimable: isClaimable, NotReady: isNotReady, Actions: actions,
			})
		}
	}
	sort.Slice(bottlenecks, func(i, j int) bool {
		if bottlenecks[i].BlocksCount == bottlenecks[j].BlocksCount {
			return bottlenecks[i].ID < bottlenecks[j].ID
		}
		return bottlenecks[i].BlocksCount > bottlenecks[j].BlocksCount
	})
	if len(bottlenecks) > 5 {
		bottlenecks = bottlenecks[:5]
	}

	// Since bv v0.27.0 every robot envelope carries the unscoped data hash,
	// the label's subgraph and a recipe's selection included; scope_hash is
	// what tells the scopes apart.
	hash := v.dataHash
	payload := capacityPayload{
		Agents:                agents,
		Label:                 filter,
		OpenIssueCount:        len(open),
		TotalMinutes:          totalMinutes,
		TotalDays:             float64(totalMinutes) / (60.0 * 8.0),
		SerialMinutes:         serialMinutes,
		ParallelMinutes:       parallelMinutes,
		ParallelizablePct:     parallelPct,
		EstimatedDays:         estimatedDays,
		CriticalPathMinutes:   graham.CriticalPathMinutes,
		VelocityMinutesPerDay: graham.VelocityMinutesPerDay,
		GrahamMinDays:         graham.GrahamMinDays,
		GrahamMaxDays:         graham.GrahamMaxDays,
		CriticalPathLen:       len(chain),
		CriticalPath:          chain,
		ActionableCount:       len(actionable),
		ClaimableCount:        claimable,
		Actionable:            actionable,
		Bottlenecks:           bottlenecks,
	}
	return s.envelope(payload, hash, v.scope, envelopeFull)
}

// hasLabel is --capacity-label's match since bv v0.27.0: case-insensitive
// and blind to surrounding space.
func hasLabel(issue model.Issue, label string) bool {
	for _, l := range issue.Labels {
		if strings.EqualFold(strings.TrimSpace(l), label) {
			return true
		}
	}
	return false
}
