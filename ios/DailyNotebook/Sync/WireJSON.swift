// Rows as they travel: the JSON the Mac app writes with JSON.stringify
// (src/sync/engine.ts), byte for byte: columns in table order, no spaces,
// numbers and string escapes as JavaScript prints them, bytes as base64.
import Foundation

/// One column of a synced row. JavaScript has a single number type, so every
/// number is a Double here too; whole ones are written without a fraction.
nonisolated enum WireValue: Sendable, Equatable {
    case null
    case bool(Bool)
    case number(Double)
    case string(String)
    /// A BLOB read from the database; travels as base64.
    case bytes(Data)
    /// An array or object, as its JSON text. No column this version knows
    /// holds one; a field from a newer version may, and is sent back as is.
    case raw(String)

    /// JavaScript truthiness, for the few places the engine relies on it.
    var isTruthy: Bool {
        switch self {
        case .null: false
        case .bool(let b): b
        case .number(let n): n != 0 && !n.isNaN
        case .string(let s): !s.isEmpty
        case .bytes, .raw: true
        }
    }
}

typealias WireRow = [String: WireValue]

nonisolated struct WireError: Error, LocalizedError {
    let message: String
    var errorDescription: String? { message }
}

nonisolated enum WireJSON {
    // MARK: Writing

    /// `JSON.stringify` of the row's columns, in the order given, then of
    /// `extra`: fields of a newer version, which this one carries unread.
    static func encode(_ row: WireRow, columns: [String], extra: WireRow = [:]) -> Data {
        var out = Data()
        out.reserveCapacity(256)
        out.append(UInt8(ascii: "{"))
        let known = Set(columns)
        let fields = columns.map { ($0, row[$0] ?? .null) } + extra.keys.sorted().filter { !known.contains($0) }.map { ($0, extra[$0]!) }
        for (i, (column, value)) in fields.enumerated() {
            if i > 0 { out.append(UInt8(ascii: ",")) }
            appendString(column, to: &out)
            out.append(UInt8(ascii: ":"))
            switch value {
            case .null: out.append(contentsOf: "null".utf8)
            case .raw(let json): out.append(contentsOf: json.utf8)
            case .bool(let b): out.append(contentsOf: (b ? "true" : "false").utf8)
            case .number(let n): out.append(contentsOf: number(n).utf8)
            case .string(let s): appendString(s, to: &out)
            case .bytes(let d):
                out.append(UInt8(ascii: "\""))
                out.append(d.base64EncodedData())
                out.append(UInt8(ascii: "\""))
            }
        }
        out.append(UInt8(ascii: "}"))
        return out
    }

    private static let hex = Array("0123456789abcdef".utf8)

    private static func appendString(_ s: String, to out: inout Data) {
        out.append(UInt8(ascii: "\""))
        var copy = s
        copy.withUTF8 { bytes in
            var start = 0
            for (i, byte) in bytes.enumerated() where byte < 0x20 || byte == UInt8(ascii: "\"") || byte == UInt8(ascii: "\\") {
                if i > start { out.append(UnsafeBufferPointer(rebasing: bytes[start..<i])) }
                start = i + 1
                switch byte {
                case UInt8(ascii: "\""): out.append(contentsOf: #"\""#.utf8)
                case UInt8(ascii: "\\"): out.append(contentsOf: #"\\"#.utf8)
                case 0x08: out.append(contentsOf: #"\b"#.utf8)
                case 0x09: out.append(contentsOf: #"\t"#.utf8)
                case 0x0A: out.append(contentsOf: #"\n"#.utf8)
                case 0x0C: out.append(contentsOf: #"\f"#.utf8)
                case 0x0D: out.append(contentsOf: #"\r"#.utf8)
                default: out.append(contentsOf: [UInt8(ascii: "\\"), UInt8(ascii: "u"), UInt8(ascii: "0"), UInt8(ascii: "0"), hex[Int(byte >> 4)], hex[Int(byte & 15)]])
                }
            }
            if start < bytes.count { out.append(UnsafeBufferPointer(rebasing: bytes[start...])) }
        }
        out.append(UInt8(ascii: "\""))
    }

    /// A number as JavaScript prints it (Number::toString; null when not finite).
    static func number(_ x: Double) -> String {
        guard x.isFinite else { return "null" }
        if x == 0 { return "0" }
        if x < 0 { return "-" + number(-x) }
        if x == x.rounded(), x < 9e15 { return String(Int64(x)) }

        // Swift prints the same shortest digits; only the layout differs.
        let parts = "\(x)".split(separator: "e")
        let mantissa = parts[0].split(separator: ".", omittingEmptySubsequences: false)
        var digits = Array((mantissa[0] + (mantissa.count > 1 ? mantissa[1] : "")).utf8)
        // n: where the decimal point sits, counted from the first digit.
        var n = mantissa[0].count + (parts.count > 1 ? Int(parts[1]) ?? 0 : 0)
        while digits.first == UInt8(ascii: "0") {
            digits.removeFirst()
            n -= 1
        }
        while digits.last == UInt8(ascii: "0") { digits.removeLast() }
        let k = digits.count
        let text = String(decoding: digits, as: UTF8.self)
        if k <= n, n <= 21 { return text + String(repeating: "0", count: n - k) }
        if 0 < n, n <= 21 { return text.prefix(n) + "." + text.dropFirst(n) }
        if -6 < n, n <= 0 { return "0." + String(repeating: "0", count: -n) + text }
        let exponent = (n - 1 < 0 ? "-" : "+") + String(abs(n - 1))
        return (k == 1 ? text : text.prefix(1) + "." + text.dropFirst()) + "e" + exponent
    }

    // MARK: Reading

    /// Parses a remote object. Its top level must be a JSON object.
    static func decode(_ data: Data) throws -> WireRow {
        try data.withUnsafeBytes { raw in
            var parser = Parser(bytes: raw.bindMemory(to: UInt8.self))
            parser.skipSpace()
            guard parser.peek() == UInt8(ascii: "{") else { throw WireError(message: "云端记录不是 JSON 对象") }
            let row = try parser.object()
            parser.skipSpace()
            guard parser.at == parser.bytes.count else { throw WireError(message: "云端记录的 JSON 后面有多余内容") }
            return row
        }
    }

    private struct Parser {
        let bytes: UnsafeBufferPointer<UInt8>
        var at = 0

        func peek() -> UInt8? { at < bytes.count ? bytes[at] : nil }

        mutating func skipSpace() {
            while let c = peek(), c == 0x20 || c == 0x0A || c == 0x0D || c == 0x09 { at += 1 }
        }

        func bad(_ what: String) -> WireError { WireError(message: "云端记录的 JSON 无法解析：\(what)（位置 \(at)）") }

        mutating func expect(_ c: UInt8) throws {
            guard peek() == c else { throw bad("缺少 \(Character(UnicodeScalar(c)))") }
            at += 1
        }

        mutating func object() throws -> WireRow {
            var row: WireRow = [:]
            try expect(UInt8(ascii: "{"))
            skipSpace()
            if peek() == UInt8(ascii: "}") {
                at += 1
                return row
            }
            while true {
                skipSpace()
                let key = try string()
                skipSpace()
                try expect(UInt8(ascii: ":"))
                row[key] = try value(depth: 0)
                skipSpace()
                if peek() == UInt8(ascii: ",") {
                    at += 1
                    continue
                }
                try expect(UInt8(ascii: "}"))
                return row
            }
        }

        mutating func value(depth: Int) throws -> WireValue {
            guard depth < 64 else { throw bad("嵌套过深") }
            skipSpace()
            switch peek() {
            case UInt8(ascii: "\""): return .string(try string())
            case UInt8(ascii: "{"):
                let start = at
                _ = try nested(open: UInt8(ascii: "{"), close: UInt8(ascii: "}"), keyed: true, depth: depth)
                return .raw(String(decoding: UnsafeBufferPointer(rebasing: bytes[start..<at]), as: UTF8.self))
            case UInt8(ascii: "["):
                let start = at
                _ = try nested(open: UInt8(ascii: "["), close: UInt8(ascii: "]"), keyed: false, depth: depth)
                return .raw(String(decoding: UnsafeBufferPointer(rebasing: bytes[start..<at]), as: UTF8.self))
            case UInt8(ascii: "t"): try literal("true"); return .bool(true)
            case UInt8(ascii: "f"): try literal("false"); return .bool(false)
            case UInt8(ascii: "n"): try literal("null"); return .null
            default: return .number(try numberToken())
            }
        }

        /// Reads past an array or object without keeping it.
        mutating func nested(open: UInt8, close: UInt8, keyed: Bool, depth: Int) throws {
            try expect(open)
            skipSpace()
            if peek() == close {
                at += 1
                return
            }
            while true {
                skipSpace()
                if keyed {
                    _ = try string()
                    skipSpace()
                    try expect(UInt8(ascii: ":"))
                }
                _ = try value(depth: depth + 1)
                skipSpace()
                if peek() == UInt8(ascii: ",") {
                    at += 1
                    continue
                }
                try expect(close)
                return
            }
        }

        mutating func literal(_ word: String) throws {
            for c in word.utf8 { try expect(c) }
        }

        mutating func numberToken() throws -> Double {
            let start = at
            while let c = peek(), (c >= UInt8(ascii: "0") && c <= UInt8(ascii: "9")) || c == UInt8(ascii: "-") || c == UInt8(ascii: "+")
                || c == UInt8(ascii: ".") || c == UInt8(ascii: "e") || c == UInt8(ascii: "E")
            {
                at += 1
            }
            guard at > start, let n = Double(String(decoding: bytes[start..<at], as: UTF8.self)) else { throw bad("不是数字") }
            return n
        }

        mutating func string() throws -> String {
            try expect(UInt8(ascii: "\""))
            var start = at
            var pieces: String?
            while true {
                guard let c = peek() else { throw bad("字符串没有结束") }
                if c == UInt8(ascii: "\"") {
                    let tail = String(decoding: UnsafeBufferPointer(rebasing: bytes[start..<at]), as: UTF8.self)
                    at += 1
                    return pieces.map { $0 + tail } ?? tail
                }
                if c == UInt8(ascii: "\\") {
                    var text = (pieces ?? "") + String(decoding: UnsafeBufferPointer(rebasing: bytes[start..<at]), as: UTF8.self)
                    at += 1
                    guard let e = peek() else { throw bad("转义没有结束") }
                    at += 1
                    switch e {
                    case UInt8(ascii: "\""): text.append("\"")
                    case UInt8(ascii: "\\"): text.append("\\")
                    case UInt8(ascii: "/"): text.append("/")
                    case UInt8(ascii: "b"): text.append("\u{08}")
                    case UInt8(ascii: "f"): text.append("\u{0C}")
                    case UInt8(ascii: "n"): text.append("\n")
                    case UInt8(ascii: "r"): text.append("\r")
                    case UInt8(ascii: "t"): text.append("\t")
                    case UInt8(ascii: "u"):
                        var unit = try hex4()
                        // A surrogate pair is one character; a lone half has none.
                        if (0xD800..<0xDC00).contains(unit), at + 1 < bytes.count, bytes[at] == UInt8(ascii: "\\"), bytes[at + 1] == UInt8(ascii: "u") {
                            let saved = at
                            at += 2
                            let low = try hex4()
                            if (0xDC00..<0xE000).contains(low) {
                                unit = 0x10000 + ((unit - 0xD800) << 10) + (low - 0xDC00)
                            } else {
                                at = saved
                            }
                        }
                        text.unicodeScalars.append(UnicodeScalar(unit) ?? "\u{FFFD}")
                    default: throw bad("未知的转义")
                    }
                    pieces = text
                    start = at
                    continue
                }
                at += 1
            }
        }

        mutating func hex4() throws -> UInt32 {
            guard at + 4 <= bytes.count, let v = UInt32(String(decoding: UnsafeBufferPointer(rebasing: bytes[at..<at + 4]), as: UTF8.self), radix: 16)
            else { throw bad("\\u 后面不是四位十六进制") }
            at += 4
            return v
        }
    }
}
