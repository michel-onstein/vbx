import Foundation
import Testing

@testable import VBXCore

/// vbx-cli's spelling of bv's active flags, for a command and the flags given
/// beside it — the shape of the CLI's `isActive`, small enough to state here.
private func active(command: String?, id: String? = nil, also: Set<String> = []) -> (String) -> Bool {
    { flag in
        if also.contains(flag) { return true }
        if flag == "bead-history" { return command == "robot-history" && id != nil }
        return flag == command
    }
}

@Test("bv's message names one required flag bare, and several as one of a, b or c")
func modifierMessages() {
    #expect(ModifierRules.rule("orphans-min-score")?.message
        == "--orphans-min-score requires --robot-orphans")
    #expect(ModifierRules.rule("min-confidence")?.message
        == "--min-confidence requires one of --robot-history, --bead-history or --robot-commit")
    #expect(ModifierRules.rule("history-since")?.message
        == "--history-since requires one of --robot-history, --bead-history, --robot-causality or --robot-commit")
}

// Regression (vbx-uao): vbx-cli answered --robot-orphans --history-limit 3
// where bv v0.26 refused it; v0.27.0 takes it there, so the refusal is now
// pinned beside a command that does not walk history.
@Test(
    "Every history modifier is refused beside a command that does not take it",
    arguments: [
        ("history-limit", "robot-plan"), ("history-since", "robot-orphans"), ("history-since", "robot-file-hotspots"),
        ("min-confidence", "robot-priority"), ("orphans-min-score", "robot-file-hotspots"),
        ("file-beads-limit", "robot-file-relations"), ("hotspots-limit", "robot-orphans"),
        ("relations-threshold", "robot-file-beads"), ("relations-limit", "robot-impact"),
        ("related-min-relevance", "robot-causality"), ("related-max-results", "robot-history"),
        ("related-include-closed", "robot-impact-network"), ("network-depth", "robot-related"),
    ])
func historyModifierRefused(modifier: String, command: String) {
    let message = ModifierRules.violation(given: [modifier, command], isActive: active(command: command))
    #expect(message == ModifierRules.rule(modifier)?.message)
    #expect(message?.hasPrefix("--\(modifier) requires ") == true)
}

@Test(
    "A modifier beside a command it modifies is accepted",
    arguments: [
        ("history-limit", "robot-history"), ("history-limit", "robot-causality"),
        ("history-since", "robot-causality"), ("min-confidence", "robot-history"),
        ("orphans-min-score", "robot-orphans"), ("file-beads-limit", "robot-file-beads"),
        ("hotspots-limit", "robot-file-hotspots"), ("relations-limit", "robot-file-relations"),
        ("related-include-closed", "robot-related"), ("network-depth", "robot-impact-network"),
        ("forecast-agents", "robot-forecast"), ("agents", "robot-capacity"),
        ("severity", "robot-alerts"), ("robot-not-ready-labels", "robot-next"),
        ("robot-by-label", "robot-priority"), ("suggest-confidence", "robot-suggest"),
        // bv v0.27.0's wider rules (vbx-987b.1.9).
        ("history-limit", "robot-orphans"), ("history-limit", "robot-impact"),
        ("history-limit", "robot-triage"), ("severity", "robot-drift"),
        ("robot-max-results", "robot-alerts"), ("robot-max-results", "robot-priority"),
        ("robot-min-confidence", "robot-priority"), ("robot-min-confidence", "robot-suggest"),
        ("min-confidence", "robot-commit"),
        // bv v0.30.0's wider --robot-not-ready-labels rule (vbx-987b.4.4).
        ("robot-not-ready-labels", "robot-insights"), ("robot-not-ready-labels", "robot-label-flow"),
        ("robot-not-ready-labels", "robot-burndown"), ("robot-not-ready-labels", "robot-graph"),
        ("robot-not-ready-labels", "robot-diff"), ("robot-not-ready-labels", "robot-alerts"),
        ("robot-not-ready-labels", "robot-drift"), ("robot-not-ready-labels", "robot-blocker-chain"),
        ("robot-not-ready-labels", "robot-whatif"), ("robot-not-ready-labels", "robot-sprint-show"),
        ("robot-not-ready-labels", "robot-capacity"), ("robot-not-ready-labels", "robot-impact"),
        ("robot-not-ready-labels", "robot-related"), ("robot-not-ready-labels", "robot-causality"),
        ("robot-not-ready-labels", "robot-search"), ("robot-not-ready-labels", "export-pages"),
    ])
func modifierAccepted(modifier: String, command: String) {
    #expect(ModifierRules.violation(given: [modifier], isActive: active(command: command)) == nil)
}

// bv v0.27.0 (vbx-987b.1.5): a hook's approval is meaningful only beside an
// export, and the rule lists bv's seven commands in bv's order.
@Test("--trust-hooks and --hook-env are refused alone and accepted beside an export")
func hookTrustModifiers() {
    #expect(ModifierRules.rule("trust-hooks")?.message
        == "--trust-hooks requires one of --export, --export-md, --export-pages, --export-graph, "
        + "--priority-brief, --agent-brief or --pages")
    for modifier in ["trust-hooks", "hook-env"] {
        #expect(ModifierRules.violation(given: [modifier], isActive: active(command: nil)) != nil)
        #expect(ModifierRules.violation(
            given: [modifier], isActive: active(command: nil, also: ["export"])) == nil)
    }
}

@Test("bv's --bead-history is active as --robot-history with an id")
func beadHistoryCounts() {
    #expect(ModifierRules.violation(
        given: ["history-limit"], isActive: active(command: "robot-history", id: "x")) == nil)
}

@Test("A flag that is not a command — --export, --search — satisfies its modifiers")
func flagRequirements() {
    #expect(ModifierRules.violation(
        given: ["export-format"], isActive: active(command: nil, also: ["export-md"])) == nil)
    #expect(ModifierRules.violation(
        given: ["search-mode"], isActive: active(command: "robot-triage")) != nil)
    #expect(ModifierRules.violation(
        given: ["robot-search", "search-mode"],
        isActive: active(command: "robot-search", also: ["search"])) == nil)
}

@Test("Two misused modifiers are refused for the first in bv's order")
func firstRuleWins() {
    // bv lists history-since before history-limit, whatever the command line's order.
    let message = ModifierRules.violation(
        given: ["history-limit", "history-since", "robot-orphans"],
        isActive: active(command: "robot-orphans"))
    #expect(message?.hasPrefix("--history-since ") == true)
}

@Test("Each modifier has one rule, and each rule requires something")
func rulesAreWellFormed() {
    let flags = ModifierRules.all.map(\.flag)
    #expect(Set(flags).count == flags.count)
    #expect(ModifierRules.all.allSatisfy { !$0.requires.isEmpty })
    // Every listed modifier says what it does.
    #expect(ModifierRules.all.filter { $0.section != nil }.allSatisfy { !$0.help.isEmpty })
}

// vbx-pfy: vbx-cli spelled four of bv's modifiers its own way, so bv's rules
// for them could not apply. They take bv's names and bv's rules now.
@Test("bv's search, suggest and graph modifiers have bv's rules")
func renamedModifierRules() {
    #expect(ModifierRules.rule("search-limit")?.message == "--search-limit requires --search")
    #expect(ModifierRules.rule("suggest-bead")?.message
        == "--suggest-bead requires --robot-suggest")
    #expect(ModifierRules.rule("graph-depth")?.message == "--graph-depth requires --robot-graph")
    let graphRoot = ModifierRules.rule("graph-root")?.message
    #expect(graphRoot?.hasPrefix("--graph-root requires one of --robot-graph, --robot-triage,") == true)
    #expect(graphRoot?.hasSuffix(" --agent-brief, --emit-script or --debug-render") == true)
    // vbx-cli's own spellings are gone, with no rule left behind for them.
    for old in ["limit", "depth", "root", "threshold"] {
        #expect(ModifierRules.rule(old) == nil)
    }
}

// vbx-987b.4.3: bv v0.30.0 lets --graph-root scope every robot command, not
// the graph, triage and next alone; the commands that still refuse it are the
// ones with no analysis to root (metrics, recipes).
@Test(
    "--graph-root modifies every command bv v0.30.0 scopes with it",
    arguments: [
        ("robot-graph", true), ("robot-triage", true), ("robot-next", true),
        ("robot-plan", true), ("robot-insights", true), ("robot-suggest", true),
        ("robot-alerts", true), ("robot-burndown", true), ("search", true),
        ("robot-metrics", false), ("robot-recipes", false), ("robot-baseline", false),
    ])
func graphRootCommands(command: String, accepted: Bool) {
    let message = ModifierRules.violation(
        given: ["graph-root", command], isActive: active(command: command))
    #expect((message == nil) == accepted)
}

@Test("--search-limit needs a query, not just --robot-search")
func searchLimitNeedsQuery() {
    #expect(ModifierRules.violation(
        given: ["search-limit", "robot-search"], isActive: active(command: "robot-search"))
        == "--robot-search requires --search")
    #expect(ModifierRules.violation(
        given: ["search-limit"], isActive: active(command: "robot-triage"))
        == "--search-limit requires --search")
    #expect(ModifierRules.violation(
        given: ["search-limit", "robot-search", "search"],
        isActive: active(command: "robot-search", also: ["search"])) == nil)
}

@Test(
    "--graph-format is refused outside bv's values, with bv's message",
    arguments: [
        ("svg", #"invalid --graph-format "svg" (expected one of json, dot, mermaid)"#),
        ("dott",
         #"invalid --graph-format "dott" (expected one of json, dot, mermaid); did you mean "dot"?"#),
        ("", #"invalid --graph-format "" (expected one of json, dot, mermaid)"#),
        ("mermiad",
         #"invalid --graph-format "mermiad" (expected one of json, dot, mermaid); did you mean "mermaid"?"#),
        ("js",
         #"invalid --graph-format "js" (expected one of json, dot, mermaid); did you mean "json"?"#),
        ("graphviz", #"invalid --graph-format "graphviz" (expected one of json, dot, mermaid)"#),
        (#"a"b"#, #"invalid --graph-format "a\"b" (expected one of json, dot, mermaid)"#),
    ])
func graphFormatRefused(value: String, message: String) {
    #expect(EnumRules.violation { $0 == "graph-format" ? value : nil } == message)
}

@Test("--graph-format accepts bv's values whatever their case and padding")
func graphFormatAccepted() {
    for value in ["json", "dot", "mermaid", "DOT", " json ", "Mermaid"] {
        #expect(EnumRules.violation { $0 == "graph-format" ? value : nil } == nil, "\(value)")
    }
    // A flag that was not given is never checked.
    #expect(EnumRules.violation { _ in nil } == nil)
}

@Test("--help lists a modifier with what it needs, in vbx-cli's spelling")
func helpLinesFollowTheRule() {
    let lines = ModifierRules.helpLines(.history) { flag in
        flag == "bead-history" ? nil : "--" + flag
    }
    let text = lines.joined(separator: "\n")
    #expect(text.contains("--history-limit N"))
    #expect(text.contains("--robot-history,"))
    #expect(!text.contains("bead-history"))
    #expect(lines.allSatisfy { $0.count <= 79 })
    // A modifier that is not listed in its section's help is in another.
    let listed = ModifierSection.allCases.flatMap {
        ModifierRules.helpLines($0) { "--" + $0 }
    }.joined(separator: "\n")
    for rule in ModifierRules.all where rule.section != nil {
        #expect(listed.contains(rule.usage), "\(rule.flag) is missing from --help")
    }
}

// Regression (vbx-xthd): --as-of and --diff-since shared one slot and were
// silently ignored by every command that did not read it, answering for the
// present with exit 0.
@Test(
    "--as-of and --diff-since are refused beside a command that does not read them",
    arguments: [
        ("as-of", "robot-triage"), ("as-of", "robot-plan"), ("as-of", "robot-insights"),
        ("as-of", "robot-alerts"), ("as-of", "robot-diff"),
        ("revision", "robot-triage"), ("diff-since", "robot-triage"),
        ("diff-since", "robot-snapshot"), ("diff-since", "robot-history"),
        ("as-of", "robot-correlation-stats"),
    ])
func unhonouredRefused(flag: String, command: String) {
    let name = flag == "revision" ? "as-of" : flag
    #expect(
        ModifierRules.unhonouredViolation(given: [flag, command], command: command, exporting: false)
            == "--\(name) is not supported with --\(command)")
}

@Test("--as-of is read by --robot-snapshot and --diff-since by --robot-diff")
func unhonouredAccepted() {
    #expect(ModifierRules.unhonouredViolation(
        given: ["as-of"], command: "robot-snapshot", exporting: false) == nil)
    #expect(ModifierRules.unhonouredViolation(
        given: ["revision"], command: "robot-snapshot", exporting: false) == nil)
    #expect(ModifierRules.unhonouredViolation(
        given: ["diff-since"], command: "robot-diff", exporting: false) == nil)
    #expect(ModifierRules.unhonouredViolation(
        given: ["as-of"], command: nil, exporting: false) == nil)
}

@Test(
    "--as-of is read by each of the history commands and --robot-cass (vbx-nvs7)",
    arguments: ModifierRules.asOfHistoryCommands)
func asOfReadByHistoryCommands(command: String) {
    #expect(ModifierRules.unhonouredViolation(
        given: ["as-of", command], command: command, exporting: false) == nil)
    #expect(ModifierRules.unhonouredViolation(
        given: ["revision", command], command: command, exporting: false) == nil)
}

@Test("--robot-diff with both flags is refused for --as-of, which vbx-cli does not port")
func diffWithBothFlagsRefused() {
    #expect(ModifierRules.unhonouredViolation(
        given: ["diff-since", "as-of", "robot-diff"], command: "robot-diff", exporting: false)
        == "--as-of is not supported with --robot-diff")
}

// vbx-axvt: an export reads --diff-since as bv v0.29.0's "Changes since"
// summary, and still refuses --as-of.
@Test("An export reads --diff-since and refuses --as-of")
func exportReadsDiffSinceRefusesAsOf() {
    #expect(ModifierRules.unhonouredViolation(
        given: ["as-of"], command: nil, exporting: true) == "--as-of is not supported with an export")
    #expect(ModifierRules.unhonouredViolation(
        given: ["diff-since"], command: nil, exporting: true) == nil)
    #expect(ModifierRules.unhonouredViolation(
        given: ["diff-since", "as-of"], command: nil, exporting: true)
        == "--as-of is not supported with an export")
}

@Test("bv v0.27.0's --robot-max-results and --robot-min-confidence are refused where it refuses them")
func robotResultModifiersRefused() {
    #expect(ModifierRules.violation(
        given: ["robot-max-results"], isActive: active(command: "robot-graph"))
        .map { $0.hasPrefix("--robot-max-results requires one of --robot-triage") } == true)
    #expect(ModifierRules.violation(
        given: ["robot-min-confidence"], isActive: active(command: "robot-triage"))
        == "--robot-min-confidence requires one of --robot-priority, --robot-suggest, --robot-history, --bead-history or --robot-commit")
}

@Test("pflag 1.1's value errors name what the flag wanted")
func valueErrorsAreNotStrconvs() throws {
    #expect(throws: FlagFailure.self) { try FlagSpecs.boolValue("maybe", flag: "--x") }
    do {
        _ = try FlagSpecs.boolValue("maybe", flag: "--x")
    } catch let failure as FlagFailure {
        #expect(failure.message == "invalid argument \"maybe\" for \"--x\" flag: must be true or false")
    }
}

@Test("bv v0.27.0's --brief, --robot-include-inactive and --robot-history-timeout-ms are refused beside the wrong command")
func v027FlagsRefused() {
    #expect(ModifierRules.violation(given: ["brief"], isActive: active(command: "robot-next"))
        == "--brief requires one of --robot-triage, --robot-triage-by-track or --robot-triage-by-label")
    #expect(ModifierRules.violation(given: ["brief"], isActive: active(command: "robot-triage")) == nil)
    #expect(ModifierRules.violation(
        given: ["robot-include-inactive"], isActive: active(command: "robot-plan")) != nil)
    for command in ["robot-triage", "robot-priority", "robot-insights", "robot-forecast", "robot-capacity", "export"] {
        #expect(ModifierRules.violation(
            given: ["robot-include-inactive"], isActive: active(command: command)) == nil)
    }
    #expect(ModifierRules.violation(
        given: ["robot-history-timeout-ms"], isActive: active(command: "robot-priority")) != nil)
    #expect(ModifierRules.violation(
        given: ["robot-history-timeout-ms"], isActive: active(command: "robot-next")) == nil)
}

@Test("The history budget is the flag, else the environment, else the engine's default")
func historyTimeoutResolution() {
    let env = ["BV_ROBOT_HISTORY_TIMEOUT_MS": " 250 "]
    #expect(ModifierRules.resolvedHistoryTimeout(flag: 0, environment: env) == 0)
    #expect(ModifierRules.resolvedHistoryTimeout(flag: nil, environment: env) == 250)
    #expect(ModifierRules.resolvedHistoryTimeout(flag: -1, environment: env) == 250)
    #expect(ModifierRules.resolvedHistoryTimeout(flag: nil, environment: [:]) == nil)
    #expect(ModifierRules.resolvedHistoryTimeout(
        flag: nil, environment: ["BV_ROBOT_HISTORY_TIMEOUT_MS": "soon"]) == nil)
    #expect(ModifierRules.resolvedHistoryTimeout(
        flag: nil, environment: ["BV_ROBOT_HISTORY_TIMEOUT_MS": "-5"]) == nil)
}

// vbx-qajc: the graph, script and site modifiers each need their own export,
// and --script-format's values are bv's enum.
@Test("The graph, script and site modifiers are refused alone and accepted beside their export")
func graphScriptAndSiteModifiers() {
    let pairs = [
        ("graph-preset", "export-graph"), ("graph-title", "export-graph"),
        ("script-limit", "emit-script"), ("script-format", "emit-script"),
        ("pages-title", "export-pages"), ("pages-subtitle", "export-pages"),
        ("pages-include-closed", "export-pages"), ("watch-export", "export-pages"),
    ]
    for (modifier, command) in pairs {
        #expect(ModifierRules.violation(given: [modifier], isActive: active(command: nil)) != nil)
        #expect(ModifierRules.violation(
            given: [modifier], isActive: active(command: nil, also: [command])) == nil)
        #expect(ModifierRules.violation(
            given: [modifier], isActive: active(command: "robot-triage")) != nil)
    }
}

@Test("--script-format accepts bash, fish and zsh and suggests the nearest on a typo")
func scriptFormatEnum() {
    for value in ["bash", "fish", "ZSH"] {
        #expect(EnumRules.violation(value: { $0 == "script-format" ? value : nil }) == nil)
    }
    #expect(EnumRules.violation(value: { $0 == "script-format" ? "bsh" : nil })
        == "invalid --script-format \"bsh\" (expected one of bash, fish, zsh); did you mean \"bash\"?")
    #expect(EnumRules.violation(value: { $0 == "script-format" ? "powershell" : nil })
        == "invalid --script-format \"powershell\" (expected one of bash, fish, zsh)")
}
