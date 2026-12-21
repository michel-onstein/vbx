import SwiftUI
import VBXAppCore
import VBXCore

/// The Inspector's per-bead context from the engine: alerts that name the
/// bead, hygiene suggestions, history milestones and cycle time.
///
/// A section the engine answered with nothing is hidden. A section whose
/// report is unavailable says so with a dash and the reason — never an empty
/// list, which would claim "no alerts". Reads only what the store already
/// holds, because `.task` does not run in a snapshot.
struct BeadContextSections: View {
    let context: BeadContext
    /// The bead's ETA forecast; nil when none, or not read.
    var forecast: BeadForecast?
    let store: ProjectStore

    private var alertsUnavailable: Bool {
        context.alerts == nil && store.unavailableReason(.alerts) != nil
    }
    /// Nil with no recorded failure means "not read yet" (the Inspector's task
    /// is reading it), which is not a failure to announce.
    private var hygieneUnavailable: Bool {
        context.suggestions == nil && store.unavailableReason(.hygiene) != nil
    }

    private var forecastUnavailable: Bool {
        forecast == nil && store.unavailableReason(.beadForecast) != nil
    }

    var body: some View {
        let alerts = context.alerts ?? []
        let suggestions = context.suggestions ?? []
        let milestones = context.milestones
        let cycle = context.cycleTimes
        let any =
            !(forecast?.rows.isEmpty ?? true) || forecastUnavailable || alertsUnavailable || hygieneUnavailable || !alerts.isEmpty
            || !suggestions.isEmpty || !milestones.isEmpty || !cycle.isEmpty
        if any {
            VStack(alignment: .leading, spacing: 16) {
                Divider()
                if forecastUnavailable {
                    unavailable("Forecast", .beadForecast)
                } else if let forecast, !forecast.rows.isEmpty {
                    block("Forecast") {
                        Grid(alignment: .leading, horizontalSpacing: 14, verticalSpacing: 4) {
                            ForEach(forecast.rows, id: \.name) { r in
                                GridRow {
                                    Text(r.name).foregroundStyle(.secondary)
                                    Text(r.text).monospacedDigit()
                                }
                            }
                        }
                        .font(.caption)
                    }
                }
                if alertsUnavailable {
                    unavailable("Alerts", .alerts)
                } else if !alerts.isEmpty {
                    block("Alerts") {
                        ForEach(alerts) { alert in
                            VStack(alignment: .leading, spacing: 2) {
                                Text("\(alert.severity.displayName) · \(alert.type)")
                                    .font(.caption.weight(.medium))
                                Text(alert.message).font(.caption)
                                    .fixedSize(horizontal: false, vertical: true)
                                if let action = alert.suggestedAction {
                                    Text(action).font(.caption).foregroundStyle(.secondary)
                                }
                            }
                        }
                    }
                }
                if hygieneUnavailable {
                    unavailable("Hygiene", .hygiene)
                } else if !suggestions.isEmpty {
                    block("Hygiene") {
                        ForEach(suggestions) { s in
                            VStack(alignment: .leading, spacing: 2) {
                                Text(s.type).font(.caption.weight(.medium))
                                Text(s.summary).font(.caption)
                                    .fixedSize(horizontal: false, vertical: true)
                                if !s.reason.isEmpty {
                                    Text(s.reason).font(.caption).foregroundStyle(.secondary)
                                }
                            }
                        }
                    }
                }
                if !milestones.isEmpty {
                    block("Milestones") {
                        Grid(alignment: .leading, horizontalSpacing: 14, verticalSpacing: 4) {
                            ForEach(milestones, id: \.name) { m in
                                GridRow {
                                    Text(m.name).foregroundStyle(.secondary)
                                    if let t = m.event.timestamp {
                                        Text(t.formatted(date: .abbreviated, time: .shortened))
                                    } else {
                                        Text(EngineReportText.absent).foregroundStyle(.tertiary)
                                    }
                                }
                            }
                        }
                        .font(.caption)
                    }
                }
                if !cycle.isEmpty {
                    block("Cycle time") {
                        Grid(alignment: .leading, horizontalSpacing: 14, verticalSpacing: 4) {
                            ForEach(cycle, id: \.name) { c in
                                GridRow {
                                    Text(c.name).foregroundStyle(.secondary)
                                    Text(c.text).monospacedDigit()
                                }
                            }
                        }
                        .font(.caption)
                    }
                }
            }
        }
    }

    private func block<Content: View>(
        _ title: String, @ViewBuilder content: () -> Content
    ) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(title).font(.caption.weight(.semibold)).foregroundStyle(.secondary)
            content()
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func unavailable(_ title: String, _ report: EngineReport) -> some View {
        block(title) {
            Text(EngineReportText.absent).foregroundStyle(.tertiary)
                .help(
                    store.unavailableReason(report).map {
                        EngineReportText.unavailable(report, $0)
                    } ?? "")
        }
    }
}
