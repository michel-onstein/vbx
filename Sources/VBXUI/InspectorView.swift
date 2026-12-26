import VBXAppCore
import VBXCore
import SwiftUI

/// Detail pane for the selected bead: fields, metrics with their status,
/// dependencies both ways, and comments.
struct InspectorView: View {
    @EnvironmentObject var store: ProjectStore
    /// What closing the bead releases, as the engine answered for it. Nil
    /// until it answers, and when it could not — never an empty list, which
    /// would read as "unblocks nothing".
    @State private var unblocks: [String]?
    /// The bead's ETA forecast. Nil: not read, none, or unavailable — the
    /// store's `unavailableReason(.beadForecast)` tells the last two apart.
    @State private var forecast: BeadForecast?
    /// The dependency edit awaiting the engine's verdict, if one is open.
    @State private var dependencyEdit: DependencyEdit?

    private struct DependencyEdit: Identifiable {
        let mode: DependencyEditSheet.Mode
        var id: String {
            switch mode {
            case .add: "add"
            case .remove(let target): "remove:\(target)"
            }
        }
    }

    var body: some View {
        Group {
            if store.selection.count > 1 {
                BatchWhatIfView(ids: store.orderedSelection())
            } else if let issue = store.selectedIssue {
                ScrollView {
                    VStack(alignment: .leading, spacing: 16) {
                        header(issue)
                        Divider()
                        metrics(issue)
                        Divider()
                        dependencies(issue)
                        BeadContextSections(
                            context: store.beadContext(for: issue.id), forecast: forecast,
                            store: store)
                        if !issue.description.isEmpty {
                            Divider()
                            section("Description") {
                                MarkdownText(
                                    source: issue.description,
                                    beadTitles: store.beadTitles)
                            }
                        }
                        if !issue.comments.isEmpty {
                            Divider()
                            comments(issue)
                        }
                    }
                    .padding(14)
                    // Pin the content to the top edge: a container taller than
                    // the content must not centre it (vbx-v5n5).
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                }
                // A new bead opens at its top. Without an identity per bead the
                // scroll view is reused and keeps the previous bead's offset,
                // so a short bead selected after a long one opens part-way down.
                .id(issue.id)
                .task(id: BeadReportKey(id: issue.id, reload: store.reloadStamp)) {
                    // Forget the previous bead's answer first, or it shows
                    // against this one until the engine replies.
                    unblocks = nil
                    forecast = nil
                    unblocks = await store.unblocks(issue.id)
                    forecast = await store.beadForecast(issue.id)
                    if store.hygiene == nil { await store.loadHygiene() }
                }
                .sheet(item: $dependencyEdit) { edit in
                    DependencyEditSheet(issue: issue, mode: edit.mode)
                }
                // Bead links carry a vbx:// URL. Handling them here keeps the
                // click inside the app: without this the system would try to
                // launch a second vbx for the scheme.
                .environment(
                    \.openURL,
                    OpenURLAction { url in
                        guard let id = BeadURL.bead(in: url) else { return .systemAction }
                        return store.select(id: id) ? .handled : .discarded
                    })
            } else {
                EmptyStateView(
                    symbol: "sidebar.trailing",
                    title: "No bead selected",
                    message: "Select a bead to see its detail and metrics."
                )
            }
        }
    }

    private func header(_ issue: Issue) -> some View {
        VStack(alignment: .leading, spacing: 7) {
            HStack {
                CopyableIDLabel(id: issue.id, store: store)
                Spacer()
                StatusChip(status: issue.status)
            }
            SearchHighlight.text(issue.title, query: store.query.searchText)
                .font(.title3.weight(.medium))
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)

            HStack(spacing: 6) {
                Label(issue.type.displayName, systemImage: issue.type.symbolName)
                Text("·")
                Text(issue.priorityLabel)
                if let assignee = issue.assignee, !assignee.isEmpty {
                    Text("·")
                    Text(assignee)
                }
            }
            .font(.caption)
            .foregroundStyle(.secondary)

            if !issue.labels.isEmpty {
                LabelPills(labels: issue.labels)
            }

            if store.notReady.contains(issue.id) {
                HStack(spacing: 6) {
                    NotReadyBadge()
                    Text("A not-ready label withholds this bead from being claimed")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }

            if store.actionable.contains(issue.id) {
                Label("Actionable now — nothing is blocking this", systemImage: "bolt.fill")
                    .font(.caption)
                    .foregroundStyle(.yellow)
            }

            // Only while the engine says the deferral still withholds the
            // bead: a date that has passed is no reason for anything, and
            // whether it has passed is decided at the engine's clock.
            if store.deferred.contains(issue.id) {
                Label(
                    DeferUntilCell.reason(issue.deferUntil),
                    systemImage: DeferUntilCell.symbol
                )
                .font(.caption)
                .foregroundStyle(.orange)
                .fixedSize(horizontal: false, vertical: true)
            }

            // Both are the record's own fields, shown as they arrive: the
            // engine's loader has already taken `due_at` over `due_date`.
            if let due = issue.dueDate {
                Label(Self.dueText(due), systemImage: "calendar")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .accessibilityIdentifier("inspector-due")
            }
            if let ref = issue.externalRef, !ref.isEmpty {
                Label(Self.externalRefText(ref), systemImage: "link")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("inspector-external-ref")
            }
        }
    }

    /// The due-date line, in the words the Inspector uses.
    static func dueText(_ date: Date) -> String {
        "Due \(date.formatted(date: .abbreviated, time: .omitted))"
    }

    /// The external-reference line.
    static func externalRefText(_ ref: String) -> String { "External ref \(ref)" }

    @ViewBuilder
    private func metrics(_ issue: Issue) -> some View {
        section("Metrics") {
            Grid(alignment: .leading, horizontalSpacing: 14, verticalSpacing: 5) {
                GridRow {
                    Text("Blocks").foregroundStyle(.secondary)
                    Text("\(store.metrics.blocks(issue.id))").monospacedDigit()
                }
                GridRow {
                    Text("Blocked by").foregroundStyle(.secondary)
                    Text("\(store.metrics.blockedBy(issue.id))").monospacedDigit()
                }
                GridRow {
                    Text("Unblocks").foregroundStyle(.secondary)
                    if let known = store.knownUnblocks(issue.id) ?? unblocks {
                        Text("\(known.count)").monospacedDigit()
                    } else {
                        Text(EngineReportText.absent).foregroundStyle(.tertiary)
                            .help(store.unavailableReason(.unblocks).map {
                                EngineReportText.unavailable(.unblocks, $0)
                            } ?? "")
                    }
                }
                metricRow(
                    "PageRank", value: store.metrics.pageRank?[issue.id],
                    status: store.metrics.status?.pageRank, decimals: 4)
                metricRow(
                    "Betweenness", value: store.metrics.betweenness?[issue.id],
                    status: store.metrics.status?.betweenness, decimals: 3)
                metricRow(
                    "Critical path", value: store.metrics.criticalPath?[issue.id],
                    status: store.metrics.status?.critical, decimals: 2)
            }
            .font(.callout)

            let resolved = store.knownUnblocks(issue.id) ?? unblocks ?? []
            if !resolved.isEmpty {
                Text("Closing this unblocks: \(resolved.joined(separator: ", "))")
                    .font(.caption)
                    .foregroundStyle(.blue)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    private func metricRow(
        _ label: String, value: Double?, status: MetricStatusEntry?, decimals: Int
    ) -> some View {
        GridRow {
            Text(label).foregroundStyle(.secondary)
            if let value {
                Text(String(format: "%.\(decimals)f", value)).monospacedDigit()
            } else {
                Text(status?.annotation ?? "not computed")
                    .foregroundStyle(.tertiary)
                    .font(.caption)
            }
        }
    }

    @ViewBuilder
    private func dependencies(_ issue: Issue) -> some View {
        let blockers = store.blockers(of: issue)
        let dependents = store.dependents(of: issue)

        section("Dependencies") {
            if blockers.isEmpty && dependents.isEmpty {
                Text("No dependencies.").font(.caption).foregroundStyle(.secondary)
            }
            if store.canEdit([issue.id]) {
                Button("Add Dependency…") { dependencyEdit = DependencyEdit(mode: .add) }
                    .buttonStyle(.link)
                    .font(.caption)
            }
            if !blockers.isEmpty {
                Text("Waiting on").font(.caption.weight(.semibold)).foregroundStyle(.secondary)
                ForEach(blockers, id: \.0.id) { dep, target in
                    HStack(spacing: 4) {
                        linkRow(
                            id: dep.dependsOnID,
                            title: target?.title ?? "(not in this workspace)",
                            status: target?.status,
                            note: dep.type.isBlocking ? nil : dep.type.rawValue
                        )
                        if store.canEdit([issue.id]) && dep.type.isBlocking {
                            Button {
                                dependencyEdit = DependencyEdit(
                                    mode: .remove(target: dep.dependsOnID))
                            } label: {
                                Image(systemName: "minus.circle")
                            }
                            .buttonStyle(.plain)
                            .help("Remove this dependency")
                            .accessibilityLabel("Remove dependency on \(dep.dependsOnID)")
                        }
                    }
                }
            }
            if !dependents.isEmpty {
                Text("Blocking").font(.caption.weight(.semibold)).foregroundStyle(.secondary)
                    .padding(.top, 3)
                ForEach(dependents) { dependent in
                    linkRow(
                        id: dependent.id, title: dependent.title,
                        status: dependent.status, note: nil)
                }
            }
        }
    }

    private func linkRow(id: String, title: String, status: IssueStatus?, note: String?)
        -> some View
    {
        BeadLink(id: id) {
            HStack(spacing: 6) {
                if let status {
                    Image(systemName: status.symbolName).font(.caption2).foregroundStyle(.secondary)
                }
                Text(id).font(.caption.monospaced())
                Text(title).font(.caption).lineLimit(1).foregroundStyle(.secondary)
                if let note {
                    Text(note)
                        .font(.caption2)
                        .padding(.horizontal, 4)
                        .background(.quaternary, in: Capsule())
                }
                Spacer()
            }
        }
        .buttonStyle(.plain)
        .contentShape(Rectangle())
    }

    private func comments(_ issue: Issue) -> some View {
        section("Comments (\(issue.comments.count))") {
            ForEach(issue.comments) { comment in
                VStack(alignment: .leading, spacing: 2) {
                    HStack {
                        Text(comment.author).font(.caption.weight(.medium))
                        Spacer()
                        if let date = comment.createdAt {
                            Text(date, style: .date).font(.caption2).foregroundStyle(.tertiary)
                        }
                    }
                    MarkdownText(
                        source: comment.text,
                        font: .caption,
                        beadTitles: store.beadTitles)
                }
                .padding(7)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(.quaternary.opacity(0.4), in: RoundedRectangle(cornerRadius: 6))
            }
        }
    }

    @ViewBuilder
    private func section<Content: View>(
        _ title: String, @ViewBuilder content: () -> Content
    ) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(title).font(.caption.weight(.semibold)).foregroundStyle(.secondary)
            content()
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}
