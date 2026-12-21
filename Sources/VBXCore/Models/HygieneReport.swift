import Foundation

/// The engine's hygiene suggestions — bv's `--robot-suggest`, the Hygiene tab
/// of its Alerts panel: likely duplicates, missing dependencies, labels worth
/// adding, stale cleanup and dependency cycles.
///
/// **Every figure is the engine's.** Confidence is shown as it came; nothing is
/// scored or ranked in Swift. An empty list is the engine's own verdict, so a
/// report that failed is ``EngineReport/hygiene`` unavailable, never this empty.
public struct HygieneReport: Decodable, Sendable, Equatable {
    public var suggestions: [HygieneSuggestion]

    public init(suggestions: [HygieneSuggestion] = []) {
        self.suggestions = suggestions
    }

    enum CodingKeys: String, CodingKey { case suggestions }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        if c.contains(.suggestions) {
            let inner = try c.nestedContainer(keyedBy: CodingKeys.self, forKey: .suggestions)
            suggestions = try inner.decodeIfPresent([HygieneSuggestion].self, forKey: .suggestions) ?? []
        } else {
            suggestions = []
        }
    }

    /// The suggestion types present, in the order the engine first named them.
    public var types: [String] {
        var seen: [String] = []
        for s in suggestions where !seen.contains(s.type) { seen.append(s.type) }
        return seen
    }
}

/// One hygiene finding. The type is an open string: a bv that names a new kind
/// is shown, not dropped.
public struct HygieneSuggestion: Decodable, Sendable, Equatable, Identifiable {
    public var type: String
    public var targetBead: String
    public var relatedBead: String
    public var summary: String
    public var reason: String
    public var confidence: Double
    /// bv's command to act on it, shown verbatim and never run. Absent when
    /// the engine could not name a live tracker route.
    public var actionCommand: String?

    public var id: String { "\(type)|\(targetBead)|\(relatedBead)|\(summary)" }

    enum CodingKeys: String, CodingKey {
        case type, summary, reason, confidence
        case targetBead = "target_bead"
        case relatedBead = "related_bead"
        case actionCommand = "action_command"
    }

    public init(
        type: String, targetBead: String, relatedBead: String = "", summary: String,
        reason: String = "", confidence: Double = 0, actionCommand: String? = nil
    ) {
        self.type = type
        self.targetBead = targetBead
        self.relatedBead = relatedBead
        self.summary = summary
        self.reason = reason
        self.confidence = confidence
        self.actionCommand = actionCommand
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        type = try c.decodeIfPresent(String.self, forKey: .type) ?? ""
        targetBead = try c.decodeIfPresent(String.self, forKey: .targetBead) ?? ""
        relatedBead = try c.decodeIfPresent(String.self, forKey: .relatedBead) ?? ""
        summary = try c.decodeIfPresent(String.self, forKey: .summary) ?? ""
        reason = try c.decodeIfPresent(String.self, forKey: .reason) ?? ""
        confidence = try c.decodeIfPresent(Double.self, forKey: .confidence) ?? 0
        let action = try c.decodeIfPresent(String.self, forKey: .actionCommand)?
            .trimmingCharacters(in: .whitespacesAndNewlines)
        actionCommand = (action?.isEmpty == false) ? action : nil
    }

    /// A readable name for the type; an unknown one is shown as the engine
    /// spelled it, tidied.
    public var typeDisplayName: String {
        switch type {
        case "missing_dependency": "Missing dependency"
        case "potential_duplicate": "Possible duplicate"
        case "label_suggestion": "Label"
        case "stale_cleanup": "Stale cleanup"
        case "cycle_warning": "Cycle"
        default: type.replacingOccurrences(of: "_", with: " ").capitalized
        }
    }
}
