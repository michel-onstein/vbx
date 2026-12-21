import Foundation

/// The engine's suggestion that a bead's priority should change: bv's
/// `--robot-priority` recommendation, which the graph draws as an overlay.
///
/// Every number is the engine's. Swift reads the direction and the suggested
/// priority; it never derives either from the bead.
public struct PriorityHint: Codable, Sendable, Hashable, Identifiable {
    /// Which way the engine would move the priority. Open: a value this build
    /// does not know reads as ``unchanged`` rather than dropping the hint.
    public enum Direction: String, Codable, Sendable, Hashable {
        case increase, decrease
        case unchanged = "none"

        public init(from decoder: Decoder) throws {
            let raw = try decoder.singleValueContainer().decode(String.self)
            self = Direction(rawValue: raw) ?? .unchanged
        }
    }

    public var id: String
    public var title: String
    public var currentPriority: Int
    public var suggestedPriority: Int
    public var confidence: Double
    public var direction: Direction
    public var reasoning: [String]

    private enum CodingKeys: String, CodingKey {
        case id = "issue_id"
        case title, confidence, direction, reasoning
        case currentPriority = "current_priority"
        case suggestedPriority = "suggested_priority"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        currentPriority = try c.decodeIfPresent(Int.self, forKey: .currentPriority) ?? 0
        suggestedPriority = try c.decodeIfPresent(Int.self, forKey: .suggestedPriority) ?? 0
        confidence = try c.decodeIfPresent(Double.self, forKey: .confidence) ?? 0
        direction = try c.decodeIfPresent(Direction.self, forKey: .direction) ?? .unchanged
        reasoning = try c.decodeIfPresent([String].self, forKey: .reasoning) ?? []
    }

    public init(
        id: String, title: String = "", currentPriority: Int = 0, suggestedPriority: Int = 0,
        confidence: Double = 0, direction: Direction = .unchanged, reasoning: [String] = []
    ) {
        self.id = id
        self.title = title
        self.currentPriority = currentPriority
        self.suggestedPriority = suggestedPriority
        self.confidence = confidence
        self.direction = direction
        self.reasoning = reasoning
    }

    /// Whether the engine suggests a change at all.
    public var suggestsChange: Bool { direction != .unchanged }
}

/// The `--robot-priority` report: every recommendation, hint or not.
public struct PriorityHints: Codable, Sendable, Hashable {
    public var recommendations: [PriorityHint]

    private enum CodingKeys: String, CodingKey { case recommendations }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        recommendations =
            try c.decodeIfPresent([PriorityHint].self, forKey: .recommendations) ?? []
    }

    public init(recommendations: [PriorityHint] = []) {
        self.recommendations = recommendations
    }

    public static let empty = PriorityHints()

    /// The hints that ask for a change, keyed by bead, for the overlay.
    public var changes: [String: PriorityHint] {
        Dictionary(
            recommendations.filter(\.suggestsChange).map { ($0.id, $0) },
            uniquingKeysWith: { first, _ in first })
    }
}
