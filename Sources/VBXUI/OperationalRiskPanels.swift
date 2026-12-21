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
/// (its collateral). Shown, never run: the edge is removed in the bead's
/// dependency editor, which previews it first.
struct CycleCutsPanel: View {
    @EnvironmentObject var store: ProjectStore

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
