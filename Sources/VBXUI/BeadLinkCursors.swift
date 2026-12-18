import AppKit
import SwiftUI
import VBXCore

/// Gives linked bead ids a pointing-hand cursor and a tooltip.
///
/// ## Why this is not just an attribute
///
/// ``MarkdownText`` sets `appKit.cursor` and `appKit.toolTip` on each linked
/// range, and neither survives: SwiftUI carries `.link`, colour and underline
/// to the screen and drops both hover affordances — so the click works, the
/// styling works, and the pointer and tooltip silently do not.
/// `.pointerStyle(.link)` would be the modern spelling, but it is macOS 15,
/// and it applies to a whole `Text` rather than to the id inside it.
///
/// ## Why the overlay lays the text out itself
///
/// Up to macOS 26 this overlay found SwiftUI's private backing `NSTextField`
/// and asked it where the links were. macOS 27 draws selectable text itself,
/// behind an `AppKitTextInteractionView` with no field and no public route to
/// its layout, so that search found nothing and the cursor died quietly — a
/// fail-soft over a private detail is a silent regression waiting for an OS
/// release (`vbx-20f`;
/// BUGS.md, 2026-12-18).
///
/// So the overlay is handed the very attributed string its `Text` renders,
/// with the fonts resolved to AppKit, and lays it out with `NSLayoutManager`
/// at its own width — which is the `Text`'s width, because it is an overlay on
/// that `Text`. Nothing is looked up in a view tree it does not own, so no OS
/// release can take the rects away without the tests noticing.
///
/// It **never intercepts a click**, or it would break the link it exists to
/// advertise, along with text selection.
struct BeadLinkCursors: NSViewRepresentable {
    /// The prose as its `Text` renders it, fonts resolved (see
    /// ``ProseFont/attributed(_:)``).
    let text: NSAttributedString
    /// Titles by bead id, for the tooltip.
    let beadTitles: [String: String]

    func makeNSView(context: Context) -> BeadLinkCursorView {
        let view = BeadLinkCursorView()
        view.text = text
        view.beadTitles = beadTitles
        return view
    }

    func updateNSView(_ view: BeadLinkCursorView, context: Context) {
        view.text = text
        view.beadTitles = beadTitles
        view.refresh()
    }
}

/// Holds the cursor and tooltip rects for one run of linked prose.
final class BeadLinkCursorView: NSView {

    /// One linked id on screen.
    struct LinkRect: Equatable {
        let rect: NSRect
        let bead: String
    }

    var text = NSAttributedString()
    var beadTitles: [String: String] = [:]
    private(set) var linkRects: [LinkRect] = []

    override var isFlipped: Bool { true }

    /// Never takes a click. The link underneath must stay clickable and the
    /// text selectable; this view exists only to own cursor and tooltip rects.
    override func hitTest(_ point: NSPoint) -> NSView? { nil }

    override func layout() {
        super.layout()
        refresh()
    }

    func refresh() {
        let found = Self.layout(text, width: bounds.width).links
        guard found != linkRects else { return }
        linkRects = found
        window?.invalidateCursorRects(for: self)
        removeAllToolTips()
        for link in linkRects {
            if let title = beadTitles[link.bead] {
                addToolTip(link.rect, owner: title as NSString, userData: nil)
            }
        }
    }

    override func resetCursorRects() {
        super.resetCursorRects()
        for link in linkRects {
            addCursorRect(link.rect, cursor: .pointingHand)
        }
    }

    /// Where the linked ids fall when `text` is wrapped at `width`, and how
    /// tall the whole text is.
    ///
    /// The height is not used to draw anything: it is what lets a test prove
    /// this layout and SwiftUI's agree, by comparing it with the height SwiftUI
    /// gave the `Text`. Laid out through `NSLayoutManager` rather than measured
    /// with string widths, because prose wraps.
    static func layout(_ text: NSAttributedString, width: CGFloat) -> (links: [LinkRect], height: CGFloat) {
        guard text.length > 0, width > 0 else { return ([], 0) }

        let storage = NSTextStorage(attributedString: text)
        let manager = NSLayoutManager()
        // The overlay is exactly as wide as the `Text`, and every line SwiftUI
        // drew fits inside that. A sliver of slack keeps a line that fills it
        // to the pixel from wrapping here on a rounding difference; it cannot
        // pull the next word up, which already failed to fit in the wider
        // width SwiftUI was offered.
        let container = NSTextContainer(size: CGSize(width: width + 1, height: .greatestFiniteMagnitude))
        container.lineFragmentPadding = 0
        manager.addTextContainer(container)
        storage.addLayoutManager(manager)
        manager.ensureLayout(for: container)

        var links: [LinkRect] = []
        text.enumerateAttribute(.link, in: NSRange(location: 0, length: text.length)) { value, range, _ in
            guard let bead = beadID(from: value) else { return }
            let glyphs = manager.glyphRange(forCharacterRange: range, actualCharacterRange: nil)
            manager.enumerateEnclosingRects(
                forGlyphRange: glyphs,
                withinSelectedGlyphRange: NSRange(location: NSNotFound, length: 0),
                in: container
            ) { rect, _ in
                links.append(LinkRect(rect: rect, bead: bead))
            }
        }
        return (links, manager.usedRect(for: container).height)
    }

    /// The bead an attribute value names, if it names one.
    private static func beadID(from value: Any?) -> String? {
        switch value {
        case let url as URL: return BeadURL.bead(in: url)
        case let string as String: return URL(string: string).flatMap(BeadURL.bead(in:))
        default: return nil
        }
    }
}

/// A font ``MarkdownText`` can name to SwiftUI and to AppKit alike.
///
/// The link overlay has to lay the prose out the way SwiftUI does, and a
/// SwiftUI `Font` cannot be turned into an `NSFont`. So prose fonts are named
/// by text style and weight, which both frameworks resolve to the same system
/// font.
struct ProseFont: Equatable {
    enum Weight: Equatable { case regular, semibold }

    var style: Font.TextStyle
    var weight: Weight = .regular

    var swiftUI: Font {
        let font = Font.system(style)
        return weight == .semibold ? font.weight(.semibold) : font
    }

    var appKit: NSFont {
        let base = NSFont.preferredFont(forTextStyle: Self.appKitStyle(style))
        guard weight == .semibold else { return base }
        return NSFont.systemFont(ofSize: base.pointSize, weight: .semibold)
    }

    /// `text` with every run's font resolved as SwiftUI would draw it: the
    /// base font, bold or italic for emphasis, monospaced for inline code.
    /// Built run by run so offsets are UTF-16, as `NSAttributedString`'s are.
    func attributed(_ text: AttributedString) -> NSAttributedString {
        let base = appKit
        let result = NSMutableAttributedString()
        for run in text.runs {
            var font = base
            let intent = run.inlinePresentationIntent ?? []
            if intent.contains(.code) {
                font = NSFont.monospacedSystemFont(ofSize: base.pointSize, weight: .regular)
            }
            var traits: NSFontDescriptor.SymbolicTraits = []
            if intent.contains(.stronglyEmphasized) { traits.insert(.bold) }
            if intent.contains(.emphasized) { traits.insert(.italic) }
            if !traits.isEmpty {
                let descriptor = font.fontDescriptor.withSymbolicTraits(
                    font.fontDescriptor.symbolicTraits.union(traits))
                font = NSFont(descriptor: descriptor, size: font.pointSize) ?? font
            }
            var attributes: [NSAttributedString.Key: Any] = [.font: font]
            if let link = run.link { attributes[.link] = link }
            result.append(NSAttributedString(
                string: String(text[run.range].characters), attributes: attributes))
        }
        return result
    }

    private static func appKitStyle(_ style: Font.TextStyle) -> NSFont.TextStyle {
        switch style {
        case .largeTitle: .largeTitle
        case .title: .title1
        case .title2: .title2
        case .title3: .title3
        case .headline: .headline
        case .subheadline: .subheadline
        case .callout: .callout
        case .footnote: .footnote
        case .caption: .caption1
        case .caption2: .caption2
        default: .body
        }
    }
}
