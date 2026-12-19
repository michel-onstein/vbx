import Foundation

/// Security-scoped bookmarks for the workspaces the user has granted, so the
/// sandboxed App Store build can reach them again after a relaunch (ADR-031).
///
/// In a sandbox, the URL the Open panel returns is the *grant*: the process
/// may use that folder until it quits, and a path string rebuilt from it the
/// next launch grants nothing. A bookmark created with `.withSecurityScope`
/// carries the grant across launches; resolving it and calling
/// `startAccessingSecurityScopedResource` turns it back on. Recents, window
/// restoration and `vbx://` links all reopen by path, so the bookmarks are
/// keyed by the standardized path and looked up from it.
///
/// The Developer ID build is not sandboxed and needs none of this, but it runs
/// the same code: creating and resolving a security-scoped bookmark works
/// outside a sandbox too, which is also what lets the tests exercise it.
public final class WorkspaceBookmarks: @unchecked Sendable {

    /// App-wide, like ``RecentWorkspaces/shared``: a grant belongs to the
    /// process, not to one window.
    public static let shared = WorkspaceBookmarks()

    /// How many grants are kept. More than the recents menu shows, because a
    /// restored window's workspace need not be in that list, but bounded so
    /// the preferences do not grow with every folder ever opened.
    public static let limit = 20

    private let defaults: UserDefaults
    private let key: String
    private let lock = NSLock()

    /// - Parameters:
    ///   - defaults: injected so tests never write into the real preferences.
    public init(defaults: UserDefaults = .standard, key: String = "workspaceBookmarks") {
        self.defaults = defaults
        self.key = key
    }

    /// The paths a grant is held for, newest first.
    public var paths: [String] {
        lock.withLock { stored().map(\.path) }
    }

    /// Records a grant for `url`, which should be the URL the Open panel
    /// returned: that is the one carrying the user's permission.
    ///
    /// Returns false when no bookmark could be made. The workspace still opens
    /// this launch; it just cannot be reopened without asking again.
    @discardableResult
    public func remember(_ url: URL) -> Bool {
        guard
            let data = try? url.bookmarkData(
                options: [.withSecurityScope], includingResourceValuesForKeys: nil, relativeTo: nil)
        else { return false }
        lock.withLock { store(path: RecentWorkspaces.standardized(url.path), data: data) }
        return true
    }

    /// Starts security-scoped access to the grant covering `path` — a bookmark
    /// for `path` itself or for a folder holding it — and returns the token
    /// that keeps it started. Access ends when the token is released.
    ///
    /// Nil when no grant covers the path, or it no longer resolves. That is
    /// the normal case outside a sandbox, where nothing needs granting.
    public func access(_ path: String) -> WorkspaceAccess? {
        let target = RecentWorkspaces.standardized(path)
        return lock.withLock { () -> WorkspaceAccess? in
            guard let entry = stored().first(where: { Self.covers($0.path, target) }) else {
                return nil
            }
            var stale = false
            guard
                let url = try? URL(
                    resolvingBookmarkData: entry.data, options: [.withSecurityScope],
                    relativeTo: nil, bookmarkDataIsStale: &stale)
            else { return nil }
            let access = WorkspaceAccess(url: url)
            // A stale bookmark still resolves, but has to be re-made while the
            // access it grants is started, or the next launch loses it.
            if stale,
                let fresh = try? url.bookmarkData(
                    options: [.withSecurityScope], includingResourceValuesForKeys: nil,
                    relativeTo: nil)
            {
                store(path: entry.path, data: fresh)
            }
            return access
        }
    }

    /// Runs `body` with access to `path` started, then ends it. For a probe
    /// that has to read a workspace before anything decides to open it.
    public func withAccess<T>(_ path: String, _ body: () throws -> T) rethrows -> T {
        let access = access(path)
        defer { access?.end() }
        return try body()
    }

    /// Drops every grant.
    public func clear() {
        lock.withLock { defaults.removeObject(forKey: key) }
    }

    // MARK: - Storage

    private struct Entry {
        let path: String
        let data: Data
    }

    /// Whether a grant for `granted` covers `target`: the same path, or a
    /// folder above it. A folder grant reaches everything inside it.
    static func covers(_ granted: String, _ target: String) -> Bool {
        if granted == target { return true }
        let folder = granted.hasSuffix("/") ? granted : granted + "/"
        return target.hasPrefix(folder)
    }

    private func stored() -> [Entry] {
        let raw = defaults.array(forKey: key) as? [[String: Any]] ?? []
        return raw.compactMap { item in
            guard let path = item["path"] as? String, let data = item["bookmark"] as? Data else {
                return nil
            }
            return Entry(path: path, data: data)
        }
    }

    /// Callers hold `lock`.
    private func store(path: String, data: Data) {
        var entries = stored().filter { $0.path != path }
        entries.insert(Entry(path: path, data: data), at: 0)
        if entries.count > Self.limit {
            entries.removeLast(entries.count - Self.limit)
        }
        defaults.set(entries.map { ["path": $0.path, "bookmark": $0.data] }, forKey: key)
    }
}

/// Security-scoped access that stays started for as long as this is held.
///
/// ``ProjectStore`` holds one for the open workspace, so every write — `br`'s
/// edits and the engine's in-process ones alike — happens while it is active.
/// Starts and stops are counted per URL by the system, so two windows on one
/// workspace each holding a token is fine.
public final class WorkspaceAccess: @unchecked Sendable {
    public let url: URL
    /// Whether the system granted access. False outside a sandbox for a URL
    /// that needs none, and for a grant that has been revoked.
    public let isActive: Bool
    private var ended = false
    private let lock = NSLock()

    init(url: URL) {
        self.url = url
        self.isActive = url.startAccessingSecurityScopedResource()
    }

    /// Ends access now rather than when the token is released.
    public func end() {
        lock.withLock {
            guard !ended else { return }
            ended = true
            if isActive { url.stopAccessingSecurityScopedResource() }
        }
    }

    deinit { end() }
}
