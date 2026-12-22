package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	bvcorrelation "github.com/Dicklesworthstone/beads_viewer/pkg/correlation"
	"github.com/Dicklesworthstone/beads_viewer/pkg/export"
	"github.com/Dicklesworthstone/beads_viewer/pkg/hooks"
)

// exportGraphRequest is bv's --export-graph with the flags it reads: the
// global scope, --graph-preset, --graph-title, --diff-since,
// --robot-include-inactive, --history-limit, --force-full-analysis and the
// export hooks' modifiers.
type exportGraphRequest struct {
	triageRequest
	// Path is --export-graph's value: a .html file for the interactive graph,
	// a .svg or .png for a static snapshot, or "html"/"interactive"/empty for
	// an auto-named HTML file in the working directory. A value with no
	// extension is a static SVG of that name.
	Path string `json:"path"`
	// Preset is --graph-preset: compact (default) or roomy.
	Preset string `json:"preset"`
	// Title is --graph-title; empty is the project name.
	Title string `json:"title"`
	// DiffSince is bv's --diff-since, which overlays the interactive graph.
	DiffSince string `json:"diff_since"`
	// HistoryLimit is --history-limit; zero is bv's default.
	HistoryLimit int `json:"history_limit"`
	// ForceFullAnalysis is bv's --force-full-analysis.
	ForceFullAnalysis bool `json:"force_full_analysis"`
	// Inline returns the HTML in the reply instead of writing it, for the
	// app's save panel; Path then only names the format.
	Inline bool `json:"inline"`
	// HooksDir, TrustHooks and HookEnv are as for export_report.
	HooksDir   string   `json:"hooks_dir"`
	TrustHooks string   `json:"trust_hooks"`
	HookEnv    []string `json:"hook_env"`
}

type exportGraphPayload struct {
	Path           string `json:"path"`
	Format         string `json:"format"`
	Nodes          int    `json:"nodes"`
	Edges          int    `json:"edges"`
	Content        string `json:"content,omitempty"`
	HookPreOutput  string `json:"hook_pre_output,omitempty"`
	HookPostOutput string `json:"hook_post_output,omitempty"`
	HookError      string `json:"hook_error,omitempty"`
}

// exportGraph writes bv's graph export: the interactive HTML page (bv's own
// export.GenerateInteractiveGraphHTML) or a static SVG/PNG snapshot
// (export.SaveGraphSnapshot). What is reproduced here is the assembly
// cmd/bv keeps unexported: the triage, history and hygiene suggestions the
// page embeds.
func (s *Session) exportGraph(req []byte) ([]byte, error) {
	r, err := decode[exportGraphRequest](req)
	if err != nil {
		return nil, err
	}
	// triageRequest names --graph-root itself, which hides the scope's own
	// field of the same name; bv scopes the whole export to the subgraph.
	r.scopeRequest.GraphRoot = r.GraphRoot
	v, err := s.view(r.scopeRequest)
	if err != nil {
		return nil, err
	}
	g, err := s.graphScopeFor(r.scopeRequest)
	if err != nil {
		return nil, err
	}
	issues := g.issues
	if len(issues) == 0 || (g.candidates != nil && len(g.candidates) == 0) {
		if r.Label != "" && g.candidates != nil && len(g.candidates) == 0 {
			// bv warns, on its own line, before it finds nothing to export.
			return nil, fmt.Errorf("Warning: No issues found with label %q\nNo issues to export (check filters)", r.Label)
		}
		return nil, fmt.Errorf("No issues to export (check filters)")
	}
	now := robotNow()
	dir := s.projectDir()
	projectName := "project"
	if dir != "" {
		projectName = filepath.Base(dir)
	}

	path := r.Path
	format := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	interactive := path == "" || path == "html" || path == "interactive" || format == "html"
	if path == "" || path == "html" || path == "interactive" {
		format = "html"
		path = export.GenerateInteractiveGraphFilenameWithOpts(projectName, now, dir, s.headShort())
	} else if format == "" {
		format = "svg"
		path += ".svg"
	}

	var diff *analysis.SnapshotDiff
	if r.DiffSince != "" {
		if format != "html" {
			return nil, fmt.Errorf("Error: --diff-since is only supported for interactive HTML --export-graph targets (.html), not %q", format)
		}
		scoped, err := s.scopedDiff(r.DiffSince, r.scopeRequest)
		if err != nil {
			return nil, fmt.Errorf("Error computing diff since %s: %w", r.DiffSince, err)
		}
		diff = scoped.diff
	}

	var payload exportGraphPayload
	var executor *hooks.Executor
	if !r.Inline {
		hooksDir := ""
		if s.config.ExportHooks {
			hooksDir = r.HooksDir
			if hooksDir == "" {
				hooksDir, _ = os.Getwd()
			}
		}
		var pre strings.Builder
		executor, err = hooks.RunHooks(hooksDir, hooks.ExportContext{
			ExportPath:   path,
			ExportFormat: format,
			IssueCount:   len(issues),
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

	// The analysis is over the scope's graph, as bv builds its own analyzer
	// over the export's issues.
	analyzer := g.analyzer(s.readinessIndex())
	analyzer.SetNow(now)
	if r.ForceFullAnalysis {
		full := analysis.FullAnalysisConfig()
		analyzer.SetConfig(&full)
	}
	stats := analyzer.Analyze()
	payload.Path = path
	payload.Format = format
	payload.Nodes = len(issues)
	payload.Edges = stats.EdgeCount

	if interactive {
		title := r.Title
		if title == "" {
			title = projectName
		}
		var history *bvcorrelation.HistoryReport
		if dir != "" {
			limit := r.HistoryLimit
			if limit <= 0 {
				limit = defaultHistoryLimit
			}
			// bv correlates the export's own beads: under a scope, the core
			// the scope selected, not the context around it.
			correlated := issues
			if g.candidates != nil {
				correlated = nil
				for _, iss := range issues {
					if g.candidates[iss.ID] {
						correlated = append(correlated, iss)
					}
				}
			}
			if report, _ := s.boundedHistory(correlated, limit); report != nil {
				history = report
			}
		}
		opts := analysis.TriageOptions{
			WaitForPhase2:     true,
			ActionableOnly:    !r.IncludeInactive,
			Readiness:         s.readinessIndex(),
			CandidateIDs:      g.candidates,
			UnblockIDs:        g.unblock,
			VelocityIssues:    g.velocityOrIssues(),
			History:           history,
			ForceFullAnalysis: r.ForceFullAnalysis,
			NotReadyLabels:    notReadyLabels(r.NotReadyLabels),
			Weights:           s.feedbackWeights(),
		}
		triage := analysis.ComputeTriageWithOptionsAndTime(issues, opts, now)
		if !s.claimsProven() {
			suppressUnprovenTriageClaims(&triage)
		}
		s.attachDriftAlerts(&triage, r.triageRequest, triageRun{view: v, graph: issues, historyIssues: issues, scope: g}, nil)

		var suggestions []analysis.Suggestion
		visible := make(map[string]bool, len(issues))
		for _, iss := range issues {
			visible[iss.ID] = true
		}
		cfg := analysis.DefaultSuggestAllConfig()
		cfg.MinConfidence = 0.6
		cfg.MaxSuggestions = 20
		cfg.CandidateIDs = visible
		if set := generateSuggestions(issues, cfg, v.dataHash, now); len(set.Suggestions) > 0 {
			strip := !s.claimsProven() || v.asOf != nil
			for _, sug := range set.Suggestions {
				if !visible[sug.TargetBead] || (sug.RelatedBead != "" && !visible[sug.RelatedBead]) {
					continue
				}
				if strip {
					sug = sug.WithAction(nil)
				}
				suggestions = append(suggestions, sug)
			}
		}

		envelopeBytes, err := s.envelope(struct{}{}, v.dataHash, v.scope, envelopeFull)
		if err != nil {
			return nil, fmt.Errorf("Error encoding graph source authority: %w", err)
		}
		var envelope map[string]json.RawMessage
		if err := json.Unmarshal(envelopeBytes, &envelope); err != nil {
			return nil, err
		}
		// bv's page fails closed unless the envelope's source_authority
		// proves the claims. vbx has no authority report to carry, so a
		// session whose load was complete says the one thing the page reads.
		if s.claimsProven() {
			envelope["source_authority"] = json.RawMessage(`{"claim_safe":true}`)
		}

		out := path
		if r.Inline {
			tmp, err := os.CreateTemp("", "vbx-graph-*.html")
			if err != nil {
				return nil, err
			}
			tmp.Close()
			defer os.Remove(tmp.Name())
			out = tmp.Name()
		}
		written, err := export.GenerateInteractiveGraphHTML(export.InteractiveGraphOptions{
			Issues:            issues,
			VelocityIssues:    g.velocityOrIssues(),
			Stats:             &stats,
			Readiness:         s.readinessIndex(),
			CandidateIDs:      g.candidates,
			UnblockIDs:        g.unblock,
			Weights:           s.feedbackWeights(),
			IncludeInactive:   r.IncludeInactive,
			ForceFullAnalysis: r.ForceFullAnalysis,
			Triage:            &triage,
			Suggestions:       suggestions,
			History:           history,
			Diff:              diff,
			DiffSince:         r.DiffSince,
			Title:             title,
			DataHash:          v.dataHash,
			Path:              out,
			ProjectName:       projectName,
			ExportedAt:        now,
			GitHash:           s.headShort(),
			WorkDir:           dir,
			RobotEnvelope:     envelope,
		})
		if err != nil {
			return nil, fmt.Errorf("Error exporting interactive graph: %w", err)
		}
		if r.Inline {
			data, err := os.ReadFile(written)
			if err != nil {
				return nil, err
			}
			payload.Content = string(data)
		} else {
			payload.Path = written
		}
	} else {
		if err := export.SaveGraphSnapshot(export.GraphSnapshotOptions{
			Path:      path,
			Title:     r.Title,
			Preset:    r.Preset,
			Issues:    issues,
			Stats:     &stats,
			Readiness: s.readinessIndex(),
			DataHash:  v.dataHash,
		}); err != nil {
			return nil, fmt.Errorf("Error exporting graph snapshot: %w", err)
		}
	}

	if executor != nil {
		var post strings.Builder
		executor.SetLogger(func(msg string) { fmt.Fprintf(&post, "  → %s\n", msg) })
		postErr := executor.RunPostExport()
		if len(executor.Results()) > 0 {
			fmt.Fprintln(&post, executor.Summary())
		}
		payload.HookPostOutput = post.String()
		if postErr != nil {
			payload.HookError = fmt.Sprintf("Error: %v (export written to %s)", postErr, payload.Path)
		}
	}
	return json.Marshal(payload)
}

// headShort is `git rev-parse --short HEAD` answered from the object store,
// or "" where there is no repository.
func (s *Session) headShort() string {
	extractor, err := s.extractor()
	if err != nil {
		return ""
	}
	hash, err := extractor.resolve("HEAD")
	if err != nil {
		return ""
	}
	if text := hash.String(); len(text) >= 7 {
		return text[:7]
	}
	return ""
}
