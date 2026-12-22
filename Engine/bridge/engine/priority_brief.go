package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/agents"
	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/export"
	"github.com/Dicklesworthstone/beads_viewer/pkg/hooks"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
)

// priorityBriefRequest is bv's --priority-brief with the flags it reads: the
// global scope, --robot-max-results, --robot-include-inactive,
// --robot-history-timeout-ms, --diff-since and the export hooks' two
// modifiers. The embedded triage request carries the first four.
type priorityBriefRequest struct {
	triageRequest
	// Path is the Markdown file to write. Empty returns the brief without
	// writing, for a caller that saves it through its own panel.
	Path string `json:"path"`
	// DiffSince is bv's --diff-since beside the brief: the "Changes since"
	// section.
	DiffSince string `json:"diff_since"`
	// ForceFullAnalysis is bv's --force-full-analysis.
	ForceFullAnalysis bool `json:"force_full_analysis"`
	// HooksDir, TrustHooks and HookEnv are as for export_report.
	HooksDir   string   `json:"hooks_dir"`
	TrustHooks string   `json:"trust_hooks"`
	HookEnv    []string `json:"hook_env"`
}

type priorityBriefPayload struct {
	Content        string `json:"content"`
	Path           string `json:"path,omitempty"`
	IssueCount     int    `json:"issue_count"`
	HookPreOutput  string `json:"hook_pre_output,omitempty"`
	HookPostOutput string `json:"hook_post_output,omitempty"`
	HookError      string `json:"hook_error,omitempty"`
}

// priorityBrief renders the Markdown brief bv's --priority-brief writes: a
// triage with every report's decision intel beside it. The rendering is bv's
// own export.GeneratePriorityBriefFromTriageJSON; what is reproduced here is
// the assembly cmd/bv keeps unexported.
func (s *Session) priorityBrief(req []byte) ([]byte, error) {
	var r priorityBriefRequest
	if err := decodeInto(req, &r); err != nil {
		return nil, err
	}
	v, err := s.view(r.scopeRequest)
	if err != nil {
		return nil, err
	}
	g, err := s.graphScopeFor(r.scopeRequest)
	if err != nil {
		return nil, err
	}
	plan, err := s.triagePlan(r.triageRequest, v, g)
	if err != nil {
		return nil, err
	}
	v = plan.view

	now := robotNow()
	var payload priorityBriefPayload
	var executor *hooks.Executor
	if r.Path != "" {
		hooksDir := ""
		if s.config.ExportHooks {
			hooksDir = r.HooksDir
			if hooksDir == "" {
				hooksDir, _ = os.Getwd()
			}
		}
		var pre strings.Builder
		executor, err = hooks.RunHooks(hooksDir, hooks.ExportContext{
			ExportPath:   r.Path,
			ExportFormat: "markdown",
			IssueCount:   len(s.issuesForBrief()),
			Timestamp:    now,
		}, !s.config.ExportHooks, hooks.ExecutionOptions{TrustDigest: r.TrustHooks, AllowEnv: r.HookEnv})
		if err != nil {
			return nil, err
		}
		if executor != nil {
			executor.SetLogger(func(msg string) { fmt.Fprintf(&pre, "  → %s\n", msg) })
			if err := executor.RunPreExport(); err != nil {
				payload.HookPreOutput = pre.String()
				payload.HookError = fmt.Sprintf("pre-export hook failed: %v", err)
				return json.Marshal(payload)
			}
			payload.HookPreOutput = pre.String()
		}
	}

	triage, drifted := s.briefTriageResult(r, g, plan, false, now)
	triageJSON, err := json.Marshal(triage)
	if err != nil {
		return nil, fmt.Errorf("marshaling triage data: %w", err)
	}
	config := s.briefConfig(r, v, g, plan, drifted, now)
	if r.DiffSince != "" {
		scoped, err := s.scopedDiff(r.DiffSince, r.scopeRequest)
		if err != nil {
			return nil, fmt.Errorf("Error computing diff since %s: %w", r.DiffSince, err)
		}
		config.Diff = scoped.diff
		config.DiffSince = r.DiffSince
	}
	brief, err := export.GeneratePriorityBriefFromTriageJSON(triageJSON, config)
	if err != nil {
		return nil, fmt.Errorf("Error generating priority brief: %w", err)
	}
	if !s.claimsProven() {
		brief = "> Readiness is provisional because source data is incomplete or stale. Restore the affected sources before claiming work.\n\n" + brief
	}

	payload.Content = brief
	payload.IssueCount = len(g.issues)
	if r.Path != "" {
		if err := export.SafeWriteOutput(r.Path, []byte(brief), 0o644); err != nil {
			return nil, fmt.Errorf("Error writing priority brief: %w", err)
		}
		payload.Path = r.Path
		if executor != nil {
			var post strings.Builder
			executor.SetLogger(func(msg string) { fmt.Fprintf(&post, "  → %s\n", msg) })
			postErr := executor.RunPostExport()
			if len(executor.Results()) > 0 {
				fmt.Fprintln(&post, executor.Summary())
			}
			payload.HookPostOutput = post.String()
			if postErr != nil {
				payload.HookError = fmt.Sprintf("Error: %v (export written to %s)", postErr, r.Path)
			}
		}
	}
	return json.Marshal(payload)
}

// briefTriageResult is the triage both briefs render from: bv's full-config
// triage of the scope, with its git history, its unproven claims gated and
// the drift alerts merged in. groups adds the by-track and by-label
// groupings and the feedback weights, as --agent-brief asks for them.
func (s *Session) briefTriageResult(
	r priorityBriefRequest, g graphScope, plan triageRun, groups bool, now time.Time,
) (analysis.TriageResult, *driftRun) {
	opts := plan.options(s, r.triageRequest)
	opts.UseFastConfig = false
	opts.SeedDataHash = ""
	opts.ActionableOnly = !r.IncludeInactive
	opts.ForceFullAnalysis = r.ForceFullAnalysis
	opts.GroupByTrack = groups
	opts.GroupByLabel = groups
	historyStatus := ""
	if hasOpenIssues(plan.historyIssues, g.candidates) {
		if gated, refused := s.triageHistoryGate(); refused {
			historyStatus = gated
		} else {
			report, status := s.boundedHistoryWithin(
				plan.historyIssues, triageHistoryLimit, historyTimeout(r.HistoryTimeoutMs))
			opts.History = report
			historyStatus = status
		}
	}
	triage := analysis.ComputeTriageWithOptionsAndTime(plan.graph, opts, now)
	triage.Meta.HistoryStatus = historyStatus
	if !s.claimsProven() {
		suppressUnprovenTriageClaims(&triage)
	}
	// --agent-brief's drift is measured by an analyzer carrying the
	// feedback weights; the priority brief's by one without.
	var weights *analysis.Weights
	if groups {
		weights = s.feedbackWeights()
	}
	if groups && plan.root != "" {
		// --agent-brief measures its drift over its dispatch context, which
		// under a --graph-root is the subgraph itself, not the whole graph
		// with the candidates narrowed to it (vbx-i8ak).
		sc := r.scopeRequest
		sc.GraphRoot = plan.root
		run, err := s.computeDriftNarrowed(sc, false, nil, weights)
		if err != nil || run == nil || run.result == nil {
			return triage, nil
		}
		mergeDriftAlerts(&triage, run.result.Alerts)
		return triage, run
	}
	drifted := s.attachDriftAlerts(&triage, r.triageRequest, plan, weights)
	return triage, drifted
}

// briefConfig is the priority brief's configuration: the limits
// --robot-max-results sets and bv's executive data over the scope.
func (s *Session) briefConfig(
	r priorityBriefRequest, v robotView, g graphScope, plan triageRun, drifted *driftRun, now time.Time,
) export.PriorityBriefConfig {
	config := export.DefaultPriorityBriefConfig()
	config.DataHash = v.dataHash
	if r.MaxResults > 0 {
		config.MaxRecommendations = r.MaxResults
		if r.MaxResults < config.MaxQuickWins {
			config.MaxQuickWins = r.MaxResults
		}
		if r.MaxResults < config.MaxBlockers {
			config.MaxBlockers = r.MaxResults
		}
	}
	// Under a --graph-root bv's context holds the subgraph (unless a recipe
	// kept its topology), and measures velocity over the root's descendants.
	exec := g
	if plan.root != "" {
		exec.issues = plan.historyIssues
		exec.velocity = plan.velocity
	}
	s.priorityBriefExecutiveData(&config, exec, drifted, r, now)
	return config
}

func (s *Session) issuesForBrief() []model.Issue {
	issues, _, _ := s.snapshot()
	return issues
}

// priorityBriefExecutiveData is bv's populatePriorityBriefExecutiveData: the
// capacity, the priority recommendations, the advanced insights, the hygiene
// suggestions, the label cascades, the cross-repo flow, the active sprint and
// the baseline drift, each over the beads the scope shows.
func (s *Session) priorityBriefExecutiveData(
	config *export.PriorityBriefConfig, g graphScope, drifted *driftRun, r priorityBriefRequest, now time.Time,
) {
	graphIssues := g.issues
	if len(graphIssues) == 0 {
		return
	}
	velocity := g.velocityOrIssues()
	if len(velocity) == 0 {
		velocity = graphIssues
	}
	analyzer := g.analyzer(s.readinessIndex())
	analyzer.SetNow(now)
	if w := s.feedbackWeights(); w != nil {
		analyzer.SetWeights(*w)
	}
	if r.ForceFullAnalysis {
		full := analysis.FullAnalysisConfig()
		analyzer.SetConfig(&full)
	}
	stats := analyzer.Analyze()

	visible := make(map[string]bool, len(graphIssues))
	open := make([]model.Issue, 0, len(graphIssues))
	for _, iss := range graphIssues {
		if g.candidates != nil && !g.candidates[iss.ID] {
			continue
		}
		visible[iss.ID] = true
		if !iss.Status.IsClosed() && !iss.Status.IsTombstone() && !iss.IsTemplate &&
			!iss.Pinned && iss.Status != model.StatusPinned && !iss.Ephemeral {
			open = append(open, iss)
		}
	}

	if len(open) > 0 {
		g1 := analysis.ComputeGrahamBounds(open, velocity, &stats, 1, now.UTC())
		if g1.TotalMinutes > 0 {
			g2 := analysis.ComputeGrahamBounds(open, velocity, &stats, 2, now.UTC())
			g4 := analysis.ComputeGrahamBounds(open, velocity, &stats, 4, now.UTC())
			parallel := float64(max(0, g1.TotalMinutes-g1.CriticalPathMinutes)) / float64(g1.TotalMinutes) * 100.0
			var critical []string
			for _, id := range g1.CriticalPathIDs {
				if visible[id] {
					critical = append(critical, id)
				}
			}
			config.GlobalCapacity = &export.PriorityBriefCapacity{
				OpenCount:           len(open),
				TotalMinutes:        g1.TotalMinutes,
				CriticalPathMinutes: g1.CriticalPathMinutes,
				ParallelizablePct:   parallel,
				Days1Agent:          g1.GrahamMinDays,
				Days2AgentsMin:      g2.GrahamMinDays,
				Days2AgentsMax:      g2.GrahamMaxDays,
				Days4AgentsMin:      g4.GrahamMinDays,
				Days4AgentsMax:      g4.GrahamMaxDays,
				CriticalPathIDs:     critical,
			}
		}
	}

	limit := 5
	if r.MaxResults > 0 {
		limit = r.MaxResults
	}
	config.MaxPriorityAlerts = limit
	config.MaxCycleBreaks = limit
	config.MaxSuggestions = limit
	config.MaxLabelCascades = limit

	mode := analysis.SelectionReadyLeaf
	if r.IncludeInactive {
		mode = analysis.SelectionAllScopedCandidates
	}
	eligible := analyzer.CandidateIssueSet(mode)
	byID := make(map[string]model.Issue, len(graphIssues))
	for _, iss := range graphIssues {
		byID[iss.ID] = iss
	}
	claimsProven := s.claimsProven()
	for _, rec := range analyzer.GenerateRecommendationsFromStats(&stats, analysis.DefaultThresholds()) {
		if visible[rec.IssueID] && eligible[rec.IssueID] {
			iss, ok := byID[rec.IssueID]
			attachPriorityRecommendationAction(&rec, iss, ok, false, claimsProven)
			config.PriorityRecommendations = append(config.PriorityRecommendations, rec)
			if len(config.PriorityRecommendations) >= limit {
				break
			}
		}
	}

	adv := analysis.DefaultAdvancedInsightsConfig()
	adv.TopKSetLimit = limit
	adv.ParallelCutLimit = limit
	adv.KPathsLimit = limit
	adv.CycleBreakLimit = limit
	if cycles := stats.Cycles(); len(cycles) > 0 && g.candidates != nil {
		edges := 0
		for _, c := range cycles {
			edges += len(c)
		}
		adv.CycleBreakLimit = max(limit, edges)
	}
	if ins := analyzer.GenerateAdvancedInsightsFromStats(&stats, adv); ins != nil {
		if ins.CycleBreak != nil {
			if !claimsProven {
				for i := range ins.CycleBreak.Suggestions {
					c := &ins.CycleBreak.Suggestions[i]
					c.Action, c.ActionCommand = nil, ""
					c.ActionUnavailableReason = "source authority is incomplete or stale"
				}
			}
			for _, cb := range ins.CycleBreak.Suggestions {
				if visible[cb.EdgeFrom] && visible[cb.EdgeTo] {
					config.CycleBreaks = append(config.CycleBreaks, cb)
					if len(config.CycleBreaks) >= limit {
						break
					}
				}
			}
		}
		if ins.TopKSet != nil {
			for _, item := range ins.TopKSet.Items {
				if !visible[item.ID] {
					continue
				}
				cloned := item
				if len(item.Unblocks) > 0 {
					kept := make([]string, 0, len(item.Unblocks))
					for _, id := range item.Unblocks {
						if visible[id] {
							kept = append(kept, id)
						}
					}
					cloned.Unblocks = kept
					if len(kept) != len(item.Unblocks) || g.candidates != nil {
						cloned.MarginalGain = len(kept)
					}
				}
				if cloned.MarginalGain <= 0 && len(cloned.Unblocks) == 0 {
					continue
				}
				config.TopKItems = append(config.TopKItems, cloned)
				config.TopKTotalGain += cloned.MarginalGain
				if len(config.TopKItems) >= limit {
					break
				}
			}
		}
		if ins.ParallelCut != nil {
			for _, pc := range ins.ParallelCut.Suggestions {
				if !visible[pc.ID] {
					continue
				}
				cloned := pc
				if len(pc.EnabledTracks) > 0 {
					kept := make([]string, 0, len(pc.EnabledTracks))
					for _, id := range pc.EnabledTracks {
						if visible[id] {
							kept = append(kept, id)
						}
					}
					cloned.EnabledTracks = kept
					if len(kept) != len(pc.EnabledTracks) || g.candidates != nil {
						cloned.ParallelGain = len(kept) - 1
					}
				}
				if cloned.ParallelGain <= 0 {
					continue
				}
				config.ParallelCut = append(config.ParallelCut, cloned)
				if len(config.ParallelCut) >= limit {
					break
				}
			}
		}
		if ins.KPaths != nil {
			for _, p := range ins.KPaths.Paths {
				if len(p.IssueIDs) < 2 {
					continue
				}
				all := true
				for _, id := range p.IssueIDs {
					if !visible[id] {
						all = false
						break
					}
				}
				if all {
					config.KPaths = append(config.KPaths, p)
					if len(config.KPaths) >= limit {
						break
					}
				}
			}
		}
	}

	scoped := make([]model.Issue, 0, len(visible))
	for _, iss := range graphIssues {
		if visible[iss.ID] {
			scoped = append(scoped, iss)
		}
	}
	if len(scoped) == 0 {
		return
	}
	sug := analysis.DefaultSuggestAllConfig()
	sug.MinConfidence = 0.6
	sug.MaxSuggestions = max(limit*3, 15)
	sug.CandidateIDs = visible
	if set := generateSuggestions(graphIssues, sug, config.DataHash, now.UTC()); len(set.Suggestions) > 0 {
		strip := !claimsProven
		for _, item := range set.Suggestions {
			if visible[item.TargetBead] && (item.RelatedBead == "" || visible[item.RelatedBead]) {
				if strip {
					item = item.WithAction(nil)
				}
				config.Suggestions = append(config.Suggestions, item)
				if len(config.Suggestions) >= limit {
					break
				}
			}
		}
	}
	config.LabelCascades = scopedLabelCascades(graphIssues, analyzer.Readiness(), g.candidates, visible, now.UTC(), limit)
	config.CrossRepoFlow = analysis.ComputeCrossRepoFlow(scoped, visible)
	config.ActiveSprint = s.reportActiveSprint(g, scoped, now.UTC())
	if drifted != nil {
		config.BaselineDrift = reportBaselineDrift(drifted, visible, false)
	}
}

// agentsBlurb is bv's AGENTS.md workflow blurb — the text `bv --agents-add`
// appends, between its version markers — for the app to offer. The engine only
// returns it: writing a file in the workspace is the caller's choice, and the
// sandboxed app has no business doing it unasked.
func (s *Session) agentsBlurb() ([]byte, error) {
	return json.Marshal(struct {
		Version int    `json:"version"`
		Content string `json:"content"`
	}{agents.BlurbVersion, agents.AgentBlurb})
}
