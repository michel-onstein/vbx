import VBXAppCore
import VBXCore
import SwiftUI

/// What a dependency edit is about to do, as the engine's `check_dep` says,
/// shown before `br` writes anything.
///
/// A check the engine could not answer is drawn as unavailable and leaves the
/// confirm button disabled — it is never read as "safe" (the same rule as every
/// engine report, see ``UnavailableReportLabel``).
struct DependencyEditSheet: View {
    enum Mode: Equatable {
        /// Pick a bead for `issue` to depend on.
        case add
        /// Drop `issue`'s dependency on this bead.
        case remove(target: String)
    }

    @EnvironmentObject var store: ProjectStore
    @Environment(\.dismiss) private var dismiss
    let issue: Issue
    let mode: Mode

    @State private var target = ""
    @State private var check: DependencyCheck?
    @State private var checking = false

    private var chosenTarget: String? {
        if case .remove(let id) = mode { return id }
        let trimmed = target.trimmingCharacters(in: .whitespaces)
        return trimmed.isEmpty ? nil : trimmed
    }

    private var isRemoval: Bool { if case .remove = mode { true } else { false } }

    private var candidates: [Issue] {
        let query = target.trimmingCharacters(in: .whitespaces).lowercased()
        guard !query.isEmpty else { return [] }
        return store.issues.filter {
            $0.id != issue.id
                && ($0.id.lowercased().contains(query) || $0.title.lowercased().contains(query))
        }.prefix(6).map { $0 }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(isRemoval ? "Remove dependency" : "Add dependency")
                .font(.headline)
            Text(
                isRemoval
                    ? "\(issue.id) will stop waiting on \(chosenTarget ?? "")."
                    : "\(issue.id) will wait on the bead you choose."
            )
            .font(.callout).foregroundStyle(.secondary)

            if !isRemoval {
                TextField("Bead id or title", text: $target)
                    .textFieldStyle(.roundedBorder)
                    .onSubmit { Task { await runCheck() } }
                    .onChange(of: target) { _, _ in check = nil }
                ForEach(candidates) { candidate in
                    Button {
                        target = candidate.id
                        Task { await runCheck() }
                    } label: {
                        HStack {
                            Text(candidate.id).font(.caption.monospaced())
                            Text(candidate.title).font(.caption).lineLimit(1)
                                .foregroundStyle(.secondary)
                            Spacer()
                        }
                    }
                    .buttonStyle(.plain)
                }
            }

            verdict

            HStack {
                Spacer()
                Button("Cancel", role: .cancel) { dismiss() }
                if !isRemoval && check == nil {
                    Button("Check") { Task { await runCheck() } }
                        .disabled(chosenTarget == nil || checking)
                }
                Button(isRemoval ? "Remove" : "Add") {
                    guard let check else { return }
                    Task {
                        if await store.applyDependency(check) { dismiss() }
                    }
                }
                .keyboardShortcut(.defaultAction)
                .disabled(!canConfirm)
            }
        }
        .padding(20)
        .frame(width: 420)
        .task { if isRemoval { await runCheck() } }
    }

    private var canConfirm: Bool {
        guard let check else { return false }
        return check.isAllowed && !check.wouldCycle && check.missingIDs.isEmpty
            && !(check.alreadyExists && !isRemoval)
    }

    @ViewBuilder
    private var verdict: some View {
        if checking {
            ProgressView().controlSize(.small)
        } else if let check {
            VStack(alignment: .leading, spacing: 4) {
                ForEach(check.consequences, id: \.self) { line in
                    Label(line, systemImage: check.isAllowed && !check.wouldCycle
                        ? "info.circle" : "exclamationmark.triangle")
                        .font(.caption)
                        .foregroundStyle(check.isAllowed && !check.wouldCycle ? Color.secondary : .orange)
                }
                if check.consequences.isEmpty {
                    Label("The engine finds no side effects.", systemImage: "checkmark.circle")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
        } else if let reason = store.unavailableReason(.dependencyCheck) {
            UnavailableReportLabel(report: .dependencyCheck, reason: reason) {
                await runCheck()
            }
        }
    }

    private func runCheck() async {
        guard let id = chosenTarget else { return }
        checking = true
        check = await store.checkDependency(issue.id, dependsOn: id, remove: isRemoval)
        checking = false
    }
}
