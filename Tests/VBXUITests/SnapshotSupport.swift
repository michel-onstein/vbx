import AppKit
import VBXAppCore
import VBXCore
import Foundation
import SwiftUI
import Testing

/// Renders SwiftUI views offscreen to PNG.
///
/// This needs no Screen Recording or Accessibility grant — `ImageRenderer`
/// draws through the process's own graphics context rather than capturing the
/// screen — so view rendering is verifiable in environments where screenshotting
/// the live app is not.
@MainActor
enum Snapshot {
    /// Where rendered images land, for a human to inspect after a run.
    static var outputDirectory: URL {
        let dir =
            ProcessInfo.processInfo.environment["VBX_SNAPSHOT_DIR"].map(URL.init(fileURLWithPath:))
            ?? URL(fileURLWithPath: NSTemporaryDirectory()).appendingPathComponent("vbx-snapshots")
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        return dir
    }

    /// Renders `view` and writes it as `<name>.png`.
    ///
    /// Uses a real `NSHostingView` inside an offscreen window rather than
    /// `ImageRenderer`. That matters: `ImageRenderer` does not lay out
    /// `ScrollView` content, so every scrolling view (Board, Insights, Labels,
    /// Inspector) renders completely blank through it. Hosting performs a
    /// genuine AppKit layout and draw, which is also closer to what the running
    /// app puts on screen.
    @discardableResult
    static func render<V: View>(
        _ view: V,
        name: String,
        size: CGSize,
        scale: CGFloat = 2
    ) throws -> RenderResult {
        let root =
            view
            .frame(width: size.width, height: size.height)
            // An explicit ground colour: without it the render is transparent
            // and every "is it blank?" check becomes meaningless.
            .background(Color(nsColor: .windowBackgroundColor))

        let host = NSHostingView(rootView: AnyView(root))
        host.frame = CGRect(origin: .zero, size: size)

        // A window is required for SwiftUI to perform a full layout pass;
        // a detached view lays out only partially.
        let window = NSWindow(
            contentRect: host.frame,
            styleMask: [.borderless],
            backing: .buffered,
            defer: false
        )
        window.contentView = host
        window.setFrame(host.frame, display: true)

        host.layoutSubtreeIfNeeded()
        // Let SwiftUI settle: lazy containers resolve their content on the
        // run loop, not synchronously inside layout.
        RunLoop.main.run(until: Date().addingTimeInterval(0.15))
        host.layoutSubtreeIfNeeded()
        window.displayIfNeeded()

        guard let rep = host.bitmapImageRepForCachingDisplay(in: host.bounds) else {
            throw SnapshotError.renderProducedNoImage(name)
        }
        host.cacheDisplay(in: host.bounds, to: rep)

        guard let cgImage = rep.cgImage else {
            throw SnapshotError.renderProducedNoImage(name)
        }
        guard let png = rep.representation(using: .png, properties: [:]) else {
            throw SnapshotError.encodingFailed(name)
        }

        let url = outputDirectory.appendingPathComponent("\(name).png")
        try png.write(to: url)

        return RenderResult(
            name: name, url: url, image: cgImage, bytes: png.count,
            pointWidth: size.width, pointHeight: size.height)
    }

    enum SnapshotError: Error, CustomStringConvertible {
        case renderProducedNoImage(String)
        case encodingFailed(String)

        var description: String {
            switch self {
            case .renderProducedNoImage(let n): "ImageRenderer produced no image for \(n)"
            case .encodingFailed(let n): "PNG encoding failed for \(n)"
            }
        }
    }
}

/// A rendered snapshot, with enough introspection to assert it is not blank.
/// A mean colour, in 0…255 per channel.
struct RGB: Equatable {
    let r: Double
    let g: Double
    let b: Double

    /// Manhattan distance, which is enough to say "different" and "how much".
    func distance(to other: RGB) -> Double {
        abs(r - other.r) + abs(g - other.g) + abs(b - other.b)
    }
}

struct RenderResult {
    let name: String
    let url: URL
    let image: CGImage
    let bytes: Int

    var width: Int { image.width }
    var height: Int { image.height }

    /// The size the view was asked for, in points. Recorded so a region can be
    /// given in the same units the caller used.
    let pointWidth: CGFloat
    let pointHeight: CGFloat

    /// Fraction of pixels differing from the modal (background) colour.
    ///
    /// This is the substance check: a view that lays out but draws nothing
    /// still produces a valid PNG, so asserting on file size alone would pass
    /// for a blank canvas.
    func inkCoverage() -> Double {
        inkCoverage(in: nil)
    }

    /// Ink coverage within `region`, in **points** from the top-left, or the
    /// whole image when nil.
    ///
    /// Points rather than pixels so a caller can use the same numbers it passed
    /// to ``Snapshot/render(_:name:size:scale:)`` without knowing the scale.
    ///
    /// The whole-image figure cannot answer "did *this part* draw". For a view
    /// whose scrolling pane fills most of the frame, the pane's own text pushes
    /// coverage past any threshold on its own — so a header that vanished
    /// entirely would still pass.
    func inkCoverage(in region: CGRect?) -> Double {
        guard let data = image.dataProvider?.data,
            let ptr = CFDataGetBytePtr(data)
        else { return 0 }

        let bytesPerPixel = image.bitsPerPixel / 8
        let bytesPerRow = image.bytesPerRow
        guard bytesPerPixel >= 3 else { return 0 }

        // The image is rendered at `scale`, so a region given in points has to
        // be multiplied up. Derived from the image rather than passed, so the
        // two cannot disagree.
        var minX = 0, minY = 0, maxX = width, maxY = height
        if let region {
            let scale = CGFloat(width) / CGFloat(pointWidth)
            minX = max(0, Int(region.minX * scale))
            minY = max(0, Int(region.minY * scale))
            maxX = min(width, Int(region.maxX * scale))
            maxY = min(height, Int(region.maxY * scale))
            guard minX < maxX, minY < maxY else { return 0 }
        }

        // Sample on a grid; a full scan of a 2x-scaled view is needless work.
        let step = max(1, min(maxX - minX, maxY - minY) / 120)
        var histogram: [UInt32: Int] = [:]
        var sampled = 0

        for y in stride(from: minY, to: maxY, by: step) {
            for x in stride(from: minX, to: maxX, by: step) {
                let offset = y * bytesPerRow + x * bytesPerPixel
                let r = UInt32(ptr[offset])
                let g = UInt32(ptr[offset + 1])
                let b = UInt32(ptr[offset + 2])
                // Quantise so antialiasing noise does not fragment the histogram.
                let key = (r / 16) << 16 | (g / 16) << 8 | (b / 16)
                histogram[key, default: 0] += 1
                sampled += 1
            }
        }
        guard sampled > 0, let background = histogram.values.max() else { return 0 }
        return Double(sampled - background) / Double(sampled)
    }

    /// Where the leftmost ink sits, as a fraction of the width — nil when the
    /// image is blank.
    ///
    /// For alignment, which a snapshot flatters: an image of centred content
    /// and an image of leading content both look like "a cell with something in
    /// it", and both pass an ink-coverage check. This is the number that tells
    /// them apart.
    func firstInkFraction() -> Double? { firstInkFraction(in: nil) }

    /// As above, within `region` (points from the top-left), and as a fraction
    /// of *that region's* width.
    ///
    /// Needed because a cell cannot be captured on its own: `cacheDisplay` on a
    /// view inside a table produces a blank image, so the whole hosting view is
    /// captured and the cell's rect is measured inside it.
    func firstInkFraction(in region: CGRect?) -> Double? {
        guard let data = image.dataProvider?.data,
            let ptr = CFDataGetBytePtr(data)
        else { return nil }
        let bytesPerPixel = image.bitsPerPixel / 8
        let bytesPerRow = image.bytesPerRow
        guard bytesPerPixel >= 3, width > 0, height > 0 else { return nil }

        var minX = 0, minY = 0, maxX = width, maxY = height
        if let region {
            let scale = CGFloat(width) / CGFloat(pointWidth)
            minX = max(0, Int(region.minX * scale))
            minY = max(0, Int(region.minY * scale))
            maxX = min(width, Int(region.maxX * scale))
            maxY = min(height, Int(region.maxY * scale))
            guard minX < maxX, minY < maxY else { return nil }
        }

        // The background is the region's own top-left corner. Rows are striped
        // and cells draw over a row background rather than transparency, so a
        // fixed white is wrong.
        let corner = minY * bytesPerRow + minX * bytesPerPixel
        let bg = (Int(ptr[corner]), Int(ptr[corner + 1]), Int(ptr[corner + 2]))
        func differs(_ x: Int, _ y: Int) -> Bool {
            let offset = y * bytesPerRow + x * bytesPerPixel
            let delta =
                abs(Int(ptr[offset]) - bg.0) + abs(Int(ptr[offset + 1]) - bg.1)
                + abs(Int(ptr[offset + 2]) - bg.2)
            // A tolerance, because antialiasing puts near-background pixels
            // everywhere and they are not ink.
            return delta > 24
        }

        for x in minX..<maxX {
            for y in minY..<maxY where differs(x, y) {
                return Double(x - minX) / Double(maxX - minX)
            }
        }
        return nil
    }

    /// The fraction of pixels within `region` (points from the top-left) that
    /// differ from the same pixel of `other`, a render of the same size.
    ///
    /// Ink coverage cannot tell two different drawings of equal density apart:
    /// "No labels" and "Label health unavailable" are each a symbol, a title
    /// and a line of text in the middle of the pane, and their coverage agreed
    /// to four decimal places. This compares what is drawn, not how much.
    func difference(from other: RenderResult, in region: CGRect) -> Double {
        guard width == other.width, height == other.height,
            let data = image.dataProvider?.data, let ptr = CFDataGetBytePtr(data),
            let otherData = other.image.dataProvider?.data,
            let otherPtr = CFDataGetBytePtr(otherData)
        else { return 1 }
        let bytesPerPixel = image.bitsPerPixel / 8
        let bytesPerRow = image.bytesPerRow
        let otherBytesPerPixel = other.image.bitsPerPixel / 8
        let otherBytesPerRow = other.image.bytesPerRow
        guard bytesPerPixel >= 3, otherBytesPerPixel >= 3 else { return 1 }

        let scale = CGFloat(width) / CGFloat(pointWidth)
        let minX = max(0, Int(region.minX * scale))
        let minY = max(0, Int(region.minY * scale))
        let maxX = min(width, Int(region.maxX * scale))
        let maxY = min(height, Int(region.maxY * scale))
        guard minX < maxX, minY < maxY else { return 0 }

        var differing = 0
        for y in minY..<maxY {
            for x in minX..<maxX {
                let a = y * bytesPerRow + x * bytesPerPixel
                let b = y * otherBytesPerRow + x * otherBytesPerPixel
                let delta =
                    abs(Int(ptr[a]) - Int(otherPtr[b])) + abs(Int(ptr[a + 1]) - Int(otherPtr[b + 1]))
                    + abs(Int(ptr[a + 2]) - Int(otherPtr[b + 2]))
                // The same tolerance as ``firstInkFraction(in:)``: antialiasing
                // is not a difference in what was drawn.
                if delta > 24 { differing += 1 }
            }
        }
        return Double(differing) / Double((maxX - minX) * (maxY - minY))
    }

    /// The fraction of pixels within `region` (points from the top-left) drawn
    /// in the search highlight's yellow — strongly red and green, weakly blue.
    ///
    /// Ink coverage counts text too, so it cannot say a *highlight* was drawn;
    /// this counts only the mark's own colour, which neither text nor the
    /// window's neutral ground has.
    func highlightCoverage(in region: CGRect) -> Double {
        guard let data = image.dataProvider?.data, let ptr = CFDataGetBytePtr(data) else { return 0 }
        let bytesPerPixel = image.bitsPerPixel / 8
        let bytesPerRow = image.bytesPerRow
        guard bytesPerPixel >= 3 else { return 0 }
        let scale = CGFloat(width) / CGFloat(pointWidth)
        let minX = max(0, Int(region.minX * scale))
        let minY = max(0, Int(region.minY * scale))
        let maxX = min(width, Int(region.maxX * scale))
        let maxY = min(height, Int(region.maxY * scale))
        guard minX < maxX, minY < maxY else { return 0 }
        var yellow = 0
        for y in minY..<maxY {
            for x in minX..<maxX {
                let o = y * bytesPerRow + x * bytesPerPixel
                // Red and blue by magnitude rather than by offset, so the test
                // holds whichever of RGBA and BGRA the bitmap was drawn in.
                let p0 = Int(ptr[o]), g = Int(ptr[o + 1]), p2 = Int(ptr[o + 2])
                let r = max(p0, p2), b = min(p0, p2)
                if r > 170, g > 150, r - b > 50, g - b > 45 { yellow += 1 }
            }
        }
        return Double(yellow) / Double((maxX - minX) * (maxY - minY))
    }

    /// The mean colour, for comparing two renders of the same thing.
    ///
    /// Ink coverage cannot see a background tint — a plain row and a tinted row
    /// have identical coverage, because both are a flat fill. The average is
    /// what separates them, and it is also how "is the tint subtle?" becomes a
    /// number rather than an opinion.
    func averageColour() -> RGB {
        guard let data = image.dataProvider?.data,
            let ptr = CFDataGetBytePtr(data)
        else { return RGB(r: 0, g: 0, b: 0) }
        let bytesPerPixel = image.bitsPerPixel / 8
        let bytesPerRow = image.bytesPerRow
        guard bytesPerPixel >= 3, width > 0, height > 0 else { return RGB(r: 0, g: 0, b: 0) }

        var r = 0, g = 0, b = 0, n = 0
        for y in stride(from: 0, to: height, by: max(1, height / 40)) {
            for x in stride(from: 0, to: width, by: max(1, width / 40)) {
                let offset = y * bytesPerRow + x * bytesPerPixel
                r += Int(ptr[offset])
                g += Int(ptr[offset + 1])
                b += Int(ptr[offset + 2])
                n += 1
            }
        }
        guard n > 0 else { return RGB(r: 0, g: 0, b: 0) }
        return RGB(r: Double(r) / Double(n), g: Double(g) / Double(n), b: Double(b) / Double(n))
    }

    /// Number of visually distinct colours, quantised. A view rendering only
    /// its background scores 1.
    func distinctColors() -> Int {
        guard let data = image.dataProvider?.data,
            let ptr = CFDataGetBytePtr(data)
        else { return 0 }
        let bytesPerPixel = image.bitsPerPixel / 8
        let bytesPerRow = image.bytesPerRow
        guard bytesPerPixel >= 3 else { return 0 }

        let step = max(1, min(width, height) / 120)
        var seen = Set<UInt32>()
        for y in stride(from: 0, to: height, by: step) {
            for x in stride(from: 0, to: width, by: step) {
                let offset = y * bytesPerRow + x * bytesPerPixel
                let r = UInt32(ptr[offset]) / 16
                let g = UInt32(ptr[offset + 1]) / 16
                let b = UInt32(ptr[offset + 2]) / 16
                seen.insert(r << 16 | g << 8 | b)
            }
        }
        return seen.count
    }
}

/// Captures an `NSView` hierarchy that already exists, rather than building one.
///
/// `Snapshot.render` hosts a SwiftUI view of its own, which is no use for asking
/// where content sits inside a cell the *table* built.
///
/// Capture the **root** hosting view and measure a sub-rect of the result.
/// Capturing a cell on its own does not work: `cacheDisplay` on a view inside a
/// table returns a uniform, empty image, so every measurement taken from it is
/// nil no matter what is on screen.
@MainActor
enum ViewCapture {
    static func image(of view: NSView) throws -> RenderResult {
        view.layoutSubtreeIfNeeded()
        view.window?.displayIfNeeded()
        let bounds = view.bounds
        guard bounds.width > 1, bounds.height > 1,
            let rep = view.bitmapImageRepForCachingDisplay(in: bounds)
        else { throw Snapshot.SnapshotError.renderProducedNoImage("captured view") }
        view.cacheDisplay(in: bounds, to: rep)
        guard let cgImage = rep.cgImage else {
            throw Snapshot.SnapshotError.renderProducedNoImage("captured view")
        }
        return RenderResult(
            name: "captured", url: URL(fileURLWithPath: "/dev/null"), image: cgImage,
            bytes: 0, pointWidth: bounds.width, pointHeight: bounds.height)
    }
}

/// A ProjectStore loaded from the demo fixture, for hosting real views.
@MainActor
enum Fixture {
    static var path: String {
        URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .appendingPathComponent("Fixtures/demo")
            .path
    }

    /// The readiness fixture: bv 0.25's readiness and blocking edge cases,
    /// kept apart from the demo so the demo's numbers stay stable.
    static var readinessPath: String {
        URL(fileURLWithPath: path).deletingLastPathComponent()
            .appendingPathComponent("readiness").path
    }

    /// Fully loaded store, including Phase-2 metrics, so metric-dependent views
    /// render their real content rather than placeholders.
    static func loadedStore() async -> ProjectStore {
        let store = ProjectStore()
        await store.open(path: path)
        await store.computePhase2()
        return store
    }

    /// A store over a private copy of the fixture.
    ///
    /// For anything that writes into the workspace — a baseline, a recipe.
    /// Swift Testing runs tests in parallel, so two of them writing to the
    /// shared fixture interfere: one test removing `<project>/.bv` takes
    /// another's file with it, and the failure surfaces in whichever test
    /// happened to lose the race. A private copy makes that impossible, and
    /// leaves the checkout untouched besides.
    ///
    /// A store over a private copy of the fixture that is a **git repository**,
    /// with everything committed.
    ///
    /// `writableStore()` gives a copy with no history, which is no use for
    /// anything comparing against `HEAD`: with no commit there is nothing to
    /// diff and the state is correctly "unknown" rather than clean. This
    /// commits the fixture first, so the workspace starts genuinely clean and a
    /// write makes exactly one bead dirty.
    ///
    /// Returns the store and the directory, which the caller removes when done.
    static func committedStore(
        eagerHistory: Bool = false
    ) async throws -> (store: ProjectStore, directory: URL) {
        let directory = try copy(prefix: "vbx-git")

        // An identity in the environment rather than in config: it must not
        // depend on whatever the machine running the tests has set, and it must
        // not write into the user's global config either.
        let environment = [
            "GIT_AUTHOR_NAME": "Fixture", "GIT_AUTHOR_EMAIL": "fixture@example.invalid",
            "GIT_COMMITTER_NAME": "Fixture", "GIT_COMMITTER_EMAIL": "fixture@example.invalid",
        ].merging(ProcessInfo.processInfo.environment) { mine, _ in mine }

        func git(_ arguments: [String]) throws {
            let process = Process()
            process.executableURL = URL(fileURLWithPath: "/usr/bin/env")
            process.arguments = ["git"] + arguments
            process.currentDirectoryURL = directory
            process.environment = environment
            process.standardOutput = Pipe()
            process.standardError = Pipe()
            try process.run()
            process.waitUntilExit()
        }
        try git(["init", "-q"])
        try git(["add", "-A"])
        try git(["commit", "-qm", "fixture"])

        let store = ProjectStore()
        // Off unless the test's subject is the walk itself: every store the
        // suite opens would otherwise start one, and dozens of concurrent git
        // walks is contention the harness pays for and learns nothing from.
        store.loadsHistoryEagerly = eagerHistory
        await store.open(path: directory.path)
        return (store, directory)
    }

    /// A store over a git repository whose history links commits to a bead
    /// the way bv's correlator does: the fixture committed, then vbx-4 claimed
    /// in the same commit as new code (co-committed), then a code commit whose
    /// message closes it (explicit id). The demo fixture itself sits inside
    /// this repository, where no commit changes its beads beside code under
    /// it, so its own history has events but no linked commits.
    ///
    /// Returns the store and the directory, which the caller removes when done.
    static func historyStore() async throws -> (store: ProjectStore, directory: URL) {
        let directory = try copy(prefix: "vbx-history")
        let environment = [
            "GIT_AUTHOR_NAME": "Fixture", "GIT_AUTHOR_EMAIL": "fixture@example.invalid",
            "GIT_COMMITTER_NAME": "Fixture", "GIT_COMMITTER_EMAIL": "fixture@example.invalid",
            "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_SYSTEM": "/dev/null",
        ].merging(ProcessInfo.processInfo.environment) { mine, _ in mine }

        func git(_ arguments: [String], at date: String) throws {
            let process = Process()
            process.executableURL = URL(fileURLWithPath: "/usr/bin/env")
            process.arguments = ["git"] + arguments
            process.currentDirectoryURL = directory
            process.environment = environment.merging(
                ["GIT_AUTHOR_DATE": date, "GIT_COMMITTER_DATE": date]) { _, dated in dated }
            process.standardOutput = Pipe()
            process.standardError = Pipe()
            try process.run()
            process.waitUntilExit()
            // A step that failed would leave a history short of a commit, and
            // every count asserted over it would fail somewhere far from here.
            guard process.terminationStatus == 0 else {
                throw CocoaError(.executableLoad, userInfo: [
                    NSLocalizedDescriptionKey:
                        "git \(arguments.joined(separator: " ")) exited \(process.terminationStatus)",
                ])
            }
        }
        func write(_ relative: String, _ text: String) throws {
            let url = directory.appendingPathComponent(relative)
            try FileManager.default.createDirectory(
                at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
            try text.write(to: url, atomically: true, encoding: .utf8)
        }

        try git(["init", "-q"], at: "2026-08-01T10:00:00Z")
        try git(["add", "-A"], at: "2026-08-01T10:00:00Z")
        try git(["commit", "-qm", "fixture"], at: "2026-08-01T10:00:00Z")

        let beadsURL = directory.appendingPathComponent(".beads/issues.jsonl")
        let beads = try String(contentsOf: beadsURL, encoding: .utf8)
            .split(separator: "\n", omittingEmptySubsequences: false)
            .map { line in
                line.contains("\"id\": \"vbx-4\"")
                    ? line.replacingOccurrences(
                        of: "\"status\": \"open\"", with: "\"status\": \"in_progress\"")
                    : String(line)
            }
            .joined(separator: "\n")
        try beads.write(to: beadsURL, atomically: true, encoding: .utf8)
        try write("Sources/IssueList.swift", "struct IssueList {}\n")
        try git(["add", "-A"], at: "2026-08-02T10:00:00Z")
        try git(["commit", "-qm", "Start the issue list"], at: "2026-08-02T10:00:00Z")

        try write("Sources/IssueList.swift", "struct IssueList {\n    var rows: [String]\n}\n")
        try git(["add", "-A"], at: "2026-08-03T10:00:00Z")
        try git(["commit", "-qm", "Closes vbx-4: rows in the issue list"], at: "2026-08-03T10:00:00Z")

        let store = ProjectStore()
        store.loadsHistoryEagerly = false
        await store.open(path: directory.path)
        return (store, directory)
    }

    /// Returns the store and the directory, which the caller removes when done.
    static func writableStore() async throws -> (store: ProjectStore, directory: URL) {
        let directory = try copy()

        let store = ProjectStore()
        await store.open(path: directory.path)
        await store.computePhase2()
        return (store, directory)
    }

    /// Copies a workspace to a fresh temporary directory, keeping only the
    /// committed `issues.jsonl` and dropping `br`'s local state beside it.
    ///
    /// The fixture's beads are the JSONL. `.beads/beads.db` and its side
    /// files are a cache `br` builds the first time it runs in a directory, and
    /// one left in a checkout's `Fixtures/demo` — by anyone who ever ran `br`
    /// there — went into every copy. When that cache did not hold the rows the
    /// JSONL did, the copy's first `br update` answered `ISSUE_NOT_FOUND`
    /// while `br list` in the same directory found the bead, and every test
    /// writing through `br` failed on a clean `main`. With the cache gone, `br`
    /// builds it from the JSONL the test is actually about. See BUGS.md,
    /// 2026-10-01 (vbx-fcq).
    ///
    /// Returns the copy, which the caller removes when done.
    static func copy(from source: String? = nil, prefix: String = "vbx-fixture") throws -> URL {
        let directory = URL(fileURLWithPath: NSTemporaryDirectory())
            .appendingPathComponent("\(prefix)-\(UUID().uuidString)")
        try FileManager.default.copyItem(
            at: URL(fileURLWithPath: source ?? path), to: directory)

        let beads = directory.appendingPathComponent(".beads")
        let entries = (try? FileManager.default.contentsOfDirectory(atPath: beads.path)) ?? []
        for entry in entries where entry != "issues.jsonl" {
            try FileManager.default.removeItem(at: beads.appendingPathComponent(entry))
        }
        // bv's local state, which vbx writes too: the semantic search index
        // and a saved baseline — exactly what `.gitignore` keeps out of the
        // repository. Searching or saving a baseline with `Fixtures/demo` open
        // leaves them in a checkout, and the copy then differs from what was
        // committed. `historyStore` commits the whole copy, so a stray index
        // made its root commit touch more than `.beads/`: no longer beads-only,
        // it counted as a fourth commit, and a test asserting four passed in
        // that one checkout and failed in every clean one (vbx-n86).
        // `.bv/recipes.yaml` is shared configuration and stays.
        for relative in [".bv/semantic", ".bv/baseline.json"] {
            let url = directory.appendingPathComponent(relative)
            if FileManager.default.fileExists(atPath: url.path) {
                try FileManager.default.removeItem(at: url)
            }
        }
        return directory
    }
}
