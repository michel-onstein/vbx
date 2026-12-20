import AppKit
import VBXAppCore
import VBXCore
import SwiftUI
import Testing

@testable import VBXUI

/// The Flow surface on a large workspace (vbx-m39s.1).
///
/// The matrix is N² cells. It was a `Grid` of one `Button` per cell, each of
/// which walked the whole matrix for the heat scale's peak — O(N⁴), all on the
/// main actor before the first frame. 240 labels took 7.5 s to lay out and
/// about two and a half minutes before the test returned.
@MainActor
@Suite("Flow matrix on a large workspace")
struct FlowMatrixPerformanceTests {

    /// A square flow over `count` labels, about one cell in nine non-zero.
    static func largeFlow(labels count: Int) -> LabelFlow {
        let labels = (0..<count).map { "label-\($0)" }
        var matrix = Array(repeating: Array(repeating: 0, count: count), count: count)
        for row in 0..<count {
            for column in 0..<count where (row * 31 + column * 17) % 9 == 0 {
                matrix[row][column] = (row + column) % 23 + 1
            }
        }
        return LabelFlow(labels: labels, flowMatrix: matrix)
    }

    @Test("Selecting Flow on 240 labels lays out in well under a second")
    func largeMatrixLaysOutQuickly() async throws {
        let store = await Fixture.loadedStore()
        let size = CGSize(width: 900, height: 700)
        let view = FlowMatrixView(override: Self.largeFlow(labels: 240))
            .environmentObject(store)
            .frame(width: size.width, height: size.height)

        // Measured from building the host to its being gone again: the old
        // matrix spent most of its time *after* the first frame.
        let start = Date()
        do {
            let host = NSHostingView(rootView: AnyView(view))
            host.frame = CGRect(origin: .zero, size: size)
            let window = NSWindow(
                contentRect: host.frame, styleMask: [.titled], backing: .buffered, defer: false)
            window.contentView = host
            host.layoutSubtreeIfNeeded()
            window.displayIfNeeded()
            window.contentView = nil
        }
        let elapsed = Date().timeIntervalSince(start)
        // Generous for a loaded CI machine; the drawn matrix takes ~0.05 s.
        #expect(elapsed < 2.0, "the flow matrix took \(elapsed)s to lay out")
        await store.close()
    }

    @Test("The large matrix still draws its heat map")
    func largeMatrixDraws() async throws {
        let store = await Fixture.loadedStore()
        let result = try Snapshot.render(
            FlowMatrixView(override: Self.largeFlow(labels: 240)).environmentObject(store),
            name: "flow-matrix-large",
            size: CGSize(width: 900, height: 700)
        )
        // A lazy stack that drew nothing would pass the timing test above.
        #expect(result.inkCoverage() > 0.05, "the large flow matrix drew nothing")
        #expect(result.distinctColors() > 4)
        await store.close()
    }

    @Test("A point maps to the cell drawn under it, and a gap to none")
    func hitTesting() {
        let geometry = FlowMatrixGeometry(columns: 3)
        let stride = FlowMatrixGeometry.cellWidth + FlowMatrixGeometry.spacing

        #expect(geometry.column(at: 0) == 0)
        #expect(geometry.column(at: FlowMatrixGeometry.cellWidth - 0.5) == 0)
        // The two points between cells belong to neither.
        #expect(geometry.column(at: FlowMatrixGeometry.cellWidth + 1) == nil)
        #expect(geometry.column(at: stride) == 1)
        #expect(geometry.column(at: 2 * stride + 1) == 2)
        #expect(geometry.column(at: 3 * stride) == nil)
        #expect(geometry.column(at: -1) == nil)

        // Drawing and hit-testing agree: every cell's centre maps back to it.
        for column in 0..<3 {
            #expect(geometry.column(at: geometry.rect(column: column).midX) == column)
        }
        #expect(geometry.cellsWidth == geometry.rect(column: 2).maxX)
        #expect(FlowMatrixGeometry(columns: 0).cellsWidth == 0)
    }
}
