import VBXCore

/// Everything the store holds that describes one open workspace and is not a
/// bead, a filter or the history report: the reports loaded beside the bead
/// set, the sprint dashboard, engine search results, the site export wizard
/// and the record of which reports failed.
///
/// **One value, replaced wholesale.** ``ProjectStore`` holds exactly one of
/// these and every open starts by assigning a fresh `WorkspaceScope()`, so a
/// property added here is reset by construction — there is no list of
/// "things to clear" to forget it from (vbx-2k3f, finishing vbx-thv). The
/// store's own properties of the same names read and write through it, so a
/// view is unchanged.
///
/// A loader that awaits the engine takes ``ProjectStore``'s workspace
/// generation before it starts and publishes only if it is still current, so
/// a late answer for the workspace left is never written into the new value.
struct WorkspaceScope {
    var labelAnalysis: LabelAnalysis = .empty
    var labelFlow: LabelFlow = .empty
    var labelAttention: LabelAttention = .empty
    var triage: Triage = .empty
    var triageFeedbackState: TriageFeedback?
    /// Verdicts given from this window, by bead: they name beads of this
    /// workspace only.
    var triageVerdicts: [String: TriageVerdict] = [:]
    var triageFeedbackError: String?
    var repos: RepoList = .empty

    var alerts: AlertReport = .empty
    var unfilteredAlerts: AlertReport = .empty
    /// Critical alerts already seen by the last good unfiltered read; nil
    /// before the first one.
    var announcedCriticalIDs: Set<String>?
    var baseline: BaselineInfo = .empty

    var sprints: SprintList = .empty
    var burndown: Burndown = .empty
    var capacity: Capacity = .empty
    var sprintForecast: SprintForecast = .empty
    var sprintError: String?
    var selectedSprintID: String = ""

    var searchResults: SearchResults = .empty
    /// Lowercase search keys of the loaded issue set, rebuilt with it.
    var searchKeys: SearchKeys = .empty

    var siteBundle: SiteBundle = .empty
    var sitePreview: SitePreview = .empty
    var siteDeployment: SiteDeployment = .empty
    var siteError: String?

    /// Why each report is unavailable. Every failure on record was a failure
    /// to read the workspace being left.
    var unavailable: [EngineReport: String] = [:]
}
