package engine

import (
	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
)

// bv's --brief (#183) for --robot-triage: only what an agent needs to pick
// work — identity, claim state and dependency edges — and none of the score
// breakdowns, project health, commands, drift alerts or feedback that make
// the full payload expensive. The shapes are bv's `briefTriageOutput` and
// its siblings; the engine's envelope sits beside them as for every report.

type briefRecommendation struct {
	ID        string             `json:"id"`
	Title     string             `json:"title"`
	Type      string             `json:"type,omitempty"`
	Status    string             `json:"status"`
	Priority  int                `json:"priority"`
	Assignee  string             `json:"assignee,omitempty"`
	Score     float64            `json:"score"`
	Claimable bool               `json:"claimable"`
	NotReady  bool               `json:"not_ready,omitempty"`
	Unblocks  []string           `json:"unblocks,omitempty"`
	BlockedBy []string           `json:"blocked_by,omitempty"`
	Actions   model.IssueActions `json:"actions"`
}

type briefTrackGroup struct {
	TrackID         string                `json:"track_id"`
	Reason          string                `json:"reason"`
	Recommendations []briefRecommendation `json:"recommendations"`
	TopPick         *analysis.TopPick     `json:"top_pick,omitempty"`
	ClaimCommand    string                `json:"claim_command,omitempty"`
	TotalUnblocks   int                   `json:"total_unblocks"`
}

type briefLabelGroup struct {
	Label           string                `json:"label"`
	Recommendations []briefRecommendation `json:"recommendations"`
	TopPick         *analysis.TopPick     `json:"top_pick,omitempty"`
	ClaimCommand    string                `json:"claim_command,omitempty"`
	TotalUnblocks   int                   `json:"total_unblocks"`
}

type briefTriageResult struct {
	Brief                  bool                   `json:"brief"`
	QuickRef               analysis.QuickRef      `json:"quick_ref"`
	Recommendations        []briefRecommendation  `json:"recommendations"`
	RecommendationsByTrack []briefTrackGroup      `json:"recommendations_by_track,omitempty"`
	RecommendationsByLabel []briefLabelGroup      `json:"recommendations_by_label,omitempty"`
	QuickWins              []analysis.QuickWin    `json:"quick_wins,omitempty"`
	BlockersToClear        []analysis.BlockerItem `json:"blockers_to_clear,omitempty"`
}

func compactRecommendations(in []analysis.Recommendation) []briefRecommendation {
	out := make([]briefRecommendation, 0, len(in))
	for _, rec := range in {
		out = append(out, briefRecommendation{
			ID: rec.ID, Title: rec.Title, Type: rec.Type, Status: rec.Status,
			Priority: rec.Priority, Assignee: rec.Assignee, Score: rec.Score,
			Claimable: rec.Claimable, NotReady: rec.NotReady,
			Unblocks: rec.UnblocksIDs, BlockedBy: rec.BlockedBy, Actions: rec.Actions,
		})
	}
	return out
}

// briefTriage is bv's encodeBriefTriage over a computed triage.
func briefTriage(triage analysis.TriageResult) briefTriageResult {
	out := briefTriageResult{
		Brief:           true,
		QuickRef:        triage.QuickRef,
		Recommendations: compactRecommendations(triage.Recommendations),
		QuickWins:       triage.QuickWins,
		BlockersToClear: triage.BlockersToClear,
	}
	for _, group := range triage.RecommendationsByTrack {
		out.RecommendationsByTrack = append(out.RecommendationsByTrack, briefTrackGroup{
			TrackID: group.TrackID, Reason: group.Reason,
			Recommendations: compactRecommendations(group.Recommendations),
			TopPick:         group.TopPick, ClaimCommand: group.ClaimCommand,
			TotalUnblocks: group.TotalUnblocks,
		})
	}
	for _, group := range triage.RecommendationsByLabel {
		out.RecommendationsByLabel = append(out.RecommendationsByLabel, briefLabelGroup{
			Label:           group.Label,
			Recommendations: compactRecommendations(group.Recommendations),
			TopPick:         group.TopPick, ClaimCommand: group.ClaimCommand,
			TotalUnblocks: group.TotalUnblocks,
		})
	}
	return out
}
