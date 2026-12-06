import Foundation
import Testing

@testable import SyncCore

@Suite struct WireJSONTests {
    /// Each pair is a number and what `String(n)` gives in JavaScript.
    @Test func numbersPrintAsInJavaScript() {
        let cases: [(Double, String)] = [
            (0, "0"), (-0.0, "0"), (1, "1"), (-1, "-1"), (1250, "1250"), (1_764_900_000_000, "1764900000000"), (0.048, "0.048"), (7.25, "7.25"),
            (-3.5, "-3.5"), (0.1 + 0.2, "0.30000000000000004"), (1e-7, "1e-7"), (0.000001, "0.000001"), (0.00001234, "0.00001234"),
            (1.5e-7, "1.5e-7"), (123456789.125, "123456789.125"), (1_764_900_000_000.5, "1764900000000.5"), (9_007_199_254_740_992, "9007199254740992"),
            (1e15, "1000000000000000"), (1e16, "10000000000000000"), (1.2345e20, "123450000000000000000"), (1e21, "1e+21"), (1.5e300, "1.5e+300"),
            (5e-324, "5e-324"), (1.7976931348623157e308, "1.7976931348623157e+308"), (4.35, "4.35"), (100.5, "100.5"), (.nan, "null"), (.infinity, "null"),
        ]
        for (number, text) in cases { #expect(WireJSON.number(number) == text) }
    }

    @Test func stringsEscapeAsJSONStringifyDoes() {
        let row: WireRow = ["a": .string("q\" b\\ n\n r\r t\t \u{08}\u{0C}\u{01}\u{1f}\u{7f}\u{2028} / 你好 😀"), "b": .null, "c": .bool(true), "d": .bytes(Data([0, 255, 16]))]
        let text = String(decoding: WireJSON.encode(row, columns: ["a", "b", "c", "d", "missing"]), as: UTF8.self)
        #expect(text == #"{"a":"q\" b\\ n\n r\r t\t \b\f\u0001\u001f"# + "\u{7f}\u{2028}" + #" / 你好 😀","b":null,"c":true,"d":"AP8Q","missing":null}"#)
    }

    @Test func readsAnyJSONObject() throws {
        let text = #" { "s" : "a\"\\\/\b\f\n\r\té你😀\ud83dx" , "i":-12, "f":1.5e3, "t":true,"f2":false,"n":null,"o":{"k":[1,{"z":"}"}]},"a":[ ], "e":"" } "#
        let row = try WireJSON.decode(Data(text.utf8))
        #expect(row["s"] == .string("a\"\\/\u{08}\u{0C}\n\r\té你😀\u{FFFD}x"))
        #expect(row["i"] == .number(-12))
        #expect(row["f"] == .number(1500))
        #expect(row["t"] == .bool(true))
        #expect(row["f2"] == .bool(false))
        #expect(row["n"] == .null)
        #expect(row["o"] == .raw(#"{"k":[1,{"z":"}"}]}"#))
        #expect(row["a"] == .raw("[ ]"))
        #expect(row["e"] == .string(""))
        #expect(row.count == 9)
    }

    @Test func rejectsWhatIsNotAnObject() {
        for text in ["", "[]", "\"x\"", "{", #"{"a":}"#, #"{"a":1,}"#, #"{"a":1} x"#, #"{"a":"\q"}"#, #"{"a":tru}"#] {
            #expect(throws: WireError.self) { try WireJSON.decode(Data(text.utf8)) }
        }
    }

    @Test func tableKeys() {
        #expect(SyncTable.parse(key: "notes/0mabc_x-9.json")?.id == "0mabc_x-9")
        #expect(SyncTable.parse(key: "trip_plans/p1.json")?.table.name == "trip_plans")
        for bad in ["notes/a b.json", "notes/.json", "notes/a.txt", "widgets/a.json", "notes/a/b.json", "notes.json", "sync_state/a.json"] {
            #expect(SyncTable.parse(key: bad) == nil)
        }
    }
}
