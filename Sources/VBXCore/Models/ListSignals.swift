import Foundation

/// Each bead's operational risk and ETA, as bv v0.29/v0.30's list draws them
/// as badges and sorts by (`Risk ↓`, `ETA ↑`). The engine's `list_signals`.
///
/// **A bead missing from a map has no figure**, never a zero: bv draws no
/// badge for a closed, pinned, template or ephemeral bead, for a risk of zero,
/// or for a bead it cannot estimate, and the list shows a dash for each.
public struct ListSignals: Decodable, Sendable, Equatable {
    /// Composite risk, 0–1, keyed by bead id.
    public var risk: [String: Double]
    /// Estimated days to completion for one agent, keyed by bead id.
    public var etaDays: [String: Double]

    public init(risk: [String: Double] = [:], etaDays: [String: Double] = [:]) {
        self.risk = risk
        self.etaDays = etaDays
    }

    enum CodingKeys: String, CodingKey {
        case risk
        case etaDays = "eta_days"
    }
}
