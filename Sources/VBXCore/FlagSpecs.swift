import Foundation

/// What a vbx-cli flag's value is, and so how it is parsed.
public enum FlagKind: Sendable, Equatable {
    /// Text, kept as given.
    case string
    /// Text, lowercased (`--format`).
    case lowercased
    /// pflag `Int`.
    case int
    /// pflag `Float64`.
    case double
    /// bv's `--related-min-relevance`: an int percent 0-100, or a fraction
    /// 0.0-1.0 when the value holds a ".".
    case percentOrFraction
    /// Comma-separated text (`--files`).
    case commaList
    /// Text, once per occurrence (`--id-pattern`).
    case repeated
    /// A switch: present means true, `=false` means not given.
    case flag
    /// pflag `Bool` that is true when bare and takes `=value`
    /// (`--export-include-graph`).
    case optionalBool
}

/// A parsed flag value.
public enum FlagValue: Sendable, Equatable {
    case string(String)
    case int(Int)
    case double(Double)
    case list([String])
    case bool(Bool)

    /// The value as the engine's JSON request carries it.
    public var requestValue: Any {
        switch self {
        case .string(let value): value
        case .int(let value): value
        case .double(let value): value
        case .list(let value): value
        case .bool(let value): value
        }
    }
}

/// A flag's value pflag or bv refuses. `status` is the exit code (bv exits 1
/// for a value pflag cannot parse, vbx-cli's own refusals are 2), and `bare`
/// marks cobra's own flag-parse line, which carries no "Error: ".
public struct FlagFailure: Error, Equatable, Sendable {
    public let message: String
    public var status: Int32 = 2
    public var bare = false
}

/// One vbx-cli flag, declared once: what the parser reads, which request key
/// the request builders send it under, and the line `--help` prints for it.
public struct FlagSpec: Sendable, Equatable {
    /// Without the leading `--`.
    public let name: String
    /// Other spellings, with their dashes (`-f`, `--revision`).
    public let aliases: [String]
    public let kind: FlagKind
    /// The engine request field this flag fills, or nil when it is not sent
    /// as itself (a path, a format, a flag read some other way).
    public let requestKey: String?
    /// The value used when the flag is not given and the engine needs one.
    public let defaultValue: FlagValue?
    /// The flag as `--help` writes it, with its value placeholder; nil when
    /// the flag's help is a modifier rule's or a shared line's.
    public let usage: String?
    public let help: [String]

    init(
        _ name: String, _ kind: FlagKind, aliases: [String] = [], request: String? = nil,
        defaultValue: FlagValue? = nil, usage: String? = nil, help: [String] = []
    ) {
        self.name = name
        self.kind = kind
        self.aliases = aliases
        self.requestKey = request
        self.defaultValue = defaultValue
        self.usage = usage
        self.help = help
    }

    /// Every spelling on the command line.
    public var spellings: [String] { ["--" + name] + aliases }

    /// Parses the flag's raw text. A `.flag` and an `.optionalBool` take
    /// pflag's boolean spelling; the others are refused as pflag refuses.
    public func parse(_ raw: String) throws -> FlagValue {
        let flag = "--" + name
        switch kind {
        case .string, .repeated: return .string(raw)
        case .lowercased: return .string(raw.lowercased())
        case .int: return .int(try FlagSpecs.intValue(raw, flag: flag))
        case .double: return .double(try FlagSpecs.doubleValue(raw, flag: flag))
        case .percentOrFraction:
            return .int(try FlagSpecs.parsePercentOrFraction(raw, flag: name))
        case .commaList: return .list(raw.split(separator: ",").map(String.init))
        case .flag, .optionalBool: return .bool(try FlagSpecs.boolValue(raw, flag: flag))
        }
    }
}

/// vbx-cli's flags, declared once. The parser, the request builders and
/// `--help` read this table, so one place splits `--flag=value` and one place
/// validates a number: a flag added here takes `=value`, refuses a bad
/// number and reaches the engine under its request key, with nothing else to
/// remember (vbx-q983).
///
/// The command flags (`--robot-*`, `--feedback-*`, `--save-baseline`,
/// `--json`, `--toon`) are not here: they are ``robotCommands``-style
/// selections, not values.
public enum FlagSpecs {
    public static let all: [FlagSpec] = [
        // Where to read.
        FlagSpec("path", .string, usage: "--path PATH",
            help: ["Folder, .beads directory, data file or workspace.yaml"]),
        FlagSpec("workspace", .string, usage: "--workspace FILE",
            help: ["Load this .bv/workspace.yaml, skipping discovery"]),
        FlagSpec("format", .lowercased, aliases: ["-f"], usage: "--format json|toon",
            help: ["Output format (default json)"]),

        // Scope.
        FlagSpec("label", .string, request: "label", usage: "--label L",
            help: ["The label's subgraph; only its beads are picked"]),
        FlagSpec("recipe", .string, request: "recipe", usage: "--recipe NAME|FILE",
            help: ["What a recipe selects — a name, or a .yaml/.yml path"]),
        // bv's --repo: every command, no modifier rule (vbx-3q2e).
        FlagSpec("repo", .string, request: "repo", usage: "--repo PREFIX",
            help: ["Only beads whose id or source repo starts with PREFIX"]),
        FlagSpec("as-of", .string, aliases: ["--revision"]),
        FlagSpec("diff-since", .string, usage: "--diff-since REV",
            help: [
                "With --export or --export-md (markdown, html or json),",
                "add bv's \"Changes since REV\" summary; with --robot-diff,",
                "the revision to diff against",
            ]),

        // Reports.
        FlagSpec("export", .string, usage: "--export FILE",
            help: ["Write a report; a --recipe supplies export defaults"]),
        FlagSpec("export-md", .string, usage: "--export-md FILE",
            help: ["The same, always Markdown"]),
        FlagSpec("priority-brief", .string, usage: "--priority-brief FILE",
            help: ["Write bv's priority brief: a triage and its decision intel as Markdown"]),
        FlagSpec("agent-brief", .string, usage: "--agent-brief DIR",
            help: ["Write bv's agent brief bundle: triage, insights, brief, plan and companions"]),
        FlagSpec("export-graph", .string, usage: "--export-graph FILE",
            help: [
                "Write the dependency graph: .html is interactive,",
                ".svg or .png a static picture; html or an empty value",
                "names an HTML file after the project",
            ]),
        FlagSpec("graph-preset", .lowercased, request: "preset"),
        FlagSpec("graph-title", .string, request: "title"),
        FlagSpec("export-pages", .string, usage: "--export-pages DIR",
            help: ["Write a static site (the Export Static Site bundle) into DIR"]),
        FlagSpec("pages-title", .string, request: "title"),
        FlagSpec("pages-subtitle", .string, request: "subtitle"),
        FlagSpec("pages-include-closed", .optionalBool, request: "include_closed"),
        FlagSpec("pages-include-history", .optionalBool, request: "include_history"),
        FlagSpec("watch-export", .optionalBool),
        FlagSpec("emit-script", .flag, usage: "--emit-script",
            help: ["Print a shell script for the top ready beads"]),
        FlagSpec("script-limit", .int, request: "limit"),
        FlagSpec("script-format", .lowercased, request: "format"),
        FlagSpec("export-format", .string, request: "format"),
        FlagSpec("export-template", .string, request: "template"),
        FlagSpec("export-include-graph", .optionalBool, request: "include_graph"),
        FlagSpec("trust-hooks", .string, request: "trust_hooks"),
        FlagSpec("hook-env", .repeated, request: "hook_env"),
        // bv's AGENTS.md editing (vbx-frrg). The five actions are parsed by
        // hand beside the feedback pair; these two modify them.
        FlagSpec("agents-dry-run", .flag, usage: "--agents-dry-run",
            help: ["With --agents-*, show what would happen without writing"]),
        FlagSpec("agents-force", .flag, usage: "--agents-force",
            help: ["With --agents-*, skip the confirmation question"]),
        FlagSpec("no-hooks", .flag, usage: "--no-hooks",
            help: [
                "Skip .bv/hooks.yaml; by default its pre- and",
                "post-export commands run around the write, as",
                "bv runs them (they are the repository's commands)",
            ]),

        // Search.
        FlagSpec("search", .string, usage: "--search QUERY",
            help: ["The query; a bead id returns that bead first"]),
        FlagSpec("search-mode", .string, request: "mode"),
        FlagSpec("search-preset", .string, request: "preset"),
        FlagSpec("search-min-score", .string),
        FlagSpec("search-limit", .int, request: "limit"),

        // Suggest, alerts, capacity and forecast.
        FlagSpec("suggest-type", .string, request: "type"),
        FlagSpec("suggest-bead", .string, request: "bead"),
        FlagSpec("suggest-confidence", .double, request: "min_confidence"),
        FlagSpec("severity", .string, request: "severity"),
        FlagSpec("alert-type", .string, request: "type"),
        FlagSpec("alert-label", .string, request: "alert_label"),
        FlagSpec("capacity-label", .string, request: "capacity_label"),
        FlagSpec("agents", .int, request: "agents", defaultValue: .int(1)),
        FlagSpec("forecast-label", .string, request: "forecast_label"),
        FlagSpec("forecast-sprint", .string, request: "forecast_sprint"),
        FlagSpec("forecast-agents", .int, request: "agents", defaultValue: .int(1)),

        // Self-description: bv's --robot-schema takes one command's name.
        FlagSpec("schema-command", .string, request: "command"),

        // Graph.
        FlagSpec("graph-format", .string, request: "format"),
        FlagSpec("graph-root", .string, request: "root"),
        FlagSpec("graph-depth", .int, request: "depth"),

        // Priority and triage; spelled like commands, so matched as flags.
        FlagSpec("robot-not-ready-labels", .string, request: "not_ready_labels"),
        FlagSpec("brief", .flag, request: "brief"),
        FlagSpec("robot-include-inactive", .flag, request: "include_inactive"),
        FlagSpec("robot-history-timeout-ms", .int, request: "history_timeout_ms"),
        FlagSpec("robot-by-label", .string, request: "by_label"),
        FlagSpec("robot-by-assignee", .string, request: "by_assignee"),
        FlagSpec("robot-max-results", .int, request: "max_results"),
        FlagSpec("robot-min-confidence", .double, request: "min_confidence"),

        // History and correlation.
        FlagSpec("id", .string, request: "id"),
        FlagSpec("file", .string, request: "path"),
        FlagSpec("files", .commaList, request: "files"),
        FlagSpec("correlation-by", .string, request: "by"),
        FlagSpec("correlation-reason", .string, request: "reason"),
        FlagSpec("id-pattern", .repeated, usage: "--id-pattern REGEX",
            help: [
                "A bead-id shape commit messages are matched for,",
                "e.g. 'vbx-[a-z0-9]{3,}' for br's ids (repeatable;",
                "capture group 1 is the id, else the whole match)",
            ]),
        FlagSpec("history-limit", .int, request: "history_limit"),
        FlagSpec("history-since", .string, request: "history_since"),
        FlagSpec("min-confidence", .double, request: "min_confidence"),
        FlagSpec("hotspots-limit", .int, request: "hotspots_limit"),
        FlagSpec("relations-threshold", .double, request: "relations_threshold"),
        FlagSpec("relations-limit", .int, request: "relations_limit"),
        FlagSpec("file-beads-limit", .int, request: "file_beads_limit"),
        FlagSpec("network-depth", .int, request: "network_depth"),
        FlagSpec("related-min-relevance", .percentOrFraction, request: "related_min_relevance"),
        FlagSpec("related-max-results", .int, request: "related_max_results"),
        FlagSpec("related-include-closed", .flag, request: "related_include_closed"),
        FlagSpec("orphans-min-score", .int, request: "orphans_min_score"),

        // Output.
        FlagSpec("pretty", .flag, usage: "--pretty", help: ["Indent JSON output"]),
        FlagSpec("list-commands", .flag, usage: "--list-commands",
            help: ["Print the command list as JSON"]),
        FlagSpec("help", .flag, aliases: ["-h"]),
    ]

    private static let byName: [String: FlagSpec] = {
        var table: [String: FlagSpec] = [:]
        for spec in all {
            for spelling in spec.spellings { table[spelling] = spec }
        }
        return table
    }()

    /// The flag named by `--name`, by its dashed spelling or an alias.
    public static func spec(forArgument argument: String) -> FlagSpec? { byName[argument] }

    /// The flag by bare name.
    public static func spec(named name: String) -> FlagSpec? { byName["--" + name] }

    /// pflag's `--flag=value` spelling, split in the one place that does it:
    /// `--format=toon`, `--export-template=` (an empty value) and
    /// `--id-pattern=REGEX` arrive as one argument.
    public static func split(_ argument: String) -> (name: String, inline: String?) {
        if argument.hasPrefix("--"), let equals = argument.firstIndex(of: "=") {
            return (String(argument[..<equals]), String(argument[argument.index(after: equals)...]))
        }
        return (argument, nil)
    }

    /// Help lines for the flags in `names`, in that order, as `--help` writes
    /// them: the usage in a 21-column gutter and the text beside it.
    public static func helpLines(_ names: [String]) -> [String] {
        var lines: [String] = []
        for name in names {
            guard let spec = spec(named: name), let usage = spec.usage else { continue }
            let gutter = usage.count < 21 ? usage.padding(toLength: 21, withPad: " ", startingAt: 0) : usage
            for (index, text) in spec.help.enumerated() {
                if index == 0 {
                    lines.append("  " + gutter + (usage.count < 21 ? "" : "\n" + String(repeating: " ", count: 23)) + text)
                } else {
                    lines.append(String(repeating: " ", count: 23) + text)
                }
            }
        }
        return lines.flatMap { $0.split(separator: "\n", omittingEmptySubsequences: false).map(String.init) }
    }

    // MARK: Value parsing

    /// cobra's line for a flag value pflag could not parse. pflag 1.1 (bv
    /// v0.27.0) no longer passes `strconv`'s error through: each type says
    /// what it wanted — "must be an integer", "must be a number", "must be
    /// true or false" — whatever the parse failure was, overflow included.
    private static func parseMessage(_ raw: String, flag: String, reason: String) -> String {
        "invalid argument \"\(raw)\" for \"\(flag)\" flag: \(reason)"
    }

    /// An integer flag's value, refused when it is not one. bv's flags are
    /// pflag `Int`s, so its parse failure is cobra's: the line below, on
    /// stderr, and **exit 1** — not the 2 of an argument vbx-cli itself
    /// rejects. The text is pflag's `Int` error.
    public static func intValue(_ raw: String, flag: String) throws -> Int {
        guard let value = Int(raw) else {
            throw FlagFailure(
                message: parseMessage(raw, flag: flag, reason: "must be an integer"),
                status: 1, bare: true)
        }
        return value
    }

    /// A float flag's value (pflag `Float64`), refused as ``intValue`` refuses
    /// an integer. Go's `ParseFloat` takes `inf` and `nan` and Swift's
    /// `Double` does too, so the two accept the same spellings.
    public static func doubleValue(_ raw: String, flag: String) throws -> Double {
        guard let value = Double(raw) else {
            throw FlagFailure(
                message: parseMessage(raw, flag: flag, reason: "must be a number"),
                status: 1, bare: true)
        }
        return value
    }

    /// A boolean flag's `--flag=value` (pflag `Bool`), refused as ``intValue``
    /// refuses an integer, with pflag's `Bool` text.
    public static func boolValue(_ raw: String, flag: String) throws -> Bool {
        guard let value = parseGoBool(raw) else {
            throw FlagFailure(
                message: parseMessage(raw, flag: flag, reason: "must be true or false"),
                status: 1, bare: true)
        }
        return value
    }

    /// Go's `strconv.ParseBool`, which is what pflag accepts.
    public static func parseGoBool(_ value: String) -> Bool? {
        switch value {
        case "1", "t", "T", "TRUE", "true", "True": true
        case "0", "f", "F", "FALSE", "false", "False": false
        default: nil
        }
    }

    /// bv's --related-min-relevance: an int percent 0-100, or — when the
    /// value holds a "." — a fraction 0.0-1.0, rounded to the nearest percent.
    public static func parsePercentOrFraction(_ raw: String, flag: String) throws -> Int {
        let value = raw.trimmingCharacters(in: .whitespaces)
        if value.contains(".") {
            guard let fraction = Double(value) else {
                throw FlagFailure(message:
                    "--\(flag): \"\(value)\" is not a number (expected int 0-100 percent OR float 0.0-1.0 fraction)")
            }
            guard fraction >= 0, fraction <= 1 else {
                throw FlagFailure(message:
                    "--\(flag): float \(fraction) out of range (expected 0.0-1.0 fraction; for percent use int 0-100)")
            }
            return Int(fraction * 100 + 0.5)
        }
        guard let percent = Int(value) else {
            throw FlagFailure(message:
                "--\(flag): \"\(value)\" is not an integer (expected int 0-100 percent OR float 0.0-1.0 fraction)")
        }
        guard percent >= 0, percent <= 100 else {
            throw FlagFailure(message:
                "--\(flag): int \(percent) out of range (expected 0-100 percent; for fraction use float 0.0-1.0)")
        }
        return percent
    }
}
