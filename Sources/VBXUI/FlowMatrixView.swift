import VBXAppCore
import VBXCore
import SwiftUI

/// Cross-label dependency heat map.
///
/// Each cell is "how much does the row label block the column label". Clicking
/// one filters the list to the beads behind it; the drilldown below names the
/// individual dependencies rather than leaving the number unexplained.
///
/// **The matrix is N² cells, so it is drawn, not composed** (vbx-m39s.1). It
/// was once a `Grid` of one `Button` per cell, each asking
/// ``LabelFlow/peakCount`` — itself a walk of the whole matrix — for its
/// colour: O(N⁴) on the main actor, every cell laid out before the first
/// frame. On 240 labels that held the window for minutes. Now the rows sit in
/// a `LazyVStack`, so only the visible ones exist, each row is one `Canvas`,
/// and the scale's peak is computed once per body. A click and the hover
/// readout map a point to a cell through ``FlowMatrixGeometry``.
struct FlowMatrixView: View {
    @EnvironmentObject var store: ProjectStore
    @State private var selectedCell: Cell?
    @StateObject private var hover = FlowHover()

    struct Cell: Equatable {
        let from: String
        let to: String
    }

    /// The matrix to draw: the store's, unless a test hands one in.
    var override: LabelFlow?

    private var flow: LabelFlow { override ?? store.labelFlow }

    var body: some View {
        matrixOrEmpty.reportAvailability(.labelFlow)
    }

    @ViewBuilder
    private var matrixOrEmpty: some View {
        if flow.labels.isEmpty {
            if store.isLoading && override == nil {
                // The report arrives with the workspace; until it has, an
                // empty matrix is "not read yet", not "no flow".
                ProgressView("Loading label flow…")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                EmptyStateView(
                    symbol: "square.grid.3x3",
                    title: "No cross-label flow",
                    message: "This workspace has no blocking dependencies between labels."
                )
            }
        } else {
            let flow = self.flow
            let peak = max(flow.peakCount, 1)
            ScrollView([.horizontal, .vertical]) {
                VStack(alignment: .leading, spacing: 18) {
                    summary(flow)
                    matrix(flow, peak: peak)
                    if let cell = selectedCell { drilldown(cell) }
                }
                .padding(16)
            }
        }
    }

    private func summary(_ flow: LabelFlow) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text("Cross-label flow").font(.headline)
            Text(
                "\(flow.totalCrossLabelDeps) dependencies cross a label boundary. "
                    + "A cell is how much the row label blocks the column label."
            )
            .font(.caption)
            .foregroundStyle(.secondary)

            if !flow.bottleneckLabels.isEmpty {
                HStack(spacing: 5) {
                    Text("Bottlenecks").font(.caption.weight(.semibold))
                        .foregroundStyle(.secondary)
                    LabelPills(labels: flow.bottleneckLabels)
                }
            }
        }
    }

    private func matrix(_ flow: LabelFlow, peak: Int) -> some View {
        let geometry = FlowMatrixGeometry(columns: flow.labels.count)
        return LazyVStack(
            alignment: .leading, spacing: FlowMatrixGeometry.spacing,
            pinnedViews: [.sectionHeaders]
        ) {
            Section {
                ForEach(flow.labels.indices, id: \.self) { row in
                    FlowMatrixRow(
                        flow: flow, row: row, peak: peak, geometry: geometry,
                        selectedColumn: selectedColumn(in: flow, row: row),
                        hover: hover,
                        select: { column in select(flow, row: row, column: column) }
                    )
                }
            } header: {
                FlowMatrixHeader(flow: flow, geometry: geometry, hover: hover)
            }
        }
    }

    /// The selected cell's column, when it lies on `row`.
    private func selectedColumn(in flow: LabelFlow, row: Int) -> Int? {
        guard let selectedCell, flow.labels[row] == selectedCell.from else { return nil }
        return flow.labels.firstIndex(of: selectedCell.to)
    }

    private func select(_ flow: LabelFlow, row: Int, column: Int) {
        let count = flow.count(from: row, to: column) ?? 0
        guard row != column, count > 0 else { return }
        let cell = Cell(from: flow.labels[row], to: flow.labels[column])
        selectedCell = selectedCell == cell ? nil : cell
        // Filtering to both labels is what makes the cell actionable:
        // the list then shows exactly the beads the number counts.
        store.query.labels = [cell.from, cell.to]
        store.surface = .flow
    }

    @ViewBuilder
    private func drilldown(_ cell: Cell) -> some View {
        let deps = flow.dependencies(from: cell.from, to: cell.to)
        VStack(alignment: .leading, spacing: 7) {
            Text("\(cell.from) → \(cell.to)").font(.headline)
            if deps.isEmpty {
                Text("No individual dependencies recorded for this pair.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            ForEach(deps) { dep in
                VStack(alignment: .leading, spacing: 3) {
                    Text("\(dep.issueCount) blocking dependencies")
                        .font(.caption.weight(.medium))
                    ForEach(dep.issueIDs, id: \.self) { id in
                        BeadLink(id: id) {
                            HStack(spacing: 6) {
                                Text(id).font(.caption.monospaced())
                                Text(store.issuesByID[id]?.title ?? "(not in this workspace)")
                                    .font(.caption)
                                    .foregroundStyle(.secondary)
                                    .lineLimit(1)
                                Spacer()
                            }
                        }
                        .buttonStyle(.plain)
                        .contentShape(Rectangle())
                    }
                }
                .padding(8)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(.quaternary.opacity(0.4), in: RoundedRectangle(cornerRadius: 6))
            }
        }
        .frame(maxWidth: 620, alignment: .leading)
    }
}

/// Where the matrix's cells sit, shared by drawing and hit-testing so a click
/// lands on the cell that was drawn under it.
struct FlowMatrixGeometry: Equatable {
    static let headerWidth: CGFloat = 108
    static let cellWidth: CGFloat = 38
    static let cellHeight: CGFloat = 26
    static let spacing: CGFloat = 2

    let columns: Int

    /// The width of a row's cells, without its label.
    var cellsWidth: CGFloat {
        columns == 0 ? 0 : CGFloat(columns) * (Self.cellWidth + Self.spacing) - Self.spacing
    }

    /// The rectangle of `column` within a row's cells.
    func rect(column: Int) -> CGRect {
        CGRect(
            x: CGFloat(column) * (Self.cellWidth + Self.spacing), y: 0,
            width: Self.cellWidth, height: Self.cellHeight)
    }

    /// The column under `x`, or nil in a gap between cells or past either end.
    func column(at x: CGFloat) -> Int? {
        guard x >= 0 else { return nil }
        let stride = Self.cellWidth + Self.spacing
        let column = Int(x / stride)
        guard column < columns, x - CGFloat(column) * stride < Self.cellWidth else { return nil }
        return column
    }
}

/// The cell under the pointer. An object rather than view state so a move
/// redraws the readout alone, not every visible row.
@MainActor
final class FlowHover: ObservableObject {
    @Published var cell: (row: Int, column: Int)?

    func set(_ cell: (row: Int, column: Int)?) {
        guard cell?.row != self.cell?.row || cell?.column != self.cell?.column else { return }
        self.cell = cell
    }
}

/// The column labels, with a readout of the hovered cell above them — the
/// per-cell tooltip a drawn row cannot carry.
private struct FlowMatrixHeader: View {
    let flow: LabelFlow
    private var labels: [String] { flow.labels }
    let geometry: FlowMatrixGeometry
    @ObservedObject var hover: FlowHover

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(readout)
                .font(.caption.monospacedDigit())
                .foregroundStyle(.secondary)
                .lineLimit(1)
            HStack(spacing: FlowMatrixGeometry.spacing) {
                // Corner cell: the row header column's own header.
                Text("blocks →")
                    .font(.caption2)
                    .foregroundStyle(.tertiary)
                    .frame(width: FlowMatrixGeometry.headerWidth, alignment: .trailing)
                ForEach(labels.indices, id: \.self) { index in
                    Text(labels[index])
                        .font(.caption2)
                        .lineLimit(1)
                        .rotationEffect(.degrees(-45))
                        .frame(width: FlowMatrixGeometry.cellWidth, height: 44)
                }
            }
        }
        .padding(.bottom, 2)
        .background(.background)
    }

    private var readout: String {
        guard let cell = hover.cell, labels.indices.contains(cell.row),
            labels.indices.contains(cell.column)
        else { return " " }
        let from = labels[cell.row]
        let to = labels[cell.column]
        let count = flow.count(from: cell.row, to: cell.column) ?? 0
        return cell.row == cell.column ? from : "\(from) blocks \(to): \(count)"
    }
}

/// One row of the matrix: its label, then every cell drawn into one `Canvas`.
private struct FlowMatrixRow: View {
    let flow: LabelFlow
    let row: Int
    let peak: Int
    let geometry: FlowMatrixGeometry
    let selectedColumn: Int?
    let hover: FlowHover
    let select: (Int) -> Void

    var body: some View {
        let label = flow.labels[row]
        HStack(spacing: FlowMatrixGeometry.spacing) {
            Text(label)
                .font(.caption)
                .lineLimit(1)
                .frame(width: FlowMatrixGeometry.headerWidth, alignment: .trailing)
                .help(label)
            cells
                .frame(width: geometry.cellsWidth, height: FlowMatrixGeometry.cellHeight)
                .contentShape(Rectangle())
                .onTapGesture { location in
                    if let column = geometry.column(at: location.x) { select(column) }
                }
                .onContinuousHover { phase in
                    switch phase {
                    case .active(let location):
                        hover.set(geometry.column(at: location.x).map { (row, $0) })
                    case .ended:
                        hover.set(nil)
                    }
                }
                .accessibilityElement()
                .accessibilityLabel(accessibilitySummary(label))
        }
    }

    private var cells: some View {
        let counts = flow.flowMatrix.indices.contains(row) ? flow.flowMatrix[row] : []
        return Canvas { context, _ in
            for column in 0..<geometry.columns {
                let count = column < counts.count ? counts[column] : 0
                let isDiagonal = column == row
                let rect = geometry.rect(column: column)
                let shape = Path(roundedRect: rect, cornerRadius: 2)
                if isDiagonal || count == 0 {
                    context.fill(
                        shape,
                        with: .style(.quaternary.opacity(isDiagonal ? 0.25 : 0.12)))
                } else {
                    // Colour scales with the cell's share of the largest
                    // off-diagonal count. The diagonal is excluded from the
                    // scale — a label depending on itself is not flow between
                    // labels, and letting it set the maximum would wash out
                    // every cell that is.
                    let intensity = 0.25 + 0.75 * (Double(count) / Double(peak))
                    context.fill(shape, with: .color(Color.accentColor.opacity(intensity)))
                }
                if isDiagonal || count > 0 {
                    let text = Text(isDiagonal ? "·" : "\(count)")
                        .font(.caption.monospacedDigit())
                        .foregroundStyle(isDiagonal ? Color.secondary : Color.white)
                    context.draw(text, at: CGPoint(x: rect.midX, y: rect.midY))
                }
                if column == selectedColumn {
                    context.stroke(
                        Path(roundedRect: rect.insetBy(dx: 0.75, dy: 0.75), cornerRadius: 3),
                        with: .style(.primary), lineWidth: 1.5)
                }
            }
        }
    }

    private func accessibilitySummary(_ label: String) -> String {
        let blocked = flow.labels.indices.compactMap { column -> String? in
            guard column != row, let count = flow.count(from: row, to: column), count > 0 else {
                return nil
            }
            return "\(flow.labels[column]) \(count)"
        }
        return blocked.isEmpty
            ? "\(label) blocks no other label"
            : "\(label) blocks " + blocked.joined(separator: ", ")
    }
}
