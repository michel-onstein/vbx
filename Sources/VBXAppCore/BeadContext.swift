import Foundation
import VBXCore

/// What the engine's reports say about one bead, for the Inspector: the alerts
/// that name it, the hygiene suggestions that concern it, its history
/// milestones and its cycle time — bv 0.30's detail-pane context.
///
/// **Each part is nil when its report is unavailable, and empty only when the
/// engine answered and had nothing to say.** An absent report is never drawn as
/// "no alerts". Nothing here is computed in Swift: it selects the engine's rows
/// by bead id and passes them on.
public struct BeadContext: Equatable, Sendable {
    /// Alerts whose bead, or related bead, is this one. Nil: alerts unavailable.
    public var alerts: [HealthAlert]?
    /// Hygiene suggestions targeting, or relating to, this bead. Nil: not read,
    /// or the read failed.
    public var suggestions: [HygieneSuggestion]?
    /// The bead's git history record. Nil: history not walked, or the bead has
    /// none (no repository, or nothing correlated).
    public var history: BeadHistory?

    public init(
        alerts: [HealthAlert]? = nil, suggestions: [HygieneSuggestion]? = nil,
        history: BeadHistory? = nil
    ) {
        self.alerts = alerts
        self.suggestions = suggestions
        self.history = history
    }

    /// The milestones the engine recorded, in lifecycle order. Empty when none
    /// was reached.
    public var milestones: [(name: String, event: BeadEvent)] {
        guard let m = history?.milestones else { return [] }
        return [
            ("Created", m.created), ("Claimed", m.claimed),
            ("Closed", m.closed), ("Reopened", m.reopened),
        ].compactMap { name, event in event.map { (name, $0) } }
    }

    /// The cycle-time durations that were reached, formatted. A duration never
    /// reached is absent, never "0s".
    public var cycleTimes: [(name: String, text: String)] {
        guard let c = history?.cycleTime else { return [] }
        return [
            ("Created to claimed", c.createToClaim),
            ("Claimed to closed", c.claimToClose),
            ("Created to closed", c.createToClose),
        ].compactMap { name, ns in CycleTime.describe(ns).map { (name, $0) } }
    }

    public static func == (a: BeadContext, b: BeadContext) -> Bool {
        a.alerts == b.alerts && a.suggestions == b.suggestions && a.history == b.history
    }

    /// Selects `id`'s rows out of the three reports.
    public static func make(
        id: String, alerts: AlertReport?, hygiene: HygieneReport?, history: BeadHistory?
    ) -> BeadContext {
        BeadContext(
            alerts: alerts?.alerts.filter { $0.issueID == id || $0.relatedIssueID == id },
            suggestions: hygiene?.suggestions.filter {
                $0.targetBead == id || $0.relatedBead == id
            },
            history: history)
    }
}

extension ProjectStore {
    /// The Inspector's context for `id`. Alerts come from the unfiltered
    /// report, so a severity filter on the Alerts tab does not hide them here.
    public func beadContext(for id: String) -> BeadContext {
        BeadContext.make(
            id: id,
            alerts: unavailableReason(.alerts) == nil ? unfilteredAlerts : nil,
            hygiene: hygiene,
            history: historyLoaded ? history.histories[id] : nil)
    }
}
