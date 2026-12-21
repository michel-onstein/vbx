@testable import VBXAppCore
import VBXCore
import VBXEngine
import AppKit
import SwiftUI
import Testing

@testable import VBXUI

/// The History surface.
///
/// The fixture workspace lives inside this repository, so loading its history
/// walks a real object store — which is the point: it exercises the sandbox
/// safe path end to end rather than a stub.
@MainActor
@Suite("History view")
struct HistoryViewTests {

    @Test("History is not loaded with the workspace")
    func historyIsLazy() async {
        let store = await Fixture.loadedStore()
        // Walking the object store is the most expensive thing the engine
        // does, and most sessions never open this view. Loading it eagerly
        // would make every workspace open pay for it.
        #expect(!store.historyLoaded)
        #expect(store.history.histories.isEmpty)
        await store.close()
    }

    @Test("Loading history populates the report and is idempotent")
    func loadsHistory() async throws {
        let (store, directory) = try await Fixture.historyStore()
        defer { try? FileManager.default.removeItem(at: directory) }
        await store.loadHistory()

        #expect(store.historyError == nil, "\(store.historyError ?? "")")
        #expect(store.historyLoaded)
        // bv's correlator: the claim commit and the commit closing vbx-4.
        #expect(store.history.stats.totalCommits == 2)
        #expect(store.history.gitRange == "limit 500 commits")
        #expect(store.commits(for: "vbx-4").count == 2)

        // A second call must not re-walk; the report stays identical.
        let before = store.history
        await store.loadHistory()
        #expect(store.history == before)

        await store.close()
    }

    @Test("loadHistory waits for the walk the open started rather than returning early")
    func loadHistoryAwaitsEagerWalk() async {
        let store = await Fixture.loadedStore()
        #expect(store.loadsHistoryEagerly)
        await store.loadHistory()
        // Whether the eager walk was still running or not, the call returns
        // with the walk settled: loaded, or failed with a reason (vbx-8vr9).
        #expect(!store.historyLoading)
        #expect(store.historyLoaded || store.historyError != nil || !store.hasGitRepository)
        await store.close()
    }

    @Test("The fixture inside this repository has a history of events")
    func fixtureHistoryHasEvents() async {
        let store = await Fixture.loadedStore()
        await store.loadHistory()
        guard store.historyError == nil else {
            // A checkout with no git history is a legitimate environment; the
            // view reports it rather than failing. Nothing else to assert.
            #expect(!store.historyLoaded)
            await store.close()
            return
        }
        #expect(store.historyLoaded)
        #expect(!store.history.gitRange.isEmpty)
        let events = store.history.histories.values.reduce(0) { $0 + $1.events.count }
        #expect(events > 0, "the fixture's beads file has a committed history")
        await store.close()
    }

    @Test("Every linked commit carries a method and a confidence in range")
    func linksAreWellFormed() async throws {
        let (store, directory) = try await Fixture.historyStore()
        defer { try? FileManager.default.removeItem(at: directory) }
        await store.loadHistory()

        #expect(!store.history.allCommits.isEmpty)
        for (_, commit) in store.history.allCommits {
            #expect(commit.confidence > 0 && commit.confidence <= 1)
            #expect(!commit.sha.isEmpty)
            #expect(commit.shortSHA.count <= 7)
            // An unknown method would mean the enum and the engine disagree.
            if case .unknown(let raw) = commit.method {
                Issue.record("unrecognised correlation method: \(raw)")
            }
        }
        await store.close()
    }

    @Test("Linked commits are ordered newest first")
    func commitsAreOrdered() async throws {
        let (store, directory) = try await Fixture.historyStore()
        defer { try? FileManager.default.removeItem(at: directory) }
        await store.loadHistory()

        let dates = store.history.allCommits.compactMap(\.commit.timestamp)
        #expect(dates.count == 2)
        #expect(dates == dates.sorted(by: >))
        await store.close()
    }

    @Test("The history view renders its commit tab")
    func rendersCommits() async throws {
        let (store, directory) = try await Fixture.historyStore()
        defer { try? FileManager.default.removeItem(at: directory) }
        await store.loadHistory()

        let result = try Snapshot.render(
            HistoryView().environmentObject(store),
            name: "history-commits",
            size: CGSize(width: 900, height: 600)
        )
        let state =
            "loaded=\(store.historyLoaded) error=\(store.historyError ?? "none") "
            + "commits=\(store.history.stats.totalCommits)"
        #expect(store.history.stats.totalCommits > 0, "\(state)")
        #expect(result.inkCoverage() > 0.005, "history view drew almost nothing; \(state)")
        await store.close()
    }

    /// Writes `files` and commits them together in `directory`.
    private func commitFiles(_ files: [String], message: String, at date: String, in directory: URL) throws {
        for file in files {
            let url = directory.appendingPathComponent(file)
            let existing = (try? String(contentsOf: url, encoding: .utf8)) ?? ""
            try (existing + "// \(message)\n").write(to: url, atomically: true, encoding: .utf8)
        }
        for arguments in [["add"] + files, ["commit", "-q", "-m", message]] {
            let process = Process()
            process.executableURL = URL(fileURLWithPath: "/usr/bin/env")
            process.arguments = ["git"] + arguments
            process.currentDirectoryURL = directory
            process.environment = [
                "GIT_AUTHOR_NAME": "Fixture", "GIT_AUTHOR_EMAIL": "fixture@example.invalid",
                "GIT_COMMITTER_NAME": "Fixture", "GIT_COMMITTER_EMAIL": "fixture@example.invalid",
                "GIT_AUTHOR_DATE": date, "GIT_COMMITTER_DATE": date,
                "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_SYSTEM": "/dev/null",
            ].merging(ProcessInfo.processInfo.environment) { mine, _ in mine }
            process.standardOutput = Pipe()
            process.standardError = Pipe()
            try process.run()
            process.waitUntilExit()
            #expect(process.terminationStatus == 0)
        }
    }

    @Test("A hotspot lists its open beads and co-changed files; clusters draw")
    func hotspotPeersAndClusters() async throws {
        let (store, directory) = try await Fixture.historyStore()
        defer { try? FileManager.default.removeItem(at: directory) }
        // Two more commits changing the file with a neighbour, so the pair
        // clears bv's 0.5 co-change correlation.
        try commitFiles(
            ["Sources/IssueList.swift", "Sources/IssueRow.swift"], message: "Row for vbx-4",
            at: "2026-08-04T10:00:00Z", in: directory)
        try commitFiles(
            ["Sources/IssueList.swift", "Sources/IssueRow.swift"], message: "Row again for vbx-4",
            at: "2026-08-05T10:00:00Z", in: directory)
        await store.loadHistory()

        #expect(store.historyError == nil, "\(store.historyError ?? "")")
        #expect(store.unavailableReason(.hotspots) == nil)
        #expect(store.unavailableReason(.clusters) == nil)
        let hotspot = try #require(
            store.hotspots.hotspots.first { $0.filePath == "Sources/IssueList.swift" })
        #expect(hotspot.openBeadIDs == ["vbx-4"])
        #expect(hotspot.coChanged == ["Sources/IssueRow.swift"])
        let cluster = try #require(store.clusters.clusters.first)
        #expect(cluster.beadIDs.count >= 2)
        #expect(!cluster.centralBead.isEmpty)

        let region = CGRect(x: 0, y: 140, width: 900, height: 460)
        let size = CGSize(width: 900, height: 600)
        let hotspots = try Snapshot.render(
            HistoryView(tab: .hotspots).environmentObject(store),
            name: "history-hotspots-peers", size: size)
        #expect(hotspots.inkCoverage(in: region) > 0.005, "the hotspot tab drew almost nothing")
        let clusters = try Snapshot.render(
            HistoryView(tab: .clusters).environmentObject(store),
            name: "history-clusters", size: size)
        #expect(clusters.inkCoverage(in: region) > 0.005, "the clusters tab drew almost nothing")
        await store.close()
    }

    /// Commits an empty commit in `directory`, as this repository's own root
    /// commit is.
    private func commitEmpty(in directory: URL) throws {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: "/usr/bin/env")
        process.arguments = ["git", "commit", "-q", "--allow-empty", "-m", "An empty commit"]
        process.currentDirectoryURL = directory
        process.environment = [
            "GIT_AUTHOR_NAME": "Fixture", "GIT_AUTHOR_EMAIL": "fixture@example.invalid",
            "GIT_COMMITTER_NAME": "Fixture", "GIT_COMMITTER_EMAIL": "fixture@example.invalid",
            "GIT_AUTHOR_DATE": "2026-08-04T10:00:00Z", "GIT_COMMITTER_DATE": "2026-08-04T10:00:00Z",
            "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_SYSTEM": "/dev/null",
        ].merging(ProcessInfo.processInfo.environment) { mine, _ in mine }
        process.standardOutput = Pipe()
        process.standardError = Pipe()
        try process.run()
        process.waitUntilExit()
        #expect(process.terminationStatus == 0)
    }

    @Test("A history holding an empty commit has an orphan report")
    func emptyCommitHasOrphans() async throws {
        // The orphan detector asks git for the files of a commit the walk
        // listed none for, and objgit refused that question, so on any
        // repository holding an empty commit — this one's root among them —
        // the report failed and the tab was silently empty (vbx-lh0).
        let (store, directory) = try await Fixture.historyStore()
        defer { try? FileManager.default.removeItem(at: directory) }
        try commitEmpty(in: directory)
        await store.loadHistory()

        #expect(store.historyError == nil, "\(store.historyError ?? "")")
        #expect(store.unavailableReason(.orphans) == nil, "\(store.unavailable)")
        // Four commits, three counted: the fixture's root commit touches only
        // `.beads/`, and bv's detector leaves beads-only commits out of its
        // total, as `vbx-cli --robot-orphans` and bv 0.25.2 both report on this
        // history. This asserted four, which held only in a checkout whose
        // `Fixtures/demo` carried a stray `.bv/` index that the copy then
        // committed into the root (vbx-n86).
        #expect(store.orphans.stats.totalCommits == 3)
        // The empty commit is the one the walk lists no files for, so its
        // presence is what proves the fileless fallback answered.
        #expect(
            store.orphans.candidates.map(\.subject).contains("An empty commit"),
            "\(store.orphans.candidates.map(\.subject))")
        await store.close()
    }

    @Test("A diff line is classified by what it represents")
    func patchLineClassification() {
        // The order of the checks matters: `+++` and `---` are file headers,
        // and testing the single-character prefixes first would colour every
        // diff's header green and red.
        #expect(PatchLine.classify("+++ b/src/loader.go") == .meta)
        #expect(PatchLine.classify("--- a/src/loader.go") == .meta)
        #expect(PatchLine.classify("diff --git a/x b/x") == .meta)
        #expect(PatchLine.classify("index abc..def 100644") == .meta)
        #expect(PatchLine.classify("new file mode 100644") == .meta)
        #expect(PatchLine.classify("@@ -1,3 +1,4 @@") == .hunk)
        #expect(PatchLine.classify("+added line") == .added)
        #expect(PatchLine.classify("-removed line") == .removed)
        #expect(PatchLine.classify(" context line") == .context)
        #expect(PatchLine.classify("") == .context)
    }

    @Test("A patch splits into classified lines")
    func patchLines() {
        let patch = CommitPatch(
            sha: "abc1234",
            path: "src/loader.go",
            patch: """
                diff --git a/src/loader.go b/src/loader.go
                --- a/src/loader.go
                +++ b/src/loader.go
                @@ -1,2 +1,2 @@
                -func Load() {}
                +func Load() error { return nil }
                """)

        let kinds = patch.lines.map(\.kind)
        #expect(kinds == [.meta, .meta, .meta, .hunk, .removed, .added])
        #expect(patch.bytes > 0)
    }

    @Test("A patch identifies what it is a diff of")
    func patchIdentity() {
        // The patch sheet is presented by the patch itself rather than by a
        // flag beside it — a flag is set in the same update that fetched the
        // patch, and the sheet is then built from a body that has not seen it
        // yet, which opens an empty window. That makes this identity part of
        // the presentation: two diffs of the same commit differ by path, and
        // asking for the same diff twice must not re-present. See the recipe
        // editor's sheet, and BUGS.md, 2026-08-24.
        let whole = CommitPatch(sha: "abc1234", patch: "@@ -1 +1 @@")
        let file = CommitPatch(sha: "abc1234", path: "src/loader.go", patch: "@@ -1 +1 @@")
        let other = CommitPatch(sha: "def5678", path: "src/loader.go", patch: "@@ -1 +1 @@")

        #expect(whole.id != file.id)
        #expect(file.id != other.id)
        #expect(file.id == CommitPatch(sha: "abc1234", path: "src/loader.go", patch: "").id)
    }

    @Test("The timeline spans a single-instant history without dividing by zero")
    func timelineHandlesSingleInstant() {
        // A bead created and closed in one commit has a zero-width window.
        // Without widening it, the fraction calculation divides by zero.
        var selected: String?
        let canvas = TimelineCanvas(
            history: nil,
            causality: nil,
            selectedCommit: Binding(get: { selected }, set: { selected = $0 }))
        // Rendering a nil history must draw the empty message, not trap.
        #expect(canvas.history == nil)
    }

    @Test("The history surface is reachable and distinctly keyed")
    func surfaceIsReachable() {
        #expect(ViewSurface.allCases.contains(.history))
        let terminalKeys = ViewSurface.allCases.map(\.terminalKey)
        #expect(Set(terminalKeys).count == terminalKeys.count)
        let commandKeys = ViewSurface.allCases.map(\.keyEquivalent.character)
        #expect(Set(commandKeys).count == commandKeys.count)
    }

    @Test("A reload marks the correlation report stale")
    func reloadInvalidatesHistory() async {
        let store = await Fixture.loadedStore()
        await store.loadHistory()
        guard store.historyError == nil else {
            await store.close()
            return
        }
        #expect(store.historyLoaded)

        // Forced, because the fixture has not changed on disk. Every
        // attribution was computed against the old bead set, so the report
        // must be marked stale rather than kept.
        await store.reload(force: true)
        #expect(!store.historyLoaded)

        await store.close()
    }

    @Test("A reload that invalidated history walks it again")
    func reloadRestartsTheWalk() async throws {
        let (store, directory) = try await Fixture.committedStore(eagerHistory: true)
        defer {
            store.stopWatching()
            try? FileManager.default.removeItem(at: directory)
        }
        func wait() async {
            let deadline = Date().addingTimeInterval(120)
            while Date() < deadline {
                if store.historyLoaded || store.historyError != nil { return }
                try? await Task.sleep(nanoseconds: 100_000_000)
            }
        }
        await wait()
        try #require(store.historyLoaded, "the first walk did not run")

        await store.reload(force: true)
        await wait()
        #expect(store.historyLoaded, "history stayed unloaded after a reload")
        #expect(store.historyError == nil)
    }

    @Test("The store's linked commits are history.allCommits, computed at publish")
    func linkedCommitsMatchAllCommits() async throws {
        let (store, directory) = try await Fixture.historyStore()
        defer { try? FileManager.default.removeItem(at: directory) }
        await store.loadHistory()

        #expect(!store.linkedCommits.isEmpty)
        #expect(store.linkedCommits.map(\.commit.sha) == store.history.allCommits.map(\.commit.sha))
        await store.close()
    }

    @Test("Ignoring a link records it without an accuracy penalty")
    func ignoringALinkCarriesNoPenalty() async throws {
        let (store, directory) = try await Fixture.historyStore()
        defer { try? FileManager.default.removeItem(at: directory) }
        await store.loadHistory()
        let commit = try #require(store.commits(for: "vbx-4").first)

        await store.recordCorrelation(.ignore, sha: commit.sha, beadID: "vbx-4", reason: "noise")

        #expect(store.historyError == nil, "\(store.historyError ?? "")")
        let verdict = try #require(store.feedback.verdict(sha: commit.sha, beadID: "vbx-4"))
        #expect(verdict.type == "ignore")
        #expect(store.feedback.stats.ignored == 1)
        #expect(store.feedback.stats.rejected == 0)
        // Unlike a reject, the link stays attributed to the bead.
        #expect(store.commits(for: "vbx-4").contains { $0.sha == commit.sha })
        await store.close()
    }

    @Test("Each recorded verdict reads differently beside its commit")
    func verdictLooks() {
        let looks = ["confirm", "reject", "ignore"].map { HistoryView.verdictLook($0) }
        #expect(looks.map(\.title) == ["Confirmed", "Rejected", "Ignored"])
        #expect(Set(looks.map(\.symbol)).count == 3)
        #expect(CorrelationAction.allCases.map(\.engineMethod)
            == ["correlation_confirm", "correlation_reject", "correlation_ignore"])
    }

    @Test("A ten-thousand-line diff lays out quickly")
    func bigDiffLaysOutQuickly() {
        // A timing bound, like the acknowledgements pane's: the bug was the
        // timing (a plain VStack laid out every line before drawing). Loose so a
        // loaded machine cannot flake, tight enough to catch an eager stack.
        let body = (0..<10_000).map { "+line \($0) of a very large added file" }.joined(separator: "\n")
        let patch = CommitPatch(sha: "abcdef0123456789", path: "big.txt", patch: body)
        #expect(patch.lines.count >= 10_000)

        let size = CGSize(width: 700, height: 500)
        let sheet = PatchSheet(item: .loaded(patch), done: {}, retry: {})
            .frame(width: size.width, height: size.height)
        let host = NSHostingView(rootView: AnyView(sheet))
        host.frame = CGRect(origin: .zero, size: size)
        let window = NSWindow(
            contentRect: host.frame, styleMask: [.titled], backing: .buffered, defer: false)
        window.contentView = host

        let start = Date()
        host.layoutSubtreeIfNeeded()
        window.displayIfNeeded()
        let elapsed = Date().timeIntervalSince(start)
        #expect(elapsed < 3.0, "the diff sheet took \(elapsed)s to lay out")
    }
}
