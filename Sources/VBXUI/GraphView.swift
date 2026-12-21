import VBXAppCore
import VBXCore
import SwiftUI

/// Pure drawing surface for a laid-out dependency graph.
///
/// Split out of `GraphView` so it takes everything it needs as plain values.
/// That makes it synchronously renderable, which is what lets a snapshot test
/// capture the real drawing instead of the "laying out…" placeholder.
struct GraphCanvas: View {
    let layout: GraphLayout
    let issuesByID: [String: Issue]
    let actionable: Set<String>
    let pageRank: [String: Double]?
    var selection: String?
    var hovered: String?
    var camera = GraphCamera()
    /// The toolbar search, whose matches are marked behind each node's label.
    var searchText = ""
    /// The engine's priority hints by bead, drawn as a badge on each node it
    /// asks to change. Empty when the overlay is off.
    var priorityHints: [String: PriorityHint] = [:]
    /// What-if mode: the beads being simulated as completed, and the beads the
    /// engine says that would unblock. Both empty when the mode is off.
    var whatIfCompleted: Set<String> = []
    var whatIfUnblocked: Set<String> = []

    /// The largest PageRank, taken once when the canvas is built. `radius(for:)`
    /// runs for every node in `draw` and again in `node(at:)`; scanning the
    /// whole dictionary inside it made each frame and each mouse move
    /// quadratic in the node count.
    let maxPageRank: Double

    init(
        layout: GraphLayout,
        issuesByID: [String: Issue],
        actionable: Set<String>,
        pageRank: [String: Double]?,
        selection: String? = nil,
        hovered: String? = nil,
        camera: GraphCamera = GraphCamera(),
        searchText: String = "",
        priorityHints: [String: PriorityHint] = [:],
        whatIfCompleted: Set<String> = [],
        whatIfUnblocked: Set<String> = []
    ) {
        self.whatIfCompleted = whatIfCompleted
        self.whatIfUnblocked = whatIfUnblocked
        self.layout = layout
        self.issuesByID = issuesByID
        self.actionable = actionable
        self.pageRank = pageRank
        self.selection = selection
        self.hovered = hovered
        self.camera = camera
        self.searchText = searchText
        self.priorityHints = priorityHints
        self.maxPageRank = pageRank?.values.max() ?? 0
    }

    /// Node radius encodes PageRank when available, uniform otherwise — an
    /// un-computed metric must not masquerade as "all equally important".
    func radius(for id: String) -> CGFloat {
        guard let pageRank, let value = pageRank[id], maxPageRank > 0
        else { return 16 }
        return 13 + 16 * CGFloat(value / maxPageRank)
    }

    var body: some View {
        Canvas { context, _ in
            context.translateBy(x: camera.pan.width, y: camera.pan.height)
            context.scaleBy(x: camera.zoom, y: camera.zoom)
            draw(in: &context)
        }
    }

    func draw(in context: inout GraphicsContext) {
        let highlighted = hovered ?? selection

        // Edges first so nodes sit on top.
        for edge in layout.edges {
            var path = Path()
            path.move(to: edge.start)
            let mid = (edge.start.y + edge.end.y) / 2
            path.addCurve(
                to: edge.end,
                control1: CGPoint(x: edge.start.x, y: mid),
                control2: CGPoint(x: edge.end.x, y: mid))

            let touches = highlighted == edge.from || highlighted == edge.to
            let color: Color = edge.isBackEdge ? .red : (touches ? .accentColor : .secondary)
            context.stroke(
                path,
                with: .color(color.opacity(touches ? 0.95 : (edge.isBackEdge ? 0.8 : 0.32))),
                style: StrokeStyle(
                    lineWidth: touches ? 2.4 : 1.3,
                    dash: edge.isBackEdge ? [5, 3] : []
                )
            )
        }

        for node in layout.nodes {
            let r = radius(for: node.id)
            let rect = CGRect(
                x: node.position.x - r, y: node.position.y - r, width: r * 2, height: r * 2)
            let issue = issuesByID[node.id]
            let isSelected = node.id == selection
            let isHovered = node.id == hovered

            context.fill(Circle().path(in: rect), with: .color(fill(for: issue)))

            if node.inCycle {
                // Cycle membership gets its own unmistakable ring.
                context.stroke(
                    Circle().path(in: rect.insetBy(dx: -3, dy: -3)),
                    with: .color(.red), style: StrokeStyle(lineWidth: 2, dash: [4, 2]))
            }
            if isSelected || isHovered {
                context.stroke(
                    Circle().path(in: rect.insetBy(dx: -4, dy: -4)),
                    with: .color(.accentColor), lineWidth: isSelected ? 3 : 2)
            }
            if actionable.contains(node.id) {
                context.stroke(Circle().path(in: rect), with: .color(.yellow), lineWidth: 2)
            }
            if whatIfCompleted.contains(node.id) {
                // Simulated as done: a dashed green ring, the node struck out.
                context.stroke(
                    Circle().path(in: rect.insetBy(dx: -5, dy: -5)),
                    with: .color(Self.whatIfColor), style: StrokeStyle(lineWidth: 2.5, dash: [3, 3]))
            }
            if whatIfUnblocked.contains(node.id) {
                // Becomes ready: a solid green halo.
                context.stroke(
                    Circle().path(in: rect.insetBy(dx: -6, dy: -6)),
                    with: .color(Self.whatIfColor), lineWidth: 4)
            }

            if let hint = priorityHints[node.id] { drawPriorityHint(hint, at: node.position, radius: r, in: &context) }

            let labelCenter = CGPoint(x: node.position.x, y: node.position.y + r + 9)
            drawSearchHighlight(for: node.id, centredAt: labelCenter, in: &context)
            let label = Text(node.id).font(Self.labelFont)
            context.draw(context.resolve(label.foregroundStyle(.primary)), at: labelCenter)
        }
    }

    /// The what-if overlay's colour, kept apart from the priority hints' green.
    static let whatIfColor = Color.mint

    private static let labelFont = Font.system(size: 9, weight: .medium)

    /// The colour of a hint: green asks for a higher priority, orange a lower.
    static func color(for direction: PriorityHint.Direction) -> Color {
        direction == .increase ? .green : .orange
    }

    /// A triangle on the node's upper right pointing the way the engine would
    /// move the priority, and the engine's own `P2→P1` beside it.
    private func drawPriorityHint(
        _ hint: PriorityHint, at position: CGPoint, radius r: CGFloat,
        in context: inout GraphicsContext
    ) {
        let color = Self.color(for: hint.direction)
        let tip = CGPoint(x: position.x + r * 0.75, y: position.y - r * 0.75)
        let up = hint.direction == .increase
        var triangle = Path()
        triangle.move(to: CGPoint(x: tip.x, y: tip.y + (up ? -6 : 6)))
        triangle.addLine(to: CGPoint(x: tip.x - 5, y: tip.y + (up ? 4 : -4)))
        triangle.addLine(to: CGPoint(x: tip.x + 5, y: tip.y + (up ? 4 : -4)))
        triangle.closeSubpath()
        context.fill(triangle, with: .color(color))
        context.stroke(triangle, with: .color(.white.opacity(0.9)), lineWidth: 1)
        let text = Text("P\(hint.currentPriority)→P\(hint.suggestedPriority)")
            .font(.system(size: 8, weight: .semibold))
        context.draw(
            context.resolve(text.foregroundStyle(color)),
            at: CGPoint(x: tip.x + 22, y: tip.y), anchor: .center)
    }

    /// Marks the search's matches behind a node's label.
    ///
    /// A `Canvas` draws a resolved `Text` without its background attributes,
    /// so the marks are rectangles measured from the label's own prefixes:
    /// the width of the text up to each match's start and end.
    private func drawSearchHighlight(
        for id: String, centredAt center: CGPoint, in context: inout GraphicsContext
    ) {
        let ranges = IssueQuery.matchRanges(in: id, query: searchText)
        guard !ranges.isEmpty else { return }
        func width(_ s: Substring) -> CGFloat {
            context.resolve(Text(String(s)).font(Self.labelFont))
                .measure(in: CGSize(width: CGFloat.greatestFiniteMagnitude, height: 100)).width
        }
        let full = context.resolve(Text(id).font(Self.labelFont))
            .measure(in: CGSize(width: CGFloat.greatestFiniteMagnitude, height: 100))
        let left = center.x - full.width / 2
        for range in ranges {
            let start = width(id[..<range.lowerBound])
            let end = width(id[..<range.upperBound])
            let rect = CGRect(
                x: left + start - 1, y: center.y - full.height / 2,
                width: end - start + 2, height: full.height)
            context.fill(
                RoundedRectangle(cornerRadius: 2).path(in: rect),
                with: .color(SearchHighlight.color))
        }
    }

    private func fill(for issue: Issue?) -> Color {
        guard let issue else { return .gray }
        return issue.status.graphFill
    }

    /// Nearest node within its own radius, in canvas coordinates.
    ///
    /// Through the camera rather than repeating its arithmetic: when the two
    /// disagree, clicks land on the node that *was* under the cursor before the
    /// last zoom, which reads as the graph ignoring the click.
    func node(at point: CGPoint) -> LayoutNode? {
        let p = camera.canvasPoint(for: point)
        return layout.nodes
            .map { ($0, hypot($0.position.x - p.x, $0.position.y - p.y)) }
            .filter { $0.1 <= radius(for: $0.0.id) + 4 }
            .min { $0.1 < $1.1 }?.0
    }
}

/// Interactive dependency graph: owns layout, camera and hit-testing, and
/// delegates all drawing to `GraphCanvas`.
struct GraphView: View {
    @EnvironmentObject var store: ProjectStore
    @State private var layout: GraphLayout = .empty
    @State private var camera = GraphCamera()
    @State private var hovered: String?
    @State private var isLaidOut = false
    /// Set until a non-empty layout has been centred in a measured pane, so the
    /// camera is centred whichever of the two (layout, pane) arrives last.
    @State private var needsCentring = true

    // Both continuous gestures are applied as increments — the change since the
    // last event — rather than recomputed from a camera captured at the start.
    // A pinch and a drag can run at once on a trackpad, and two gestures each
    // recomputing from their own baseline would discard each other's work; the
    // graph then jumps between two cameras while both hands are moving.
    @State private var lastDragTranslation: CGSize = .zero
    @State private var lastMagnification: CGFloat = 1

    /// The pane's size, for the zoom buttons — which are drawn over the graph
    /// rather than inside the reader that measures it.
    @State private var paneSize: CGSize = .zero

    /// What the layout was last computed from. Held rather than derived in
    /// `body`: `body` runs on every pan, pinch and hover change, and hashing
    /// every visible id and edge each time is work for nothing when none of
    /// them moved. Refreshed when the store publishes, which a pan never does.
    @State private var layoutKey: Int?
    /// The priority-hints overlay, off until asked for: the hints are a read
    /// of their own, and most visits to the graph do not want them.
    @State private var showPriorityHints = false
    /// What-if mode: simulate completing the selected beads and mark what
    /// becomes ready. Off until asked for.
    @State private var whatIfOn = false
    @State private var whatIfResult: WhatIfBatch?
    /// The dependency edit the context menu opened. It goes through the same
    /// ``DependencyEditSheet`` as the Inspector, so the engine's `check_dep`
    /// verdict comes before anything is written.
    @State private var dependencyEdit: GraphDependencyEdit?

    private var canvas: GraphCanvas {
        GraphCanvas(
            layout: layout,
            issuesByID: store.issuesByID,
            actionable: store.actionable,
            pageRank: store.metrics.pageRank,
            selection: store.focusedID,
            hovered: hovered,
            camera: camera,
            searchText: store.query.searchText,
            priorityHints: showPriorityHints ? (store.priorityHints?.changes ?? [:]) : [:],
            whatIfCompleted: whatIfOn ? Set(store.orderedSelection()) : [],
            whatIfUnblocked: whatIfOn ? Set(whatIfResult?.delta.unblockedIssueIDs ?? []) : []
        )
    }

    var body: some View {
        ZStack(alignment: .topLeading) {
            GeometryReader { geo in
                canvas
                    .contentShape(Rectangle())
                    // Two-finger scrolling. An overlay, so its rectangle is the
                    // canvas's; it never takes a click, so every gesture below
                    // is untouched.
                    .overlay {
                        GraphScrollCatcher { translation in
                            camera = camera.panned(by: translation)
                        }
                    }
                    .gesture(
                        DragGesture()
                            .onChanged { value in
                                camera = camera.panned(
                                    by: CGSize(
                                        width: value.translation.width - lastDragTranslation.width,
                                        height: value.translation.height
                                            - lastDragTranslation.height))
                                lastDragTranslation = value.translation
                            }
                            .onEnded { _ in lastDragTranslation = .zero }
                    )
                    // Simultaneous with the drag: a pinch that also slides is
                    // one motion to the hand, and making them exclusive means
                    // whichever the framework recognises first wins and the
                    // other half of the motion is dropped.
                    .simultaneousGesture(
                        MagnifyGesture()
                            .onChanged { value in
                                guard lastMagnification > 0 else { return }
                                camera = camera.magnified(
                                    by: value.magnification / lastMagnification,
                                    around: anchor(of: value, in: geo.size))
                                lastMagnification = value.magnification
                            }
                            .onEnded { _ in lastMagnification = 1 }
                    )
                    .onTapGesture { location in
                        if let hit = canvas.node(at: location) { store.select(id: hit.id) }
                    }
                    .contextMenu { dependencyMenu }
                    .onContinuousHover { phase in
                        switch phase {
                        case .active(let point): hovered = canvas.node(at: point)?.id
                        case .ended: hovered = nil
                        }
                    }
                    .onAppear {
                        paneSize = geo.size
                        centreIfNeeded()
                    }
                    // The buttons sit outside this reader and zoom about the
                    // middle of the pane, so the size has to be carried out to
                    // them.
                    .onChange(of: geo.size) { _, size in
                        paneSize = size
                        centreIfNeeded()
                    }
            }

            controls
        }
        .background(.background.secondary)
        .sheet(item: $dependencyEdit) { edit in
            DependencyEditSheet(issue: edit.issue, mode: edit.mode)
        }
        .task(id: layoutKey) { await rebuild() }
        .onAppear { refreshLayoutKey() }
        .onReceive(store.objectWillChange) { _ in
            // `objectWillChange` fires before the change lands, so read on the
            // next turn of the run loop.
            DispatchQueue.main.async { refreshLayoutKey() }
        }
        .overlay {
            if !isLaidOut {
                ProgressView("Laying out graph…")
            } else if layout.nodes.isEmpty {
                EmptyStateView(
                    symbol: "point.3.connected.trianglepath.dotted",
                    title: "Nothing to plot",
                    message: "No beads match the current filter."
                )
            }
        }
    }

    /// The bead under the pointer, or the selected one: a context menu has no
    /// click position to hit-test, and hover is where the pointer last was.
    private var menuSubject: Issue? {
        (hovered ?? store.focusedID).flatMap { store.issuesByID[$0] }
    }

    @ViewBuilder
    private var dependencyMenu: some View {
        if let issue = menuSubject {
            Button("Add Dependency to \(issue.id)…") {
                dependencyEdit = GraphDependencyEdit(issue: issue, mode: .add)
            }
            let removable = GraphDependencyMenu.removable(
                for: issue.id, edges: store.edges, cycles: layout.cycles)
            if !removable.isEmpty {
                Menu("Remove Dependency") {
                    ForEach(removable) { entry in
                        Button(entry.title) {
                            dependencyEdit = GraphDependencyEdit(
                                issue: issue, mode: .remove(target: entry.target))
                        }
                    }
                }
            }
        } else {
            Text("Select a bead to edit its dependencies")
        }
    }

    /// Recompute only when the visible set or edges actually change — keyed on
    /// the ids and edges themselves, so two filters of equal size do not look
    /// alike.
    private func refreshLayoutKey() {
        let key = GraphLayoutKey.make(ids: store.visibleIssues.map(\.id), edges: store.edges)
        if key != layoutKey { layoutKey = key }
    }

    private func rebuild() async {
        let ids = store.visibleIssues.map(\.id)
        let edges = store.edges
        isLaidOut = false
        // Layout is pure and can be expensive, so keep it off the main actor.
        let result = await Task.detached(priority: .userInitiated) {
            GraphLayoutEngine.layout(nodes: ids, edges: edges)
        }.value
        // A superseded `.task(id:)` is cancelled, but the detached work still
        // finishes; its result must not overwrite the newer layout.
        guard !Task.isCancelled else { return }
        layout = result
        isLaidOut = true
        centreIfNeeded()
    }

    /// Centres the camera once, when a non-empty layout and a measured pane
    /// are both there.
    private func centreIfNeeded() {
        guard needsCentring, layout.size.width > 0, paneSize.width > 0 else { return }
        camera = camera.centred(content: layout.size, in: paneSize)
        needsCentring = false
    }

    /// Where a pinch is happening, in the canvas's own coordinates.
    ///
    /// `MagnifyGesture` reports its anchor as a `UnitPoint` — a fraction of the
    /// view — so it has to be multiplied back out by the size the gesture was
    /// measured in.
    private func anchor(of value: MagnifyGesture.Value, in size: CGSize) -> CGPoint {
        CGPoint(x: value.startAnchor.x * size.width, y: value.startAnchor.y * size.height)
    }

    /// The middle of the pane, which is what the buttons zoom about.
    ///
    /// Anchoring them matters for the same reason it matters for a pinch: a
    /// step that leaves the pan alone slides the graph across the pane and off
    /// it, so zooming in twice from the buttons used to need a drag afterwards
    /// to find the nodes again. Before the pane has been measured there is
    /// nothing to anchor to, and the origin is the old behaviour.
    private var paneCentre: CGPoint {
        CGPoint(x: paneSize.width / 2, y: paneSize.height / 2)
    }

    private var controls: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 6) {
                Button { camera = camera.zoomed(to: camera.zoom - 0.15, around: paneCentre) } label: {
                    Image(systemName: "minus.magnifyingglass")
                }
                .help("Zoom out — or pinch on a trackpad")
                Button { camera = camera.zoomed(to: camera.zoom + 0.15, around: paneCentre) } label: {
                    Image(systemName: "plus.magnifyingglass")
                }
                .help("Zoom in — or pinch on a trackpad")
                Button { camera = GraphCamera().centred(content: layout.size, in: paneSize) } label: {
                    Image(systemName: "arrow.counterclockwise")
                }
                .help("Reset view")
                Text("\(Int(camera.zoom * 100))%")
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(.secondary)
            }
            .buttonStyle(.bordered)
            .controlSize(.small)

            if !layout.cycles.isEmpty {
                Label(
                    "\(layout.cycles.count) dependency cycle\(layout.cycles.count == 1 ? "" : "s")",
                    systemImage: "exclamationmark.triangle.fill"
                )
                .font(.caption)
                .foregroundStyle(.red)
                .padding(6)
                .background(.red.opacity(0.1), in: RoundedRectangle(cornerRadius: 6))
                .help(layout.cycles.map { $0.joined(separator: " → ") }.joined(separator: "\n"))
            }

            PriorityHintsControl(isOn: $showPriorityHints)

            WhatIfGraphControl(isOn: $whatIfOn, result: $whatIfResult)

            GraphLegend(hasPageRank: store.metrics.pageRank != nil)
        }
        .padding(10)
    }
}

/// The graph's priority-hints switch, and the state of the read behind it.
///
/// The hints are the engine's; this reads them once the switch is on. A failed
/// read is unavailable, never "no hints" (see ``UnavailableReportLabel``).
struct PriorityHintsControl: View {
    @EnvironmentObject var store: ProjectStore
    @Binding var isOn: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Toggle("Priority hints", isOn: $isOn)
                .toggleStyle(.checkbox)
                .font(.caption)
                .help("Mark the beads the engine suggests re-prioritising")
            if isOn {
                if let reason = store.unavailableReason(.priorityHints) {
                    UnavailableReportLabel(report: .priorityHints, reason: reason) {
                        await store.loadPriorityHints()
                    }
                } else if let hints = store.priorityHints {
                    let changes = hints.changes.count
                    Text(changes == 0 ? "No priority changes suggested"
                        : "\(changes) suggested change\(changes == 1 ? "" : "s")")
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                } else {
                    ProgressView().controlSize(.small)
                }
            }
        }
        .padding(7)
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 6))
        .task(id: isOn) {
            if isOn, store.priorityHints == nil { await store.loadPriorityHints() }
        }
    }
}

/// The graph's what-if switch (bv's graph what-if mode): with it on, the
/// selected beads are simulated as completed and the engine's answer marks what
/// becomes ready. Every figure is the engine's; a failed read is unavailable,
/// never "unblocks nothing".
struct WhatIfGraphControl: View {
    @EnvironmentObject var store: ProjectStore
    @Binding var isOn: Bool
    @Binding var result: WhatIfBatch?
    @State private var loading = false

    private struct Key: Hashable {
        let on: Bool
        let ids: [Issue.ID]
        let reload: Int
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Toggle("What if completed", isOn: $isOn)
                .toggleStyle(.checkbox)
                .font(.caption)
                .help("Simulate completing the selected beads and mark what becomes ready")
            if isOn { status }
        }
        .padding(7)
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 6))
        .task(id: Key(on: isOn, ids: store.orderedSelection(), reload: store.reloadStamp)) {
            await run()
        }
    }

    @ViewBuilder
    private var status: some View {
        let ids = store.orderedSelection()
        if ids.isEmpty {
            Text("Select a bead to simulate completing it")
                .font(.caption2).foregroundStyle(.secondary)
        } else if let reason = store.unavailableReason(.whatIf) {
            UnavailableReportLabel(report: .whatIf, reason: reason) { await run() }
        } else if let result {
            Text(Self.summary(result))
                .font(.caption2).foregroundStyle(.secondary)
        } else if loading {
            ProgressView().controlSize(.small)
        }
    }

    static func summary(_ result: WhatIfBatch) -> String {
        let direct = result.delta.directUnblocks
        let cascade = result.delta.transitiveUnblocks
        return "Unblocks \(direct) bead\(direct == 1 ? "" : "s"), \(cascade) in the cascade"
    }

    private func run() async {
        let ids = store.orderedSelection()
        guard isOn, !ids.isEmpty else {
            result = nil
            return
        }
        loading = true
        result = await store.simulateCompleting(ids)
        loading = false
    }
}

struct GraphLegend: View {
    let hasPageRank: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            Text("Legend").font(.caption2.weight(.semibold)).foregroundStyle(.secondary)
            ForEach(IssueStatus.graphLegend, id: \.self) { status in
                legendRow(status.graphFill, status.displayName)
            }
            HStack(spacing: 5) {
                Circle().strokeBorder(.yellow, lineWidth: 2).frame(width: 9, height: 9)
                Text("Actionable").font(.caption2)
            }
            Text(hasPageRank ? "Size = PageRank" : "Size = uniform (metrics pending)")
                .font(.caption2)
                .foregroundStyle(.tertiary)
        }
        .padding(7)
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 6))
    }

    private func legendRow(_ color: Color, _ label: String) -> some View {
        HStack(spacing: 5) {
            Circle().fill(color).frame(width: 9, height: 9)
            Text(label).font(.caption2)
        }
    }
}

/// The identity of what a graph layout was computed from: the visible ids and
/// the edges, in order. A count would call "label A, 5 beads" and "label B,
/// 5 beads" the same graph.
enum GraphLayoutKey {
    static func make(ids: [String], edges: [GraphEdge]) -> Int {
        var hasher = Hasher()
        hasher.combine(ids)
        hasher.combine(edges)
        return hasher.finalize()
    }
}

/// A dependency edit opened from the graph's context menu.
struct GraphDependencyEdit: Identifiable {
    let id = UUID()
    let issue: Issue
    let mode: DependencyEditSheet.Mode
}

/// What the graph's context menu offers for removing a bead's dependencies.
/// Which edges sit on a cycle comes from the layout's own strongly connected
/// components (presentation, not a metric); the verdict on removing one is
/// the engine's, in the sheet.
enum GraphDependencyMenu {
    struct Entry: Identifiable, Equatable {
        let target: String
        let inCycle: Bool
        var id: String { target }
        var title: String { inCycle ? "\(target) (cycle cut)" : target }
    }

    /// The blocking edges leaving `id`, those inside a cycle first.
    static func removable(for id: String, edges: [GraphEdge], cycles: [[String]]) -> [Entry] {
        let component = cycles.first { $0.contains(id) }.map(Set.init) ?? []
        return edges
            .filter { $0.from == id && $0.type.isBlocking }
            .map { Entry(target: $0.to, inCycle: component.contains($0.to)) }
            .sorted { ($0.inCycle ? 0 : 1, $0.target) < ($1.inCycle ? 0 : 1, $1.target) }
    }
}
