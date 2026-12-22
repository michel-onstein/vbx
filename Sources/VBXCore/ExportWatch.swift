import Foundation

/// What `vbx-cli --export-pages --watch-export` watches: the files the
/// workspace was read from, polled for a change in modification time, size
/// or existence. A directory stands for its immediate children.
///
/// Polling rather than FSEvents keeps the loop a plain `while` in a
/// command-line tool with no run loop, and a beads file changes at human
/// speed. bv debounces its watcher by 500 ms; the CLI polls at that interval,
/// so a burst of writes inside one interval re-exports once.
public struct ExportWatch {
    /// One watched path's fingerprint: nil while it does not exist.
    struct Stamp: Equatable {
        var modified: Date
        var size: Int
    }

    public let paths: [String]
    private var stamps: [String: Stamp?]

    public init(paths: [String]) {
        self.paths = Array(Set(paths.filter { !$0.isEmpty })).sorted()
        stamps = Self.read(self.paths)
    }

    /// True once per change since the last call (or since `init`).
    public mutating func changed() -> Bool {
        let now = Self.read(paths)
        defer { stamps = now }
        return now != stamps
    }

    private static func read(_ paths: [String]) -> [String: Stamp?] {
        var out: [String: Stamp?] = [:]
        let files = FileManager.default
        for path in paths {
            out[path] = stamp(path)
            var isDirectory: ObjCBool = false
            guard files.fileExists(atPath: path, isDirectory: &isDirectory), isDirectory.boolValue,
                let children = try? files.contentsOfDirectory(atPath: path)
            else { continue }
            for child in children {
                let full = (path as NSString).appendingPathComponent(child)
                out[full] = stamp(full)
            }
        }
        return out
    }

    private static func stamp(_ path: String) -> Stamp? {
        guard let attributes = try? FileManager.default.attributesOfItem(atPath: path) else { return nil }
        return Stamp(
            modified: attributes[.modificationDate] as? Date ?? .distantPast,
            size: (attributes[.size] as? NSNumber)?.intValue ?? 0)
    }
}
