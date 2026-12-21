package engine

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
)

// siteREADME is the bundle's README.md, which bv's pages export writes beside
// the viewer (useful when the site is deployed from a repository). It is a
// port of bv v0.30.0's generateREADME, which lives in package main and so
// cannot be called; the text is the same, so the two bundles agree.
func siteREADME(title string, triage *analysis.TriageResult, stats *analysis.GraphStats) string {
	var b strings.Builder

	if title == "" {
		title = "Project Dashboard"
	}
	fmt.Fprintf(&b, "# %s\n\n", title)

	if triage != nil {
		health := triage.ProjectHealth.Counts
		completionPct := float64(0)
		if health.Total > 0 {
			completionPct = float64(health.Closed) / float64(health.Total) * 100
		}
		blockedCount := triage.QuickRef.ReadinessBlockedCount
		if blockedCount == 0 && health.Blocked > 0 {
			blockedCount = health.Blocked
		}

		b.WriteString("## 📊 Executive Summary\n\n")
		fmt.Fprintf(&b, "**%d** total issues | **%.0f%%** complete | **%d** ready to work | **%d** blocked\n\n",
			health.Total, completionPct, health.Actionable, blockedCount)

		if blockedCount > 0 && health.Actionable > 0 {
			if float64(blockedCount)/float64(health.Actionable) > 1.0 {
				b.WriteString("⚠️ **Health Warning:** More issues are blocked than actionable. Focus on clearing blockers.\n\n")
			}
		}
	}

	if triage != nil && len(triage.QuickRef.TopPicks) > 0 {
		b.WriteString("## 🎯 Top Priorities\n\n")
		b.WriteString("The graph analysis identified these as the highest-impact items to work on:\n\n")
		for i, pick := range triage.QuickRef.TopPicks {
			fmt.Fprintf(&b, "### %d. %s\n", i+1, pick.Title)
			fmt.Fprintf(&b, "**ID:** `%s` | **Impact Score:** %.2f", pick.ID, pick.Score)
			if pick.Unblocks > 0 {
				fmt.Fprintf(&b, " | **Unblocks:** %d issues", pick.Unblocks)
			}
			b.WriteString("\n\n")
			if len(pick.Reasons) > 0 {
				b.WriteString("**Why this matters:**\n")
				for _, reason := range pick.Reasons {
					fmt.Fprintf(&b, "- %s\n", reason)
				}
				b.WriteString("\n")
			}
		}
	}

	if triage != nil && len(triage.BlockersToClear) > 0 {
		b.WriteString("## 🚧 Critical Bottlenecks\n\n")
		b.WriteString("These issues are blocking the most downstream work. Clearing them has outsized impact:\n\n")
		maxBlockers := min(5, len(triage.BlockersToClear))
		b.WriteString("| Issue | Title | Unblocks | Status |\n")
		b.WriteString("|-------|-------|----------|--------|\n")
		for i := 0; i < maxBlockers; i++ {
			blocker := triage.BlockersToClear[i]
			status := "Ready"
			if !blocker.Actionable {
				status = fmt.Sprintf("Blocked by %d", len(blocker.BlockedBy))
			}
			fmt.Fprintf(&b, "| `%s` | %s | **%d** issues | %s |\n",
				blocker.ID, escapeMarkdownTableCell(truncateTitle(blocker.Title, 40)), blocker.UnblocksCount, status)
		}
		if len(triage.BlockersToClear) > 5 {
			fmt.Fprintf(&b, "\n*+%d more bottlenecks in the dashboard*\n", len(triage.BlockersToClear)-5)
		}
		b.WriteString("\n")
	}

	var cycles [][]string
	if stats != nil {
		cycles = stats.Cycles()
	}
	if len(cycles) > 0 {
		b.WriteString("## 🔴 Dependency Cycles Detected!\n\n")
		b.WriteString("**These are structural bugs** that make completion impossible. Fix immediately:\n\n")
		for i := 0; i < min(3, len(cycles)); i++ {
			fmt.Fprintf(&b, "- `%s`\n", strings.Join(cycles[i], "` → `"))
		}
		if len(cycles) > 3 {
			fmt.Fprintf(&b, "\n*+%d more cycles - see dashboard for details*\n", len(cycles)-3)
		}
		b.WriteString("\n")
	}

	if triage != nil && len(triage.Alerts) > 0 {
		hasCritical, hasWarning := false, false
		for _, alert := range triage.Alerts {
			switch alert.Severity {
			case "critical":
				hasCritical = true
			case "warning":
				hasWarning = true
			}
		}
		if hasCritical || hasWarning {
			b.WriteString("## ⚠️ Alerts\n\n")
			for _, alert := range triage.Alerts {
				if alert.Severity == "critical" || alert.Severity == "warning" {
					icon := "🟡"
					if alert.Severity == "critical" {
						icon = "🔴"
					}
					fmt.Fprintf(&b, "- %s **%s**: %s\n", icon, alert.Type, alert.Message)
				}
			}
			b.WriteString("\n")
		}
	}

	if stats != nil && stats.NodeCount > 0 {
		b.WriteString("## 📈 Graph Analysis\n\n")
		densityHealth := "🟢 Healthy"
		densityDesc := "Issues are well-isolated and can be parallelized"
		if stats.Density > 0.15 {
			densityHealth = "🔴 High Coupling"
			densityDesc = "Many inter-dependencies; changes cascade widely"
		} else if stats.Density > 0.05 {
			densityHealth = "🟡 Moderate"
			densityDesc = "Normal coupling for a complex project"
		}
		fmt.Fprintf(&b, "- **Dependency Density:** %.3f (%s) — %s\n", stats.Density, densityHealth, densityDesc)
		fmt.Fprintf(&b, "- **Graph Size:** %d issues with %d dependencies\n", stats.NodeCount, stats.EdgeCount)
		if len(cycles) > 0 {
			fmt.Fprintf(&b, "- **Cycles:** %d circular dependencies detected (must fix!)\n", len(cycles))
		} else if stats.EdgeCount > 0 {
			b.WriteString("- **Cycles:** None detected ✓\n")
		}
		b.WriteString("\n")
	}

	if triage != nil && len(triage.QuickWins) > 0 {
		b.WriteString("## 🏃 Quick Wins\n\n")
		b.WriteString("Low-effort items that clear the path forward:\n\n")
		for i := 0; i < min(5, len(triage.QuickWins)); i++ {
			qw := triage.QuickWins[i]
			unblockText := ""
			if len(qw.UnblocksIDs) > 0 {
				unblockText = fmt.Sprintf(" (unblocks %d)", len(qw.UnblocksIDs))
			}
			fmt.Fprintf(&b, "- **%s**: %s%s\n", qw.ID, qw.Title, unblockText)
			if qw.Reason != "" {
				fmt.Fprintf(&b, "  - *%s*\n", qw.Reason)
			}
		}
		if len(triage.QuickWins) > 5 {
			fmt.Fprintf(&b, "\n*+%d more quick wins in the dashboard*\n", len(triage.QuickWins)-5)
		}
		b.WriteString("\n")
	}

	if triage != nil {
		health := triage.ProjectHealth.Counts
		b.WriteString("## 📋 Status Summary\n\n")
		if len(health.ByPriority) > 0 {
			var items []string
			for p := 0; p <= 4; p++ {
				if count, ok := health.ByPriority[p]; ok && count > 0 {
					items = append(items, fmt.Sprintf("P%d: %d", p, count))
				}
			}
			if len(items) > 0 {
				fmt.Fprintf(&b, "**By Priority:** %s\n\n", strings.Join(items, " | "))
			}
		}
		if len(health.ByType) > 0 {
			var items []string
			for t, count := range health.ByType {
				if count > 0 {
					items = append(items, fmt.Sprintf("%s: %d", t, count))
				}
			}
			if len(items) > 0 {
				sort.Strings(items)
				fmt.Fprintf(&b, "**By Type:** %s\n\n", strings.Join(items, " | "))
			}
		}
	}

	b.WriteString("---\n\n")
	fmt.Fprintf(&b, "*Generated %s by [bv](https://github.com/Dicklesworthstone/beads_viewer)*\n\n",
		robotNow().Format("Jan 2, 2006 at 3:04 PM MST"))
	return b.String()
}

// truncateTitle shortens a title to maxLen runes with an ellipsis (bv's rule).
func truncateTitle(title string, maxLen int) string {
	if maxLen < 4 {
		maxLen = 4
	}
	runes := []rune(title)
	if len(runes) <= maxLen {
		return title
	}
	return string(runes[:maxLen-3]) + "..."
}

// escapeMarkdownTableCell keeps a title from breaking a table row.
func escapeMarkdownTableCell(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.ReplaceAll(s, "\r", "")
}
