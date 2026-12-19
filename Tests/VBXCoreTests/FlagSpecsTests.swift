import Foundation
import Testing

@testable import VBXCore

@Test("--flag=value is split in one place, on the first equals sign only")
func flagSplit() {
    #expect(FlagSpecs.split("--format=toon") == (name: "--format", inline: "toon"))
    #expect(FlagSpecs.split("--export-template=").inline == "")
    #expect(FlagSpecs.split("--id-pattern=a=b").inline == "a=b")
    #expect(FlagSpecs.split("--path").inline == nil)
    #expect(FlagSpecs.split("-f").inline == nil)
}

@Test("A flag is found by its name and by each of its aliases")
func flagLookup() {
    #expect(FlagSpecs.spec(forArgument: "--revision")?.name == "as-of")
    #expect(FlagSpecs.spec(forArgument: "-f")?.name == "format")
    #expect(FlagSpecs.spec(forArgument: "-h")?.name == "help")
    #expect(FlagSpecs.spec(forArgument: "--nonsense") == nil)
}

@Test("Every flag is declared once, spellings included")
func flagNamesUnique() {
    let spellings = FlagSpecs.all.flatMap(\.spellings)
    #expect(Set(spellings).count == spellings.count)
}

@Test("A number a flag cannot parse is cobra's line with exit 1, never a default")
func numberRefused() throws {
    let integer = try #require(FlagSpecs.spec(named: "history-limit"))
    #expect(try integer.parse("7") == .int(7))
    do {
        _ = try integer.parse("x")
        Issue.record("accepted a non-number")
    } catch let failure as FlagFailure {
        #expect(failure.status == 1)
        #expect(failure.bare)
        #expect(failure.message
            == "invalid argument \"x\" for \"--history-limit\" flag: must be an integer")
    }
    let overflow = try #require(FlagSpecs.spec(named: "search-limit"))
    // pflag 1.1 says the same for an overflow as for text.
    do {
        _ = try overflow.parse("99999999999999999999")
        Issue.record("accepted an overflow")
    } catch let failure as FlagFailure {
        #expect(failure.message
            == "invalid argument \"99999999999999999999\" for \"--search-limit\" flag: must be an integer")
    }
    let double = try #require(FlagSpecs.spec(named: "min-confidence"))
    #expect(try double.parse("0.5") == .double(0.5))
    do {
        _ = try double.parse("half")
        Issue.record("accepted text")
    } catch let failure as FlagFailure {
        #expect(failure.message
            == "invalid argument \"half\" for \"--min-confidence\" flag: must be a number")
    }
}

@Test("Every numeric flag in the table refuses text, through the one parser")
func everyNumericFlagRefuses() {
    for spec in FlagSpecs.all where spec.kind == .int || spec.kind == .double {
        #expect(throws: FlagFailure.self, "--\(spec.name)") { try spec.parse("not-a-number") }
    }
}

@Test("--related-min-relevance takes a percent or a fraction")
func percentOrFraction() throws {
    let spec = try #require(FlagSpecs.spec(named: "related-min-relevance"))
    #expect(try spec.parse("40") == .int(40))
    #expect(try spec.parse("0.5") == .int(50))
    #expect(throws: FlagFailure.self) { try spec.parse("101") }
    #expect(throws: FlagFailure.self) { try spec.parse("1.5") }
}

@Test("Lists, lowercasing and switches parse as declared")
func otherKinds() throws {
    #expect(try #require(FlagSpecs.spec(named: "files")).parse("a,b") == .list(["a", "b"]))
    #expect(try #require(FlagSpecs.spec(named: "format")).parse("TOON") == .string("toon"))
    let toggle = try #require(FlagSpecs.spec(named: "export-include-graph"))
    #expect(try toggle.parse("false") == .bool(false))
    #expect(throws: FlagFailure.self) { try toggle.parse("maybe") }
}

@Test("The request keys are those the engine reads")
func requestKeys() {
    func key(_ name: String) -> String? { FlagSpecs.spec(named: name)?.requestKey }
    #expect(key("robot-min-confidence") == "min_confidence")
    #expect(key("suggest-type") == "type")
    #expect(key("alert-label") == "alert_label")
    #expect(key("file") == "path")
    #expect(key("forecast-agents") == "agents")
    #expect(key("path") == nil)
}

@Test("--help lines come from the table, in the 21-column gutter")
func helpFromTable() {
    #expect(FlagSpecs.helpLines(["path"]) == [
        "  --path PATH          Folder, .beads directory, data file or workspace.yaml",
    ])
    #expect(FlagSpecs.helpLines(["no-hooks"]).count == 3)
    #expect(FlagSpecs.helpLines(["no-hooks"])[1].hasPrefix(String(repeating: " ", count: 23)))
}

// bv v0.27.0 (vbx-987b.1.5): the hook approval reaches the engine under its
// own request keys, and --hook-env may be given more than once.
@Test("--trust-hooks and --hook-env are declared once, with their request keys")
func hookTrustFlags() {
    #expect(FlagSpecs.spec(named: "trust-hooks")?.requestKey == "trust_hooks")
    #expect(FlagSpecs.spec(named: "trust-hooks")?.kind == .string)
    #expect(FlagSpecs.spec(named: "hook-env")?.requestKey == "hook_env")
    #expect(FlagSpecs.spec(named: "hook-env")?.kind == .repeated)
}
