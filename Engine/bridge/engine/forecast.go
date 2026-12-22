package engine

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
)

// Forecast: bv 0.26.0's --robot-forecast, whose handler (robot_registry.go)
// is unexported in cmd/bv and is reproduced here. The estimate itself is bv's
// analysis.EstimateETAForIssue, called rather than copied.
//
// The `eta` method is the app's single-bead estimate over every bead; this is
// the robot command, which forecasts over the scope:
//
//   - The analysis is bv's RobotContext.Analyzer: a fresh analyzer over the
//     scope's issues, with the source-wide readiness and the scope's
//     candidates, analysed in full at the pinned clock.
//   - The targets are the candidates, narrowed by --forecast-label (an exact
//     label) and --forecast-sprint (the sprint's beads). `all` forecasts every
//     target that is not closed; an id forecasts that bead, and one outside
//     the targets is bv's "not found in selected forecast scope".
//   - The envelope hashes the scope's issues, as bv's EnvelopeWithHash does
//     here, rather than carrying the unscoped hash.

type forecastRequest struct {
	// Target is a bead id, or "all".
	Target string `json:"target"`
	Agents int    `json:"agents"`
	// Label and Sprint are bv's --forecast-label and --forecast-sprint:
	// filters on the targets, distinct from the scope's --label.
	ForecastLabel  string `json:"forecast_label"`
	ForecastSprint string `json:"forecast_sprint"`
	// MaxResults is --robot-max-results: the most forecasts `all` returns.
	MaxResults int `json:"max_results"`
	// NotReadyLabels is bv's opt-in not-ready label-class (--robot-not-ready-labels).
	NotReadyLabels string `json:"not_ready_labels"`
	// IncludeInactive is bv's --robot-include-inactive: templates, pinned and
	// ephemeral beads are forecast too.
	IncludeInactive bool `json:"include_inactive"`
	scopeRequest
}

// forecastSummary is bv's ForecastSummary, present for more than one forecast.
type forecastSummary struct {
	TotalMinutes int     `json:"total_minutes"`
	TotalDays    float64 `json:"total_days"`
	// The Graham bounds are bv v0.30.0's: the makespan of the forecast beads
	// with the request's agents, absent when nothing is left to schedule.
	CriticalPathMinutes   int       `json:"critical_path_minutes,omitempty"`
	CriticalPathIDs       []string  `json:"critical_path_ids,omitempty"`
	VelocityMinutesPerDay float64   `json:"velocity_minutes_per_day,omitempty"`
	ParallelizablePct     *float64  `json:"parallelizable_pct,omitempty"`
	GrahamMinDays         float64   `json:"graham_min_days,omitempty"`
	GrahamMaxDays         float64   `json:"graham_max_days,omitempty"`
	EstimatedDays         float64   `json:"estimated_days,omitempty"`
	AvgConfidence         float64   `json:"avg_confidence"`
	EarliestETA           time.Time `json:"earliest_eta"`
	LatestETA             time.Time `json:"latest_eta"`
}

func (s *Session) forecast(req []byte) ([]byte, error) {
	var r forecastRequest
	if err := decodeInto(req, &r); err != nil {
		return nil, err
	}
	if r.Target == "" {
		return nil, fmt.Errorf("forecast requires a \"target\": a bead id or \"all\"")
	}
	v, err := s.view(r.scopeRequest)
	if err != nil {
		return nil, err
	}
	// bv v0.27.0 forecasts over the graph the scope selected from
	// (GraphIssues, GraphAnalyzer), with the scope's candidates reporting.
	g, err := s.graphScopeFor(r.scopeRequest)
	if err != nil {
		return nil, err
	}
	now := robotNow()
	analyzer := g.analyzer(s.readinessIndex())
	analyzer.SetNow(now)
	stats := analyzer.Analyze()

	label := strings.TrimSpace(r.ForecastLabel) != ""
	var sprintBeads map[string]bool
	if strings.TrimSpace(r.ForecastSprint) != "" {
		// bv treats an unreadable sprint file as one without the sprint.
		sprints, _ := s.loadSprints(r.repo())
		for _, sprint := range sprints {
			if sprint.ID == r.ForecastSprint {
				sprintBeads = make(map[string]bool, len(sprint.BeadIDs))
				for _, id := range sprint.BeadIDs {
					sprintBeads[id] = true
				}
				break
			}
		}
		if sprintBeads == nil {
			return nil, fmt.Errorf("Sprint not found: %s", r.ForecastSprint)
		}
	}

	targets := make([]model.Issue, 0, len(g.issues))
	for _, issue := range g.issues {
		if !analyzer.IsCandidate(issue.ID) {
			continue
		}
		// Case-insensitive and blind to surrounding space, as
		// --capacity-label's is, since bv v0.27.0.
		if label && !hasLabel(issue, strings.TrimSpace(r.ForecastLabel)) {
			continue
		}
		if sprintBeads != nil && !sprintBeads[issue.ID] {
			continue
		}
		targets = append(targets, issue)
	}

	etaIssues := g.velocityOrIssues()
	agents := r.Agents
	if agents <= 0 {
		agents = 1
	}
	forecasts := make([]analysis.ETAEstimate, 0)
	// issueByID is every bead a forecast was drawn for, which is what
	// annotates it and what the summary's schedule is made of.
	issueByID := make(map[string]model.Issue, len(targets))
	if r.Target == "all" {
		etaContext := analysis.NewETAContext(etaIssues, &stats, now)
		for _, issue := range targets {
			// bv forecasts only work still to do: not closed, not a
			// tombstone, not a template, pinned or ephemeral bead — unless
			// --robot-include-inactive asks for those.
			if issue.Status.IsClosed() || issue.Status.IsTombstone() {
				continue
			}
			if !r.IncludeInactive && (issue.IsTemplate || issue.Pinned || issue.Status == model.StatusPinned || issue.Ephemeral) {
				continue
			}
			issueByID[issue.ID] = issue
			forecasts = append(forecasts, etaContext.EstimateForIssue(issue, agents))
		}
		sort.Slice(forecasts, func(i, j int) bool {
			if !forecasts[i].ETADate.Equal(forecasts[j].ETADate) {
				return forecasts[i].ETADate.Before(forecasts[j].ETADate)
			}
			return forecasts[i].IssueID < forecasts[j].IssueID
		})
		if r.MaxResults > 0 && len(forecasts) > r.MaxResults {
			forecasts = forecasts[:r.MaxResults]
		}
	} else {
		selected := false
		for _, issue := range targets {
			if issue.ID == r.Target {
				selected = true
				issueByID[issue.ID] = issue
				break
			}
		}
		if !selected {
			return nil, fmt.Errorf("Issue not found in selected forecast scope: %s", r.Target)
		}
		eta, err := analysis.EstimateETAForIssue(etaIssues, &stats, r.Target, agents, now)
		if err != nil {
			return nil, fmt.Errorf("Error: %v", err)
		}
		forecasts = append(forecasts, eta)
	}

	// bv v0.30.0 annotates each forecast with its bead's status, priority and
	// readiness: whether it can be claimed now, and the authority-gated
	// actions that go with it.
	readiness := s.readinessWithLabels(r.NotReadyLabels)
	historical := v.asOf != nil
	claimsProven := s.claimsProven()
	for i := range forecasts {
		issue, ok := issueByID[forecasts[i].IssueID]
		if !ok {
			continue
		}
		forecasts[i].Status = string(issue.Status)
		priority := issue.Priority
		forecasts[i].Priority = &priority
		forecasts[i].Claimable, forecasts[i].NotReady, forecasts[i].Actions =
			annotateReadiness(issue, readiness, now, historical, claimsProven)
	}

	output := map[string]any{
		"agents":         agents,
		"forecast_count": len(forecasts),
		"forecasts":      forecasts,
	}
	if summary := summariseForecasts(forecasts); summary != nil {
		addForecastBounds(summary, forecasts, issueByID, etaIssues, &stats, agents, now, analyzer.IsCandidate)
		output["summary"] = summary
	}
	filters := map[string]string{}
	if label {
		filters["label"] = r.ForecastLabel
	}
	if sprintBeads != nil {
		filters["sprint"] = r.ForecastSprint
	}
	if len(filters) > 0 {
		output["filters"] = filters
	}
	return s.envelope(output, v.dataHash, v.scope, envelopeFull)
}

// addForecastBounds is bv v0.30.0's Graham bounds on the summary: the
// forecast beads scheduled over the agents, the critical path kept to the
// scope's candidates, and the figures rounded as bv rounds them. Nothing is
// added when the schedule has no work in it.
func addForecastBounds(
	summary *forecastSummary, forecasts []analysis.ETAEstimate, issueByID map[string]model.Issue,
	etaIssues []model.Issue, stats *analysis.GraphStats, agents int, now time.Time,
	isCandidate func(string) bool,
) {
	emitted := make([]model.Issue, 0, len(forecasts))
	for _, forecast := range forecasts {
		if issue, ok := issueByID[forecast.IssueID]; ok {
			emitted = append(emitted, issue)
		}
	}
	if len(emitted) == 0 {
		return
	}
	graham := analysis.ComputeGrahamBounds(emitted, etaIssues, stats, agents, now)
	if graham.TotalMinutes <= 0 {
		return
	}
	parallel := float64(max(0, graham.TotalMinutes-graham.CriticalPathMinutes)) / float64(graham.TotalMinutes) * 100.0
	var chain []string
	for _, id := range graham.CriticalPathIDs {
		if isCandidate(id) {
			chain = append(chain, id)
		}
	}
	summary.CriticalPathMinutes = graham.CriticalPathMinutes
	summary.CriticalPathIDs = chain
	summary.VelocityMinutesPerDay = math.Round(graham.VelocityMinutesPerDay*100) / 100
	rounded := math.Round(parallel*10) / 10
	summary.ParallelizablePct = &rounded
	summary.GrahamMinDays = math.Round(graham.GrahamMinDays*100) / 100
	summary.GrahamMaxDays = math.Round(graham.GrahamMaxDays*100) / 100
	summary.EstimatedDays = summary.GrahamMaxDays
}

// summariseForecasts is bv's summary: totals and the ETA span, only when
// there is more than one forecast to summarise.
func summariseForecasts(forecasts []analysis.ETAEstimate) *forecastSummary {
	if len(forecasts) <= 1 {
		return nil
	}
	totalMinutes := 0
	totalConfidence := 0.0
	earliest, latest := forecasts[0].ETADate, forecasts[0].ETADate
	for _, forecast := range forecasts {
		totalMinutes += forecast.EstimatedMinutes
		totalConfidence += forecast.Confidence
		if forecast.ETADate.Before(earliest) {
			earliest = forecast.ETADate
		}
		if forecast.ETADate.After(latest) {
			latest = forecast.ETADate
		}
	}
	return &forecastSummary{
		TotalMinutes:  totalMinutes,
		TotalDays:     float64(totalMinutes) / (60.0 * 8.0),
		AvgConfidence: totalConfidence / float64(len(forecasts)),
		EarliestETA:   earliest,
		LatestETA:     latest,
	}
}
