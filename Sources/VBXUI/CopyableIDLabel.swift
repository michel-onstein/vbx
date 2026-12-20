import SwiftUI
import VBXAppCore
import VBXCore

/// The bead id in the inspector header, with a copy button that appears while
/// the pointer is over the row.
///
/// The button is always laid out and only its opacity changes, so the row's
/// height and the id's position do not move when it appears.
struct CopyableIDLabel: View {
    let id: Issue.ID
    let store: ProjectStore

    @State private var hovering = false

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
            } label: {
                Image(systemName: "doc.on.doc").font(.caption)
            }
            .buttonStyle(.borderless)
            .foregroundStyle(.secondary)
            .help("Copy ID")
            .accessibilityLabel("Copy ID")
            .opacity(hovering ? 1 : 0)
        }
        .contentShape(Rectangle())
        .onHover { hovering = $0 }
    }
}
