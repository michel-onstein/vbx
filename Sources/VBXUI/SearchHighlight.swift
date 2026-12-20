import AppKit
import SwiftUI
import VBXCore

/// Draws the toolbar search's matches where a bead's text is shown.
///
/// The ranges come from ``IssueQuery/matchRanges(in:query:subsequence:)`` —
/// the filter's own matching rule — never from a second copy here, so what is
/// highlighted is exactly why the row matched. An empty query highlights
/// nothing, which is how clearing the search clears every highlight.
enum SearchHighlight {
    /// The system's find-highlight yellow, softened so text on it stays legible
    /// in either appearance.
    static let nsColor = NSColor.findHighlightColor.withAlphaComponent(0.6)
    static let color = Color(nsColor: nsColor)

    /// `text` with its matches marked, for a SwiftUI `Text`.
    static func attributed(_ text: String, query: String) -> AttributedString {
        var attributed = AttributedString(text)
        for range in IssueQuery.matchRanges(in: text, query: query) {
            guard let r = Range(range, in: attributed) else { continue }
            attributed[r].backgroundColor = color
        }
        return attributed
    }

    /// A `Text` of `text` with its matches marked.
    static func text(_ text: String, query: String) -> Text {
        Text(attributed(text, query: query))
    }

    /// `text` with its matches marked, for an `NSTextField`: the field's own
    /// font and tail truncation carried into the attributes, because an
    /// attributed value replaces both.
    static func nsAttributed(_ text: String, query: String, font: NSFont?) -> NSAttributedString {
        let paragraph = NSMutableParagraphStyle()
        paragraph.lineBreakMode = .byTruncatingTail
        var base: [NSAttributedString.Key: Any] = [
            .foregroundColor: NSColor.labelColor, .paragraphStyle: paragraph,
        ]
        if let font { base[.font] = font }
        let attributed = NSMutableAttributedString(string: text, attributes: base)
        for range in IssueQuery.matchRanges(in: text, query: query) {
            attributed.addAttribute(.backgroundColor, value: nsColor, range: NSRange(range, in: text))
        }
        return attributed
    }
}
