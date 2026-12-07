// Well-known subscriptions, recognized by name, as on the Mac
// (gui/brands.go; written from ios/tools/ledger/brands.tsx): each has a tile, the category its charges
// go to, and the currency it is usually billed in. The table itself is in
// BrandTable.swift.
import Foundation

struct Brand: Identifiable, Hashable {
    /// A logo that is its own tile or disc becomes the tile: the tile takes
    /// its colour, and what it cuts out (a note, a play triangle) shows in
    /// `back`.
    enum Full: Hashable {
        case square, circle

        /// How much of the tile the logo takes.
        var scale: CGFloat { self == .circle ? 0.82 : 0.92 }
    }

    let name: String
    /// Lowercase pieces of a name that mean this app; the longest match wins.
    let match: [String]
    /// Its shelf in the picker.
    let kind: Kind
    /// Offered first, before 更多.
    let pick: Bool
    let bg: UInt32
    let fg: UInt32
    /// Image name in Assets/Brands.
    let logo: String?
    let full: Full?
    let back: UInt32
    /// A mark simple-icons does not carry: an image in its own colours.
    let art: String?
    /// Without a mark of its own: an SF Symbol.
    let symbol: String?
    /// Where its charges go by default.
    let category: String
    /// The currency it is usually billed in, "" for CNY.
    let cur: String

    var id: String { name }

    init(
        _ name: String, _ match: [String], kind: Kind, pick: Bool = false, bg: UInt32, fg: UInt32 = 0xffffff, logo: String? = nil,
        full: Full? = nil, back: UInt32 = 0xffffff, art: String? = nil, symbol: String? = nil, category: String, cur: String = ""
    ) {
        self.name = name
        self.match = match
        self.kind = kind
        self.pick = pick
        self.bg = bg
        self.fg = fg
        self.logo = logo
        self.full = full
        self.back = back
        self.art = art
        self.symbol = symbol
        self.category = category
        self.cur = cur
    }

    /// The quick picks under the name field.
    static let picks = all.filter(\.pick)

    /// The app a subscription's name means, if we know it.
    static func of(_ name: String) -> Brand? {
        let s = name.trimmingCharacters(in: .whitespaces).lowercased()
        guard !s.isEmpty else { return nil }
        var best: Brand?
        var length = 0
        for b in all {
            for m in b.match where m.count > length && s.contains(m) {
                best = b
                length = m.count
            }
        }
        return best
    }

    /// Apps to suggest while a name is being typed: those whose name or
    /// keywords it is part of.
    static func suggest(_ typed: String, limit: Int = 8) -> [Brand] {
        let s = typed.trimmingCharacters(in: .whitespaces).lowercased()
        guard !s.isEmpty else { return [] }
        return Array(
            all.filter { b in
                let name = b.name.lowercased()
                return name != s && (name.contains(s) || b.match.contains { $0.contains(s) || s.contains($0) })
            }.prefix(limit))
    }
}
