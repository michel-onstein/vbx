package engine

import (
	"math"
	"sort"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
)

// generateSuggestions returns what bv v0.30.0's
// analysis.GenerateAllSuggestionsAt returns, without its quadratic step.
//
// bv's dependency branch lifts the detector's cap to MaxInt whenever
// CandidateIDs is set — which the report always sets — and then runs
// analysis.GetCycleFreeSuggestions over every match: one depth-first search
// per suggestion, each clearing a map the size of the workspace. Only the
// first Dependencies.MaxSuggestions accepted survive the truncation that
// follows, so on a 3,000-bead workspace bv searched the graph for millions of
// suggestions to keep twenty: over five minutes (vbx-m39s.3).
//
// The filter is order-dependent but forward-only — a suggestion's fate turns
// on the graph and the suggestions accepted before it — so stopping once the
// cap is reached keeps exactly bv's prefix. Everything else is bv's: the other
// detectors run through bv's own function with dependencies switched off, and
// the merge repeats bv's final filter, order and cap.
// TestGenerateSuggestionsMatchesBV holds the two equal.
func generateSuggestions(issues []model.Issue, config analysis.SuggestAllConfig, dataHash string, now time.Time) analysis.SuggestionSet {
	wantDeps := config.EnableDependencies &&
		(config.FilterType == "" || config.FilterType == analysis.SuggestionMissingDependency)
	if !wantDeps || config.Dependencies.MaxSuggestions <= 0 {
		// Without a cap, every match survives and there is nothing to stop early for.
		return analysis.GenerateAllSuggestionsAt(issues, config, dataHash, now)
	}

	others := config
	others.EnableDependencies = false
	merged := analysis.GenerateAllSuggestionsAt(issues, others, dataHash, now).Suggestions

	for _, sug := range missingDependencies(issues, config) {
		if config.MinConfidence > 0 && sug.Confidence < config.MinConfidence {
			continue
		}
		if config.FilterType != "" && sug.Type != config.FilterType {
			continue
		}
		if config.FilterBead != "" && sug.TargetBead != config.FilterBead && sug.RelatedBead != config.FilterBead {
			continue
		}
		merged = append(merged, sug)
	}

	// bv's order: confidence, then stable semantic fields.
	sort.Slice(merged, func(i, j int) bool {
		left, right := merged[i], merged[j]
		if left.Confidence != right.Confidence {
			return left.Confidence > right.Confidence
		}
		if left.Type != right.Type {
			return left.Type < right.Type
		}
		if left.TargetBead != right.TargetBead {
			return left.TargetBead < right.TargetBead
		}
		if left.RelatedBead != right.RelatedBead {
			return left.RelatedBead < right.RelatedBead
		}
		if left.Summary != right.Summary {
			return left.Summary < right.Summary
		}
		if left.Reason != right.Reason {
			return left.Reason < right.Reason
		}
		return left.ActionCommand < right.ActionCommand
	})
	if config.MaxSuggestions > 0 && len(merged) > config.MaxSuggestions {
		merged = merged[:config.MaxSuggestions]
	}
	for i := range merged {
		merged[i].GeneratedAt = now
	}
	return analysis.NewSuggestionSetAt(merged, dataHash, now)
}

// missingDependencies is bv's dependency branch of GenerateAllSuggestionsAt:
// detect, keep the candidates, drop what would close a cycle, cap. bv detects
// with the cap lifted to MaxInt, which on a large workspace builds millions of
// suggestions — each with its metadata and mutation action — to keep twenty.
//
// The detector sorts its matches into a total order (confidence, from, to)
// before it converts any, and stops at its cap, so its output under a cap is a
// prefix of its output without one. The filters after it are forward-only too.
// So detecting under a growing cap, until either the cap is not reached (that
// was everything) or the capped run already yields the full prefix, returns
// what the uncapped run would.
func missingDependencies(issues []model.Issue, config analysis.SuggestAllConfig) []analysis.Suggestion {
	limit := config.Dependencies.MaxSuggestions
	detectCfg := config.Dependencies
	for detect := max(64, 4*limit); ; detect *= 2 {
		if detect <= 0 || detect >= math.MaxInt/2 {
			detect = math.MaxInt
		}
		detectCfg.MaxSuggestions = detect
		detected := analysis.DetectMissingDependencies(issues, detectCfg)
		exhausted := len(detected) < detect || detect == math.MaxInt
		if config.CandidateIDs != nil {
			detected = analysis.FilterSuggestionsByCandidates(detected, config.CandidateIDs)
		}
		kept := cycleFreePrefix(issues, detected, limit)
		if len(kept) >= limit || exhausted {
			return kept
		}
	}
}

// cycleFreePrefix is analysis.GetCycleFreeSuggestions truncated to limit
// accepted suggestions, stopping as soon as it has them: each suggestion is
// tested against the graph plus the suggestions accepted before it, which is
// why the prefix is bv's prefix.
func cycleFreePrefix(issues []model.Issue, suggestions []analysis.Suggestion, limit int) []analysis.Suggestion {
	if len(suggestions) == 0 {
		return nil
	}
	adj := make(map[string][]string, len(issues))
	for _, issue := range issues {
		for _, dep := range issue.Dependencies {
			if dep == nil || !dep.Type.IsBlocking() {
				continue
			}
			adj[issue.ID] = append(adj[issue.ID], dep.DependsOnID)
		}
	}
	visited := make(map[string]bool)
	canReach := func(start, goal string) bool {
		if start == goal {
			return true
		}
		clear(visited)
		stack := []string{start}
		visited[start] = true
		for len(stack) > 0 {
			curr := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for _, next := range adj[curr] {
				if next == goal {
					return true
				}
				if !visited[next] {
					visited[next] = true
					stack = append(stack, next)
				}
			}
		}
		return false
	}

	out := make([]analysis.Suggestion, 0, min(limit, len(suggestions)))
	for _, sug := range suggestions {
		if len(out) >= limit {
			break
		}
		if sug.Type != analysis.SuggestionMissingDependency || sug.TargetBead == "" || sug.RelatedBead == "" {
			out = append(out, sug)
			continue
		}
		if canReach(sug.RelatedBead, sug.TargetBead) {
			continue
		}
		adj[sug.TargetBead] = append(adj[sug.TargetBead], sug.RelatedBead)
		out = append(out, sug)
	}
	return out
}
