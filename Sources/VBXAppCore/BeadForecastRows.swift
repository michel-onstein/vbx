import Foundation
import VBXCore

extension BeadForecast {
    /// The Inspector's Forecast rows. Nothing is computed here: the engine's
    /// numbers are formatted. A date the engine did not give is absent, never
    /// "today", and so is an estimate of zero.
    public var rows: [(name: String, text: String)] {
        var out: [(name: String, text: String)] = []
        if let etaDate {
            var text = etaDate.formatted(date: .abbreviated, time: .omitted)
            if let low = etaDateLow, let high = etaDateHigh {
                text +=
                    " (\(low.formatted(date: .abbreviated, time: .omitted))"
                    + " – \(high.formatted(date: .abbreviated, time: .omitted)))"
            }
            out.append(("ETA", text))
        }
        if estimatedDays > 0 {
            out.append(
                ("Estimate", estimatedDays.formatted(.number.precision(.fractionLength(0...1))) + " d"))
        }
        if etaDate != nil || estimatedDays > 0 {
            out.append(("Confidence", confidence.formatted(.percent.precision(.fractionLength(0)))))
        }
        return out
    }
}
