package engine

// agentBriefHelpers is bv v0.30.0's generateJQHelpers (cmd/bv/main.go): the
// helpers.md --agent-brief writes beside the JSON it describes. Copied
// verbatim, since bv keeps it unexported; the parity check compares the
// file bv writes with this one byte for byte.
func agentBriefHelpers() string {
	return `# jq Helper Snippets

Quick reference for extracting data from the agent brief JSON files.

## triage.json

### Top Picks
` + "```bash" + `
# Get top 3 recommendations
jq '.quick_ref.top_picks[:3]' triage.json

# Get IDs of top picks
jq '.quick_ref.top_picks[].id' triage.json

# Get top pick with highest unblocks
jq '.quick_ref.top_picks | max_by(.unblocks)' triage.json
` + "```" + `

### Recommendations
` + "```bash" + `
# List all recommendations with scores
jq '.recommendations[] | {id, score, action}' triage.json

# Filter high-score items (score > 0.15)
jq '.recommendations[] | select(.score > 0.15)' triage.json

# Get breakdown metrics
jq '.recommendations[] | {id, pr: .breakdown.pagerank_norm, bw: .breakdown.betweenness_norm}' triage.json
` + "```" + `

### Quick Wins
` + "```bash" + `
# List quick wins
jq '.quick_wins[] | {id, title, reason}' triage.json

# Count quick wins
jq '.quick_wins | length' triage.json
` + "```" + `

### Blockers
` + "```bash" + `
# Get actionable blockers
jq '.blockers_to_clear[] | select(.actionable)' triage.json

# Sort by unblocks count
jq '.blockers_to_clear | sort_by(-.unblocks_count)' triage.json
` + "```" + `

## insights.json

### Graph Metrics
` + "```bash" + `
# Top PageRank issues
jq '.full_stats.pagerank | to_entries | sort_by(-.value)[:5]' insights.json

# Top betweenness bottlenecks
jq '.Bottlenecks[:5]' insights.json

# Find hub issues (strong dependency aggregators)
jq '.Hubs[:3]' insights.json
` + "```" + `

### Project Health
` + "```bash" + `
# Get velocity metrics
jq '.Velocity' insights.json

# List critical-path keystones
jq '.Keystones[:5]' insights.json

# Top operational risk issues (churn, fan variance, cross-repo, stale blocked)
jq '(.high_risk // [])[:5] | map({issue_id, composite_risk, explanation})' insights.json
` + "```" + `

## Additional Analytical Files (emitted when applicable)
` + "```bash" + `
# Parallel execution tracks for multi-agent dispatch
jq '(.plan.tracks // [])[] | {track: .track_id, items: [.items[].id]}' plan.json

# Full drift & baseline alerts with suggested actions
jq '(.alerts // [])[] | {severity, type, issue_id, message, suggested_action}' drift.json

# Hygiene suggestions (duplicates, missing deps, cycle breaks)
jq '(.suggestions // [])[] | {type, confidence, target_bead, action_command}' suggestions.json

# Label health, 4-week velocity & blockage cascades
jq '(.labels // [])[] | {label, health, health_level, blocked_count, trend: .trend_direction}' labels.json
jq '(.cascades // [])[] | {source: .source_label, blocked_count, total_impact, affected: .affected_labels}' labels.json

# Global Graham capacity bounds & priority misalignment alerts
jq '.global_capacity' forecast.json
jq '(.priority_recommendations // [])[] | {id: .issue_id, from: .current_priority, to: .suggested_priority, conf: .confidence}' forecast.json

# Active sprints & burndown
jq '(.sprints // [])[] | {id, name, on_track: .burndown.on_track, remaining: .burndown.remaining_issues}' sprints.json

# Code hotspots, suspicious orphan commits & hydrated per-bead history (with --pages-include-history)
jq '(.file_hotspots // [])[:5] | .[] | {path, open_beads, co_changed}' history.json
jq '(.orphans // [])[] | {short_sha, suspicion_score, probable_bead_id, confirm_command}' history.json
# Hydrate compact commit_catalog / bead_catalog entries for a specific bead ID
jq --arg id "bv-123" '. as $h | ($h.histories[$id].commits // []) | map(($h.commit_catalog[.sha] // {}) + .)' history.json
jq --arg id "bv-123" '. as $h | ($h.histories[$id].related // []) | map(($h.bead_catalog[.bead_id] // {}) + .)' history.json

# Snapshot changelog since a git ref (with --diff-since <ref>)
jq '{since: .diff_since, from: .resolved_revision, summary: .diff.summary, added: [.diff.new_issues[].id], closed: [.diff.closed_issues[].id]}' diff.json
` + "```" + `

## Combining Files
` + "```bash" + `
# Cross-reference top picks with insights
jq -s '.[0].quick_ref.top_picks[0].id as $id | .[1].full_stats.pagerank[$id] // 0' triage.json insights.json

# Export summary to CSV
jq -r '.recommendations[] | [.id, .score, .action] | @csv' triage.json
` + "```" + `
`
}
