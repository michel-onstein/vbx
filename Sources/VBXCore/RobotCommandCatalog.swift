/// The robot commands vbx-cli answers, for the app's Help reference.
///
/// vbx-cli's own table (`robotCommands`, in its `main.swift`) cannot be linked
/// from the app — it lives in an executable target — so this is the part of it
/// a reader sees: the flag and the summary `--help` prints. It is kept honest by
/// `RobotProtocolReferenceTests`, which reads that table's source and fails when
/// a command is added, removed or reworded on one side only (vbx-wqil).
public enum RobotCommandCatalog {
    public struct Entry: Equatable, Sendable {
        public let flag: String
        public let summary: String
    }

    /// Every command, sorted by flag as `vbx-cli --help` lists them.
    public static let all: [Entry] = [
        Entry(flag: "feedback-accept", summary: "Record that a recommendation was taken"),
        Entry(flag: "feedback-ignore", summary: "Record that a recommendation was passed over"),
        Entry(flag: "feedback-reset", summary: "Clear every verdict and weight adjustment"),
        Entry(flag: "feedback-show", summary: "The verdicts and adjusted weights"),
        Entry(flag: "robot-actionable", summary: "Beads with nothing blocking them"),
        Entry(flag: "robot-alerts", summary: "Drift and health alerts"),
        Entry(flag: "robot-baseline", summary: "The saved baseline"),
        Entry(flag: "robot-blocker-chain", summary: "Full blocker chain"),
        Entry(flag: "robot-burndown", summary: "Sprint burndown"),
        Entry(flag: "robot-capabilities", summary: "bv's command and contract manifest"),
        Entry(flag: "robot-capacity", summary: "Capacity simulation"),
        Entry(flag: "robot-cass", summary: "Coding-agent (cass) sessions correlated to a bead (--id)"),
        Entry(flag: "robot-causality", summary: "One bead's causal chain"),
        Entry(flag: "robot-check-dep", summary: "Check blocking edges (--id from:to,remove:from:to) for cycles and readiness"),
        Entry(flag: "robot-commit", summary: "Beads a commit is linked to (--id SHA|REV), with reject and ignore commands"),
        Entry(flag: "robot-confirm-correlation", summary: "Confirm a commit-to-bead link is correct"),
        Entry(flag: "robot-correlation-stats", summary: "Correlation feedback accuracy"),
        Entry(flag: "robot-diff", summary: "Diff against a revision"),
        Entry(flag: "robot-docs", summary: "Agent documentation by topic (--id guide|commands|examples|env|exit-codes|all)"),
        Entry(flag: "robot-drift", summary: "Drift against the saved baseline"),
        Entry(flag: "robot-explain-correlation", summary: "Why a commit is linked to a bead"),
        Entry(flag: "robot-file-beads", summary: "Beads that touched a file"),
        Entry(flag: "robot-file-hotspots", summary: "Most-touched files"),
        Entry(flag: "robot-file-relations", summary: "Co-change partners"),
        Entry(flag: "robot-forecast", summary: "ETA forecasts, one bead or all"),
        Entry(flag: "robot-graph", summary: "Graph export"),
        Entry(flag: "robot-help", summary: "bv's agent help text"),
        Entry(flag: "robot-history", summary: "Bead-to-commit correlation"),
        Entry(flag: "robot-ignore-correlation", summary: "Ignore a commit-to-bead link, with no accuracy penalty"),
        Entry(flag: "robot-impact", summary: "Risk of changing files"),
        Entry(flag: "robot-impact-network", summary: "Bead impact network"),
        Entry(flag: "robot-impact-scores", summary: "Composite impact scores"),
        Entry(flag: "robot-info", summary: "Resolved source and hash"),
        Entry(flag: "robot-insights", summary: "Deep graph metrics"),
        Entry(flag: "robot-issues", summary: "Every bead"),
        Entry(flag: "robot-label-attention", summary: "Attention ranking"),
        Entry(flag: "robot-label-flow", summary: "Cross-label flow"),
        Entry(flag: "robot-label-health", summary: "Per-label health"),
        Entry(flag: "robot-metrics", summary: "Graph metrics"),
        Entry(flag: "robot-next", summary: "The single claim-safe next bead"),
        Entry(flag: "robot-orphans", summary: "Commits no bead accounts for"),
        Entry(flag: "robot-plan", summary: "Parallel execution tracks"),
        Entry(flag: "robot-priority", summary: "Priority misalignment"),
        Entry(flag: "robot-recipe-apply", summary: "Beads a recipe selects"),
        Entry(flag: "robot-recipes", summary: "Available recipes"),
        Entry(flag: "robot-reject-correlation", summary: "Reject an incorrect commit-to-bead link"),
        Entry(flag: "robot-related", summary: "Related work"),
        Entry(flag: "robot-repos", summary: "Repositories in the workspace"),
        Entry(flag: "robot-revisions", summary: "Bead-changing commits"),
        Entry(flag: "robot-schema", summary: "JSON Schemas of the robot outputs (--schema-command NAME for one)"),
        Entry(flag: "robot-search", summary: "Search (text or hybrid)"),
        Entry(flag: "robot-search-presets", summary: "Available weight presets"),
        Entry(flag: "robot-snapshot", summary: "Beads as of a revision"),
        Entry(flag: "robot-sprint-list", summary: "All sprints"),
        Entry(flag: "robot-sprint-show", summary: "One sprint"),
        Entry(flag: "robot-suggest", summary: "Duplicates, deps, labels, cycles"),
        Entry(flag: "robot-triage", summary: "Ranked recommendations"),
        Entry(flag: "robot-triage-by-label", summary: "Recommendations grouped by label"),
        Entry(flag: "robot-triage-by-track", summary: "Recommendations grouped by execution track"),
        Entry(flag: "robot-unblocks", summary: "What closing a bead unblocks"),
        Entry(flag: "robot-whatif", summary: "What completing one bead, or several jointly (--id a,b), unblocks"),
        Entry(flag: "save-baseline", summary: "Save the current metrics as the drift baseline"),
    ]
}
