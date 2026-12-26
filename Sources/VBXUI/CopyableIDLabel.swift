import AppKit
import SwiftUI
import VBXAppCore
import VBXCore

/// The bead id in the inspector header, with a copy button right of it.
///
/// The button is always drawn, in the secondary colour, brightening to the
/// primary one under the pointer. A hover-only button went unfound (vbx-mzng).
/// After a copy the symbol swaps to a checkmark for ``confirmationDuration``,
/// so a click visibly did something.
struct CopyableIDLabel: View {
    let id: Issue.ID
    let store: ProjectStore

    /// Shown for a moment after a copy.
    @State private var copied = false
    @State private var hovering = false
    @State private var resetTask: Task<Void, Never>?

    /// How long the checkmark stays.
    static let confirmationDuration: Duration = .seconds(1)

    /// The symbol the button draws: the copy glyph, or the checkmark once copied.
    static func symbol(copied: Bool) -> String {
        copied ? "checkmark" : "doc.on.doc"
    }

    /// What clicking the button does: the bare id onto the general pasteboard,
    /// through the same path as the list's Copy ID. Returns what was written.
    @discardableResult
    static func copy(_ id: Issue.ID, in store: ProjectStore) -> String? {
        store.copyIDs([id])
    }

    var body: some View {
        HStack(spacing: 4) {
            Text(id).font(.caption.monospaced()).foregroundStyle(.secondary)
            Button {
                Self.copy(id, in: store)
                copied = true
                resetTask?.cancel()
                resetTask = Task {
                    try? await Task.sleep(for: Self.confirmationDuration)
                    if !Task.isCancelled { copied = false }
                }
            } label: {
                Image(systemName: Self.symbol(copied: copied)).font(.caption)
            }
            .buttonStyle(.borderless)
            .foregroundStyle(hovering || copied ? .primary : .secondary)
            .help("Copy ID")
            .accessibilityLabel("Copy ID")
            .onHover { inside in
                hovering = inside
                if inside { NSCursor.pointingHand.push() } else { NSCursor.pop() }
            }
            .onDisappear {
                resetTask?.cancel()
                if hovering { NSCursor.pop(); hovering = false }
            }
        }
    }
}
