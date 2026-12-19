import SwiftUI
import VBXCore

extension IssueStatus {
    /// The one colour a status is drawn in, wherever it is drawn.
    ///
    /// The list's chip, the graph's nodes and the graph's legend all read this,
    /// so a status cannot be teal in one and grey in another. Colour is never
    /// the only signal — the chip also carries the SF Symbol, which is what
    /// serves colour-blind users and monochrome.
    public var tint: Color {
        switch self {
        case .open: .blue
        case .inProgress: .orange
        case .blocked: .red
        case .review: .purple
        case .deferred, .draft: .gray
        case .pinned, .hooked: .teal
        case .closed: .green
        case .tombstone, .unknown: .secondary
        }
    }

    /// The colour of a graph node: the tint, with a closed bead receded so the
    /// work still to do stands out.
    var graphFill: Color {
        self == .closed ? tint.opacity(0.55) : tint
    }

    /// The statuses the graph legend names, in the order it lists them.
    ///
    /// Every status the graph draws in its own colour is here; the legend rows
    /// are generated from this list, so adding a colour above cannot leave the
    /// legend behind.
    static let graphLegend: [IssueStatus] = [
        .open, .inProgress, .blocked, .review, .deferred, .closed,
    ]
}

/// A value over a caption: one statistic.
///
/// Replaces the private `stat` / `metric` / `change` / `countChip` helpers that
/// each view carried. They differed only in font and argument order; the
/// differences that are real are parameters here.
struct StatView: View {
    enum Layout {
        /// The value above its caption.
        case stacked
        /// The value and its caption side by side.
        case inline
    }

    let value: String
    let label: String
    var tint: Color = .primary
    var layout: Layout = .stacked
    var valueFont: Font = .callout.monospacedDigit().weight(.medium)
    var labelFont: Font = .caption2
    var alignment: HorizontalAlignment = .leading

    var body: some View {
        switch layout {
        case .stacked:
            VStack(alignment: alignment, spacing: 1) {
                valueText
                labelText
            }
        case .inline:
            HStack(spacing: 3) {
                valueText
                labelText
            }
        }
    }

    private var valueText: some View {
        Text(value).font(valueFont).foregroundStyle(tint)
    }

    private var labelText: some View {
        Text(label).font(labelFont).foregroundStyle(.secondary)
    }
}

/// A bead's labels as pills.
///
/// Identity is the position, not the label: a bead carrying the same label
/// twice is bad data, but it must not collide and drop a pill.
struct LabelPills: View {
    let labels: [String]
    var spacing: CGFloat = 4

    var body: some View {
        HStack(spacing: spacing) {
            ForEach(Array(labels.enumerated()), id: \.offset) { _, label in
                LabelPill(label: label)
            }
        }
    }
}
