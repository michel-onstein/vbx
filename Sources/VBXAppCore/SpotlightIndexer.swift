import CoreSpotlight
import CryptoKit
import Foundation
import VBXCore

/// Publishes beads to Spotlight, so typing an id anywhere on the system finds
/// it and opens it in vbx.
///
/// Best-effort throughout, for the same reason the notifier is:
/// `CSSearchableIndex.default()` needs a bundle identifier, and the test suite
/// and the CLI both run without one. Indexing is a convenience, never a
/// requirement, so every path here degrades to doing nothing.
///
/// **One domain per workspace, and an identifier that names the workspace.**
/// Windows share one process-wide indexer (``shared``), so a window switching
/// workspace clears only its own old domain and never another window's items,
/// and two workspaces holding the same bead id do not overwrite each other.
/// `indexSearchableItems` upserts and never removes an absent item, so each
/// reload deletes the ids that vanished itself (vbx-kbr).
public actor SpotlightIndexer {
    /// Every window's indexer: the state that says what is in the index has to
    /// be shared, or one window's reload would not know what another wrote.
    public static let shared = SpotlightIndexer()

    private static let domainPrefix = "com.qjam.vbx.beads"

    /// What this process has put in each domain, by identifier. A domain absent
    /// here has not been indexed this run, so whatever an earlier run left in
    /// it is unknown and is cleared before the first index.
    private var indexed: [String: Set<String>] = [:]

    public init() {}

    private var isAvailable: Bool {
        Bundle.main.bundleIdentifier != nil && CSSearchableIndex.isIndexingAvailable()
    }

    // MARK: - Naming

    /// The domain holding `workspace`'s beads.
    public static func domain(for workspace: String) -> String {
        let digest = SHA256.hash(data: Data(workspace.utf8))
        let hex = digest.prefix(8).map { String(format: "%02x", $0) }.joined()
        return "\(domainPrefix).\(hex)"
    }

    private static let separator: Character = "\u{1F}"

    /// The Spotlight identifier of a bead: the workspace and the id, so the
    /// same id in two workspaces is two items.
    public static func identifier(workspace: String, id: String) -> String {
        "\(workspace)\(separator)\(id)"
    }

    /// What a Spotlight identifier refers to. Static and pure so it can be
    /// tested without an index.
    public static func target(fromIdentifier identifier: String) -> (workspace: String, id: String)? {
        guard let cut = identifier.lastIndex(of: separator) else { return nil }
        let workspace = String(identifier[..<cut])
        let id = String(identifier[identifier.index(after: cut)...])
        guard !workspace.isEmpty, !id.isEmpty else { return nil }
        return (workspace, id)
    }

    /// The bead a Spotlight activation refers to, and the workspace it lives in.
    public static func target(from userInfo: [AnyHashable: Any]) -> (workspace: String, id: String)? {
        guard let identifier = userInfo[CSSearchableItemActivityIdentifier] as? String
        else { return nil }
        return target(fromIdentifier: identifier)
    }

    // MARK: - Planning

    /// What a reload has to do to bring a domain in line with `current`.
    struct Plan: Equatable {
        /// The domain's contents are unknown: delete all of it first.
        var clearDomain: Bool
        /// Identifiers indexed before that are no longer beads.
        var remove: [String]
    }

    /// Pure, so the removal rule is tested without an index.
    static func plan(previous: Set<String>?, current: Set<String>) -> Plan {
        guard let previous else { return Plan(clearDomain: true, remove: []) }
        return Plan(clearDomain: false, remove: previous.subtracting(current).sorted())
    }

    // MARK: - Indexing

    /// Brings the index of `workspace` in line with `issues`: adds and updates
    /// what is there, removes what a reload dropped.
    public func index(_ issues: [Issue], workspace: String) async {
        guard isAvailable else { return }
        let index = CSSearchableIndex.default()
        let domain = Self.domain(for: workspace)

        let items = issues.map { issue -> CSSearchableItem in
            let attributes = CSSearchableItemAttributeSet(contentType: .content)
            attributes.title = "\(issue.id) — \(issue.title)"
            attributes.contentDescription = issue.description.isEmpty
                ? issue.status.displayName
                : String(issue.description.prefix(400))
            // The id and labels become keywords, so both "vbx-8ou" and the
            // label find the bead.
            attributes.keywords = [issue.id, issue.status.rawValue] + issue.labels
            attributes.contentModificationDate = issue.updatedAt
            attributes.identifier = issue.id

            return CSSearchableItem(
                uniqueIdentifier: Self.identifier(workspace: workspace, id: issue.id),
                domainIdentifier: domain,
                attributeSet: attributes)
        }
        let current = Set(items.map(\.uniqueIdentifier))
        let plan = Self.plan(previous: indexed[domain], current: current)

        do {
            if plan.clearDomain {
                try await index.deleteSearchableItems(withDomainIdentifiers: [domain])
            } else if !plan.remove.isEmpty {
                try await index.deleteSearchableItems(withIdentifiers: plan.remove)
            }
            try await index.indexSearchableItems(items)
            indexed[domain] = current
        } catch {
            // A failed index costs discoverability, not correctness. Forget
            // the domain so the next load starts from a clean slate.
            indexed[domain] = nil
        }
    }

    /// Removes everything vbx has indexed.
    public func clear() async {
        guard isAvailable else { return }
        let domains = Array(indexed.keys)
        indexed = [:]
        try? await CSSearchableIndex.default()
            .deleteSearchableItems(withDomainIdentifiers: domains)
    }
}

/// A Spotlight activation for a workspace the window that received it does not
/// hold: kept here until the window that does picks it up.
@MainActor
public enum SpotlightRouter {
    public static var pending: (workspace: String, id: String)?

    /// Posted when `pending` is set, so an already-open window can claim it.
    public static let didRequest = Notification.Name("com.qjam.vbx.spotlightRequest")
}
