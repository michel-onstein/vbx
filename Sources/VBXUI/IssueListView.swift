import AppKit
import VBXAppCore
import VBXCore
import SwiftUI

/// Native sortable table, over `NSTableView`. Metric columns render a
/// placeholder rather than a zero until Phase 2 lands.
///
/// Sorting is driven from ``ProjectStore/query``'s single `sort` value rather
/// than from table-local state. The toolbar menu, bv's `s` cycle and a header
/// click all write that one value, so the header chevron and the cycle can
/// never disagree about the current order.
///
/// The table itself is ``BeadTable`` — see there for why this is not SwiftUI's
/// `Table`. What stayed SwiftUI is every cell's appearance: the column content
/// below is the same set of views as before.
struct IssueListView: View {
    @EnvironmentObject var store: ProjectStore

    /// Which columns are on screen, in what order, at what width.
    ///
    /// The key is a persistence contract: it holds users' saved layouts, so it
    /// must not be renamed casually. It is a *new* key — the previous one held
    /// a `TableColumnCustomization`, a SwiftUI type that cannot describe this
    /// table — so a layout saved before this change is ignored and the columns
    /// come back at their defaults, once.
    @AppStorage("issueListLayout")
    private var layout = BeadTableLayout()

    /// The table `BeadTable` makes, handed to the hidden-column markers.
    @State private var tableReference = TableReference()

    /// Every column, declared once.
    ///
    /// Previously a column was declared three times — the `TableColumn`, its
    /// `customizationID`, and a title→id map the hidden-column markers read —
    /// with a test whose whole job was catching those drift apart. One value
    /// each now, and that test is unnecessary.
    /// The gutter carrying `+` / `*` for a bead that is ahead of the last
    /// commit.
    ///
    /// Unsortable, so it supplies its own identifier rather than taking one
    /// from `SortColumn` — the same position the type glyph is in. Sorting by
    /// it would need a `SortColumn` case *and* an answer to what the order is
    /// between two marks; the toolbar's uncommitted count is the summary, and
    /// nobody has asked to group by it.
    static let dirtyMarkID = "dirtyMark"

    static let specs: [BeadColumnSpec] = [
        // Before the ID rather than after it, because it is read as a gutter:
        // the eye runs down one narrow strip instead of hunting a column that
        // moves with the ID's width. Protected, since it is the only surface
        // the uncommitted state has on a row — hiding it would leave the state
        // with nowhere to appear at all.
        // 10pt, and the mark on the trailing edge: it belongs to the bead
        // whose id is immediately to its right. The inset shrinks with the
        // column — 4pt each side of 10 leaves 2pt, which clips the glyph.
        //
        // The trailing overhang is what actually puts the mark *next to* the
        // id. Measured in a real table: the gutter's cell is x=6…16 and the id
        // cell starts at 33, because the table puts 17pt of `intercellSpacing`
        // between every pair of columns. Halving the column moved the glyph
        // 10pt; the remaining distance is that gap, which belongs to the table
        // and cannot be narrowed for one column without narrowing all of them.
        // -13 lets the one glyph sit in it, ending about 4pt short of the id
        // cell so the two never touch.
        //
        // The 17pt is not the row style's doing, though it was once written
        // here as if it were: it measures 17 under `.inset`, `.plain` and
        // `.fullWidth` alike. What the style moves is where the row starts —
        // 16pt, 8pt and 6pt — which is why these numbers are 10pt lower than
        // they used to be while the spacing between them is untouched.
        BeadColumnSpec(
            id: Self.dirtyMarkID, title: "", width: 10, minWidth: 10, maxWidth: 10,
            isProtected: true, contentAlignment: .trailing, contentInset: 1,
            contentTrailingInset: -13),
        BeadColumnSpec(
            id: SortColumn.id.rawValue, title: "ID", sort: .id,
            width: 96, minWidth: 70, maxWidth: 160, isProtected: true),
        BeadColumnSpec(
            id: SortColumn.priority.rawValue, title: "P", sort: .priority,
            width: 30, minWidth: 30, maxWidth: 44, editing: .priority),
        BeadColumnSpec(
            id: "type", title: "", width: 22, minWidth: 22, maxWidth: 22, isProtected: true),
        BeadColumnSpec(
            id: SortColumn.title.rawValue, title: "Title", sort: .title,
            width: 360, minWidth: 200, maxWidth: 4000, editing: .text),
        BeadColumnSpec(
            id: SortColumn.status.rawValue, title: "Status", sort: .status,
            width: 110, minWidth: 90, maxWidth: 140),
        BeadColumnSpec(
            id: SortColumn.blocks.rawValue, title: "Blocks", sort: .blocks,
            width: 52, minWidth: 52, maxWidth: 80),
        BeadColumnSpec(
            id: SortColumn.blockedBy.rawValue, title: "Blocked by", sort: .blockedBy,
            width: 74, minWidth: 74, maxWidth: 110),
        // Both counts in one column, for scanning. It sits beside the two it
        // summarises rather than replacing them: someone who wants one dense
        // column hides the other two from the header menu, and someone who
        // wants to sort by each separately still can.
        //
        // Deliberately unsortable. A sortable column's identifier must equal
        // its `SortColumn` raw value, so sorting here would need a new
        // `SortColumn` case *and* a definition of what the order is — by
        // blocks, by blocked-by, or by the two summed. None of those is
        // obviously right, and the two single-value columns already carry
        // sorting. Add a case if someone actually wants one.
        BeadColumnSpec(
            id: Self.blockedRatioID, title: "Blocked/by",
            width: 78, minWidth: 66, maxWidth: 120),
        BeadColumnSpec(
            id: SortColumn.pageRank.rawValue, title: "PageRank", sort: .pageRank,
            width: 86, minWidth: 76, maxWidth: 120),
        // Declared always, including for a workspace with no repository, where
        // it renders as absent with a reason.
        //
        // `vbx-cbw` asked for it to be *hidden* there, by analogy with History
        // (`vbx-x8x`). Two things argue the other way inside the table. The
        // established rule here is that an unavailable metric is shown as
        // absent and says why — PageRank does exactly that before Phase 2 —
        // whereas a column that comes and goes is a thing the header menu and
        // the stored layout have no concept of. And `sanitize` prunes stored
        // widths for columns it does not know about, deliberately and with a
        // test, so a column that disappeared would take the user's chosen width
        // with it and not give it back.
        BeadColumnSpec(
            id: SortColumn.commits.rawValue, title: "Commits", sort: .commits,
            width: 78, minWidth: 70, maxWidth: 110),
        // bv v0.29/v0.30's list badges, as columns: the engine's composite
        // risk and its one-agent ETA. A dash where the engine gave the bead
        // none — closed, pinned, no risk, nothing to estimate from — or has
        // not answered yet.
        BeadColumnSpec(
            id: SortColumn.risk.rawValue, title: "Risk", sort: .risk,
            width: 56, minWidth: 50, maxWidth: 90),
        BeadColumnSpec(
            id: SortColumn.eta.rawValue, title: "ETA", sort: .eta,
            width: 60, minWidth: 50, maxWidth: 90),
        BeadColumnSpec(
            id: SortColumn.labels.rawValue, title: "Labels", sort: .labels,
            width: 140, minWidth: 80, maxWidth: 4000, editing: .labels),
        BeadColumnSpec(
            id: SortColumn.created.rawValue, title: "Created", sort: .created,
            width: 100, minWidth: 80, maxWidth: 140),
        BeadColumnSpec(
            id: SortColumn.updated.rawValue, title: "Updated", sort: .updated,
            width: 100, minWidth: 80, maxWidth: 140),
        // Shown by default, last. A deferral that has to be switched on to be
        // seen is the gap this column exists to close: a bead that left Ready
        // because of `defer_until` otherwise has no visible reason. Last, so
        // a workspace that never defers anything loses only a quiet column of
        // dashes at the far edge, which the header menu hides.
        BeadColumnSpec(
            id: SortColumn.deferUntil.rawValue, title: "Deferred until", sort: .deferUntil,
            width: 110, minWidth: 90, maxWidth: 160),
    ]

    /// bv's range. Beyond P4 is backlog, and `br` rejects it.
    static let priorities = 0...4

    /// The combined blocks / blocked-by column.
    ///
    /// Not a `SortColumn` raw value, because it does not sort — the only other
    /// column in that position is the type glyph.
    static let blockedRatioID = "blockedRatio"

    /// The columns the user has put away.
    private var hiddenColumns: Set<SortColumn> {
        Set(Self.specs.compactMap { spec in
            layout.isHidden(spec.id) ? spec.sort : nil
        })
    }

    private var rows: [IssueRow] {
        let metrics = store.metrics
        let signals = store.listSignals
        return store.visibleIssues.map {
            IssueRow(
                issue: $0, metrics: metrics, commitCount: store.commitCount(for: $0.id),
                isDeferred: store.deferred.contains($0.id),
                isNotReady: store.notReady.contains($0.id),
                risk: signals?.risk[$0.id], etaDays: signals?.etaDays[$0.id])
        }
    }

    var body: some View {
        BeadTable(
            rows: rows,
            specs: Self.specs,
            tableReference: tableReference,
            selection: $store.selection,
            sort: $store.query.sort,
            layout: $layout,
            // Refused rather than applied, so a metric with no values cannot
            // become an order with nothing on screen to explain it.
            canSort: { column in
                if column.requiresPhase2, !store.metrics.hasPhase2Values { return false }
                // Ordering by counts nobody has read yet would sort by zeros
                // and put the list in an order the screen cannot explain — the
                // same refusal PageRank gets before Phase 2.
                if column.requiresHistory, !store.historyLoaded { return false }
                // Likewise risk and ETA until the engine has answered.
                if column.requiresListSignals, store.listSignals == nil { return false }
                return true
            },
            content: { spec, row in cellContent(spec, row) },
            editableText: { _, row in row.issue.title },
            commitText: { _, id, text in
                await store.setTitle(text, for: id)
            },
            valueMenu: { spec, ids in valueMenu(spec, ids) },
            rowMenu: { ids in rowMenu(for: ids) },
            editRefusal: { id in store.editingUnavailableReason(for: [id]) },
            uncommittedReason: { id in store.dirtyBeads.reason(for: id) },
            accessories: { spec, row in
                spec.id == SortColumn.title.rawValue ? titleAccessories(row) : .none
            },
            drawnContext: AnyHashable(
                DrawnContext(
                    filteredLabels: store.query.labels,
                    hasGitRepository: store.hasGitRepository,
                    pageRankStatus: store.metrics.status?.pageRank,
                    searchText: store.query.searchText,
                    signalsAbsence: signalsAbsence)),
            highlightQuery: store.query.searchText
        )
        // Shows where columns were hidden, and brings them back on a
        // double-click. Drawn over the table because a styled divider is not
        // something a table gives you — see HiddenColumnMarkers.
        .overlay {
            HiddenColumnMarkers(layout: layout, table: tableReference) { ids in
                unhide(ids)
            }
        }
        // Hiding the column being sorted by would otherwise leave the list in
        // an order with nothing on screen to explain it: the header carrying
        // the chevron is the thing that just disappeared.
        .onChange(of: layout) {
            store.query.sort = store.query.sort.whenColumnsHidden(hiddenColumns)
        }
        .overlay {
            if store.visibleIssues.isEmpty, let threshold = store.searchThresholdExcludedAll {
                // Not "no matching beads": beads match, and the threshold is
                // what hid them — so name it, and how to undo it.
                EmptyStateView(
                    symbol: "slider.horizontal.below.rectangle",
                    title: SearchThresholdText.emptyTitle(threshold),
                    message: SearchThresholdText.emptyMessage
                )
            } else if store.visibleIssues.isEmpty {
                EmptyStateView(
                    symbol: "line.3.horizontal.decrease.circle",
                    title: "No matching beads",
                    message: store.query.searchText.isEmpty
                        ? "No beads match the \(store.query.filter.displayName.lowercased()) filter."
                        : "No beads match “\(store.query.searchText)”."
                )
            }
        }
    }

    /// Why no bead has a risk or ETA yet, or nil once the engine answered.
    private var signalsAbsence: String? {
        if let reason = store.unavailableReason(.listSignals) {
            return EngineReportText.unavailable(.listSignals, reason)
        }
        return store.listSignals == nil ? "Waiting for the metrics…" : nil
    }

    /// Brings back the run of columns behind one marker.
    private func unhide(_ ids: [String]) {
        var updated = layout
        for id in ids { updated.hidden.remove(id) }
        layout = updated
    }

    // MARK: - Cell content
    //
    // Unchanged from the SwiftUI table: these are the same views, hosted in
    // the column's cell. The store is captured here rather than read from the
    // environment — a cell's subgraph does not inherit one, which is what
    // crashed the list on scroll before `PriorityCell` was handed its store.

    @ViewBuilder
    private func cell(_ spec: BeadColumnSpec, _ row: IssueRow) -> some View {
        switch spec.id {
        case Self.dirtyMarkID:
            // Absent, never zero: an unknown dirty state has no marks at all,
            // which falls out of `mark(for:)` returning nil rather than being
            // special-cased here.
            DirtyMarkCell(mark: store.dirtyBeads.mark(for: row.id))

        case SortColumn.id.rawValue:
            SearchHighlight.text(row.issue.id, query: store.query.searchText)
                .monospaced().font(.callout)

        case SortColumn.priority.rawValue:
            Text(row.issue.priorityLabel)
                .monospacedDigit()
                .foregroundStyle(row.issue.priority <= 1 ? .primary : .secondary)
                .help(
                    store.editingUnavailableReason(for: [row.id])
                        ?? "Double-click to change the priority")

        case "type":
            Image(systemName: row.issue.type.symbolName)
                .foregroundStyle(.secondary)
                .help(row.issue.type.displayName)

        case SortColumn.status.rawValue:
            StatusChip(status: row.issue.status)

        case SortColumn.blocks.rawValue:
            Text(IssueRow.countLabel(row.blocks))
                .monospacedDigit()
                .foregroundStyle(row.blocks > 0 ? .primary : .tertiary)
                .help("Issues that depend on this one")

        case SortColumn.blockedBy.rawValue:
            Text(IssueRow.countLabel(row.blockedBy))
                .monospacedDigit()
                .foregroundStyle(row.blockedBy > 0 ? .primary : .tertiary)

        case Self.blockedRatioID:
            // Three pieces rather than one string, so each side keeps the
            // de-emphasis the single-value columns give a zero. The digits come
            // from the same helper the tooltip and the tests read, so the two
            // cannot drift.
            HStack(spacing: 3) {
                Text(IssueRow.countLabel(row.blocks))
                    .foregroundStyle(row.blocks > 0 ? .primary : .tertiary)
                Text("/").foregroundStyle(.quaternary)
                Text(IssueRow.countLabel(row.blockedBy))
                    .foregroundStyle(row.blockedBy > 0 ? .primary : .tertiary)
            }
            .monospacedDigit()
            .help("Issues that depend on this one / issues it waits for")

        case SortColumn.pageRank.rawValue:
            MetricCell(
                value: row.pageRank,
                status: store.metrics.status?.pageRank,
                format: { String(format: "%.4f", $0) })

        case SortColumn.commits.rawValue:
            CommitCountCell(
                count: row.commitCount,
                reason: store.hasGitRepository
                    ? "Reading commits from git…"
                    : "This workspace is not in a git repository")

        case SortColumn.risk.rawValue:
            SignalCell(
                text: row.risk.map(SignalCell.riskLabel), tone: row.risk.map(SignalCell.riskTone),
                help: row.risk.map { "Operational risk \(SignalCell.riskLabel($0))" },
                absence: signalsAbsence ?? "No operational risk for this bead")

        case SortColumn.eta.rawValue:
            SignalCell(
                text: row.etaDays.map(SignalCell.etaLabel), tone: .primary,
                help: row.etaDays.map { "About \(SignalCell.etaLabel($0)) for one agent" },
                absence: signalsAbsence ?? "No estimate for this bead")

        case SortColumn.labels.rawValue:
            // Identity is the position, not the label: a bead carrying the
            // same label twice is bad data, but it must not collide here and
            // drop one of the pills.
            HStack(spacing: 4) {
                ForEach(Array(row.issue.labels.enumerated()), id: \.offset) { _, label in
                    LabelPill(label: label, isFiltered: store.query.labels.contains(label))
                }
            }
            // Double-clicking a pill used to toggle that label as a *filter*.
            // The cell's double-click now edits the labels, as it does for
            // Title and P, and one gesture cannot mean both things.
            //
            // Filtering by label keeps two homes, both of which show more than
            // the gesture did: the sidebar's Labels section, with a count each,
            // and the Labels surface, which lists all of them rather than only
            // the ones a visible row happens to carry. The gesture was also the
            // least reliable of the three — a SwiftUI gesture on hosted content
            // inside a table is exactly what ADR-014 records as not working.
            .help(
                store.editingUnavailableReason(for: [row.id])
                    ?? "Double-click to edit labels")

        case SortColumn.created.rawValue:
            Text(
                row.issue.createdAt.map {
                    Self.relative.localizedString(for: $0, relativeTo: .now)
                } ?? "—"
            )
            .foregroundStyle(.secondary)

        case SortColumn.updated.rawValue:
            Text(
                row.issue.updatedAt.map {
                    Self.relative.localizedString(for: $0, relativeTo: .now)
                } ?? "—"
            )
            .foregroundStyle(.secondary)

        case SortColumn.deferUntil.rawValue:
            DeferUntilCell(date: row.issue.deferUntil, isDeferred: row.isDeferred)

        default:
            EmptyView()
        }
    }

    /// What the Title cell draws beside its text.
    ///
    /// The column is edited natively, so it cannot be a hosted view; these are
    /// the accessories `EditableCell` carries either side of the field. The
    /// badges are the reason the row is interesting while time travelling, and
    /// the repository is the only place a multi-repository list shows which
    /// repository a bead is in.
    private func titleAccessories(_ row: IssueRow) -> CellAccessories {
        let badge = store.badge(for: row.id)
        let repo = store.repo(of: row.id)
        let crossRepo = store.isCrossRepo(row.id)
        let actionable = store.actionable.contains(row.id)
        let key = [
            badge.map { "\($0)" } ?? "", repo?.name ?? "", crossRepo ? "x" : "",
            actionable ? "a" : "", row.isNotReady ? "n" : "",
        ].joined(separator: ":")

        let leading: AnyView? =
            (badge == nil && repo == nil)
            ? nil
            : AnyView(
                HStack(spacing: 6) {
                    if let badge { DiffBadgeView(badge: badge) }
                    if let repo { RepoBadge(repo: repo, isCrossRepo: crossRepo) }
                })
        let trailing: AnyView? =
            (!row.isDeferred && !actionable && !row.isNotReady)
            ? nil
            : AnyView(
                HStack(spacing: 6) {
                    if row.isDeferred {
                        // The engine's verdict, so it agrees with Ready by definition.
                        Image(systemName: DeferUntilCell.symbol)
                            .font(.caption2)
                            .foregroundStyle(.orange)
                            .help(DeferUntilCell.reason(row.issue.deferUntil))
                    }
                    if row.isNotReady { NotReadyBadge() }
                    if actionable {
                        Image(systemName: "bolt.fill")
                            .font(.caption2)
                            .foregroundStyle(.yellow)
                            .help("Actionable now")
                    }
                })
        return CellAccessories(leading: leading, trailing: trailing, key: key)
    }

    private func cellContent(_ spec: BeadColumnSpec, _ row: IssueRow) -> AnyView {
        AnyView(cell(spec, row))
    }

    // MARK: - Menus

    /// The menu for whichever column was double-clicked.
    private func valueMenu(_ spec: BeadColumnSpec, _ ids: Set<Issue.ID>) -> NSMenu? {
        switch spec.editing {
        case .labels: labelMenu(ids)
        default: priorityMenu(ids)
        }
    }

    /// The label editor: every label the workspace uses, each one toggling.
    ///
    /// A menu rather than a token field. The common case is applying a label
    /// the workspace already has, which is one click here; creating one is
    /// rarer and gets an item of its own. A token field would be better at free
    /// text and is a second editing mechanism to build and keep — an
    /// `NSTokenField` in a table cell is its own project.
    private func labelMenu(_ ids: Set<Issue.ID>) -> NSMenu? {
        guard !ids.isEmpty else { return nil }
        let menu = NSMenu()
        menu.autoenablesItems = false

        // The same gate as every other edit, so a closed bead refuses here for
        // the same reason and in the same words. See ADR-017.
        if let reason = store.editingUnavailableReason(for: ids) {
            let item = NSMenuItem(title: reason, action: nil, keyEquivalent: "")
            item.isEnabled = false
            menu.addItem(item)
            return menu
        }

        for entry in store.labelCounts {
            let presence = store.labelPresence(entry.label, on: ids)
            let item = MenuAction.item(entry.label) {
                // Toggling a partly-applied label *applies* it to the rest
                // rather than clearing it: the click after a mixed checkmark is
                // far more often "make these all the same" than "take it off
                // the ones that have it".
                Task { await store.setLabel(entry.label, on: ids, present: presence != .all) }
            }
            // Three states, because across a selection a label may be on some
            // beads and not others, and a checkmark rounding that to on or off
            // would misreport what the click is about to do.
            switch presence {
            case .all: item.state = .on
            case .some: item.state = .mixed
            case .none: item.state = .off
            }
            menu.addItem(item)
        }

        if !store.labelCounts.isEmpty { menu.addItem(.separator()) }
        menu.addItem(
            MenuAction.item("New Label…") {
                guard let label = Self.askForLabel() else { return }
                Task { await store.setLabel(label, on: ids, present: true) }
            })
        return menu
    }

    /// Asks for a label to create. Nil when cancelled, or when nothing was
    /// typed — creating an empty label is not a thing to do quietly.
    ///
    /// An alert rather than an inline field: a text field inside a menu item is
    /// not a control AppKit gives you.
    static func askForLabel() -> String? {
        let alert = NSAlert()
        alert.messageText = "New Label"
        alert.informativeText = "A label exists by being used; there is nothing to create first."
        alert.addButton(withTitle: "Add")
        alert.addButton(withTitle: "Cancel")
        let field = NSTextField(frame: NSRect(x: 0, y: 0, width: 220, height: 24))
        field.placeholderString = "backend"
        alert.accessoryView = field
        alert.window.initialFirstResponder = field
        guard alert.runModal() == .alertFirstButtonReturn else { return nil }
        let trimmed = field.stringValue.trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.isEmpty ? nil : trimmed
    }

    /// The priority editor: a menu at the cell, for a closed set of values.
    ///
    /// Takes no column, because it is the priority menu wherever it is opened
    /// from. The parameter it used to take was never read — `rowMenu` passed
    /// `specs[1]`, which stopped being the priority column when the uncommitted
    /// gutter was added in front of it, and nothing noticed precisely because
    /// nothing read it.
    private func priorityMenu(_ ids: Set<Issue.ID>) -> NSMenu? {
        guard !ids.isEmpty else { return nil }
        let menu = NSMenu()
        menu.autoenablesItems = false
        // The selection's reason, not just the app-wide one: a closed bead in
        // the selection refuses the command, and the menu says which and how
        // many rather than presenting values that would do nothing.
        if let reason = store.editingUnavailableReason(for: ids) {
            // A disabled menu with no explanation is the state this app
            // deliberately avoids elsewhere; say why rather than just refuse.
            let item = NSMenuItem(title: reason, action: nil, keyEquivalent: "")
            item.isEnabled = false
            menu.addItem(item)
            return menu
        }
        // A checkmark only when every selected bead already agrees; a mixed
        // selection has no single current value to tick.
        let current = Set(store.issues.filter { ids.contains($0.id) }.map(\.priority))
        for value in Self.priorities {
            let item = NSMenuItem(
                title: "P\(value)", action: #selector(MenuAction.fire(_:)), keyEquivalent: "")
            item.state = current == [value] ? .on : .off
            item.target = MenuAction.shared
            item.representedObject = MenuAction.Payload {
                Task { await store.setPriority(value, for: ids) }
            }
            menu.addItem(item)
        }
        return menu
    }

    /// The row context menu.
    ///
    /// Structured around the three cases from the start — none, one, several —
    /// because items added later will differ between them, and retrofitting
    /// that distinction is how a menu ends up offering "Copy ID" for a
    /// right-click on empty space.
    private func rowMenu(for ids: Set<Issue.ID>) -> NSMenu? {
        // Right-clicking the background. macOS shows no menu here rather than
        // a menu of actions with nothing to act on, and a Copy ID in this
        // state would replace the clipboard with an empty string.
        guard !ids.isEmpty else { return nil }

        let menu = NSMenu()
        menu.autoenablesItems = false

        menu.addItem(
            MenuAction.item(ids.count == 1 ? "Copy ID" : "Copy \(ids.count) IDs") {
                store.copyIDs(ids)
            })

        menu.addItem(.separator())

        let priority = NSMenuItem(
            title: ids.count == 1 ? "Priority" : "Priority of \(ids.count) Beads",
            action: nil, keyEquivalent: "")
        priority.submenu = priorityMenu(ids)
        priority.isEnabled = store.canEditBeads
        menu.addItem(priority)

        if ids.count == 1, let id = ids.first {
            menu.addItem(.separator())
            menu.addItem(
                MenuAction.item("Show History") {
                    store.select(id: id)
                    store.surface = .history
                })
        }
        return menu
    }

    private static let relative: RelativeDateTimeFormatter = {
        let f = RelativeDateTimeFormatter()
        f.unitsStyle = .abbreviated
        return f
    }()
}

/// Runs a closure from an `NSMenuItem`.
///
/// `NSMenu` predates closures and wants a target/action pair, so something has
/// to hold the closure and stay alive while the menu is up. A single shared
/// target keeps that lifetime question out of every menu that needs one.
@MainActor
final class MenuAction: NSObject {
    static let shared = MenuAction()

    final class Payload: NSObject {
        let run: () -> Void
        init(_ run: @escaping () -> Void) { self.run = run }
    }

    @objc func fire(_ sender: NSMenuItem) {
        (sender.representedObject as? Payload)?.run()
    }

    /// A menu item that runs `action` when chosen.
    static func item(_ title: String, action: @escaping () -> Void) -> NSMenuItem {
        let item = NSMenuItem(title: title, action: #selector(fire(_:)), keyEquivalent: "")
        item.target = shared
        item.representedObject = Payload(action)
        return item
    }
}
extension IssueRow {
    /// A count as the list writes it: an em dash for zero.
    ///
    /// Zero is a real value here, not an absent one — the dash is de-emphasis,
    /// not the "absent, never zero" rule, which is about metrics that have not
    /// been computed.
    static func countLabel(_ value: Int) -> String { value == 0 ? "—" : "\(value)" }

    /// The combined column's text, e.g. `7 / 1`.
    ///
    /// The cell draws the two sides separately so each can be de-emphasised on
    /// its own; this is the same content as one string, for the tooltip and for
    /// tests that should not have to read pixels.
    var blockedSummary: String {
        Self.blockedSummary(blocks: blocks, blockedBy: blockedBy)
    }

    /// Static so it can be asserted directly. `IssueRow` builds itself from a
    /// `GraphMetrics`, so constructing one with chosen counts means standing up
    /// a metrics value — which tests the wrong thing.
    static func blockedSummary(blocks: Int, blockedBy: Int) -> String {
        "\(countLabel(blocks)) / \(countLabel(blockedBy))"
    }
}

/// What the list's cells read from the store rather than from a row. Hashed
/// into every row's fingerprint, so a change reloads the table.
struct DrawnContext: Hashable {
    let filteredLabels: Set<String>
    let hasGitRepository: Bool
    let pageRankStatus: MetricStatusEntry?
    /// The ID cell marks the search's matches; typing changes no bead.
    var searchText: String = ""
    /// Why the Risk and ETA columns are all dashes, when they are.
    var signalsAbsence: String?
}

struct IssueRow: Identifiable, Hashable {
    let issue: Issue
    let blocks: Int
    let blockedBy: Int
    let pageRank: Double?
    /// Commits the engine attributed to this bead, or nil when the correlation
    /// report has not been read — which is not the same as none.
    let commitCount: Int?
    /// The engine reports this bead withheld from Ready by a `defer_until`
    /// still in the future. Not derived from the date here: the engine's
    /// clock is the one Ready was computed at.
    let isDeferred: Bool
    /// The engine's verdict that a not-ready label withholds this bead
    /// (vbx-v71u.7). Settings- and engine-derived, not in the record, so it is
    /// part of the row fingerprint like the deferral.
    let isNotReady: Bool
    /// The engine's composite risk, or nil when it gave this bead none or has
    /// not answered — never zero.
    let risk: Double?
    /// The engine's estimated days to completion, nil likewise.
    let etaDays: Double?

    var id: Issue.ID { issue.id }
    var priority: Int { issue.priority }

    // Sort keys. Lowercased for text so ordering is not case-split, and
    // defaulted for dates so a bead with no timestamp sorts oldest rather
    // than being dropped.
    var titleKey: String { issue.title.lowercased() }
    var statusKey: Int { issue.status.workflowRank }
    var labelsKey: String { issue.labels.joined(separator: ",").lowercased() }
    var createdKey: Date { issue.createdAt ?? .distantPast }
    var updatedKey: Date { issue.updatedAt ?? .distantPast }
    var deferUntilKey: Date { issue.deferUntil ?? .distantPast }
    /// Absent PageRank sorts as zero *for the comparator only*; the binding
    /// refuses the sort outright until Phase 2 lands, so this is never the
    /// ordering the user actually sees.
    var pageRankKey: Double { pageRank ?? 0 }
    /// The same arrangement for commits: absent sorts as zero, and the binding
    /// refuses the ordering until the walk has landed.
    var commitsKey: Int { commitCount ?? 0 }
    /// Comparator keys only, refused until the signals are read. The order the
    /// list shows is ``IssueQuery``'s, which keeps an absent figure last.
    var riskKey: Double { risk ?? -1 }
    var etaKey: Double { etaDays ?? .infinity }

    init(
        issue: Issue, metrics: GraphMetrics, commitCount: Int? = nil, isDeferred: Bool = false,
        isNotReady: Bool = false, risk: Double? = nil, etaDays: Double? = nil
    ) {
        self.issue = issue
        self.isDeferred = isDeferred
        self.isNotReady = isNotReady
        self.risk = risk
        self.etaDays = etaDays
        self.blocks = metrics.blocks(issue.id)
        self.blockedBy = metrics.blockedBy(issue.id)
        self.pageRank = metrics.pageRank?[issue.id]
        self.commitCount = commitCount
    }

    /// The comparator that renders `column` in the given direction.
    static func comparator(
        for column: SortColumn, ascending: Bool
    ) -> KeyPathComparator<IssueRow>? {
        let order: SortOrder = ascending ? .forward : .reverse
        switch column {
        case .id: return KeyPathComparator(\IssueRow.id, order: order)
        case .title: return KeyPathComparator(\IssueRow.titleKey, order: order)
        case .status: return KeyPathComparator(\IssueRow.statusKey, order: order)
        case .priority: return KeyPathComparator(\IssueRow.priority, order: order)
        case .blocks: return KeyPathComparator(\IssueRow.blocks, order: order)
        case .blockedBy: return KeyPathComparator(\IssueRow.blockedBy, order: order)
        case .pageRank: return KeyPathComparator(\IssueRow.pageRankKey, order: order)
        case .commits: return KeyPathComparator(\IssueRow.commitsKey, order: order)
        case .labels: return KeyPathComparator(\IssueRow.labelsKey, order: order)
        case .created: return KeyPathComparator(\IssueRow.createdKey, order: order)
        case .updated: return KeyPathComparator(\IssueRow.updatedKey, order: order)
        case .deferUntil: return KeyPathComparator(\IssueRow.deferUntilKey, order: order)
        case .risk: return KeyPathComparator(\IssueRow.riskKey, order: order)
        case .eta: return KeyPathComparator(\IssueRow.etaKey, order: order)
        }
    }

    /// The column a comparator came from.
    ///
    /// Matching on the key path is what lets the header write back into the
    /// store's single sort value instead of into table-local state.
    static func column(of comparator: KeyPathComparator<IssueRow>) -> SortColumn? {
        switch comparator.keyPath {
        case \IssueRow.id: .id
        case \IssueRow.titleKey: .title
        case \IssueRow.statusKey: .status
        case \IssueRow.priority: .priority
        case \IssueRow.blocks: .blocks
        case \IssueRow.blockedBy: .blockedBy
        case \IssueRow.pageRankKey: .pageRank
        case \IssueRow.commitsKey: .commits
        case \IssueRow.labelsKey: .labels
        case \IssueRow.createdKey: .created
        case \IssueRow.updatedKey: .updated
        case \IssueRow.deferUntilKey: .deferUntil
        case \IssueRow.riskKey: .risk
        case \IssueRow.etaKey: .eta
        default: nil
        }
    }
}

/// One character saying how a bead differs from the last commit.
///
/// `+` added, `*` modified. There is no `-`: a deleted bead has no row to draw
/// it on — see `BeadDirtyState.removed`.
///
/// Replaces a tint over the whole row, which could say only "something here is
/// uncommitted": it collapsed the cases the state already keeps apart, and it
/// was suppressed under selection, so selecting a dirty row hid the fact.
///
/// The glyph carries the distinction and the accent carries the noticing. Both
/// marks take the same colour deliberately — a second colour would imply a
/// severity ordering between "new" and "edited", which there isn't.
struct DirtyMarkCell: View {
    let mark: BeadDirtyState.Mark?

    /// Monospaced so the two marks occupy the same width and the gutter reads
    /// as a column rather than as text that shifts.
    var body: some View {
        Text(Self.symbol(for: mark))
            .monospaced()
            .font(.callout)
            .foregroundStyle(.tint)
            .help(mark?.reason ?? "")
            .accessibilityLabel(mark?.reason ?? "Unchanged since the last commit")
    }

    /// A clean bead draws a space, not a dot or a dash: the gutter must be
    /// quiet enough that a marked row is what the eye finds.
    static func symbol(for mark: BeadDirtyState.Mark?) -> String {
        switch mark {
        case .added: "+"
        case .changed: "*"
        case nil: " "
        }
    }
}

/// How many commits are attributed to a bead.
///
/// **Absent is not zero**, and the two must not look alike: a column that
/// rendered nought for both would tell someone their work is uncorrelated when
/// in fact nothing has been read yet.
///
/// So zero is spelled `0` here rather than taking the house em dash that
/// `IssueRow.countLabel` gives a zero elsewhere. In this column the dash has to
/// mean *unknown*, and one glyph cannot mean both. The tooltip says which kind
/// of unknown it is — a walk still running, or a workspace with no repository
/// to walk.
struct CommitCountCell: View {
    let count: Int?
    /// Why there is no number, shown when there is none.
    let reason: String

    var body: some View {
        if let count {
            Text("\(count)")
                .monospacedDigit()
                // Zero is a real answer and a quiet one: the walk ran and
                // attributed nothing to this bead.
                .foregroundStyle(count > 0 ? .primary : .tertiary)
                .help(count == 1 ? "1 commit" : "\(count) commits")
        } else {
            Text("—")
                .foregroundStyle(.tertiary)
                .help(reason)
        }
    }
}

/// A risk or ETA from the engine's list signals, or a dash saying why there
/// is none. The text and thresholds are bv's badges (`⚠NN%`, `~N.Nd`), less
/// the glyph: the column header already says what the number is.
struct SignalCell: View {
    let text: String?
    let tone: Color?
    let help: String?
    /// Why there is no figure, shown when there is none.
    let absence: String

    var body: some View {
        if let text {
            Text(text)
                .monospacedDigit()
                .foregroundStyle(tone ?? .primary)
                .help(help ?? "")
        } else {
            Text("—")
                .foregroundStyle(.tertiary)
                .help(absence)
        }
    }

    /// bv's risk badge: a whole percentage, clamped to 0…100.
    static func riskLabel(_ risk: Double) -> String {
        "\(min(100, max(0, Int(risk * 100 + 0.5))))%"
    }

    /// bv's colours: danger from 0.65, warning from 0.45, muted below.
    static func riskTone(_ risk: Double) -> Color {
        risk >= 0.65 ? .red : risk >= 0.45 ? .orange : .secondary
    }

    /// bv's ETA badge, in days to one decimal.
    static func etaLabel(_ days: Double) -> String {
        String(format: "~%.1fd", days)
    }
}

/// Renders a Phase-2 value, or *why* there isn't one. Never shows a bare 0.
struct MetricCell: View {
    let value: Double?
    let status: MetricStatusEntry?
    var format: (Double) -> String

    var body: some View {
        if let value {
            HStack(spacing: 3) {
                Text(format(value)).monospacedDigit()
                if let entry = status, entry.state == .approx {
                    Image(systemName: "tildecircle")
                        .font(.caption2)
                        .foregroundStyle(.orange)
                        .help(entry.annotation ?? "approximate")
                }
            }
        } else {
            Text(placeholder)
                .foregroundStyle(.tertiary)
                .help(status?.annotation ?? "Not computed yet")
        }
    }

    private var placeholder: String {
        switch status?.state {
        case .timeout: "timeout"
        case .skipped: "skipped"
        case .none, .pending: "—"
        default: "—"
        }
    }
}

/// One label, drawn as a pill.
///
/// Unlike ``StatusChip`` the fill is neutral. A label carries no status
/// meaning, so the pill's job is only to bound one label against the next —
/// which a comma-joined string does not do once there are more than two.
///
/// The fill is heavier than ``StatusChip``'s 0.12 because it is grey rather
/// than tinted: measured against the window background, a neutral capsule at
/// 0.12 is indistinguishable from bare text (ink 0.049 vs 0.043), so the pill
/// would have been invisible. At 0.18 it reads.
struct LabelPill: View {
    let label: String
    /// True when this label is one the list is currently filtered by.
    var isFiltered: Bool = false

    var body: some View {
        Text(label)
            .font(.caption)
            // Weight as well as colour: a filtered pill has to be
            // distinguishable in monochrome and to a colour-blind reader, the
            // same reasoning that gives ``StatusChip`` a symbol beside its
            // tint.
            .fontWeight(isFiltered ? .semibold : .regular)
            .lineLimit(1)
            .foregroundStyle(isFiltered ? Color.accentColor : Color.secondary)
            .padding(.horizontal, 6)
            .padding(.vertical, 2)
            .background(fill, in: Capsule())
    }

    /// The capsule behind the label.
    ///
    /// The neutral fill is heavier than ``StatusChip``'s 0.12 because it is
    /// grey rather than tinted: measured against the window background, a
    /// neutral capsule at 0.12 is indistinguishable from bare text (ink 0.049
    /// vs 0.043). The filtered fill is coloured, so it reads at a lower
    /// opacity — but it is still set deliberately rather than shared, and the
    /// tests compare the two rather than trusting a number.
    private var fill: Color {
        isFiltered ? Color.accentColor.opacity(0.22) : Color.secondary.opacity(0.18)
    }
}

struct StatusChip: View {
    let status: IssueStatus

    var body: some View {
        Label(status.displayName, systemImage: status.symbolName)
            .font(.caption)
            .foregroundStyle(tint)
            .padding(.horizontal, 6)
            .padding(.vertical, 2)
            .background(tint.opacity(0.12), in: Capsule())
    }

    /// Colour is never the only signal — the SF Symbol carries the same
    /// meaning for colour-blind users and in monochrome.
    private var tint: Color { status.tint }
}

/// A bead's `defer_until`, as the list draws it.
///
/// The date is the record's; whether it still withholds the bead is the
/// engine's (`isDeferred`), so a deferral that has passed reads as history —
/// dimmed — and one still in force is marked, without this view consulting a
/// clock. Absent draws a dash, never a date.
struct DeferUntilCell: View {
    let date: Date?
    let isDeferred: Bool

    static let symbol = "moon.zzz.fill"

    var body: some View {
        if let date {
            HStack(spacing: 3) {
                if isDeferred {
                    Image(systemName: Self.symbol).font(.caption2)
                }
                Text(Self.label(date)).monospacedDigit()
            }
            .foregroundStyle(isDeferred ? AnyShapeStyle(.orange) : AnyShapeStyle(.tertiary))
            .help(isDeferred ? Self.reason(date) : "Deferral passed \(Self.full(date))")
        } else {
            Text("—").foregroundStyle(.tertiary)
        }
    }

    /// The short form the column shows.
    static func label(_ date: Date) -> String {
        date.formatted(date: .abbreviated, time: .omitted)
    }

    /// The full instant, for tooltips: a deferral is an instant, not a day.
    static func full(_ date: Date) -> String {
        date.formatted(date: .abbreviated, time: .shortened)
    }

    /// Why a deferred bead is not in Ready, in the words the Inspector uses.
    static func reason(_ date: Date?) -> String {
        guard let date else { return "Deferred — withheld from Ready" }
        return "Deferred until \(full(date)) — withheld from Ready until then"
    }
}

/// bv's `[not-ready]` mark: the engine says a configured not-ready label
/// withholds this bead from being claimed. Drawn wherever a bead is shown —
/// list, board card and Inspector — so it reads the same in all three.
struct NotReadyBadge: View {
    static let help = "Not ready — a configured not-ready label withholds this bead"

    var body: some View {
        Text("not-ready")
            .font(.caption2.weight(.semibold))
            .padding(.horizontal, 4)
            .foregroundStyle(.orange)
            .background(Capsule().fill(Color.orange.opacity(0.15)))
            .help(Self.help)
            .accessibilityLabel("Not ready")
    }
}
