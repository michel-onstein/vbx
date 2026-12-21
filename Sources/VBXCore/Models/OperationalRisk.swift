import Foundation

/// The part of the engine's `insights` payload that bv 0.28–0.29 added: the
/// operational-risk watchlist and the collateral-ranked cycle cuts.
///
/// **Every figure is the engine's.** Risk and collateral are computed in Go
/// and shown as they came; nothing here is derived in Swift. A cycle-cut
/// section the engine did not compute is ``CycleCuts/status``, not an empty
/// list: "no cycles" is the engine's own `cycleCount`.
public struct OperationalRisk: Decodable, Sendable, Equatable {
    /// The ten open beads with the highest composite risk, riskiest first.
    /// Empty when the engine named none, which bv omits rather than prints.
    public var highRisk: [HighRiskBead]
    /// Absent when the engine did not run the advanced insights at all.
    public var cycleCuts: CycleCuts?

    public init(highRisk: [HighRiskBead] = [], cycleCuts: CycleCuts? = nil) {
        self.highRisk = highRisk
        self.cycleCuts = cycleCuts
    }

    enum CodingKeys: String, CodingKey {
        case highRisk = "high_risk"
        case advanced = "advanced_insights"
    }

    enum AdvancedKeys: String, CodingKey {
        case cycleBreak = "cycle_break"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        highRisk = try c.decodeIfPresent([HighRiskBead].self, forKey: .highRisk) ?? []
        if c.contains(.advanced) {
            let a = try c.nestedContainer(keyedBy: AdvancedKeys.self, forKey: .advanced)
            cycleCuts = try a.decodeIfPresent(CycleCuts.self, forKey: .cycleBreak)
        } else {
            cycleCuts = nil
        }
    }

    /// One entry of the watchlist, with the signals behind its composite.
    public struct HighRiskBead: Decodable, Sendable, Equatable, Identifiable {
        public var issueID: String
        public var title: String
        public var status: String
        public var compositeRisk: Double
        public var fanVariance: Double
        public var activityChurn: Double
        public var crossRepoRisk: Double
        public var statusRisk: Double
        public var explanation: String

        public var id: String { issueID }

        public init(
            issueID: String, title: String = "", status: String = "",
            compositeRisk: Double, fanVariance: Double = 0, activityChurn: Double = 0,
            crossRepoRisk: Double = 0, statusRisk: Double = 0, explanation: String = ""
        ) {
            self.issueID = issueID
            self.title = title
            self.status = status
            self.compositeRisk = compositeRisk
            self.fanVariance = fanVariance
            self.activityChurn = activityChurn
            self.crossRepoRisk = crossRepoRisk
            self.statusRisk = statusRisk
            self.explanation = explanation
        }

        enum CodingKeys: String, CodingKey {
            case issueID = "issue_id"
            case title, status, explanation
            case compositeRisk = "composite_risk"
            case fanVariance = "fan_variance"
            case activityChurn = "activity_churn"
            case crossRepoRisk = "cross_repo_risk"
            case statusRisk = "status_risk"
        }

        public init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            issueID = try c.decode(String.self, forKey: .issueID)
            title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
            status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
            compositeRisk = try c.decodeIfPresent(Double.self, forKey: .compositeRisk) ?? 0
            fanVariance = try c.decodeIfPresent(Double.self, forKey: .fanVariance) ?? 0
            activityChurn = try c.decodeIfPresent(Double.self, forKey: .activityChurn) ?? 0
            crossRepoRisk = try c.decodeIfPresent(Double.self, forKey: .crossRepoRisk) ?? 0
            statusRisk = try c.decodeIfPresent(Double.self, forKey: .statusRisk) ?? 0
            explanation = try c.decodeIfPresent(String.self, forKey: .explanation) ?? ""
        }
    }

    /// bv's `cycle_break`: dependency edges whose removal would break the
    /// cycles, with what each costs.
    public struct CycleCuts: Decodable, Sendable, Equatable {
        /// `available`, `computed`, `skipped` or `error`: open, because bv
        /// adds states.
        public var state: String
        public var reason: String?
        public var cycleCount: Int
        public var advisory: String
        public var cuts: [Cut]

        /// Whether the engine's cuts can be read as they stand.
        public var isUsable: Bool { state == "available" || state == "computed" }

        public init(
            state: String = "available", reason: String? = nil, cycleCount: Int = 0,
            advisory: String = "", cuts: [Cut] = []
        ) {
            self.state = state
            self.reason = reason
            self.cycleCount = cycleCount
            self.advisory = advisory
            self.cuts = cuts
        }

        enum CodingKeys: String, CodingKey {
            case status
            case cycleCount = "cycle_count"
            case advisory
            case cuts = "suggestions"
        }

        enum StatusKeys: String, CodingKey {
            case state, reason
        }

        public init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            if c.contains(.status) {
                let s = try c.nestedContainer(keyedBy: StatusKeys.self, forKey: .status)
                state = try s.decodeIfPresent(String.self, forKey: .state) ?? "available"
                reason = try s.decodeIfPresent(String.self, forKey: .reason)
            } else {
                state = "available"
                reason = nil
            }
            cycleCount = try c.decodeIfPresent(Int.self, forKey: .cycleCount) ?? 0
            advisory = try c.decodeIfPresent(String.self, forKey: .advisory) ?? ""
            cuts = try c.decodeIfPresent([Cut].self, forKey: .cuts) ?? []
        }
    }

    /// One edge to remove, `from` depending on `to`.
    public struct Cut: Decodable, Sendable, Equatable, Identifiable {
        public var from: String
        public var to: String
        /// Cycles this edge sits in.
        public var impact: Int
        /// Active blocking dependents of `to`: what removing the edge frees.
        public var collateral: Int
        public var rationale: String

        public var id: String { "\(from)>\(to)" }

        /// The edge as the dependency preflight (`check_dep`) takes it.
        public var removeToken: String { "remove:\(from):\(to)" }

        public init(
            from: String, to: String, impact: Int = 1, collateral: Int = 0, rationale: String = ""
        ) {
            self.from = from
            self.to = to
            self.impact = impact
            self.collateral = collateral
            self.rationale = rationale
        }

        enum CodingKeys: String, CodingKey {
            case from = "edge_from"
            case to = "edge_to"
            case impact, collateral, rationale
        }

        public init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            from = try c.decode(String.self, forKey: .from)
            to = try c.decode(String.self, forKey: .to)
            impact = try c.decodeIfPresent(Int.self, forKey: .impact) ?? 0
            collateral = try c.decodeIfPresent(Int.self, forKey: .collateral) ?? 0
            rationale = try c.decodeIfPresent(String.self, forKey: .rationale) ?? ""
        }
    }
}
