package engine

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/cass"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
)

// bv's --robot-cass: the coding-agent sessions cass has indexed that
// correlate to one bead. cass is an external program, so the method runs a
// subprocess — which the App Sandbox forbids — and answers only for a session
// opened with OpenConfig.Cass, which only vbx-cli sets (ADR-020, ADR-020).

// cassRequest is the cass method's request.
type cassRequest struct {
	historyRequest
}

// cassSession is one correlated session, as bv's robotCassSession prints it.
type cassSession struct {
	SourcePath    string   `json:"source_path"`
	LineNumber    int      `json:"line_number"`
	Agent         string   `json:"agent"`
	Title         string   `json:"title"`
	Snippet       string   `json:"snippet"`
	Timestamp     string   `json:"timestamp"`
	Workspace     string   `json:"workspace,omitempty"`
	MatchType     string   `json:"match_type,omitempty"`
	BaseScore     float64  `json:"base_score"`
	FinalScore    float64  `json:"final_score"`
	Strategy      string   `json:"strategy"`
	Keywords      []string `json:"keywords,omitempty"`
	ViewCommand   string   `json:"view_command,omitempty"`
	ExpandCommand string   `json:"expand_command,omitempty"`
}

// cassResult is bv's --robot-cass payload (its envelope is spliced in front).
type cassResult struct {
	BeadID     string        `json:"bead_id"`
	BeadTitle  string        `json:"bead_title"`
	CassStatus string        `json:"cass_status"`
	Available  bool          `json:"available"`
	Strategy   string        `json:"strategy"`
	Keywords   []string      `json:"keywords"`
	TotalFound int           `json:"total_found"`
	TimedOut   bool          `json:"timed_out"`
	Diagnostic string        `json:"diagnostic,omitempty"`
	Sessions   []cassSession `json:"sessions"`
	UsageHints []string      `json:"usage_hints"`
}

// errCassNotEnabled is why the method refuses in the app.
var errCassNotEnabled = fmt.Errorf(
	"cass sessions are not available: the session was not opened with the cass option " +
		"(it runs the cass program, which the App Sandbox forbids)")

func shellQuoteCassArg(s string) string {
	if s == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// cassStatusCode is bv's cassStatusCode.
func cassStatusCode(s cass.Status) string {
	switch s {
	case cass.StatusHealthy:
		return "healthy"
	case cass.StatusNeedsIndex:
		return "needs_indexing"
	case cass.StatusNotInstalled:
		return "not_installed"
	default:
		return "unknown"
	}
}

// cassLookupBudget is bv's: BV_CASS_SEARCH_TIMEOUT_MS, default 3 s, clamped to
// 100 ms .. 1 h.
func cassLookupBudget() time.Duration {
	timeoutMs := 3000
	if raw := strings.TrimSpace(os.Getenv("BV_CASS_SEARCH_TIMEOUT_MS")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			timeoutMs = n
		}
	}
	switch {
	case timeoutMs <= 0:
		timeoutMs = 3000
	case timeoutMs < 100:
		timeoutMs = 100
	case timeoutMs > 3600000:
		timeoutMs = 3600000
	}
	return time.Duration(timeoutMs) * time.Millisecond
}

// resolveCassTarget is bv's resolveCassTargetIssue: the bead with that id, or
// the one bead whose origin's local id it is.
func resolveCassTarget(candidates []model.Issue, rawID string) *model.Issue {
	targetID := strings.TrimSpace(rawID)
	if targetID == "" {
		return nil
	}
	for i := range candidates {
		if candidates[i].ID == targetID {
			return &candidates[i]
		}
	}
	var uniqueLocal *model.Issue
	for i := range candidates {
		if candidates[i].Origin != nil && strings.TrimSpace(candidates[i].Origin.LocalID) == targetID {
			if uniqueLocal != nil {
				return nil
			}
			uniqueLocal = &candidates[i]
		}
	}
	return uniqueLocal
}

// cassSessions builds the sessions list and the counts from a correlation, as
// bv's handler does.
func cassSessions(corr cass.CorrelationResult, asOf bool, maxResults int) ([]cassSession, int, cass.CorrelationStrategy) {
	sessions := make([]cassSession, 0, len(corr.TopSessions))
	for _, hit := range corr.TopSessions {
		ts := ""
		if !hit.Timestamp.IsZero() {
			ts = hit.Timestamp.UTC().Format(time.RFC3339)
		}
		var viewCmd, expandCmd string
		if strings.TrimSpace(hit.SourcePath) != "" {
			quoted := shellQuoteCassArg(hit.SourcePath)
			if hit.LineNumber > 0 {
				viewCmd = fmt.Sprintf("cass view %s -n %d --json", quoted, hit.LineNumber)
				expandCmd = fmt.Sprintf("cass expand %s -n %d -C 3 --json", quoted, hit.LineNumber)
			} else {
				viewCmd = fmt.Sprintf("cass view %s --json", quoted)
			}
		}
		sessions = append(sessions, cassSession{
			SourcePath: hit.SourcePath, LineNumber: hit.LineNumber, Agent: hit.Agent,
			Title: hit.Title, Snippet: hit.Snippet, Timestamp: ts, Workspace: hit.Workspace,
			MatchType: hit.MatchType, BaseScore: hit.BaseScore, FinalScore: hit.FinalScore,
			Strategy: string(hit.Strategy), Keywords: hit.Keywords,
			ViewCommand: viewCmd, ExpandCommand: expandCmd,
		})
	}
	total, strategy := corr.TotalFound, corr.Strategy
	if len(sessions) == 0 && asOf {
		total, strategy = 0, ""
	}
	if maxResults > 0 && len(sessions) > maxResults {
		sessions = sessions[:maxResults]
	}
	return sessions, total, strategy
}

// cass is --robot-cass: the sessions correlated to one bead.
func (s *Session) cass(req []byte) ([]byte, error) {
	if !s.config.Cass {
		return nil, errCassNotEnabled
	}
	r, err := decode[cassRequest](req)
	if err != nil {
		return nil, err
	}
	var v robotView
	if r.AsOf != "" {
		v, err = s.viewAsOf(r.AsOf, r.scopeRequest)
	} else {
		v, err = s.view(r.scopeRequest)
	}
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(r.ID) == "" {
		return nil, fmt.Errorf("Error handling --robot-cass: --robot-cass requires a bead ID")
	}
	// bv names no as_of unsupported for cass: it answers at the commit's time.
	v.scope.asOf.clearUnsupported()
	target := resolveCassTarget(v.correlationIssues(), r.ID)
	if target == nil {
		return nil, fmt.Errorf("Bead not found: %s", strings.TrimSpace(r.ID))
	}

	workDir := s.projectDir()
	budget := cassLookupBudget()
	detector := cass.NewDetectorWithOptions(cass.WithHealthTimeout(min(budget, 2*time.Second)))
	status := detector.Check()
	available := status == cass.StatusHealthy || status == cass.StatusNeedsIndex

	// bv's ReferenceNow: SOURCE_DATE_EPOCH, else the as-of commit's time,
	// else now.
	now := robotNow()
	if _, pinned := sourceDateEpoch(); !pinned && !v.asOfTime().IsZero() {
		now = v.asOfTime().UTC()
	}

	corr := cass.CorrelationResult{BeadID: target.ID, Keywords: cass.ExtractKeywords(target.Title)}
	maxResults := intOr(r.MaxResults, 0)
	if available {
		searcher := cass.NewSearcherWithOptions(detector, cass.WithSearchTimeout(budget))
		opts := []cass.CorrelatorOption{
			cass.WithWorkspace(workDir),
			cass.WithNow(func() time.Time { return now }),
		}
		if maxResults > 0 {
			opts = append(opts, cass.WithMaxSessions(maxResults))
		}
		if v.asOf != nil {
			cutoff := v.asOfTime().UTC()
			if cutoff.IsZero() {
				cutoff = now.UTC()
			}
			opts = append(opts, cass.WithCutoff(cutoff), cass.WithNow(func() time.Time { return cutoff }))
		}
		correlator := cass.NewCorrelatorWithOptions(searcher, nil, opts...)
		ctx, cancel := context.WithTimeout(context.Background(), budget)
		corr = correlator.Correlate(ctx, target)
		cancel()
	}

	keywords := corr.Keywords
	if keywords == nil {
		keywords = []string{}
	}
	sessions, total, strategy := cassSessions(corr, v.asOf != nil, maxResults)
	result := cassResult{
		BeadID: target.ID, BeadTitle: target.Title, CassStatus: cassStatusCode(status),
		Available: available, Strategy: string(strategy), Keywords: keywords,
		TotalFound: total, TimedOut: corr.TimedOut, Diagnostic: corr.Error, Sessions: sessions,
		UsageHints: []string{
			"jq '.sessions[0].expand_command' - Command to expand surrounding transcript turns",
			"jq '.sessions[] | {agent, title, final_score, strategy, view_command}' - Ranked prior agent sessions",
			"Set BV_CASS_SEARCH_TIMEOUT_MS=8000 if timed_out is true on a large session archive",
		},
	}
	return s.envelope(result, v.envelopeDataHash(), v.scope, envelopeOverride)
}
