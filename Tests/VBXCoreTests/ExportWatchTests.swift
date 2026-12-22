import Foundation
import Testing
import VBXCore

/// `changed()` is mutating, which `#expect` cannot call inside its
/// expansion.
private func changes(_ watch: inout ExportWatch) -> Bool { watch.changed() }

// vbx-88l0: --watch-export re-exports when a file the workspace was read
// from changes, and only then.
@Suite("Export watch")
struct ExportWatchTests {
    private func scratch() throws -> URL {
        let dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("vbx-export-watch-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        return dir
    }

    @Test("A file's edit, creation and removal are each one change")
    func fileChanges() throws {
        let dir = try scratch()
        defer { try? FileManager.default.removeItem(at: dir) }
        let file = dir.appendingPathComponent("issues.jsonl")
        try Data("{}\n".utf8).write(to: file)
        var watch = ExportWatch(paths: [file.path])
        #expect(!changes(&watch))

        try Data("{}\n{}\n".utf8).write(to: file)
        #expect(changes(&watch))
        #expect(!changes(&watch), "a change is reported once")

        try FileManager.default.removeItem(at: file)
        #expect(changes(&watch))
        try Data("{}\n".utf8).write(to: file)
        #expect(changes(&watch))
    }

    @Test("A watched directory stands for its children")
    func directoryChildren() throws {
        let dir = try scratch()
        defer { try? FileManager.default.removeItem(at: dir) }
        var watch = ExportWatch(paths: [dir.path, "", dir.path])
        #expect(watch.paths == [dir.path])
        #expect(!changes(&watch))
        try Data("x".utf8).write(to: dir.appendingPathComponent("beads.db"))
        #expect(changes(&watch))
        #expect(!changes(&watch))
    }
}
