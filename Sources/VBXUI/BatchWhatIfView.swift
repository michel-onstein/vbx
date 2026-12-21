import VBXAppCore
import VBXCore
import SwiftUI

/// What completing the selected beads together would unblock — the engine's
/// batch what-if (bv's `W`), shown in the inspector while two or more beads
/// are selected. Every figure is the engine's; this only formats it.
struct BatchWhatIfView: View {
    @EnvironmentObject var store: ProjectStore
    let ids: [Issue.ID]

    @State private var result: WhatIfBatch?
    @State private var loading = false

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                VStack(alignment: .leading, spacing: 4) {
                    Text("What if \(ids.count) beads were completed?")
                        .font(.title3.weight(.medium))
                    Text(ids.joined(separator: ", "))
                        .font(.caption.monospaced())
                        .foregroundStyle(.secondary)
                        .textSelection(.enabled)
                }
                Divider()
                content
            }
            .padding(14)
        }
        .task(id: BatchKey(ids: ids, reload: store.reloadStamp)) { await run() }
    }

    @ViewBuilder
    private var content: some View {
        if loading, result == nil {
            ProgressView().controlSize(.small)
        } else if let result {
            WhatIfResultBody(result: result)
        } else if let reason = store.unavailableReason(.whatIf) {
            UnavailableReportLabel(report: .whatIf, reason: reason) { await run() }
        }
    }

    private func run() async {
        result = nil
        loading = true
        result = await store.whatIf(ids)
        loading = false
    }

    private struct BatchKey: Hashable {
        let ids: [Issue.ID]
        let reload: Int
    }
}

/// The figures of one ``WhatIfBatch``. Apart from the view that fetches it so a
/// snapshot can draw it without an engine call (`.task` does not run there).
struct WhatIfResultBody: View {
    @EnvironmentObject var store: ProjectStore
    let result: WhatIfBatch

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(alignment: .firstTextBaseline, spacing: 18) {
                figure("\(result.synergyUnblocks)", "synergy unblocks")
                figure("\(result.delta.directUnblocks)", "direct")
                figure("\(result.delta.transitiveUnblocks)", "transitive")
                figure("\(result.activeCount)", "open in batch")
            }
            if !result.delta.explanation.isEmpty {
                Text(result.delta.explanation)
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if !result.synergyIssueIDs.isEmpty {
                beads("Only the whole batch unblocks", result.synergyIssueIDs)
            }
            if !result.delta.unblockedIssueIDs.isEmpty {
                beads("Unblocked", result.delta.unblockedIssueIDs)
            }
            if let gain = result.delta.parallelizationGain {
                Text("Parallelisation gain: \(gain)").font(.caption).foregroundStyle(.secondary)
            }
            if !result.missingIDs.isEmpty {
                Label(
                    "Not found: \(result.missingIDs.joined(separator: ", "))",
                    systemImage: "exclamationmark.triangle"
                )
                .font(.caption).foregroundStyle(.orange)
            }
        }
    }

    private func figure(_ value: String, _ label: String) -> some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(value).font(.title2.monospacedDigit().weight(.semibold))
            Text(label).font(.caption).foregroundStyle(.secondary)
        }
    }

    private func beads(_ title: String, _ ids: [String]) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(title).font(.caption.weight(.semibold)).foregroundStyle(.secondary)
            ForEach(ids, id: \.self) { id in
                HStack(spacing: 6) {
                    Text(id).font(.caption.monospaced())
                    Text(store.beadTitles[id] ?? "").lineLimit(1)
                }
            }
        }
    }
}
