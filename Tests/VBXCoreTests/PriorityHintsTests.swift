import Foundation
import Testing

@testable import VBXCore

@Suite("Priority hints")
struct PriorityHintsTests {
    private func decode(_ json: String) throws -> PriorityHints {
        try JSONDecoder().decode(PriorityHints.self, from: Data(json.utf8))
    }

    @Test("Reads bv's recommendations, direction and suggested priority as the engine sent them")
    func decodesEngineShape() throws {
        let hints = try decode(
            """
            {"recommendations":[
              {"issue_id":"a","title":"A","current_priority":3,"suggested_priority":1,
               "confidence":0.8,"direction":"increase","reasoning":["why"]},
              {"issue_id":"b","title":"B","current_priority":0,"suggested_priority":2,
               "confidence":0.7,"direction":"decrease"},
              {"issue_id":"c","title":"C","current_priority":1,"suggested_priority":1,
               "confidence":0.5,"direction":"none"}]}
            """)
        #expect(hints.recommendations.count == 3)
        #expect(hints.recommendations[0].suggestedPriority == 1)
        #expect(hints.recommendations[0].reasoning == ["why"])
        #expect(hints.recommendations[1].direction == .decrease)
    }

    @Test("The overlay keeps only the hints that ask for a change")
    func changesExcludeNone() throws {
        let hints = try decode(
            """
            {"recommendations":[
              {"issue_id":"a","direction":"increase"},{"issue_id":"c","direction":"none"}]}
            """)
        #expect(Set(hints.changes.keys) == ["a"])
    }

    @Test("A direction this build does not know is kept as unchanged, not dropped")
    func unknownDirectionIsKept() throws {
        let hints = try decode(#"{"recommendations":[{"issue_id":"a","direction":"sideways"}]}"#)
        #expect(hints.recommendations.count == 1)
        #expect(hints.recommendations[0].direction == .unchanged)
    }

    @Test("A report with no recommendations decodes as empty")
    func emptyReport() throws {
        #expect(try decode("{}").recommendations.isEmpty)
    }
}
