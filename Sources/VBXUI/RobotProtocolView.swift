import SwiftUI
import VBXCore

/// The robot-protocol reference: what `vbx-cli --help` documents, read from
/// the same flag and modifier tables so it cannot drift (vbx-wqil).
///
/// Every line is its own row in a `LazyVStack`: one `Text` holding the whole
/// reference would be laid out in full before any of it drew.
public struct RobotProtocolView: View {
    public init() {}

    public var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 0) {
                ForEach(RobotProtocolReference.sections) { section in
                    Text(section.title)
                        .font(.headline)
                        .padding(.top, 14)
                        .padding(.bottom, 4)
                    ForEach(Array(section.lines.enumerated()), id: \.offset) { _, line in
                        Text(line.isEmpty ? " " : line)
                            .font(.system(.callout, design: .monospaced))
                            .textSelection(.enabled)
                    }
                }
            }
            .padding(20)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .frame(minWidth: 640, minHeight: 480)
    }
}
