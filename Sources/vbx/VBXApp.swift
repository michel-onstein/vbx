import AppKit
import VBXAppCore
import VBXUI
import VBXCore
import CoreSpotlight
import SwiftUI

@main
struct VBXApp: App {
    /// The workspace window group's identifier.
    ///
    /// Needed to open a window with *no* workspace. `openWindow(value:)`
    /// resolves a scene by the type of the value it is given, and there is no
    /// scene for "absence" — see ``VBXCommands`` for what that cost.
    static let workspaceWindowID = "workspace"

    var body: some Scene {
        // Keyed on the workspace path, which does three things at once: each
        // window gets its own identity for state restoration, `openWindow`
        // raises the window already showing a path instead of making a second
        // one, and a window remembers which workspace it had across launches.
        WindowGroup(id: Self.workspaceWindowID, for: String.self) { $path in
            WorkspaceWindow(path: $path)
        }
        .windowToolbarStyle(.unified)
        .commands { VBXCommands() }

        // Its own window rather than a sheet: the tutorial is meant to be read
        // beside the app, not instead of it.
        WindowGroup(id: "tutorial", for: String.self) { $section in
            TutorialWindow(section: section)
        }
        .defaultSize(width: 860, height: 600)

        Window("Robot Protocol Reference", id: "robot-protocol") {
            RobotProtocolView()
        }
        .defaultSize(width: 720, height: 620)

        // One window for the app, not one per workspace: it names the app.
        Window("About Visual Beads", id: "about") {
            AboutView()
        }
        .windowResizability(.contentSize)

        Settings {
            SettingsWindow()
        }
    }
}

/// One window, one workspace.
///
/// The store lives here rather than on the `App` — that is the whole of what
/// makes several workspaces open at once. `WindowGroup` already made multiple
/// windows; they were simply all rendering one store, so opening a folder in
/// either changed both.
///
/// ``ProjectStore`` was already shaped for this: it is documented as state for
/// *one* workspace and holds nothing static, so nothing had to be untangled to
/// give each window its own.
struct WorkspaceWindow: View {
    /// The workspace this window shows. Written back so the scene remembers it.
    @Binding var path: String?

    @StateObject private var store = ProjectStore(defaults: .standard)
    @Environment(\.openWindow) private var openWindow
    @State private var showingExportWizard = false
    @State private var showingReportExport = false

    var body: some View {
        ContentView()
            .environmentObject(store)
            .frame(minWidth: 1000, minHeight: 620)
            // Publishes this window's store to the menu bar. The menu is
            // app-wide but its commands are not: every one of them acts on the
            // key window's workspace, and a menu item that silently acted on
            // the wrong window would be worse than one that is disabled.
            .focusedSceneValue(\.projectStore, store)
            .task {
                switch WorkspaceWindowScene.launch(for: path) {
                case .restore(let path):
                    // Not `open(path:)`: a restored window's workspace is not
                    // something the user chose this launch, so one that has
                    // since moved lands in the neutral empty state instead of
                    // reporting an error nobody asked for.
                    await store.openRestoredWorkspace(path: path)
                case .discover:
                    await store.openInitialWorkspace()
                case .choose:
                    // File ▸ New Window: a window with no workspace yet. A
                    // cancelled panel leaves it in the empty state, whose
                    // Choose Workspace… button offers the panel again.
                    store.presentOpenPanel()
                }
            }
            // Every route that switches this window's workspace — the open
            // panel, Choose Workspace…, a `vbx://` link, discovery above —
            // ends in `open(path:)`, which sets `openedPath`. Writing it back
            // here, rather than at each route, is what keeps the scene value
            // honest: relaunch restores what the window last showed, and
            // Recent Workspaces raises this window for its workspace instead
            // of opening a second store on it (vbx-500).
            .onChange(of: store.openedPath) { _, opened in
                path = WorkspaceWindowScene.value(current: path, opened: opened)
            }
            // vbx://open?workspace=...&bead=... — the same shape the inspector's
            // inline bead links use, so one handler serves links from inside and
            // outside the app.
            .onOpenURL { url in
                Task { await store.open(url: url) }
            }
            .onContinueUserActivity(CSSearchableItemActionType) { activity in
                guard let info = activity.userInfo,
                    let target = SpotlightIndexer.target(from: info)
                else { return }
                if store.openSpotlightItem(info) { return }
                // Another workspace's bead: hand it to the window holding that
                // workspace — `openWindow(value:)` focuses the existing one —
                // rather than switching this window away from its own.
                SpotlightRouter.pending = target
                openWindow(value: workspaceRoot(of: target.workspace))
                NotificationCenter.default.post(name: SpotlightRouter.didRequest, object: nil)
            }
            .onReceive(NotificationCenter.default.publisher(for: SpotlightRouter.didRequest)) { _ in
                store.claimPendingSpotlightItem()
            }
            .sheet(isPresented: $showingExportWizard) {
                ExportWizard().environmentObject(store)
            }
            .focusedSceneValue(\.exportWizardPresented, $showingExportWizard)
            .sheet(isPresented: $showingReportExport) {
                ReportExportSheet().environmentObject(store)
            }
            .focusedSceneValue(\.reportExportPresented, $showingReportExport)
    }

    /// `<workspace>/.beads/issues.jsonl` → `<workspace>`.
    private func workspaceRoot(of source: String) -> String {
        URL(fileURLWithPath: source)
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .path
    }
}

/// The tutorial, with a store of its own.
///
/// It reads `surface` to highlight the section matching the current view. With
/// per-window stores there is no single "the" workspace to read that from, and
/// a tutorial that follows whichever window was last focused would jump around
/// while being read. Its own store keeps it still.
struct TutorialWindow: View {
    let section: String?
    @StateObject private var store = ProjectStore(defaults: .standard)

    var body: some View {
        TutorialView(initialSection: section)
            .environmentObject(store)
    }
}

/// Settings act on the key window's workspace.
///
/// Both toggles are stored per workspace today, so with several windows open
/// they need a subject. The focused window is that subject; with none, the form
/// says so rather than binding to nothing.
struct SettingsWindow: View {
    @FocusedValue(\.projectStore) private var store: ProjectStore?

    var body: some View {
        if let store {
            SettingsView().environmentObject(store)
        } else {
            Text("Open a workspace window to change its settings.")
                .foregroundStyle(.secondary)
                .frame(width: 460, height: 340)
        }
    }
}

// MARK: - Focused values

/// The key window's store, for the menu bar to act on.
private struct ProjectStoreKey: FocusedValueKey {
    typealias Value = ProjectStore
}

/// The key window's export-wizard presentation, so File ▸ Export opens the
/// sheet on the window the user is looking at.
private struct ExportWizardKey: FocusedValueKey {
    typealias Value = Binding<Bool>
}

/// The key window's report-export sheet, for File ▸ Export Report.
private struct ReportExportKey: FocusedValueKey {
    typealias Value = Binding<Bool>
}

extension FocusedValues {
    var projectStore: ProjectStore? {
        get { self[ProjectStoreKey.self] }
        set { self[ProjectStoreKey.self] = newValue }
    }

    var exportWizardPresented: Binding<Bool>? {
        get { self[ExportWizardKey.self] }
        set { self[ExportWizardKey.self] = newValue }
    }

    var reportExportPresented: Binding<Bool>? {
        get { self[ReportExportKey.self] }
        set { self[ReportExportKey.self] = newValue }
    }
}

/// Menu-bar commands. Every action lives here first so it gets a real macOS
/// shortcut, and the UI calls the same store methods.
///
/// Everything acts on ``FocusedValues/projectStore`` — the key window's store —
/// rather than a captured one, because the menu bar is app-wide while the
/// workspaces are not.
struct VBXCommands: Commands {
    @FocusedValue(\.projectStore) private var store: ProjectStore?
    @FocusedValue(\.exportWizardPresented) private var exportWizardPresented: Binding<Bool>?
    @FocusedValue(\.reportExportPresented) private var reportExportPresented: Binding<Bool>?
    @ObservedObject private var recents = RecentWorkspaces.shared
    @Environment(\.openWindow) private var openWindow

    /// The last few workspaces, most recent first.
    ///
    /// App-wide rather than per-window: where you have been is a property of
    /// the person, not of one window, and the list is backed by a single
    /// preferences key. Opening one raises the window already showing it.
    @ViewBuilder
    private var recentWorkspacesMenu: some View {
        Menu("Recent Workspaces") {
            ForEach(recents.entries) { entry in
                Button(entry.name) { openWindow(value: entry.path) }
                    .help(entry.path)
            }
            Divider()
            Button("Clear Menu") { recents.clear() }
                .disabled(recents.entries.isEmpty)
        }
        .disabled(recents.entries.isEmpty)
    }

    var body: some Commands {
        CommandGroup(replacing: .newItem) {
            // A window with no workspace yet; it opens the panel itself.
            //
            // By id *and* a New Window token (``WorkspaceWindowScene``). By id
            // alone the window's value is nil, which is the launch window's
            // value, so New Window ran launch discovery and reopened the most
            // recent workspace instead of offering a choice (vbx-500).
            //
            // And the token is a `String`, never `String?`. This was
            // `openWindow(value: String?.none)` and did nothing at all: `openWindow(value:)` is generic over any
            // `Codable & Hashable`, so `String?` compiles happily — and then
            // SwiftUI resolves the scene by the *type* of that value. The group
            // is declared `for: String.self`; nothing declares `String?`, so no
            // scene matched and no window opened. Silently, because a call that
            // finds no scene is not an error.
            //
            // The recents menu below never had the problem: it passes a plain
            // `String`, which is why one route worked and the other did not.
            Button("New Window") {
                openWindow(id: VBXApp.workspaceWindowID, value: WorkspaceWindowScene.newWindowValue())
            }
                .keyboardShortcut("n", modifiers: .command)
            Button("Open Workspace…") { store?.presentOpenPanel() }
                .keyboardShortcut("o", modifiers: .command)
                .disabled(store == nil)
            recentWorkspacesMenu
            Button("Reload") { Task { await store?.reload(force: true) } }
                .keyboardShortcut("r", modifiers: .command)
                .disabled(store?.isLoaded != true)
            Divider()
            Button("Export Report…") { reportExportPresented?.wrappedValue = true }
                .keyboardShortcut("e", modifiers: [.command, .shift])
                .disabled(store?.isLoaded != true || reportExportPresented == nil)
            Button("Export Priority Brief…") { Task { await store?.exportPriorityBrief() } }
                .disabled(store?.isLoaded != true)
            Button("Export Graph…") { Task { await store?.exportGraph() } }
                .disabled(store?.isLoaded != true)
            Button("Export Ready-Work Script…") { Task { await store?.exportReadyScript() } }
                .disabled(store?.isLoaded != true)
            Button("Copy AGENTS.md Blurb") { Task { await store?.copyAgentsBlurb() } }
                .disabled(store == nil)
            Button("Export Static Site…") { exportWizardPresented?.wrappedValue = true }
                .keyboardShortcut("e", modifiers: [.command, .option])
                .disabled(store?.isLoaded != true || exportWizardPresented == nil)
            Divider()
            Button("Install Command Line Tool…") { installCommandLineTool() }
                .disabled(!CommandLineTool.isAvailable)
        }

        // Find… focuses the bead search field. Where a focused text view has a
        // find of its own it gets the key instead (``SearchFieldFocus``).
        CommandGroup(after: .textEditing) {
            Button("Find…") { SearchFieldFocus.perform() }
                .keyboardShortcut("f", modifiers: .command)
                .disabled(store?.isSearchFieldPresent != true)
        }

        CommandMenu("View") {
            // The same list the toolbar and the sidebar read, so a command
            // cannot switch to a surface neither of them offers. Without a
            // store there is nothing open and nothing to hide.
            ForEach(store?.availableSurfaces ?? ViewSurface.allCases) { surface in
                Button(surface.displayName) { store?.surface = surface }
                    .keyboardShortcut(surface.keyEquivalent, modifiers: .command)
                    .disabled(store == nil)
            }
            Divider()
            ForEach(IssueFilter.allCases) { filter in
                Button("Filter: \(filter.displayName)") { store?.query.filter = filter }
                    .disabled(store == nil)
            }
            Divider()
            Button("Compute Full Metrics") { Task { await store?.computePhase2() } }
                .keyboardShortcut("m", modifiers: [.command, .shift])
                .disabled(store?.metrics.hasPhase2Values != false || store?.isLoaded != true)
        }

        // Replaces the standard About panel, whose credits field is a poor
        // place for several thousand lines of licence text.
        CommandGroup(replacing: .appInfo) {
            Button("About Visual Beads") { openWindow(id: "about") }
        }

        CommandGroup(replacing: .help) {
            Button("vbx Tutorial") { openWindow(id: "tutorial", value: "welcome") }
                .keyboardShortcut("/", modifiers: [.command, .shift])
            Button("Robot Protocol Reference") { openWindow(id: "robot-protocol") }
        }
    }
}

extension VBXCommands {
    /// Links the bundled `vbx-cli` somewhere on the user's PATH.
    ///
    /// The destination comes from a save panel because, under the App Sandbox,
    /// that grant is the only thing authorising the write — a hardcoded
    /// `/usr/local/bin` would simply fail.
    fileprivate func installCommandLineTool() {
        let alert = NSAlert()
        switch CommandLineTool.install() {
        case .installed(let path):
            alert.messageText = "Command line tool installed"
            alert.informativeText = "vbx-cli is linked at \(path)."
        case .failed(let message):
            alert.alertStyle = .warning
            alert.messageText = "Could not install the command line tool"
            alert.informativeText = message
        case .cancelled:
            return
        }
        alert.runModal()
    }
}

/// This workspace's not-ready labels (vbx-v71u.7): beads carrying one are
/// badged `not-ready` and never offered as claimable. Applied on Return or
/// when the field loses focus; the engine splits the list and decides.
struct NotReadyLabelsSettings: View {
    @EnvironmentObject var store: ProjectStore
    @State private var text = ""

    var body: some View {
        Section("Readiness") {
            TextField("Not-ready labels", text: $text, prompt: Text("blocked-on-design, needs-spec"))
                .onSubmit { apply() }
                .disabled(!store.isLoaded)
                .onAppear { text = store.notReadyLabels }
                .onChange(of: store.notReadyLabels) { _, new in text = new }
            Text(
                "Comma-separated, for the open workspace. Beads with one of these labels are "
                    + "badged not-ready, as bv's --robot-not-ready-labels does."
            )
            .font(.caption)
            .foregroundStyle(.secondary)
        }
    }

    private func apply() {
        Task { await store.setNotReadyLabels(text) }
    }
}

struct SettingsView: View {
    @EnvironmentObject var store: ProjectStore

    var body: some View {
        Form {
            Section("Keyboard") {
                Toggle("Terminal keys (bv single-key shortcuts)", isOn: $store.terminalKeysEnabled)
                Text(
                    "When on, bv's bindings — j/k, o/r/c/a, b/i/g/E — work whenever "
                        + "no text field has focus. Menu shortcuts always work."
                )
                .font(.caption)
                .foregroundStyle(.secondary)
            }
            DeployCredentialsSettings()
            NotReadyLabelsSettings()
            Section("Analysis") {
                Toggle("Skip expensive metrics on open", isOn: $store.skipPhase2)
                Text(
                    "Skips PageRank, betweenness, HITS and cycle detection. "
                        + "They can still be computed on demand."
                )
                .font(.caption)
                .foregroundStyle(.secondary)
            }
        }
        .formStyle(.grouped)
        .frame(width: 460, height: 260)
    }
}
