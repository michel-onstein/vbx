import Foundation

/// The envelope every C entry point returns, with `data` kept as the engine's
/// own bytes.
///
/// `data` is sliced out of the response, never decoded and re-encoded. A round
/// trip through `JSONSerialization` gave vbx-cli Foundation's text instead of
/// Go's — key order seeded per process, `/` escaped as `\/`, `0.1` printed as
/// `0.10000000000000001` — and parsed every payload three times before anyone
/// read it (vbx-kp8c). Here the envelope is scanned once for its structure,
/// only the small `ok`, `error` and `handle` values are decoded, and the caller
/// decodes `data` once, into the type it wants.
struct EngineEnvelope: Equatable {
    var ok: Bool
    var error: String?
    var handle: Int64?
    /// The `data` value exactly as the engine wrote it; nil when absent or `null`.
    var data: Data?

    struct Malformed: Error, CustomStringConvertible {
        var description: String
    }

    /// Splits an envelope into its fields. Throws when the bytes are not a
    /// JSON object, or a field holds the wrong type.
    static func parse(_ bytes: Data) throws -> EngineEnvelope {
        var scanner = Scanner(bytes: [UInt8](bytes))
        var envelope = EngineEnvelope(ok: false)
        var sawOK = false

        scanner.skipSpace()
        try scanner.expect(UInt8(ascii: "{"))
        scanner.skipSpace()
        if scanner.peek == UInt8(ascii: "}") {
            scanner.index += 1
        } else {
            while true {
                scanner.skipSpace()
                let keyRange = try scanner.valueSpan()
                let key = try JSONDecoder().decode(
                    String.self, from: Data(scanner.bytes[keyRange]))
                scanner.skipSpace()
                try scanner.expect(UInt8(ascii: ":"))
                scanner.skipSpace()
                let valueRange = try scanner.valueSpan()
                let value = Data(scanner.bytes[valueRange])
                let isNull = value == Data("null".utf8)
                switch key {
                case "ok":
                    envelope.ok = try decode(Bool.self, value, key)
                    sawOK = true
                case "error":
                    envelope.error = isNull ? nil : try decode(String.self, value, key)
                case "handle":
                    envelope.handle = isNull ? nil : try decode(Int64.self, value, key)
                case "data":
                    envelope.data = isNull ? nil : value
                default:
                    break
                }
                scanner.skipSpace()
                if scanner.peek == UInt8(ascii: ",") {
                    scanner.index += 1
                    continue
                }
                try scanner.expect(UInt8(ascii: "}"))
                break
            }
        }
        scanner.skipSpace()
        guard scanner.atEnd else { throw Malformed(description: "trailing bytes after the envelope") }
        guard sawOK else { throw Malformed(description: "envelope has no \"ok\"") }
        return envelope
    }

    private static func decode<T: Decodable>(_ type: T.Type, _ value: Data, _ key: String) throws -> T {
        do {
            return try JSONDecoder().decode(T.self, from: value)
        } catch {
            throw Malformed(description: "envelope field \"\(key)\" is not a \(T.self)")
        }
    }

    /// Finds the extent of JSON values without building them.
    ///
    /// It checks structure — balanced brackets, terminated strings, a known
    /// literal or number — not every grammar rule: the bytes come from Go's
    /// `json.Marshal`, and the caller's typed decode of `data` is what
    /// validates the value it reads.
    private struct Scanner {
        let bytes: [UInt8]
        var index = 0

        init(bytes: [UInt8]) { self.bytes = bytes }

        var atEnd: Bool { index >= bytes.count }
        var peek: UInt8? { atEnd ? nil : bytes[index] }

        mutating func skipSpace() {
            while let b = peek, b == 0x20 || b == 0x09 || b == 0x0A || b == 0x0D { index += 1 }
        }

        mutating func expect(_ byte: UInt8) throws {
            guard peek == byte else {
                throw Malformed(
                    description: "expected '\(Character(Unicode.Scalar(byte)))' at offset \(index)")
            }
            index += 1
        }

        /// Consumes one value and returns its byte range.
        mutating func valueSpan() throws -> Range<Int> {
            let start = index
            guard let first = peek else { throw Malformed(description: "unexpected end of envelope") }
            switch first {
            case UInt8(ascii: "\""):
                try skipString()
            case UInt8(ascii: "{"), UInt8(ascii: "["):
                try skipContainer()
            default:
                // A literal or a number: everything up to the next delimiter.
                while let b = peek, !Self.delimiters.contains(b) { index += 1 }
                let token = bytes[start..<index]
                guard !token.isEmpty else {
                    throw Malformed(description: "unexpected byte at offset \(start)")
                }
            }
            return start..<index
        }

        private static let delimiters: Set<UInt8> = [
            UInt8(ascii: ","), UInt8(ascii: "}"), UInt8(ascii: "]"), 0x20, 0x09, 0x0A, 0x0D,
        ]

        private mutating func skipString() throws {
            index += 1  // opening quote
            while let b = peek {
                index += 1
                if b == UInt8(ascii: "\\") {
                    index += 1
                } else if b == UInt8(ascii: "\"") {
                    return
                }
            }
            throw Malformed(description: "unterminated string")
        }

        private mutating func skipContainer() throws {
            var depth = 0
            while let b = peek {
                switch b {
                case UInt8(ascii: "\""):
                    try skipString()
                    continue
                case UInt8(ascii: "{"), UInt8(ascii: "["):
                    depth += 1
                case UInt8(ascii: "}"), UInt8(ascii: "]"):
                    depth -= 1
                    if depth == 0 {
                        index += 1
                        return
                    }
                default:
                    break
                }
                index += 1
            }
            throw Malformed(description: "unterminated object or array")
        }
    }
}
