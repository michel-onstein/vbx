import Foundation

/// A report the store reads from the engine and something on screen shows.
///
/// **An unavailable report is shown as unavailable, never as an empty one.**
/// An empty report is a claim — "no alerts", "no labels", "every commit belongs
/// to a bead", "unblocks 0" — and a failed call never made it. Every panel used
/// to make it anyway, because each call site read `(try? …) ?? .empty`
/// (vbx-lh0 for the orphans, vbx-twy for the rest). Now each read goes through
/// ``ProjectStore/fetch(_:_:)``, which publishes the failure under its report
/// in ``ProjectStore/unavailable``, and the views ask for it there.
public enum EngineReport: String, CaseIterable, Sendable {
    // History, read alongside the correlation walk.
    case orphans
    case hotspots
    case clusters
    case correlationFeedback
    // Workspace analysis, read on every load.
    case labelHealth
    case labelFlow
    case labelAttention
    case repos
    case triage
    case triageFeedback
    case alerts
    case baseline
    /// The list's Risk and ETA columns, read once Phase 2 lands.
    case listSignals
    /// The Insights panels for operational risk and cycle cuts.
    case operationalRisk
    /// The Alerts panel's Hygiene tab: bv's suggestions.
    case hygiene
    /// The graph's priority-hints overlay, read when it is switched on.
    case priorityHints
    // Read when a surface asks.
    case searchPresets
    case search
    case sprints
    case capacity
    case sprintForecast
    /// The Inspector's ETA forecast for the selected bead.
    case beadForecast
    case recipes
    case revisions
    // Read for one bead, path or commit.
    case causality
    case fileLookup
    case patch
    case unblocks
    case dependencyCheck
    case whatIf
    case cloudflareInstructions

    /// The report's name in "<name> unavailable".
    public var displayName: String {
        switch self {
        case .orphans: "Orphans"
        case .hotspots: "Hotspots"
        case .clusters: "Clusters"
        case .correlationFeedback: "Correlation feedback"
        case .labelHealth: "Label health"
        case .labelFlow: "Label flow"
        case .labelAttention: "Attention scores"
        case .repos: "Repositories"
        case .triage: "Triage"
        case .triageFeedback: "Triage feedback"
        case .alerts: "Alerts"
        case .baseline: "Baseline"
        case .listSignals: "Risk and ETA"
        case .operationalRisk: "Operational risk"
        case .hygiene: "Hygiene suggestions"
        case .priorityHints: "Priority hints"
        case .searchPresets: "Search presets"
        case .search: "Hybrid ranking"
        case .sprints: "Sprints"
        case .capacity: "Capacity"
        case .sprintForecast: "Sprint ETAs"
        case .beadForecast: "ETA forecast"
        case .recipes: "Recipes"
        case .revisions: "Revisions"
        case .causality: "Causal chain"
        case .fileLookup: "File history"
        case .patch: "Diff"
        case .unblocks: "Unblocks"
        case .dependencyCheck: "Dependency check"
        case .whatIf: "What-if"
        case .cloudflareInstructions: "Cloudflare instructions"
        }
    }

    /// Read alongside the correlation walk, and forgotten with it.
    public var isHistory: Bool {
        switch self {
        case .orphans, .hotspots, .clusters, .correlationFeedback, .causality, .fileLookup, .patch: true
        default: false
        }
    }
}
