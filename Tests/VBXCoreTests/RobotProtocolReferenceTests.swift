import Foundation
import Testing

@testable import VBXCore

/// `robotCommands` in vbx-cli's `main.swift`, read as source: the table is in an
/// executable target the tests cannot link.
private func cliCommands() throws -> [RobotCommandCatalog.Entry] {
    var url = URL(fileURLWithPath: #filePath)
    for _ in 0..<3 { url.deleteLastPathComponent() }
    let source = try String(
        contentsOf: url.appendingPathComponent("Sources/vbx-cli/main.swift"), encoding: .utf8)
    let start = try #require(source.range(of: "let robotCommands: [RobotCommand] = ["))
    let end = try #require(source.range(of: "\n]\n", range: start.upperBound..<source.endIndex))
    let table = String(source[start.upperBound..<end.lowerBound])
    let pattern = try NSRegularExpression(
        pattern: #"RobotCommand\(\s*"([^"]+)",\s*method:\s*"[^"]+",\s*summary:\s*"((?:[^"\\]|\\.)*)""#)
    let range = NSRange(table.startIndex..., in: table)
    let found = pattern.matches(in: table, range: range).map { match -> RobotCommandCatalog.Entry in
        let flag = String(table[Range(match.range(at: 1), in: table)!])
        let summary = String(table[Range(match.range(at: 2), in: table)!])
        return .init(flag: flag, summary: summary)
    }
    // Every `RobotCommand(` must have been read, or the pattern has drifted.
    #expect(found.count == table.components(separatedBy: "RobotCommand(").count - 1)
    return found.sorted { $0.flag < $1.flag }
}

@Test("The reference's commands are exactly vbx-cli's robotCommands")
func catalogMatchesCLI() throws {
    #expect(try cliCommands() == RobotCommandCatalog.all)
}

@Test("The reference lists every command and every documented flag")
func referenceCoversTables() {
    let sections = RobotProtocolReference.sections
    let commands = sections.first { $0.title == "Commands" }?.lines.joined(separator: "\n") ?? ""
    for entry in RobotCommandCatalog.all {
        #expect(commands.contains("--" + entry.flag))
        #expect(commands.contains(entry.summary))
    }
    let text = sections.flatMap(\.lines).joined(separator: "\n")
    for spec in FlagSpecs.all where spec.usage != nil {
        #expect(text.contains(spec.usage!), "missing \(spec.name)")
    }
    #expect(sections.allSatisfy { !$0.lines.isEmpty })
}
