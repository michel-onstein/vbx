import Foundation
import Testing

@testable import VBXCore

private typealias Bead = VBXCore.Issue

// vbx-fb7q: bv's timestamps are not pointers, so a record without one is emitted
// as Go's zero time. That is "never set" and decodes as absent, not year 1.

private func decode(_ json: String) throws -> Bead {
    let decoder = JSONDecoder()
    decoder.dateDecodingStrategy = .iso8601
    return try decoder.decode(Bead.self, from: Data(json.utf8))
}

@Test("Go's zero time decodes as an absent date and no edit token, and the record survives")
func zeroTimeIsAbsent() throws {
    let bead = try decode(
        #"""
        {"id":"x","title":"T","status":"open",
         "created_at":"0001-01-01T00:00:00Z","updated_at":"0001-01-01T00:00:00Z",
         "comments":[{"id":1,"issue_id":"x","author":"a","text":"t","created_at":"0001-01-01T00:00:00Z"}],
         "dependencies":[{"issue_id":"x","depends_on_id":"y","type":"blocks","created_at":"0001-01-01T00:00:00Z"}]}
        """#)
    #expect(bead.id == "x")
    #expect(bead.createdAt == nil)
    #expect(bead.updatedAt == nil)
    #expect(bead.updatedAtStamp == nil)
    #expect(bead.comments.first?.createdAt == nil)
    #expect(bead.dependencies.first?.createdAt == nil)
}

@Test("A real date still decodes, with its stamp")
func realDateStillDecodes() throws {
    let bead = try decode(
        #"{"id":"x","title":"T","status":"open","created_at":"2026-08-01T09:00:00Z","updated_at":"2026-08-02T09:00:00Z"}"#)
    #expect(bead.createdAt != nil)
    #expect(bead.updatedAt != nil)
    #expect(bead.updatedAtStamp == "2026-08-02T09:00:00Z")
}
