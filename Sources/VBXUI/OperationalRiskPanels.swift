import SwiftUI
import VBXAppCore
import VBXCore

/// What an Insights panel shows before the engine has answered, or when it
/// could not: a spinner, or the reason with a way to ask again — never an
/// empty list, which would claim no risk and no cycle.
private struct OperationalRiskGate<Content: View>: View {
    @EnvironmentObject var store: ProjectStore
    @ViewBuilder var content: (OperationalRisk) -> Content

    var body: some View {
        if let reason = store.unavailableReason(.operationalRisk) {
            UnavailableReportLabel(report: .operationalRisk, reason: reason)
        } else if let risk = store.operationalRisk {
            content(risk)
        } else {
            HStack(spacing: 6) {
                ProgressView().controlSize(.small)
                Text("Computing…").font(.caption).foregroundStyle(.secondary)
            }
            .task { await store.loadOperationalRisk() }
        }
    }
}

/// bv's High-Risk Watchlist: the open beads with the highest operational
/// risk, riskiest first, each with the engine's own explanation.
struct HighRiskPanel: View {
    @EnvironmentObject var store: ProjectStore

    var body: some View {
        Panel(
            title: "High-risk watchlist",
            subtitle: "Operational risk — fan-in variance, churn, status"
        ) {
            OperationalRiskGate { risk in
                if risk.highRisk.isEmpty {
                    Text("No open bead carries operational risk.")
                        .font(.caption).foregroundStyle(.secondary)
                } else {
                    VStack(spacing: 6) {
                        ForEach(risk.highRisk) { bead in
                            BeadLink(id: bead.issueID) {
                                VStack(alignment: .leading, spacing: 1) {
                                    HStack(spacing: 8) {
                                        Text(bead.issueID).font(.caption.monospaced())
                                        Text(bead.title)
                                            .font(.caption).lineLimit(1)
                                            .foregroundStyle(.secondary)
                                        Spacer()
                                        Text(String(format: "%.2f", bead.compositeRisk))
                                            .font(.caption.monospacedDigit())
                                    }
                                    if !bead.explanation.isEmpty {
                                        Text(bead.explanation)
                                            .font(.caption2).lineLimit(2)
                                            .foregroundStyle(.tertiary)
                                    }
                                }
                            }
                            .buttonStyle(.plain)
                            .contentShape(Rectangle())
                        }
                    }
                }
            }
        }
    }
}

/// bv's cycle cuts: the dependency edges whose removal breaks the cycles,
/// ranked by how many cycles each breaks and how little it frees besides
/// (its collateral). Never run directly: "Cut…" opens the dependency editor,
/// which previews the removal with the engine's `check_dep` first.
struct CycleCutsPanel: View {
    @EnvironmentObject var store: ProjectStore
    @State private var dependencyEdit: GraphDependencyEdit?

    var body: some View {
        Panel(
            title: "Cycle cuts",
            subtitle: "Edges to remove, ranked by cycles broken then collateral"
        ) {
            OperationalRiskGate { risk in
                if let cuts = risk.cycleCuts {
                    body(for: cuts)
                } else {
                    Text("The engine did not report cycle cuts.")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
        }
    }

    @ViewBuilder
    private func body(for cuts: OperationalRisk.CycleCuts) -> some View {
        content(for: cuts)
            .sheet(item: $dependencyEdit) { edit in
                DependencyEditSheet(issue: edit.issue, mode: edit.mode)
            }
    }

    @ViewBuilder
    private func content(for cuts: OperationalRisk.CycleCuts) -> some View {
        if !cuts.isUsable {
            Label(cuts.reason ?? "Cycle cuts are \(cuts.state).", systemImage: "exclamationmark.circle")
                .font(.caption).foregroundStyle(.orange)
        } else if cuts.cuts.isEmpty {
            Text(cuts.cycleCount == 0 ? "No dependency cycles." : "No cut was suggested for \(cuts.cycleCount) cycle(s).")
                .font(.caption).foregroundStyle(.secondary)
        } else {
            VStack(alignment: .leading, spacing: 6) {
                if !cuts.advisory.isEmpty {
                    Text(cuts.advisory).font(.caption2).foregroundStyle(.secondary)
                }
                ForEach(cuts.cuts) { cut in
                    VStack(alignment: .leading, spacing: 1) {
                        HStack(spacing: 4) {
                            BeadLink(id: cut.from) { Text(cut.from).font(.caption.monospaced()) }
                                .buttonStyle(.plain)
                            Image(systemName: "arrow.right").font(.caption2)
                                .foregroundStyle(.secondary)
                            BeadLink(id: cut.to) { Text(cut.to).font(.caption.monospaced()) }
                                .buttonStyle(.plain)
                            Spacer()
                            Text("\(cut.impact) cycle(s) · collateral \(cut.collateral)")
                                .font(.caption2.monospacedDigit()).foregroundStyle(.secondary)
                            if let issue = store.issuesByID[cut.from] {
                                Button("Cut…") {
                                    dependencyEdit = GraphDependencyEdit(
                                        issue: issue, mode: .remove(target: cut.to))
                                }
                                .controlSize(.small)
                            }
                        }
                        if !cut.rationale.isEmpty {
                            Text(cut.rationale)
                                .font(.caption2).lineLimit(2).foregroundStyle(.tertiary)
                        }
                    }
                }
            }
        }
    }
}

/// One section's status line when the engine could not use it, shared by the
/// advanced-insight panels: a skipped section is never drawn as empty.
private func sectionNotice(_ status: OperationalRisk.SectionStatus, name: String) -> some View {
    Label(status.reason ?? "\(name) is \(status.state).", systemImage: "exclamationmark.circle")
        .font(.caption).foregroundStyle(.orange)
}

/// bv 0.30's top-k set: the beads to finish, in order, for the most unlock.
struct TopKPanel: View {
    var body: some View {
        Panel(
            title: "Best beads to finish",
            subtitle: "Top-k set — most downstream unlock, in work order"
        ) {
            OperationalRiskGate { risk in
                if let topK = risk.topK {
                    if !topK.status.isUsable {
                        sectionNotice(topK.status, name: "The top-k set")
                    } else if topK.items.isEmpty {
                        Text("Nothing left to unlock.").font(.caption).foregroundStyle(.secondary)
                    } else {
                        VStack(alignment: .leading, spacing: 6) {
                            ForEach(topK.items) { item in
                                BeadLink(id: item.id) {
                                    HStack(spacing: 8) {
                                        Text(item.id).font(.caption.monospaced())
                                        Text(item.title).font(.caption).lineLimit(1)
                                            .foregroundStyle(.secondary)
                                        Spacer()
                                        Text("+\(item.marginalGain)")
                                            .font(.caption.monospacedDigit())
                                    }
                                }
                                .buttonStyle(.plain)
                                .contentShape(Rectangle())
                            }
                            Text("Together they unlock \(topK.totalGain)"
                                + (topK.status.capped ? " (list capped)" : ""))
                                .font(.caption2).foregroundStyle(.tertiary)
                        }
                    }
                } else {
                    Text("The engine did not report a top-k set.")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
        }
    }
}

/// bv 0.30's k-paths: representative longest dependency chains.
struct KPathsPanel: View {
    var body: some View {
        Panel(
            title: "Critical paths",
            subtitle: "K-paths — representative longest chains"
        ) {
            OperationalRiskGate { risk in
                if let kPaths = risk.kPaths {
                    if !kPaths.status.isUsable {
                        sectionNotice(kPaths.status, name: "K-paths")
                    } else if kPaths.paths.isEmpty {
                        Text("No dependency chain.").font(.caption).foregroundStyle(.secondary)
                    } else {
                        VStack(alignment: .leading, spacing: 6) {
                            ForEach(kPaths.paths) { path in
                                VStack(alignment: .leading, spacing: 2) {
                                    Text("#\(path.rank) · \(path.length) beads")
                                        .font(.caption2).foregroundStyle(.secondary)
                                    HStack(spacing: 4) {
                                        ForEach(Array(path.issueIDs.enumerated()), id: \.offset) { index, id in
                                            if index > 0 {
                                                Image(systemName: "arrow.right").font(.caption2)
                                                    .foregroundStyle(.secondary)
                                            }
                                            BeadLink(id: id) { Text(id).font(.caption.monospaced()) }
                                                .buttonStyle(.plain)
                                        }
                                    }
                                }
                            }
                        }
                    }
                } else {
                    Text("The engine did not report k-paths.")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
        }
    }
}

/// bv 0.30's parallel cut: beads whose completion opens parallel tracks.
struct ParallelCutPanel: View {
    var body: some View {
        Panel(
            title: "Parallel cut",
            subtitle: "Beads whose completion opens parallel work"
        ) {
            OperationalRiskGate { risk in
                if let cut = risk.parallelCut {
                    if !cut.status.isUsable {
                        sectionNotice(cut.status, name: "The parallel cut")
                    } else if cut.suggestions.isEmpty {
                        Text("No bead would widen parallel work.")
                            .font(.caption).foregroundStyle(.secondary)
                    } else {
                        VStack(alignment: .leading, spacing: 6) {
                            ForEach(cut.suggestions) { item in
                                VStack(alignment: .leading, spacing: 1) {
                                    BeadLink(id: item.id) {
                                        HStack(spacing: 8) {
                                            Text(item.id).font(.caption.monospaced())
                                            Text(item.title).font(.caption).lineLimit(1)
                                                .foregroundStyle(.secondary)
                                            Spacer()
                                            Text("+\(item.parallelGain) tracks")
                                                .font(.caption.monospacedDigit())
                                        }
                                    }
                                    .buttonStyle(.plain)
                                    .contentShape(Rectangle())
                                    if !item.enabledTracks.isEmpty {
                                        Text("Enables " + item.enabledTracks.joined(separator: ", "))
                                            .font(.caption2).lineLimit(2).foregroundStyle(.tertiary)
                                    }
                                }
                            }
                            Text("At most \(cut.maxParallel) in parallel")
                                .font(.caption2).foregroundStyle(.tertiary)
                        }
                    }
                } else {
                    Text("The engine did not report a parallel cut.")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
        }
    }
}
