import AppKit
import VBXCore
import SwiftUI

/// The bead list, over a real `NSTableView`.
///
/// ## Why not SwiftUI's `Table`
///
/// `Table` renders and sorts perfectly well, and it is not the reason this
/// exists. What it cannot express is **a double-click on a particular cell**.
/// Its only double-click hook is `primaryAction:`, which reports the selected
/// rows and not the column, and a gesture attached to cell content is not a
/// route to rely on — priority editing shipped that way and did nothing in a
/// real build. Editing is going to spread across columns that each need their
/// own editor, so the table has to be able to answer "which cell was hit".
///
/// `NSTableView` answers it directly, with `clickedRow` and `clickedColumn`,
/// and brings the rest of the behaviour a macOS table is expected to have —
/// a header menu for showing and hiding columns, drag-reordering, live resize,
/// and the field editor — as things that already work rather than things to
/// rebuild.
///
/// ## What is still SwiftUI
///
/// Every cell's *appearance*. Cell content is a SwiftUI view hosted in the
/// column's cell, so `StatusChip`, `LabelPill`, `MetricCell` and the rest are
/// unchanged and there is one description of how a bead looks. Only the
/// columns that accept an edit are drawn natively, because an `NSTextField` is
/// what a field editor edits.
struct BeadTable: NSViewRepresentable {
    let rows: [IssueRow]
    let specs: [BeadColumnSpec]

    /// Receives the table when it is made, for the overlay that marks hidden
    /// columns. Optional so a table built without an overlay needs none.
    var tableReference: TableReference?

    @Binding var selection: Set<Issue.ID>
    @Binding var sort: SortMode
    @Binding var layout: BeadTableLayout

    /// Whether a header click on this column should be accepted. Metric
    /// columns refuse until their values exist, so the header cannot appear to
    /// sort by nothing.
    let canSort: (SortColumn) -> Bool

    /// The SwiftUI content for one cell.
    let content: (BeadColumnSpec, IssueRow) -> AnyView

    /// The title to show in an editable text cell.
    let editableText: (BeadColumnSpec, IssueRow) -> String

    /// Commit of a text edit. Returning nothing: the store reloads and the
    /// table follows.
    /// Commits an edited text; true when it was accepted and written.
    ///
    /// A refusal (empty text, time travel, no `br`, a write error) changes no
    /// bead, so nothing reloads and the field would keep what was typed.
    let commitText: (BeadColumnSpec, Issue.ID, String) async -> Bool

    /// The menu for a cell whose editor is a closed set of values.
    let valueMenu: (BeadColumnSpec, Set<Issue.ID>) -> NSMenu?

    /// The row context menu, for the ids AppKit's selection rules produce.
    let rowMenu: (Set<Issue.ID>) -> NSMenu?

    /// Why this bead cannot be edited, or nil when it can.
    ///
    /// Consulted *before* the editor opens rather than at the write: by the
    /// time a title has been typed and Return pressed, an edit that vanishes
    /// with an error is worse than one that was never offered.
    let editRefusal: (Issue.ID) -> String?

    /// Why a row is marked as uncommitted, or nil when it is not.
    ///
    /// A reason rather than a Bool, because the mark alone says nothing: the
    /// same string becomes the row's tooltip. The mark itself is drawn by the
    /// marker column like any other cell — see ``IssueListView/dirtyMarkID``.
    let uncommittedReason: (Issue.ID) -> String?

    /// What an editable cell draws around its text: the badges before it and
    /// the state icons after it.
    ///
    /// The editable Title column is a native `NSTextField`, so it never reaches
    /// the hosted path that draws every other column. The badges therefore ride
    /// in the cell as accessories either side of the field, and stay put while
    /// the field editor is open.
    var accessories: (BeadColumnSpec, IssueRow) -> CellAccessories = { _, _ in .none }

    /// Whatever a cell draws that comes from the store rather than the row —
    /// the filtered labels, whether the workspace is in git, the PageRank
    /// status. Part of every row's fingerprint, so a change to it reloads.
    var drawnContext: AnyHashable = AnyHashable(0)

    /// The search whose matches the editable cells mark. Part of every row's
    /// fingerprint: typing changes no bead, so without it the highlights would
    /// stay as they were drawn for the previous query.
    var highlightQuery: String = ""

    /// Everything a row's appearance depends on, as one value compared by
    /// equality. See ``Coordinator/fingerprint(of:)``.
    struct RowFingerprint: Hashable {
        let row: IssueRow
        let mark: String?
        let refusal: String?
        let accessories: [String]
        let context: AnyHashable
        let highlightQuery: String
    }

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    func makeNSView(context: Context) -> NSScrollView {
        let table = NSTableView()
        // `.fullWidth`, because the style decides how far in the row starts and
        // `.inset` starts it too far. Measured on the real table, first cell's
        // `minX`:
        //
        //     .inset      16pt      .plain       8pt      .fullWidth   6pt
        //
        // The choice moves only that margin. `intercellSpacing` is 17pt under
        // all three, so every gap *between* columns is unchanged — including
        // the one the uncommitted mark overhangs into, which stays 4pt short of
        // the id exactly as it was. The row simply begins nearer the edge.
        //
        // Full width rather than plain because this table fills its window
        // rather than sitting in a sidebar, so the stripes and the selection
        // should run edge to edge; the 2pt it also saves is incidental.
        table.style = .fullWidth
        table.usesAlternatingRowBackgroundColors = true
        table.allowsMultipleSelection = true
        table.allowsColumnReordering = true
        table.allowsColumnResizing = true
        table.columnAutoresizingStyle = .lastColumnOnlyAutoresizingStyle
        table.rowHeight = 24
        table.dataSource = context.coordinator
        table.delegate = context.coordinator
        table.target = context.coordinator
        table.doubleAction = #selector(Coordinator.handleDoubleClick(_:))
        table.menu = context.coordinator.makeRowMenu()

        // The header's own show/hide menu, which is the affordance a macOS
        // table is expected to have and which SwiftUI could only approximate.
        table.headerView?.menu = context.coordinator.makeHeaderMenu()

        let scroll = NSScrollView()
        scroll.documentView = table
        scroll.hasVerticalScroller = true
        scroll.hasHorizontalScroller = true
        scroll.autohidesScrollers = true
        scroll.drawsBackground = false

        context.coordinator.table = table
        tableReference?.table = table
        context.coordinator.rebuildColumns()
        return scroll
    }

    func updateNSView(_ scroll: NSScrollView, context: Context) {
        let coordinator = context.coordinator
        coordinator.parent = self
        guard let table = coordinator.table else { return }

        // Sanitised once for the whole update: the rebuild test, the
        // visibility pass and the header menu all read the same value.
        var layout = self.layout
        layout.sanitize(against: specs)
        if coordinator.columnsNeedRebuild(layout: layout) {
            coordinator.rebuildColumns(layout: layout)
        } else {
            coordinator.applyVisibility(layout: layout)
        }
        coordinator.applySortIndicator()

        // Reload only when the rows actually changed. `updateNSView` runs on
        // every unrelated state change in the enclosing view, and reloading
        // here unconditionally cancels an in-progress edit on every keystroke
        // elsewhere in the app.
        let fingerprint = coordinator.fingerprint(of: rows)
        if fingerprint != coordinator.lastFingerprint {
            coordinator.lastFingerprint = fingerprint
            table.reloadData()
        }
        coordinator.applySelection()
    }

    // MARK: - Coordinator

    final class Coordinator: NSObject, NSTableViewDataSource, NSTableViewDelegate,
        NSMenuDelegate, NSTextFieldDelegate
    {
        var parent: BeadTable
        weak var table: NSTableView?
        /// One hash of every row's ``RowFingerprint``, not a value per row:
        /// the comparison on every update is then one integer, and the table
        /// holds no copy of the rows to compare against. A collision would
        /// skip one reload until the next change; at 64 bits that is not a
        /// risk worth an array of structs.
        var lastFingerprint: Int?
        /// What the header menu was last built for, so it is rebuilt when the
        /// order or the hidden set changes and not on every update.
        private var menuKey: HeaderMenuKey?
        /// What the sort indicator last drew, for the same reason.
        private var indicatorKey: IndicatorKey?
        /// Widths seen during a drag and not yet written to the layout.
        private var pendingWidths: [String: Double] = [:]
        private var widthTimer: Timer?
        /// Whether the primary mouse button is down — the drag of a column
        /// edge. Injectable because a test cannot hold the button.
        var isDragging: () -> Bool = { NSEvent.pressedMouseButtons & 1 != 0 }

        struct HeaderMenuKey: Equatable {
            let ids: [String]
            let hidden: Set<String>
        }

        struct IndicatorKey: Equatable {
            let columns: [String]
            let sort: String?
            let ascending: Bool
        }
        /// True while the table is changing its own selection, so the change
        /// notification does not write straight back into the binding it came
        /// from and fight the store over it.
        private var isApplyingSelection = false
        private var arranged: [BeadColumnSpec] = []

        init(_ parent: BeadTable) {
            self.parent = parent
        }

        /// Rows are identified by id plus what is drawn, so an edit that only
        /// changes a title still reloads.
        ///
        /// **The uncommitted mark is part of what is drawn.** Committing does
        /// not touch a single bead — `HEAD` moves and every mark clears at
        /// once — so a fingerprint of the bead fields alone is identical before
        /// and after, no reload happens, and the gutter keeps showing marks for
        /// changes that are now committed until something unrelated forces a
        /// redraw.
        ///
        /// **So is the deferral.** Whether a `defer_until` still withholds a
        /// bead is the engine's verdict at its clock, and it changes when that
        /// clock passes the date with no edit to the record at all — the same
        /// shape as the commit above. The date is in too, because a `br defer`
        /// from outside changes only that field.
        ///
        /// **And the title's accessories** — the comparison badge, the
        /// repository and the actionable bolt come from the store, not the
        /// record, and change with no edit to it.
        ///
        /// **The fingerprint is one `Hashable` value**, ``RowFingerprint``,
        /// built from the whole `IssueRow` and everything the cell closures
        /// read from outside it, rather than a hand-picked list of fields.
        /// A hand-picked list is what let PageRank, commits, labels, types and
        /// dependency counts go stale on screen: each was drawn and none was
        /// listed. Adding a field to `IssueRow` now fingerprints it for free;
        /// what lives in the store instead goes in ``drawnContext``.
        func fingerprint(of rows: [IssueRow]) -> Int {
            let editable = parent.specs.filter { $0.editing == .text }
            var hasher = Hasher()
            hasher.combine(rows.count)
            for row in rows {
                hasher.combine(
                    RowFingerprint(
                        row: row,
                        mark: parent.uncommittedReason(row.id),
                        refusal: parent.editRefusal(row.id),
                        accessories: editable.map { parent.accessories($0, row).key },
                        context: parent.drawnContext,
                        highlightQuery: parent.highlightQuery))
            }
            return hasher.finalize()
        }

        // MARK: Columns

        /// A rebuild is only needed when the *set or order* of columns
        /// changes. Hiding is applied in place, because rebuilding would
        /// discard the user's column widths along with it.
        func columnsNeedRebuild(layout: BeadTableLayout) -> Bool {
            layout.arrange(parent.specs).map(\.id) != arranged.map(\.id)
        }

        /// `layout` is already sanitised; the caller does it once.
        func rebuildColumns(layout: BeadTableLayout? = nil) {
            guard let table else { return }
            let layout = layout ?? sanitizedLayout()

            for column in table.tableColumns { table.removeTableColumn(column) }
            // Every column is added, including the hidden ones, and hiding is
            // `isHidden` rather than absence. AppKit expects that — and
            // `HiddenColumnMarkers` reads `isHidden` off the real table to draw
            // the rule showing *where* a column was put away, which it cannot
            // do for a column that is not there.
            arranged = layout.arrange(parent.specs)

            for spec in arranged {
                let column = NSTableColumn(identifier: .init(spec.id))
                column.title = spec.title
                column.width = layout.widths[spec.id].map { CGFloat($0) } ?? spec.width
                column.minWidth = spec.minWidth
                column.maxWidth = spec.maxWidth
                if let sort = spec.sort {
                    // The key is the column id; the ordering itself is resolved
                    // in `sortDescriptorsDidChange`, against the store.
                    column.sortDescriptorPrototype = NSSortDescriptor(
                        key: sort.rawValue, ascending: sort.defaultAscending)
                }
                column.isHidden = layout.isHidden(spec.id)
                table.addTableColumn(column)
            }
            menuKey = nil
            indicatorKey = nil
            refreshHeaderMenu(layout: layout)
            applySortIndicator()
            table.reloadData()
        }

        /// Hides and shows in place. Cheap, and it keeps column widths —
        /// a rebuild would reset them to the declared defaults every time a
        /// column was put away.
        func applyVisibility(layout: BeadTableLayout) {
            guard let table else { return }
            for column in table.tableColumns {
                let wanted = layout.isHidden(column.identifier.rawValue)
                if column.isHidden != wanted { column.isHidden = wanted }
            }
            refreshHeaderMenu(layout: layout)
        }

        private func sanitizedLayout() -> BeadTableLayout {
            var layout = parent.layout
            layout.sanitize(against: parent.specs)
            return layout
        }

        /// Rebuilds the header menu only when what it shows has changed.
        func refreshHeaderMenu(layout: BeadTableLayout) {
            guard let table else { return }
            let key = HeaderMenuKey(
                ids: layout.arrange(parent.specs).map(\.id), hidden: layout.hidden)
            guard key != menuKey else { return }
            menuKey = key
            table.headerView?.menu = makeHeaderMenu(layout: layout)
            headerMenuBuilds += 1
        }

        /// How many times the header menu was built, for the test that holds
        /// an unrelated update to none.
        private(set) var headerMenuBuilds = 0

        func spec(for column: NSTableColumn) -> BeadColumnSpec? {
            arranged.first { $0.id == column.identifier.rawValue }
        }

        // MARK: Data

        func numberOfRows(in tableView: NSTableView) -> Int { parent.rows.count }

        /// The tooltip for a cell, so the mark is never the only signal.
        ///
        /// The whole row answers, not just the marker cell: the mark is a
        /// single character in a gutter, and asking the user to find it before
        /// they can learn what it means would be the same mistake as the tint
        /// it replaced.
        func tableView(
            _ tableView: NSTableView, toolTipFor cell: NSCell?, rect: NSRectPointer,
            tableColumn: NSTableColumn?, row: Int, mouseLocation: NSPoint
        ) -> String {
            guard row >= 0, row < parent.rows.count else { return "" }
            let column = tableColumn.flatMap { self.spec(for: $0) }
            return Self.tooltip(
                editRefusal: parent.editRefusal(parent.rows[row].id),
                columnEdits: column?.editing != nil,
                uncommittedReason: parent.uncommittedReason(parent.rows[row].id))
        }

        /// Which of the two things a cell has to say takes the tooltip.
        ///
        /// A refusal wins, and only over a column that would otherwise have
        /// accepted an edit: it explains an affordance that just did nothing,
        /// which is the more urgent question, and on a column that never edits
        /// it would be answering a question nobody asked. The uncommitted
        /// reason is what every other cell says.
        static func tooltip(
            editRefusal: String?, columnEdits: Bool, uncommittedReason: String?
        ) -> String {
            if columnEdits, let editRefusal { return editRefusal }
            return uncommittedReason ?? editRefusal ?? ""
        }

        func tableView(
            _ tableView: NSTableView, viewFor tableColumn: NSTableColumn?, row: Int
        ) -> NSView? {
            guard let tableColumn, let spec = spec(for: tableColumn),
                row >= 0, row < parent.rows.count
            else { return nil }
            let beadRow = parent.rows[row]

            if spec.editing == .text {
                let identifier = NSUserInterfaceItemIdentifier("editable.\(spec.id)")
                let cell =
                    tableView.makeView(withIdentifier: identifier, owner: self) as? EditableCell
                    ?? EditableCell(identifier: identifier, delegate: self)
                cell.configure(
                    text: parent.editableText(spec, beadRow), rowID: beadRow.id,
                    accessories: parent.accessories(spec, beadRow),
                    highlightQuery: parent.highlightQuery)
                return cell
            }

            let identifier = NSUserInterfaceItemIdentifier("hosted.\(spec.id)")
            let cell =
                tableView.makeView(withIdentifier: identifier, owner: self) as? HostedCell
                ?? HostedCell(identifier: identifier)
            cell.host(
                parent.content(spec, beadRow),
                alignment: spec.contentAlignment, inset: spec.contentInset,
                trailingInset: spec.contentTrailingInset)
            return cell
        }

        // MARK: Selection

        func tableViewSelectionDidChange(_ notification: Notification) {
            guard !isApplyingSelection, let table else { return }
            let ids = Set(table.selectedRowIndexes.compactMap { index -> Issue.ID? in
                index < parent.rows.count ? parent.rows[index].id : nil
            })
            guard ids != parent.selection else { return }
            parent.selection = ids
        }

        func applySelection() {
            guard let table else { return }
            let wanted = IndexSet(
                parent.rows.enumerated()
                    .filter { parent.selection.contains($0.element.id) }
                    .map(\.offset))
            guard wanted != table.selectedRowIndexes else { return }
            isApplyingSelection = true
            table.selectRowIndexes(wanted, byExtendingSelection: false)
            isApplyingSelection = false
        }

        // MARK: Sorting

        func tableView(
            _ tableView: NSTableView, sortDescriptorsDidChange oldDescriptors: [NSSortDescriptor]
        ) {
            guard !isSyncingSortDescriptors else { return }
            guard let descriptor = tableView.sortDescriptors.first,
                let key = descriptor.key,
                let column = SortColumn(rawValue: key)
            else { return }
            // Refused rather than applied, so a metric with no values cannot
            // become an order with nothing on screen to explain it. The
            // indicator is put back to whatever the store still says.
            guard parent.canSort(column) else {
                // AppKit has already drawn the refused chevron and holds the
                // refused descriptor, so the gate below must not skip this.
                indicatorKey = nil
                applySortIndicator()
                return
            }
            parent.sort = SortMode.ordering(by: column, ascending: descriptor.ascending)
        }

        /// Set while the coordinator writes the table's descriptors, so the
        /// delegate callback that write triggers is not read as a header click.
        private var isSyncingSortDescriptors = false

        /// Puts AppKit's own descriptors in step with the store's sort.
        ///
        /// AppKit decides whether a header click starts a column ascending or
        /// toggles it from the descriptors it holds, so drawing the chevron
        /// alone leaves "title ascending" there after the sort moved elsewhere
        /// and the next click on Title toggles to descending (vbx-cnv).
        private func syncSortDescriptors(with table: NSTableView) {
            let wanted: [NSSortDescriptor]
            if let current = parent.sort.column {
                wanted = [NSSortDescriptor(key: current.rawValue, ascending: parent.sort.ascending)]
            } else {
                wanted = []
            }
            guard table.sortDescriptors != wanted else { return }
            isSyncingSortDescriptors = true
            table.sortDescriptors = wanted
            isSyncingSortDescriptors = false
        }

        /// Draws the chevron from the store, which is the single source of the
        /// current order — the toolbar menu and bv's `s` cycle write it too.
        func applySortIndicator() {
            guard let table else { return }
            let key = IndicatorKey(
                columns: table.tableColumns.map(\.identifier.rawValue),
                sort: parent.sort.column?.rawValue, ascending: parent.sort.ascending)
            syncSortDescriptors(with: table)
            guard key != indicatorKey else { return }
            indicatorKey = key
            for column in table.tableColumns {
                table.setIndicatorImage(nil, in: column)
            }
            guard let current = parent.sort.column,
                let column = table.tableColumns.first(where: {
                    $0.identifier.rawValue == current.rawValue
                })
            else { return }
            table.setIndicatorImage(
                NSImage(
                    named: parent.sort.ascending
                        ? "NSAscendingSortIndicator" : "NSDescendingSortIndicator"),
                in: column)
            table.highlightedTableColumn = column
        }

        // MARK: Header menu

        func makeHeaderMenu(layout: BeadTableLayout? = nil) -> NSMenu {
            let menu = NSMenu()
            menu.autoenablesItems = false
            let layout = layout ?? sanitizedLayout()
            for spec in layout.arrange(parent.specs) where !spec.isProtected {
                let item = NSMenuItem(
                    title: spec.title.isEmpty ? spec.id : spec.title,
                    action: #selector(toggleColumn(_:)), keyEquivalent: "")
                item.target = self
                item.representedObject = spec.id
                item.state = layout.isHidden(spec.id) ? .off : .on
                menu.addItem(item)
            }
            return menu
        }

        @objc private func toggleColumn(_ sender: NSMenuItem) {
            guard let id = sender.representedObject as? String else { return }
            var layout = parent.layout
            if layout.hidden.contains(id) {
                layout.hidden.remove(id)
            } else {
                layout.hidden.insert(id)
            }
            layout.sanitize(against: parent.specs)
            parent.layout = layout
        }

        // MARK: Column geometry

        func tableViewColumnDidResize(_ notification: Notification) {
            guard let column = notification.userInfo?["NSTableColumn"] as? NSTableColumn
            else { return }
            pendingWidths[column.identifier.rawValue] = Double(column.width)
            // A resize with the button up is not a drag (a programmatic one,
            // or a double-click auto-size): commit it now. During a drag the
            // width is held, because every write re-renders the whole list.
            if isDragging() {
                scheduleWidthCommit()
            } else {
                commitPendingWidths()
            }
        }

        private func scheduleWidthCommit() {
            guard widthTimer == nil else { return }
            let timer = Timer(timeInterval: 0.05, repeats: true) { [weak self] _ in
                MainActor.assumeIsolated {
                    guard let self, !self.isDragging() else { return }
                    self.commitPendingWidths()
                }
            }
            // Common modes: the drag runs the loop in event-tracking mode.
            RunLoop.main.add(timer, forMode: .common)
            widthTimer = timer
        }

        /// Writes the widths gathered so far in one change to the layout.
        func commitPendingWidths() {
            widthTimer?.invalidate()
            widthTimer = nil
            guard !pendingWidths.isEmpty else { return }
            var layout = parent.layout
            let before = layout
            for (id, width) in pendingWidths { layout.widths[id] = width }
            pendingWidths = [:]
            if layout != before { parent.layout = layout }
        }

        func tableViewColumnDidMove(_ notification: Notification) {
            guard let table else { return }
            commitPendingWidths()
            var layout = parent.layout
            // Hidden columns are in the table too, so this is the whole order.
            layout.order = table.tableColumns.map(\.identifier.rawValue)
            parent.layout = layout
        }

        // MARK: Row menu

        func makeRowMenu() -> NSMenu {
            let menu = NSMenu()
            menu.delegate = self
            return menu
        }

        /// The ids a row action should act on.
        ///
        /// AppKit's rule, which the system applies everywhere: the selection
        /// when the clicked row is part of it, and just the clicked row
        /// otherwise. Reconstructing this by hand is how a context menu comes
        /// to act on something other than what is highlighted.
        func targetIDs() -> Set<Issue.ID> {
            guard let table else { return [] }
            let clicked = table.clickedRow
            guard clicked >= 0, clicked < parent.rows.count else { return parent.selection }
            let id = parent.rows[clicked].id
            return parent.selection.contains(id) ? parent.selection : [id]
        }

        func menuNeedsUpdate(_ menu: NSMenu) {
            menu.removeAllItems()
            guard let table, table.clickedRow >= 0 else { return }
            guard let built = parent.rowMenu(targetIDs()) else { return }
            for item in built.items {
                built.removeItem(item)
                menu.addItem(item)
            }
        }

        // MARK: Editing

        @objc func handleDoubleClick(_ sender: Any?) {
            guard let table else { return }
            let row = table.clickedRow
            let columnIndex = table.clickedColumn
            guard row >= 0, columnIndex >= 0, columnIndex < table.tableColumns.count,
                row < parent.rows.count
            else { return }
            let column = table.tableColumns[columnIndex]
            guard let spec = spec(for: column), let editing = spec.editing else { return }

            // Not offered rather than refused later. The cell's tooltip carries
            // the reason, so the double-click doing nothing is explainable
            // without a dialog interrupting a double-click.
            if parent.editRefusal(parent.rows[row].id) != nil {
                NSSound.beep()
                return
            }

            switch editing {
            case .text:
                // The field editor, which is what makes this feel like every
                // other editable table on the system.
                // Editable only around the edit: `controlTextDidEndEditing`
                // closes it again.
                (table.view(atColumn: columnIndex, row: row, makeIfNecessary: true)
                    as? EditableCell)?.setEditable(true)
                table.editColumn(columnIndex, row: row, with: nil, select: true)
            case .priority, .labels:
                guard let menu = parent.valueMenu(spec, targetIDs()) else { return }
                let rect = table.frameOfCell(atColumn: columnIndex, row: row)
                menu.popUp(
                    positioning: nil,
                    at: NSPoint(x: rect.minX, y: rect.maxY),
                    in: table)
            }
        }

        /// Commits a field editor.
        func controlTextDidEndEditing(_ notification: Notification) {
            guard let field = notification.object as? NSTextField,
                let cell = field.superview as? EditableCell,
                let id = cell.rowID
            else { return }
            cell.setEditable(false)
            guard let spec = arranged.first(where: { $0.editing == .text }) else { return }
            Task { @MainActor in await commitEdit(spec, id: id, field: field) }
        }

        /// Hands the typed text on and, when it is not accepted, puts the row's
        /// own text back — a refusal reloads nothing, so the field would
        /// otherwise keep the typed string while the bead keeps the real one.
        func commitEdit(_ spec: BeadColumnSpec, id: Issue.ID, field: NSTextField) async {
            let accepted = await parent.commitText(spec, id, field.stringValue)
            guard !accepted, let row = parent.rows.first(where: { $0.id == id }) else { return }
            field.stringValue = parent.editableText(spec, row)
        }
    }
}

// MARK: - Cells

/// The SwiftUI views an ``EditableCell`` draws beside its text.
struct CellAccessories {
    var leading: AnyView?
    var trailing: AnyView?
    /// Everything the views depend on that is not in the bead record.
    ///
    /// Part of the row fingerprint, so a badge that appears or changes — a new
    /// comparison revision, a repository, the actionable set — reloads the row.
    var key: String

    static let none = CellAccessories(leading: nil, trailing: nil, key: "")
}

/// A cell whose appearance is a SwiftUI view.
///
/// Reused by `makeView(withIdentifier:)` like any AppKit cell; only the hosted
/// root view is replaced, so scrolling does not build a hosting controller per
/// row per pass.
final class HostedCell: NSTableCellView {
    private let hosting: NSHostingView<AnyView> = NSHostingView(rootView: AnyView(EmptyView()))

    /// The edge constraints, kept so the inset can follow the column's
    /// declaration. A cell is reused across the rows of one column, so these
    /// are rebuilt when a spec asks for a different inset and not per row.
    private var edges: [NSLayoutConstraint] = []

    private struct Insets: Equatable {
        var leading: CGFloat
        var trailing: CGFloat
    }
    private var currentInsets = Insets(leading: .nan, trailing: .nan)

    init(identifier: NSUserInterfaceItemIdentifier) {
        super.init(frame: .zero)
        self.identifier = identifier
        hosting.translatesAutoresizingMaskIntoConstraints = false
        addSubview(hosting)
        hosting.centerYAnchor.constraint(equalTo: centerYAnchor).isActive = true
        setInsets(leading: 4, trailing: 4)
    }

    private func setInsets(leading: CGFloat, trailing: CGFloat) {
        NSLayoutConstraint.deactivate(edges)
        edges = [
            hosting.leadingAnchor.constraint(equalTo: leadingAnchor, constant: leading),
            hosting.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -trailing),
        ]
        NSLayoutConstraint.activate(edges)
        currentInsets = Insets(leading: leading, trailing: trailing)
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) { fatalError("not used") }

    func host(
        _ view: AnyView,
        alignment: BeadColumnSpec.CellAlignment = .leading,
        inset: CGFloat = 4,
        trailingInset: CGFloat? = nil
    ) {
        // Aligned explicitly, always.
        //
        // The hosting view is pinned to both edges, so content is handed the
        // full column width — and a view given more width than it needs centres
        // itself in it. That put every hosted column's content in the middle of
        // its cell: ID, P, the glyph, Status, the counts, PageRank. Only Title
        // escaped, being the one column drawn natively. SwiftUI's `Table`
        // left-aligned cell content by default, so this restores what the list
        // looked like before it moved to `NSTableView`.
        //
        // Applied here rather than in each column's content, so a new column
        // cannot forget it — and so a column that wants the *other* edge says
        // so on its spec rather than wrapping its own content, which would put
        // the decision back in the place this exists to take it out of.
        let edge: Alignment = alignment == .leading ? .leading : .trailing
        hosting.rootView = AnyView(view.frame(maxWidth: .infinity, alignment: edge))
        let wanted = Insets(leading: inset, trailing: trailingInset ?? inset)
        if wanted != currentInsets { setInsets(leading: wanted.leading, trailing: wanted.trailing) }
    }
}

/// A cell backed by a real `NSTextField`, so the field editor can edit it.
///
/// Not editable until a double-click asks for it: a table of always-editable
/// fields reads as a form, and a stray click would start an edit nobody
/// intended.
final class EditableCell: NSTableCellView {
    private(set) var rowID: Issue.ID?
    private let field = NSTextField(labelWithString: "")
    private let leadingHost = NSHostingView(rootView: AnyView(EmptyView()))
    private let trailingHost = NSHostingView(rootView: AnyView(EmptyView()))

    init(identifier: NSUserInterfaceItemIdentifier, delegate: NSTextFieldDelegate) {
        super.init(frame: .zero)
        self.identifier = identifier
        field.translatesAutoresizingMaskIntoConstraints = false
        field.isEditable = false
        field.isBordered = false
        field.drawsBackground = false
        field.lineBreakMode = .byTruncatingTail
        field.font = .systemFont(ofSize: NSFont.systemFontSize)
        field.delegate = delegate
        field.setContentHuggingPriority(.defaultLow, for: .horizontal)
        field.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        for host in [leadingHost, trailingHost] {
            host.setContentHuggingPriority(.required, for: .horizontal)
            host.setContentCompressionResistancePriority(.required, for: .horizontal)
            host.isHidden = true
        }
        // A hidden arranged subview takes no room, so a bead with no badge
        // draws exactly what it did before the accessories existed.
        let stack = NSStackView(views: [leadingHost, field, trailingHost])
        stack.orientation = .horizontal
        stack.alignment = .centerY
        // `.fill`, so the field (the lowest hugging priority) takes the slack
        // and the trailing accessory sits at the cell's trailing end. Under
        // the default gravity areas the slack goes after the last view, and a
        // non-editable field — which, unlike an editable one, has an
        // intrinsic width — hugs its text, parking the badge right after the
        // title (vbx-bfk).
        stack.distribution = .fill
        stack.spacing = 6
        stack.translatesAutoresizingMaskIntoConstraints = false
        addSubview(stack)
        textField = field
        NSLayoutConstraint.activate([
            stack.leadingAnchor.constraint(equalTo: leadingAnchor, constant: 4),
            stack.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -4),
            stack.centerYAnchor.constraint(equalTo: centerYAnchor),
        ])
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) { fatalError("not used") }

    /// Opening the editor drops the search highlight: the field editor would
    /// otherwise carry the marked background into the text being typed.
    func setEditable(_ editable: Bool) {
        if editable { field.stringValue = field.stringValue }
        field.isEditable = editable
    }

    /// `highlightQuery` marks the search's matches in the text; empty draws it
    /// plain.
    func configure(
        text: String, rowID: Issue.ID, accessories: CellAccessories = .none,
        highlightQuery: String = ""
    ) {
        self.rowID = rowID
        if IssueQuery.matchRanges(in: text, query: highlightQuery).isEmpty {
            field.stringValue = text
        } else {
            field.attributedStringValue = SearchHighlight.nsAttributed(
                text, query: highlightQuery, font: field.font)
        }
        for (host, view) in [(leadingHost, accessories.leading), (trailingHost, accessories.trailing)] {
            host.rootView = view ?? AnyView(EmptyView())
            host.isHidden = view == nil
        }
        // Left non-editable between edits: the double-click handler opens it
        // for `editColumn` (after its refusal gate) and the commit closes it.
        field.isEditable = false
        field.isSelectable = true
        field.focusRingType = .none
    }
}
