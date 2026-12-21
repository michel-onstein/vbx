import Foundation

/// The four top-level filters bv binds to `o`, `r`, `c` and `a`.
public enum IssueFilter: String, CaseIterable, Sendable, Identifiable {
    /// Everything except closed and tombstoned, as bv's `o` is
    /// (`!isClosedLikeStatus`): blocked, deferred, review and custom statuses stay.
    case open
    /// Actionable: open with no unresolved blocking dependency.
    case ready
    case closed
    case all

    public var id: String { rawValue }

    public var displayName: String {
        switch self {
        case .open: "Open"
        case .ready: "Ready"
        case .closed: "Closed"
        case .all: "All"
        }
    }

    public var symbolName: String {
        switch self {
        case .open: "circle"
        case .ready: "bolt.circle"
        case .closed: "checkmark.circle"
        case .all: "tray.full"
        }
    }

    /// bv's single-key binding for this filter.
    public var shortcut: Character {
        switch self {
        case .open: "o"
        case .ready: "r"
        case .closed: "c"
        case .all: "a"
        }
    }
}

/// A list column the table can be ordered by.
///
/// Separate from ``SortMode`` because a column carries no direction — a header
/// click supplies that — while a sort mode is a fixed, named ordering.
public enum SortColumn: String, CaseIterable, Sendable, Identifiable {
    case id
    case title
    case status
    case priority
    case blocks
    case blockedBy
    case pageRank
    /// How many commits the engine attributed to a bead.
    case commits
    case labels
    case created
    case updated
    /// When a bead's `defer_until` lifts.
    case deferUntil
    /// The engine's composite operational risk — bv v0.29's `Risk ↓`.
    case risk
    /// The engine's estimated days to completion — bv v0.29's `ETA ↑`.
    case eta

    public var id: String { rawValue }

    /// True when ordering by this column needs Phase-2 metrics.
    ///
    /// Only `pageRank` does. `blocks` and `blockedBy` come from degree, which
    /// is Phase 1 and therefore ready the moment the workspace opens.
    public var requiresPhase2: Bool { self == .pageRank }

    /// True when ordering by this column needs the git correlation report.
    ///
    /// The same shape as ``requiresPhase2`` and for the same reason: until the
    /// walk has finished, every bead's count is *unknown*, and ordering by it
    /// would silently sort by zeros — putting beads in an order the screen
    /// cannot explain.
    public var requiresHistory: Bool { self == .commits }

    /// True when ordering by this column needs the engine's list signals
    /// (``ListSignals``) — the same refusal again, until they are read.
    public var requiresListSignals: Bool { self == .risk || self == .eta }

    /// The direction a first click on this column's header applies.
    ///
    /// Counts and scores read most usefully largest-first; names and dates
    /// smallest-first.
    public var defaultAscending: Bool {
        switch self {
        // Latest deferral first, so a first click puts the deferred beads at
        // the top rather than under every bead that has none.
        // Risk riskiest-first and ETA soonest-first: bv's `Risk ↓` and `ETA ↑`.
        case .blocks, .blockedBy, .pageRank, .commits, .created, .updated, .deferUntil, .risk:
            false
        case .id, .title, .status, .priority, .labels, .eta: true
        }
    }
}

/// An ordering for the issue list.
///
/// Every ordering the UI can be in is one case here — the toolbar menu, bv's
/// `s` cycle and the table's column headers all read and write this single
/// value, which is what stops the header and the cycle disagreeing about what
/// the current order is.
public enum SortMode: String, CaseIterable, Sendable, Identifiable {
    /// Priority ascending, then created descending — bv's default. The only
    /// ordering that is not expressible as a single column.
    case `default`
    case idAscending
    case idDescending
    case titleAscending
    case titleDescending
    case statusAscending
    case statusDescending
    /// Priority ascending (P0 first) — bv's named "priority" ordering.
    case priority
    case priorityDescending
    case blocksDescending
    case blocksAscending
    case blockedByDescending
    case blockedByAscending
    case commitsDescending
    case commitsAscending
    case labelsAscending
    case labelsDescending
    case createdAscending
    case createdDescending
    /// Most recently updated first — bv's named "recently updated" ordering.
    case updated
    case updatedAscending
    case deferUntilAscending
    case deferUntilDescending
    /// Order by computed impact, largest first. Requires Phase 2.
    case impact
    case impactAscending
    /// Riskiest first — bv's `Risk ↓`.
    case riskDescending
    case riskAscending
    /// Soonest first — bv's `ETA ↑`.
    case etaAscending
    case etaDescending

    public var id: String { rawValue }

    /// The orderings the toolbar menu lists and bv's `s` key cycles through.
    ///
    /// Every column ordering is reachable from its header, so listing all of
    /// them here would bury the named ones — and would make `s` walk twenty
    /// steps where bv walks six.
    public static let cycleCases: [SortMode] = [
        .default, .createdAscending, .createdDescending, .priority, .updated, .impact,
    ]

    public var displayName: String {
        switch self {
        case .default: "Default"
        case .idAscending: "ID ↑"
        case .idDescending: "ID ↓"
        case .titleAscending: "Title ↑"
        case .titleDescending: "Title ↓"
        case .statusAscending: "Status ↑"
        case .statusDescending: "Status ↓"
        case .priority: "Priority"
        case .priorityDescending: "Priority ↓"
        case .blocksDescending: "Blocks ↓"
        case .blocksAscending: "Blocks ↑"
        case .blockedByDescending: "Blocked by ↓"
        case .blockedByAscending: "Blocked by ↑"
        case .commitsDescending: "Commits ↓"
        case .commitsAscending: "Commits ↑"
        case .labelsAscending: "Labels ↑"
        case .labelsDescending: "Labels ↓"
        case .createdAscending: "Created ↑"
        case .createdDescending: "Created ↓"
        case .updated: "Recently Updated"
        case .updatedAscending: "Least Recently Updated"
        case .deferUntilAscending: "Deferred until ↑"
        case .deferUntilDescending: "Deferred until ↓"
        case .impact: "Impact"
        case .impactAscending: "Impact ↑"
        case .riskDescending: "Risk ↓"
        case .riskAscending: "Risk ↑"
        case .etaAscending: "ETA ↑"
        case .etaDescending: "ETA ↓"
        }
    }

    /// The column this ordering sorts by, or nil when it is not one column —
    /// `.default` orders by priority *and* creation date together.
    public var column: SortColumn? {
        switch self {
        case .default: nil
        case .idAscending, .idDescending: .id
        case .titleAscending, .titleDescending: .title
        case .statusAscending, .statusDescending: .status
        case .priority, .priorityDescending: .priority
        case .blocksAscending, .blocksDescending: .blocks
        case .blockedByAscending, .blockedByDescending: .blockedBy
        case .impact, .impactAscending: .pageRank
        case .commitsAscending, .commitsDescending: .commits
        case .labelsAscending, .labelsDescending: .labels
        case .createdAscending, .createdDescending: .created
        case .updated, .updatedAscending: .updated
        case .deferUntilAscending, .deferUntilDescending: .deferUntil
        case .riskDescending, .riskAscending: .risk
        case .etaAscending, .etaDescending: .eta
        }
    }

    /// Which way this ordering runs. `.default` reports ascending because its
    /// leading key, priority, ascends.
    /// Exhaustive on purpose, with no catch-all.
    ///
    /// It had one, falling through to descending, and it cost exactly what a
    /// silent default costs: `commitsAscending` was added, matched the
    /// catch-all, and sorted descending while claiming to ascend. A new case
    /// now has to be classified here or the build stops.
    public var ascending: Bool {
        switch self {
        case .default, .idAscending, .titleAscending, .statusAscending, .priority,
            .blocksAscending, .blockedByAscending, .commitsAscending, .labelsAscending,
            .createdAscending, .updatedAscending, .impactAscending, .deferUntilAscending,
            .riskAscending, .etaAscending:
            true
        case .idDescending, .titleDescending, .statusDescending, .priorityDescending,
            .blocksDescending, .blockedByDescending, .commitsDescending, .labelsDescending,
            .createdDescending, .updated, .impact, .deferUntilDescending, .riskDescending,
            .etaDescending:
            false
        }
    }

    /// The ordering that sorts by `column` in the given direction.
    public static func ordering(by column: SortColumn, ascending: Bool) -> SortMode {
        switch column {
        case .id: ascending ? .idAscending : .idDescending
        case .title: ascending ? .titleAscending : .titleDescending
        case .status: ascending ? .statusAscending : .statusDescending
        case .priority: ascending ? .priority : .priorityDescending
        case .blocks: ascending ? .blocksAscending : .blocksDescending
        case .blockedBy: ascending ? .blockedByAscending : .blockedByDescending
        case .pageRank: ascending ? .impactAscending : .impact
        case .commits: ascending ? .commitsAscending : .commitsDescending
        case .labels: ascending ? .labelsAscending : .labelsDescending
        case .created: ascending ? .createdAscending : .createdDescending
        case .updated: ascending ? .updatedAscending : .updated
        case .deferUntil: ascending ? .deferUntilAscending : .deferUntilDescending
        case .risk: ascending ? .riskAscending : .riskDescending
        case .eta: ascending ? .etaAscending : .etaDescending
        }
    }

    /// True when this ordering needs Phase-2 metrics, so the UI can keep it
    /// inert until they land rather than sorting by silent zeros.
    public var requiresPhase2: Bool { column?.requiresPhase2 ?? false }

    /// True when this ordering needs the correlation report, so the UI can keep
    /// it inert until the walk lands rather than sorting by silent zeros.
    public var requiresHistory: Bool { column?.requiresHistory ?? false }

    /// True when this ordering needs the engine's list signals.
    public var requiresListSignals: Bool { column?.requiresListSignals ?? false }

    /// The ordering to use once `hidden` columns are off screen.
    ///
    /// Sorting by a column nobody can see leaves the list in an order with no
    /// visible explanation: the header that would carry the chevron is gone,
    /// so the rows simply look shuffled. Falling back to `.default` is the
    /// honest answer — it is a named ordering the toolbar can still show.
    ///
    /// `.default` itself names no column, so it can never be the hidden one.
    public func whenColumnsHidden(_ hidden: Set<SortColumn>) -> SortMode {
        guard let column, hidden.contains(column) else { return self }
        return .default
    }
}

/// Applies filters, search and sorting. Pure and synchronous so it can run
/// during view updates without touching the engine.
public struct IssueQuery: Sendable {
    public var filter: IssueFilter
    public var searchText: String
    public var labels: Set<String>
    public var assignees: Set<String>
    public var sort: SortMode

    public init(
        filter: IssueFilter = .open,
        searchText: String = "",
        labels: Set<String> = [],
        assignees: Set<String> = [],
        sort: SortMode = .default
    ) {
        self.filter = filter
        self.searchText = searchText
        self.labels = labels
        self.assignees = assignees
        self.sort = sort
    }

    /// Whether the two differ in the search text at most.
    ///
    /// The search text narrows within an applied recipe; everything else here
    /// is what a recipe replaces, so a change to it ends the recipe.
    public func sameIgnoringSearch(as other: IssueQuery) -> Bool {
        filter == other.filter && labels == other.labels
            && assignees == other.assignees && sort == other.sort
    }

    /// - Parameters:
    ///   - actionable: ids the engine reports as actionable. Required for
    ///     `.ready`, because readiness is a graph property, not a field.
    ///   - metrics: used only by `.impact` sorting.
    public func apply(
        to issues: [Issue],
        actionable: Set<String> = [],
        metrics: GraphMetrics? = nil,
        commits: [String: Int]? = nil,
        signals: ListSignals? = nil,
        searchKeys: SearchKeys = .empty
    ) -> [Issue] {
        var result = issues.filter { matches($0, actionable: actionable) }
        result = Self.rank(result, query: searchText, keys: searchKeys)
        return sorted(result, metrics: metrics, commits: commits, signals: signals)
    }

    /// How many rows ``apply(to:actionable:metrics:commits:)`` would show.
    ///
    /// The sidebar reads one count per filter row; going through `apply` paid
    /// a full sort for each. Order cannot change a count, so only the filter
    /// and, when there is search text, the search match are evaluated. This
    /// is a count of displayed rows, not a metric.
    public func count(
        in issues: [Issue], actionable: Set<String> = [], searchKeys: SearchKeys = .empty
    ) -> Int {
        let matched = issues.filter { matches($0, actionable: actionable) }
        let q = searchText.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !q.isEmpty else { return matched.count }
        let lowered = q.lowercased()
        return matched.reduce(0) {
            Self.fuzzyScore(key: searchKeys.key(for: $1), loweredQuery: lowered) == nil ? $0 : $0 + 1
        }
    }

    private func matches(_ issue: Issue, actionable: Set<String>) -> Bool {
        switch filter {
        case .open where !issue.status.isActive: return false
        case .ready where !actionable.contains(issue.id): return false
        case .closed where !issue.status.isClosed: return false
        case .all where issue.status.isTombstone: return false
        default: break
        }
        if !labels.isEmpty, !issue.labels.contains(where: labels.contains) { return false }
        if !assignees.isEmpty {
            guard let a = issue.assignee, assignees.contains(a) else { return false }
        }
        return true
    }

    private func sorted(
        _ issues: [Issue], metrics: GraphMetrics?, commits: [String: Int]? = nil,
        signals: ListSignals? = nil
    ) -> [Issue] {
        // A search query imposes its own relevance order; re-sorting would
        // discard it.
        guard searchText.isEmpty else { return issues }

        // Ordering by a metric that has not been computed would sort by
        // absent values while looking like it worked. The input order is
        // returned untouched instead, which is what the UI's disabled header
        // is telling the user.
        if sort.requiresPhase2, metrics?.pageRank == nil { return issues }
        if sort.requiresListSignals, signals == nil { return issues }

        guard let column = sort.column else {
            // .default: priority ascending, then newest first.
            return issues.sorted {
                if $0.priority != $1.priority { return $0.priority < $1.priority }
                return ($0.createdAt ?? .distantPast) > ($1.createdAt ?? .distantPast)
            }
        }

        let ascending = sort.ascending
        switch column {
        case .id:
            return order(issues, ascending) { $0.id }
        case .title:
            return order(issues, ascending) { $0.title.lowercased() }
        case .status:
            return order(issues, ascending) { $0.status.workflowRank }
        case .priority:
            return order(issues, ascending) { $0.priority }
        case .blocks:
            return order(issues, ascending) { metrics?.blocks($0.id) ?? 0 }
        case .blockedBy:
            return order(issues, ascending) { metrics?.blockedBy($0.id) ?? 0 }
        case .pageRank:
            return order(issues, ascending) { metrics?.pageRank?[$0.id] ?? 0 }
        case .commits:
            // Absent sorts as zero *for the comparator only*. The UI refuses
            // the ordering outright until the walk has landed
            // (``SortColumn/requiresHistory``), so this is never the order
            // anyone actually sees with the counts unknown — the same
            // arrangement PageRank has.
            return order(issues, ascending) { commits?[$0.id] ?? 0 }
        case .labels:
            return order(issues, ascending) { $0.labels.joined(separator: ",").lowercased() }
        case .created:
            return order(issues, ascending) { $0.createdAt ?? .distantPast }
        case .updated:
            return order(issues, ascending) { $0.updatedAt ?? .distantPast }
        case .deferUntil:
            // The date, not whether it has passed: ordering by a field needs
            // no clock, and the engine's verdict is drawn on the row.
            return order(issues, ascending) { $0.deferUntil ?? .distantPast }
        case .risk:
            return orderBySignal(issues, ascending, signals?.risk ?? [:])
        case .eta:
            return orderBySignal(issues, ascending, signals?.etaDays ?? [:])
        }
    }

    /// Orders by an engine figure a bead may not have, as bv's `Risk ↓` and
    /// `ETA ↑` do: beads with a figure first, in `ascending` order of it, then
    /// the beads without one — open before closed, then by priority.
    ///
    /// A bead with no figure stays below the ones that have one in *both*
    /// directions. It is absent, not zero, so reversing the order is no reason
    /// to put it on top.
    private func orderBySignal(
        _ issues: [Issue], _ ascending: Bool, _ values: [String: Double]
    ) -> [Issue] {
        issues.sorted { a, b in
            switch (values[a.id], values[b.id]) {
            case let (x?, y?) where x != y: return ascending ? x < y : x > y
            case (.some, nil): return true
            case (nil, .some): return false
            case (nil, nil):
                if a.status.isClosed != b.status.isClosed { return !a.status.isClosed }
                if a.priority != b.priority { return a.priority < b.priority }
            default: break
            }
            return a.id < b.id
        }
    }

    /// Sorts by one key, breaking ties on id.
    ///
    /// The tie-break is not cosmetic: without it, rows carrying equal keys —
    /// every bead at the same priority, every bead with no PageRank — would
    /// reshuffle on each redraw.
    private func order<Key: Comparable>(
        _ issues: [Issue], _ ascending: Bool, by key: (Issue) -> Key
    ) -> [Issue] {
        // Each element's key is extracted once, not twice per comparison:
        // the title and labels keys lowercase a string.
        issues.map { (key($0), $0) }.sorted {
            if $0.0 == $1.0 { return $0.1.id < $1.1.id }
            return ascending ? $0.0 < $1.0 : $0.0 > $1.0
        }.map(\.1)
    }

    /// Filters to matches and orders them by descending fuzzy score.
    public static func rank(
        _ issues: [Issue], query: String, keys: SearchKeys = .empty
    ) -> [Issue] {
        let q = query.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !q.isEmpty else { return issues }

        return
            issues
            .compactMap { issue -> (Issue, Int)? in
                guard let score = fuzzyScore(key: keys.key(for: issue), loweredQuery: q) else { return nil }
                return (issue, score)
            }
            .sorted { $0.1 != $1.1 ? $0.1 > $1.1 : $0.0.id < $1.0.id }
            .map(\.0)
    }

    /// Fuzzy match over id, title, labels and assignee (bv indexes title, id,
    /// status, type, assignee, labels and repo prefix; vbx omits status and type),
    /// with a bonus for stronger match kinds so exact and prefix hits outrank
    /// scattered subsequences. The description matches by substring only: a
    /// paragraph contains almost any short query's letters in order, so a
    /// subsequence there matched every bead.
    static func fuzzyScore(issue: Issue, query: String) -> Int? {
        fuzzyScore(key: SearchKey(issue), loweredQuery: query.lowercased())
    }

    /// The scoring itself, over a bead's prebuilt lowercase ``SearchKey`` and an
    /// already-lowercased query: no `lowercased()` of a bead field happens here.
    static func fuzzyScore(key: SearchKey, loweredQuery q: String) -> Int? {
        var best: Int?

        func consider(_ h: String, weight: Int, subsequence: Bool = true) {
            guard let tier = matchTier(h, loweredQuery: q, subsequence: subsequence) else { return }
            let total = tier.score + weight
            if best == nil || total > best! { best = total }
        }

        consider(key.id, weight: 60)
        consider(key.title, weight: 50)
        for label in key.labels { consider(label, weight: 25) }
        consider(key.assignee, weight: 10)
        consider(key.description, weight: 0, subsequence: false)
        return best
    }

    /// How a lowercased query matches one lowercased field, strongest first.
    ///
    /// The one statement of the matching rule: ``fuzzyScore(key:loweredQuery:)``
    /// scores with it and ``matchRanges(in:query:subsequence:)`` highlights
    /// with it, so what is drawn as a match cannot drift from what filtered.
    enum MatchTier {
        case exact, prefix, substring, subsequence

        var score: Int {
            switch self {
            case .exact: 1000
            case .prefix: 700
            case .substring: 400
            case .subsequence: 150
            }
        }
    }

    static func matchTier(_ h: String, loweredQuery q: String, subsequence: Bool) -> MatchTier? {
        guard !h.isEmpty else { return nil }
        if h == q { return .exact }
        if h.hasPrefix(q) { return .prefix }
        if h.contains(q) { return .substring }
        if subsequence, isSubsequence(q, of: h) { return .subsequence }
        return nil
    }

    /// Where `query` matches `text`, by the rule the search filter scores
    /// with — so a highlight on screen is exactly why the bead matched.
    ///
    /// The query is trimmed and lowercased as ``rank(_:query:keys:)`` does. An
    /// exact, prefix or substring match is one range; a scattered subsequence
    /// is a range per run of matched characters, taken greedily as
    /// ``isSubsequence(_:of:)`` takes them. `subsequence` is false for a field
    /// the filter matches by substring only (the description). Empty when the
    /// field does not match, or when lowercasing changed the text's length and
    /// an offset could not be mapped back onto it. Presentation, not a metric.
    public static func matchRanges(
        in text: String, query: String, subsequence: Bool = true
    ) -> [Range<String.Index>] {
        let q = query.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !q.isEmpty else { return [] }
        let h = text.lowercased()
        guard let tier = matchTier(h, loweredQuery: q, subsequence: subsequence),
            h.count == text.count
        else { return [] }

        var offsets: [Range<Int>] = []
        switch tier {
        case .exact:
            offsets = [0..<h.count]
        case .prefix:
            offsets = [0..<q.count]
        case .substring:
            guard let r = h.range(of: q) else { return [] }
            offsets = [
                h.distance(from: h.startIndex, to: r.lowerBound)..<h.distance(
                    from: h.startIndex, to: r.upperBound)
            ]
        case .subsequence:
            var i = q.startIndex
            for (offset, ch) in h.enumerated() where i != q.endIndex && ch == q[i] {
                if let last = offsets.last, last.upperBound == offset {
                    offsets[offsets.count - 1] = last.lowerBound..<offset + 1
                } else {
                    offsets.append(offset..<offset + 1)
                }
                i = q.index(after: i)
            }
        }
        return offsets.map {
            let lower = text.index(text.startIndex, offsetBy: $0.lowerBound)
            return lower..<text.index(lower, offsetBy: $0.count)
        }
    }

    /// True when every character of `needle` appears in `haystack` in order.
    static func isSubsequence(_ needle: String, of haystack: String) -> Bool {
        var i = needle.startIndex
        guard i != needle.endIndex else { return true }
        for ch in haystack where ch == needle[i] {
            i = needle.index(after: i)
            if i == needle.endIndex { return true }
        }
        return false
    }
}

extension Array where Element == Issue {
    /// All labels present, sorted, with their counts.
    public var labelCounts: [(label: String, count: Int)] {
        var counts: [String: Int] = [:]
        for issue in self {
            for label in issue.labels { counts[label, default: 0] += 1 }
        }
        return counts.map { (label: $0.key, count: $0.value) }
            .sorted { $0.count != $1.count ? $0.count > $1.count : $0.label < $1.label }
    }

    /// All assignees present, sorted by name.
    public var assignees: [String] {
        Set(compactMap(\.assignee)).filter { !$0.isEmpty }.sorted()
    }

    public func grouped(by status: IssueStatus) -> [Issue] {
        filter { $0.status == status }
    }
}

/// The lowercase form of every field ``IssueQuery/fuzzyScore(issue:query:)``
/// matches against, built once so a search pass lowercases nothing per bead.
///
/// A string transform for display filtering, not a metric.
public struct SearchKey: Sendable {
    let id: String
    let title: String
    let labels: [String]
    let assignee: String
    let description: String

    init(_ issue: Issue) {
        id = issue.id.lowercased()
        title = issue.title.lowercased()
        labels = issue.labels.map { $0.lowercased() }
        assignee = (issue.assignee ?? "").lowercased()
        description = issue.description.lowercased()
    }
}

/// Search keys for a loaded issue set, by bead id.
///
/// ``ProjectStore`` holds one in its per-workspace scope and rebuilds it with
/// the issue set, so a reload with a changed title is searched by the new
/// title and a workspace switch drops it. A bead with no key (an empty cache,
/// or an id the cache was not built from) is keyed on the spot, so a missing
/// cache costs time and never a wrong answer. A duplicate id keeps the first
/// record, as the store's other id indexes do.
public struct SearchKeys: Sendable {
    public static let empty = SearchKeys(keys: [:])

    private let keys: [String: SearchKey]

    private init(keys: [String: SearchKey]) { self.keys = keys }

    public init(_ issues: [Issue]) {
        keys = Dictionary(
            issues.map { ($0.id, SearchKey($0)) }, uniquingKeysWith: { first, _ in first })
    }

    public var count: Int { keys.count }

    func key(for issue: Issue) -> SearchKey { keys[issue.id] ?? SearchKey(issue) }
}
