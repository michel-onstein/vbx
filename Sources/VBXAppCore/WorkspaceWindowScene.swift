import Foundation

/// The rules behind a workspace window's scene value.
///
/// The workspace `WindowGroup` is keyed on a `String`, and that value does
/// three jobs: it is what state restoration reopens, it is what
/// `openWindow(value:)` matches to raise a window already showing a
/// workspace, and — through the binding the window holds — it is the window's
/// own record of which workspace it shows. All three are wrong the moment the
/// value and the workspace on screen disagree, so the rules live here, where a
/// test can reach them, rather than inline in the scene (vbx-500).
///
/// A value is one of three things:
///
/// - **nil** — the window SwiftUI makes on a launch with nothing to restore,
///   or on a Dock click with no window open. It opens whatever launch
///   discovery lands on.
/// - **an absolute path** — a restored window, or one raised from Recent
///   Workspaces or a Spotlight hand-off. It reopens that workspace.
/// - **a New Window token** — File ▸ New Window. A window with no workspace
///   yet, which presents the open panel itself.
public enum WorkspaceWindowScene {

    /// What a window does when it first appears.
    public enum Launch: Equatable, Sendable {
        /// Run launch discovery: argument, environment, recents, directory.
        case discover
        /// Reopen this workspace, quietly if it has since gone.
        case restore(String)
        /// Open nothing, and present the open panel.
        case choose
    }

    /// The prefix every New Window token carries.
    ///
    /// Never an absolute path, so a token cannot be mistaken for a workspace.
    static let newWindowPrefix = "vbx-new-window:"

    /// A fresh scene value for File ▸ New Window.
    ///
    /// Unique per call rather than one shared constant: `openWindow(value:)`
    /// *raises* a window whose value matches, so a constant would make a
    /// second ⌘N bring back the first empty window instead of opening another.
    /// And not `openWindow(id:)` alone, which hands the window a nil value —
    /// indistinguishable from the launch window, so New Window reopened the
    /// most recent workspace instead of offering a choice.
    public static func newWindowValue() -> String {
        newWindowPrefix + UUID().uuidString
    }

    /// What a window with this scene value does on appearing.
    public static func launch(for value: String?) -> Launch {
        guard let value else { return .discover }
        if value.hasPrefix(newWindowPrefix) { return .choose }
        return .restore(value)
    }

    /// The scene value once the store has `opened` a workspace.
    ///
    /// `opened` is ``ProjectStore/openedPath`` — the same standardised path
    /// Recent Workspaces records, so the menu's `openWindow(value:)` matches
    /// the window that actually shows it. A nil `opened` (nothing loaded, or
    /// a failed open) keeps the current value: writing nil back would turn the
    /// window into a launch window, and the workspace it last showed is still
    /// the best thing to restore.
    public static func value(current: String?, opened: String?) -> String? {
        opened ?? current
    }
}
