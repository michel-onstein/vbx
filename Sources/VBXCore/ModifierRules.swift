import Foundation

/// A flag that means something only beside certain others — bv's
/// `modifierFlagRule`, from `cmd/bv/main.go` at the engine's beads_viewer
/// version.
///
/// vbx-cli refuses a modifier given without any flag it requires, as bv does:
/// bv's message word for word, and bv's exit status 1. The rule is the one
/// description of where a modifier applies, so vbx-cli's `--help` is printed
/// from it too and cannot claim a combination the parser refuses.
public struct ModifierRule: Sendable, Equatable {
    /// The modifier, without the leading `--`.
    public let flag: String
    /// The flags any one of which makes the modifier valid, under bv's names
    /// and in bv's order — the order its error lists them in. Some are bv
    /// spellings vbx-cli writes differently (`bead-history` is
    /// `--robot-history --id`) or does not have;
    /// the caller decides which are active.
    public let requires: [String]
    /// The help section the modifier is listed under, or nil for a rule over
    /// a command flag (`--robot-search`, `--robot-diff`), which the command
    /// list already names.
    public let section: ModifierSection?
    /// The flag as written in `--help`, with its value placeholder.
    public let usage: String
    /// What it does, for `--help`.
    public let help: String

    init(
        _ flag: String, requires: [String], section: ModifierSection?, usage: String? = nil,
        help: String = ""
    ) {
        self.flag = flag
        self.requires = requires
        self.section = section
        self.usage = usage ?? "--\(flag)"
        self.help = help
    }

    /// bv's error, `formatRequiredFlags` included: one flag is named bare,
    /// several as "one of --a, --b or --c". bv follows it with a `Try:` line
    /// naming a bv invocation, which vbx-cli replaces with its own pointer to
    /// `--help`.
    public var message: String {
        let names = requires.map { "--\($0)" }
        let required: String
        switch names.count {
        case 0: required = "another flag"
        case 1: required = names[0]
        default:
            required = "one of " + names.dropLast().joined(separator: ", ") + " or " + names.last!
        }
        return "--\(flag) requires \(required)"
    }
}

/// Where `--help` lists a modifier.
public enum ModifierSection: String, Sendable, CaseIterable {
    case export, search, suggest, graph, alerts, history, triage, forecast, capacity, priority
}

public enum ModifierRules {

    /// bv's `resolveRobotHistoryTimeout`: the flag when it was given (it takes
    /// effect at zero or more), else `BV_ROBOT_HISTORY_TIMEOUT_MS` when it
    /// parses to zero or more, else nothing — the engine's 10 s default.
    public static func resolvedHistoryTimeout(flag: Int?, environment: [String: String]) -> Int? {
        if let flag, flag >= 0 { return flag }
        if let text = environment["BV_ROBOT_HISTORY_TIMEOUT_MS"]?.trimmingCharacters(in: .whitespaces),
            let value = Int(text), value >= 0
        {
            return value
        }
        return nil
    }
    /// bv's modifier rules for every modifier vbx-cli accepts, in bv's order:
    /// bv reports the first rule that fails, so two misused modifiers are
    /// refused with the same message by both. Rules for flags vbx-cli does
    /// not have (`--search-weights`, `--graph-preset`, the pages and debug
    /// flags) are left out, since a flag it does not parse is refused before
    /// any rule is consulted.
    public static let all: [ModifierRule] = [
        ModifierRule(
            "trust-hooks", requires: [
                "export", "export-md", "export-pages", "export-graph", "priority-brief", "agent-brief",
                "pages",
            ], section: .export,
            usage: "--trust-hooks DIGEST",
            help: "Run .bv/hooks.yaml only if its approval digest is DIGEST (bv --hooks-info prints it)"),
        ModifierRule(
            "hook-env", requires: [
                "export", "export-md", "export-pages", "export-graph", "priority-brief", "agent-brief",
                "pages",
            ], section: .export,
            usage: "--hook-env NAME",
            help: "Let an approved hook read the environment variable NAME (repeatable)"),
        ModifierRule(
            "export-format", requires: ["export", "export-md"], section: .export,
            usage: "--export-format markdown|html|json|csv|mermaid", help: "The report's format"),
        ModifierRule(
            "export-include-graph", requires: ["export", "export-md"], section: .export,
            usage: "--export-include-graph[=false]",
            help: "Include the dependency context (default: all but csv)"),
        ModifierRule(
            "export-template", requires: ["export", "export-md"], section: .export,
            usage: "--export-template FILE",
            help: "A Go text/template for the Markdown report; --export-template= disables a recipe's"),
        ModifierRule("robot-diff", requires: ["diff-since"], section: nil),
        ModifierRule("robot-search", requires: ["search"], section: nil),
        ModifierRule(
            "search-limit", requires: ["search"], section: .search,
            usage: "--search-limit N", help: "Results returned (default 10)"),
        ModifierRule(
            "search-min-score", requires: ["search"], section: .search,
            usage: "--search-min-score S",
            help: "Minimum text similarity before hybrid ranking (-1..1); exact ids also obey it"),
        ModifierRule("schema-command", requires: ["robot-schema"], section: nil),
        ModifierRule(
            "suggest-type", requires: ["robot-suggest"], section: .suggest,
            usage: "--suggest-type T", help: "Only duplicate, dependency, label or cycle"),
        ModifierRule(
            "suggest-confidence", requires: ["robot-suggest"], section: .suggest,
            usage: "--suggest-confidence C", help: "Suggestions at or above C (0.0-1.0)"),
        ModifierRule(
            "suggest-bead", requires: ["robot-suggest"], section: .suggest,
            usage: "--suggest-bead ID", help: "Only suggestions involving the bead"),
        ModifierRule(
            "graph-format", requires: ["robot-graph"], section: .graph,
            usage: "--graph-format json|dot|mermaid", help: "The export's format"),
        ModifierRule(
            "graph-depth", requires: ["robot-graph"], section: .graph,
            usage: "--graph-depth N", help: "How deep below --graph-root (default 0, unlimited)"),
        ModifierRule(
            "graph-preset", requires: ["export-graph"], section: .export,
            usage: "--graph-preset compact|roomy", help: "The static graph's layout (default compact)"),
        ModifierRule(
            "graph-title", requires: ["export-graph"], section: .export,
            usage: "--graph-title T", help: "The graph's title (default: the project's name)"),
        ModifierRule(
            "severity", requires: ["robot-alerts", "robot-drift", "check-drift"], section: .alerts,
            usage: "--severity S", help: "Only info, warning or critical alerts"),
        ModifierRule(
            "alert-type", requires: ["robot-alerts", "robot-drift", "check-drift"], section: .alerts,
            usage: "--alert-type T", help: "Only alerts of the type, e.g. stale_issue"),
        ModifierRule(
            "alert-label", requires: ["robot-alerts", "robot-drift", "check-drift"], section: .alerts,
            usage: "--alert-label L", help: "Only alerts matching the label (not the --label scope)"),
        ModifierRule(
            "history-since",
            requires: ["robot-history", "bead-history", "robot-causality", "robot-commit"],
            section: .history, usage: "--history-since S", help: "Commits after S"),
        ModifierRule(
            "history-limit",
            requires: [
                "robot-history", "bead-history", "robot-causality", "robot-commit",
                "robot-triage", "robot-triage-by-track", "robot-triage-by-label", "robot-next",
                "robot-orphans", "robot-file-beads", "robot-file-hotspots", "robot-impact",
                "robot-file-relations", "robot-related", "robot-impact-network",
                "export-pages", "pages", "export-graph", "emit-script", "priority-brief",
                "agent-brief",
            ],
            section: .history, usage: "--history-limit N",
            help: "Commits walked (default 500, 0 for all)"),
        ModifierRule(
            "brief", requires: ["robot-triage", "robot-triage-by-track", "robot-triage-by-label"],
            section: .triage, usage: "--brief",
            help: "Compact triage: only the decision fields of each recommendation"),
        ModifierRule(
            "robot-include-inactive",
            requires: [
                "robot-triage", "robot-triage-by-track", "robot-triage-by-label",
                "robot-priority", "robot-insights", "robot-forecast", "robot-capacity",
                "emit-script", "agent-brief", "priority-brief",
                "export", "export-md", "export-pages", "pages", "export-graph",
            ],
            section: .triage, usage: "--robot-include-inactive",
            help: "Planning diagnostics for parked, blocked and container beads; never enables claims"),
        ModifierRule(
            "robot-max-results",
            requires: [
                "robot-triage", "robot-triage-by-track", "robot-triage-by-label", "robot-next",
                "robot-priority", "robot-insights", "robot-plan",
                "robot-alerts", "robot-drift", "check-drift", "robot-suggest", "robot-orphans",
                "robot-commit", "robot-sprint-list", "robot-label-health", "robot-label-flow",
                "robot-label-attention", "robot-recipes",
                "robot-file-beads", "robot-file-hotspots", "robot-file-relations", "robot-related",
                "robot-impact", "robot-impact-network", "robot-history", "bead-history",
                "robot-cass", "robot-forecast", "robot-capacity", "search", "robot-search",
                "emit-script", "priority-brief", "agent-brief",
            ],
            section: nil),
        ModifierRule(
            "robot-min-confidence",
            requires: ["robot-priority", "robot-suggest", "robot-history", "bead-history", "robot-commit"],
            section: nil),
        ModifierRule(
            "robot-history-timeout-ms",
            requires: [
                "robot-triage", "robot-triage-by-track", "robot-triage-by-label", "robot-next",
                "export-pages", "pages", "emit-script", "priority-brief", "agent-brief",
            ],
            section: .triage, usage: "--robot-history-timeout-ms N",
            help: "Budget for the git-history walk (0 is unbounded; default 10000, env BV_ROBOT_HISTORY_TIMEOUT_MS)"),
        ModifierRule(
            "robot-not-ready-labels",
            requires: [
                "robot-triage", "robot-triage-by-track", "robot-triage-by-label", "robot-next",
                "robot-plan", "robot-insights", "robot-label-flow", "robot-forecast", "robot-burndown",
                "robot-graph", "robot-diff", "diff-since", "robot-alerts", "robot-drift", "check-drift",
                "robot-blocker-chain", "robot-whatif", "robot-sprint-show", "robot-capacity",
                "robot-commit", "robot-file-beads", "robot-impact", "robot-related",
                "robot-impact-network", "robot-causality", "search", "robot-search",
                "emit-script", "priority-brief", "agent-brief", "export", "export-md",
                "export-pages", "pages", "export-graph",
            ],
            section: .triage, usage: "--robot-not-ready-labels A,B",
            help: "Labels whose beads are never a claimable top pick (env: BV_ROBOT_NOT_READY_LABELS)"),
        ModifierRule(
            "min-confidence", requires: ["robot-history", "bead-history", "robot-commit"], section: .history,
            usage: "--min-confidence C", help: "Links at or above C (0.0-1.0)"),
        ModifierRule(
            "correlation-by",
            requires: [
                "robot-confirm-correlation", "robot-reject-correlation", "robot-ignore-correlation",
            ], section: .history, usage: "--correlation-by NAME",
            help: "Who recorded the verdict (default cli)"),
        ModifierRule(
            "correlation-reason",
            requires: [
                "robot-confirm-correlation", "robot-reject-correlation", "robot-ignore-correlation",
            ], section: .history, usage: "--correlation-reason TEXT",
            help: "Why the verdict was recorded"),
        ModifierRule(
            "orphans-min-score", requires: ["robot-orphans"], section: .history,
            usage: "--orphans-min-score N", help: "Minimum suspicion score (0-100, default 30)"),
        ModifierRule(
            "file-beads-limit", requires: ["robot-file-beads"], section: .history,
            usage: "--file-beads-limit N", help: "Closed beads shown (default 20)"),
        ModifierRule(
            "hotspots-limit", requires: ["robot-file-hotspots"], section: .history,
            usage: "--hotspots-limit N", help: "Hotspots shown (default 10)"),
        ModifierRule(
            "relations-threshold", requires: ["robot-file-relations"], section: .history,
            usage: "--relations-threshold T", help: "Minimum co-change correlation (0.0-1.0)"),
        ModifierRule(
            "relations-limit", requires: ["robot-file-relations"], section: .history,
            usage: "--relations-limit N", help: "Related files shown (default 10)"),
        ModifierRule(
            "related-min-relevance", requires: ["robot-related"], section: .history,
            usage: "--related-min-relevance P", help: "Percent 0-100, or a fraction 0.0-1.0"),
        ModifierRule(
            "related-max-results", requires: ["robot-related"], section: .history,
            usage: "--related-max-results N", help: "Results per category (default 10)"),
        ModifierRule(
            "related-include-closed", requires: ["robot-related"], section: .history,
            help: "Include closed beads"),
        ModifierRule(
            "network-depth", requires: ["robot-impact-network"], section: .history,
            usage: "--network-depth N", help: "The subnetwork's depth around a bead (1-3)"),
        ModifierRule(
            "forecast-label", requires: ["robot-forecast"], section: .forecast,
            usage: "--forecast-label L", help: "Only beads carrying the label (not the --label scope)"),
        ModifierRule(
            "forecast-sprint", requires: ["robot-forecast"], section: .forecast,
            usage: "--forecast-sprint S", help: "Only the sprint's beads"),
        ModifierRule(
            "forecast-agents", requires: ["robot-forecast"], section: .forecast,
            usage: "--forecast-agents N", help: "Agents working in parallel (default 1)"),
        ModifierRule(
            "agents", requires: ["robot-capacity"], section: .capacity,
            usage: "--agents N", help: "Agents working in parallel (default 1)"),
        ModifierRule(
            "capacity-label", requires: ["robot-capacity"], section: .capacity,
            usage: "--capacity-label L", help: "Only beads carrying the label (not the --label scope)"),
        ModifierRule(
            "robot-by-label", requires: ["robot-priority"], section: .priority,
            usage: "--robot-by-label L", help: "Only recommendations for beads carrying the label"),
        ModifierRule(
            "robot-by-assignee", requires: ["robot-priority"], section: .priority,
            usage: "--robot-by-assignee A", help: "Only recommendations for the assignee's beads"),
        ModifierRule(
            "script-limit", requires: ["emit-script"], section: .export,
            usage: "--script-limit N", help: "Beads in the script (default 5)"),
        ModifierRule(
            "script-format", requires: ["emit-script"], section: .export,
            usage: "--script-format bash|fish|zsh", help: "The script's shell (default bash)"),
        ModifierRule(
            "pages-title", requires: ["export-pages"], section: .export,
            usage: "--pages-title T", help: "The site's title"),
        ModifierRule(
            "pages-subtitle", requires: ["export-pages"], section: .export,
            usage: "--pages-subtitle T", help: "The site's subtitle"),
        ModifierRule(
            "pages-include-closed", requires: ["export-pages"], section: .export,
            usage: "--pages-include-closed[=false]", help: "Closed beads in the site (default true)"),
        ModifierRule(
            "pages-include-history", requires: ["export-pages", "agent-brief"], section: .export,
            usage: "--pages-include-history[=false]", help: "Git history for time travel (default true)"),
        ModifierRule(
            "watch-export", requires: ["export-pages"], section: .export,
            usage: "--watch-export", help: "Re-export the site whenever the beads change"),
        // bv v0.30.0 appends this rule after the others, and only for a
        // non-TUI invocation: --graph-root scopes every robot command below.
        ModifierRule(
            "graph-root",
            requires: [
                "robot-graph", "robot-triage", "robot-triage-by-track", "robot-triage-by-label",
                "robot-next", "robot-plan", "robot-insights", "robot-priority", "robot-forecast",
                "robot-capacity", "robot-burndown", "robot-sprint-list", "robot-sprint-show",
                "robot-alerts", "robot-suggest", "robot-label-health", "robot-label-flow",
                "robot-label-attention", "robot-blocker-chain", "robot-whatif", "robot-check-dep",
                "robot-history", "bead-history", "robot-orphans", "robot-file-hotspots",
                "robot-file-beads", "robot-file-relations", "robot-related", "robot-commit",
                "robot-impact", "robot-impact-network", "robot-causality",
                "robot-explain-correlation", "robot-cass", "save-baseline", "check-drift",
                "robot-drift", "diff-since", "robot-diff", "search", "robot-search", "export",
                "export-md", "export-graph", "export-pages", "pages", "priority-brief",
                "agent-brief", "emit-script", "debug-render",
            ], section: .graph, usage: "--graph-root ID",
            help: "The subgraph below a bead, which every robot command then answers over"),
        ModifierRule(
            "search-mode", requires: ["search"], section: .search,
            usage: "--search-mode text|hybrid", help: "How results are ranked"),
        ModifierRule(
            "search-preset", requires: ["search"], section: .search,
            usage: "--search-preset NAME", help: "The hybrid ranking's weight preset"),
    ]

    /// The rule for a modifier, by name without `--`.
    public static func rule(_ flag: String) -> ModifierRule? {
        all.first { $0.flag == flag }
    }

    /// Every flag a modifier is given beside: bv's `validateModifierFlags`.
    /// `given` holds each flag on the command line, set or not — bv's
    /// `Changed` — and `isActive` says whether a required flag, under bv's
    /// name, is in effect: a command selected, a value that is not blank.
    /// Returns the first broken rule's message, nil when none is broken.
    public static func violation(
        given: Set<String>, isActive: (String) -> Bool
    ) -> String? {
        for rule in all where given.contains(rule.flag) {
            if !rule.requires.contains(where: isActive) { return rule.message }
        }
        return nil
    }

    /// The help lines for a section: each modifier with what it needs beside
    /// it, named as vbx-cli spells it. `spelling` maps a required bv flag to
    /// vbx-cli's, or to nil for one vbx-cli has no flag for.
    public static func helpLines(
        _ section: ModifierSection, spelling: (String) -> String?, width: Int = 79
    ) -> [String] {
        let indent = String(repeating: " ", count: 23)
        var lines: [String] = []
        for rule in all where rule.section == section {
            var names: [String] = []
            for required in rule.requires {
                if let name = spelling(required), !names.contains(name) { names.append(name) }
            }
            let text = rule.help + (names.isEmpty ? "" : "; with " + names.joined(separator: ", "))
            let head = "  " + rule.usage
            if head.count <= indent.count - 1 {
                let padded = head.padding(toLength: indent.count, withPad: " ", startingAt: 0)
                lines.append(contentsOf: wrap(text, first: padded, indent: indent, width: width))
            } else {
                lines.append(head)
                lines.append(contentsOf: wrap(text, first: indent, indent: indent, width: width))
            }
        }
        return lines
    }

    /// Wraps text at word boundaries, the first line after `first`.
    static func wrap(_ text: String, first: String, indent: String, width: Int) -> [String] {
        var lines: [String] = []
        var line = first
        var empty = true
        for word in text.split(separator: " ") {
            if !empty, line.count + 1 + word.count > width {
                lines.append(line)
                line = indent
                empty = true
            }
            line += (empty ? "" : " ") + word
            empty = false
        }
        if !empty { lines.append(line) }
        return lines
    }
}

/// A flag bv honours on every command and vbx-cli reads on one: `--as-of`
/// replaces the loaded issue set in bv, `--diff-since` is the diff's base.
/// vbx-cli refuses the flag beside any other command, or an export that does
/// not read it, rather than answer for the present with exit 0 (vbx-xthd). Unlike `ModifierRule`
/// this is a divergence from bv, not a copy of its rule, so it has its own
/// table and the parity harness compares it as vbx-cli refusing where bv
/// answers.
public struct UnhonouredModifier: Sendable, Equatable {
    /// The spellings that fill the one slot, without the leading `--`; the
    /// first is the one the message names.
    public let flags: [String]
    /// The commands that read the flag.
    public let honouredBy: [String]
    /// Whether `--export` / `--export-md` read it: `--diff-since` renders
    /// bv v0.29.0's "Changes since" summary into the report (vbx-axvt).
    public let honouredByExport: Bool

    public init(flags: [String], honouredBy: [String], honouredByExport: Bool = false) {
        self.flags = flags
        self.honouredBy = honouredBy
        self.honouredByExport = honouredByExport
    }

    /// The refusal for a command that does not read it, or for an export.
    public func message(command: String?) -> String {
        "--\(flags[0]) is not supported with "
            + (command.map { "--\($0)" } ?? "an export")
    }
}

extension ModifierRules {
    /// The history and correlation commands, which bv 0.26 answers at
    /// the revision `--as-of` names rather than the present, and
    /// `--robot-cass`, which bv 0.27 answers as of that commit's time.
    public static let asOfHistoryCommands = [
        "robot-history", "robot-causality", "robot-related", "robot-impact-network",
        "robot-orphans", "robot-file-beads", "robot-file-hotspots", "robot-file-relations",
        "robot-impact", "robot-cass",
    ]

    public static let unhonoured: [UnhonouredModifier] = [
        UnhonouredModifier(
            flags: ["as-of", "revision"], honouredBy: ["robot-snapshot"] + asOfHistoryCommands),
        UnhonouredModifier(flags: ["diff-since"], honouredBy: ["robot-diff"], honouredByExport: true),
    ]

    /// The first given flag a selected command, or an export, does not read.
    /// `--robot-diff --diff-since A --as-of B` is refused for `--as-of`: bv
    /// diffs A against the state at B, which vbx-cli does not.
    public static func unhonouredViolation(
        given: Set<String>, command: String?, exporting: Bool
    ) -> String? {
        guard command != nil || exporting else { return nil }
        for rule in unhonoured where rule.flags.contains(where: given.contains) {
            if exporting ? !rule.honouredByExport : !rule.honouredBy.contains(command ?? "") {
                return rule.message(command: exporting ? nil : command)
            }
        }
        return nil
    }
}

/// A flag whose value must be one of a fixed set — bv's `enumFlagRule`, from
/// `cmd/bv/main.go` at the engine's beads_viewer version. bv checks these
/// right after its modifier rules, with the same exit status 1.
public struct EnumRule: Sendable, Equatable {
    /// The flag, without the leading `--`.
    public let flag: String
    /// The values it accepts, in bv's order — the order its error lists them.
    public let allowed: [String]

    /// bv's `validateEnumFlags` for one given value: nil when the value,
    /// trimmed and lowercased, is allowed, else bv's message word for word,
    /// with its "did you mean" when a value is close enough.
    public func violation(_ value: String) -> String? {
        let normalized = value.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let expected = "invalid --\(flag) \(goQuoted(value)) (expected one of "
            + allowed.joined(separator: ", ") + ")"
        if normalized.isEmpty { return expected }
        if allowed.contains(normalized) { return nil }
        guard let suggestion = closest(to: normalized) else { return expected }
        return expected + "; did you mean \(goQuoted(suggestion))?"
    }

    /// bv's `suggestClosest`: the nearest allowed value by byte edit distance,
    /// within a bound that grows with the value's length; a tie goes to the
    /// candidate that sorts first, by bv's own comparison.
    func closest(to value: String) -> String? {
        var best: String?
        var bestDistance: Int
        switch value.utf8.count {
        case ...4: bestDistance = 2
        case ...10: bestDistance = 3
        default: bestDistance = 4
        }
        for candidate in allowed {
            let normalized = candidate.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            if normalized.isEmpty { continue }
            let distance = EnumRule.editDistance(value, normalized)
            if distance <= bestDistance,
                best == nil || distance < bestDistance || normalized < best!.lowercased()
            {
                best = candidate
                bestDistance = distance
            }
        }
        return best
    }

    /// bv's `levenshteinDistance`, over bytes as Go indexes a string.
    static func editDistance(_ a: String, _ b: String) -> Int {
        let a = Array(a.utf8)
        let b = Array(b.utf8)
        if a == b { return 0 }
        if a.isEmpty { return b.count }
        if b.isEmpty { return a.count }
        var previous = Array(0...b.count)
        for i in 1...a.count {
            var current = [i] + Array(repeating: 0, count: b.count)
            for j in 1...b.count {
                let cost = a[i - 1] == b[j - 1] ? 0 : 1
                current[j] = min(current[j - 1] + 1, previous[j] + 1, previous[j - 1] + cost)
            }
            previous = current
        }
        return previous[b.count]
    }
}

/// Go's `%q` for the values a flag is given: quoted, with the quote, the
/// backslash and the common control characters escaped.
func goQuoted(_ value: String) -> String {
    var out = "\""
    for scalar in value.unicodeScalars {
        switch scalar {
        case "\"": out += "\\\""
        case "\\": out += "\\\\"
        case "\n": out += "\\n"
        case "\t": out += "\\t"
        case "\r": out += "\\r"
        default:
            if scalar.value < 0x20 || scalar.value == 0x7f {
                out += String(format: "\\x%02x", scalar.value)
            } else {
                out.unicodeScalars.append(scalar)
            }
        }
    }
    return out + "\""
}

public enum EnumRules {
    /// bv's enum rules for every enum flag vbx-cli accepts, in bv's order.
    public static let all: [EnumRule] = [
        EnumRule(flag: "graph-format", allowed: ["json", "dot", "mermaid"]),
        EnumRule(flag: "script-format", allowed: ["bash", "fish", "zsh"]),
    ]

    /// The first given flag whose value is not allowed: bv's
    /// `validateEnumFlags`. `value` returns a flag's value as given, or nil
    /// when the flag was not on the command line — bv's `Changed`.
    public static func violation(value: (String) -> String?) -> String? {
        for rule in all {
            if let given = value(rule.flag), let message = rule.violation(given) {
                return message
            }
        }
        return nil
    }
}
