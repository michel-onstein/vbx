import Foundation

/// The robot-protocol reference the Help menu opens: what `vbx-cli --help`
/// says, assembled from the same tables rather than written out again.
///
/// Commands come from ``RobotCommandCatalog``; every option line comes from
/// ``FlagSpecs`` and every modifier line from ``ModifierRules``, so a flag
/// added to either appears here with nothing else to remember (vbx-wqil).
public enum RobotProtocolReference {
    public struct Section: Equatable, Identifiable, Sendable {
        public let title: String
        /// Pre-formatted lines, monospaced and already wrapped.
        public let lines: [String]
        public var id: String { title }
    }

    /// `--export`, `--search` and the other flags that are not `--robot-*`
    /// commands but are named as what a modifier needs.
    private static let namedFlags: Set<String> = [
        "export", "export-md", "priority-brief", "agent-brief", "export-graph", "export-pages", "emit-script", "search",
        "diff-since",
    ]

    /// How a modifier's required bv flag is spelled in vbx-cli, or nil for one
    /// vbx-cli has no flag for.
    static func spelling(_ flag: String) -> String? {
        if namedFlags.contains(flag) { return "--" + flag }
        if flag == "bead-history" { return nil }
        return RobotCommandCatalog.all.contains { $0.flag == flag } ? "--" + flag : nil
    }

    public static var sections: [Section] {
        func modifiers(_ section: ModifierSection) -> [String] {
            ModifierRules.helpLines(section, spelling: spelling)
        }
        return [
            Section(title: "Usage", lines: [
                "vbx-cli --robot-<command> [--path PATH] [--format json|toon] [options]",
                "",
                "Each robot command prints one JSON (or TOON) envelope on stdout.",
                "Modifiers need a flag they modify, or the run is refused as bv",
                "refuses it (exit 1).",
            ]),
            Section(title: "Commands", lines: RobotCommandCatalog.all.map {
                "  --" + $0.flag.padding(toLength: 26, withPad: " ", startingAt: 0) + $0.summary
            }),
            Section(title: "Common options", lines: FlagSpecs.helpLines(
                ["path", "workspace", "format", "pretty", "list-commands"])),
            Section(title: "Scope", lines: FlagSpecs.helpLines(["label", "recipe", "repo"])),
            Section(title: "Reports (--export)", lines:
                FlagSpecs.helpLines(["export", "export-md", "priority-brief", "agent-brief", "export-graph", "export-pages", "emit-script"]) + modifiers(.export)
                + FlagSpecs.helpLines(["no-hooks", "diff-since"])),
            Section(title: "AGENTS.md (vbx-cli only)", lines: [
                "  --agents-add / --agents-update / --agents-remove / --agents-check / --agents-reset",
                "                       Add, update or remove bv's beads workflow blurb in",
                "                       AGENTS.md (or CLAUDE.md); check is the default",
            ] + FlagSpecs.helpLines(["agents-dry-run", "agents-force"])),
            Section(title: "Search", lines: FlagSpecs.helpLines(["search"]) + modifiers(.search)),
            Section(title: "Suggest", lines: modifiers(.suggest)),
            Section(title: "Graph", lines: modifiers(.graph)),
            Section(title: "Alerts", lines: modifiers(.alerts)),
            Section(title: "History", lines: FlagSpecs.helpLines(["id-pattern"]) + modifiers(.history)),
            Section(title: "Triage", lines: modifiers(.triage)),
            Section(title: "Forecast", lines: modifiers(.forecast)),
            Section(title: "Capacity", lines: modifiers(.capacity)),
            Section(title: "Priority", lines: modifiers(.priority)),
        ].filter { !$0.lines.isEmpty }
    }
}
