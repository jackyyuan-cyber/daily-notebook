// Trip money: currencies, AA shares and who owes whom. A port of the Mac
// app's src/lib/split.ts, step for step, so a bill split on one device is
// worth the same cents on the other.
//
// Amounts are integers in hundredths of their currency (cents for CNY, and
// likewise for JPY though yen have no fraction). A trip's rate is CNY per one
// unit of its currency. "" as a currency code is CNY.
import Foundation

nonisolated struct Member: Identifiable, Hashable, Sendable {
    /// "me" is the user; nobody else has that id.
    static let me = "me"

    let id: String
    var name: String
}

/// How a bill is shared. Order matters: when cents do not divide evenly the
/// earlier member gets the odd one.
nonisolated enum Split: Equatable, Sendable {
    /// Even shares among these members.
    case equal([String])
    /// Explicit shares in the bill's currency; they sum to its amount.
    case amounts([(id: String, amount: Int)])

    static func == (a: Split, b: Split) -> Bool {
        switch (a, b) {
        case (.equal(let x), .equal(let y)): x == y
        case (.amounts(let x), .amounts(let y)): x.map(\.id) == y.map(\.id) && x.map(\.amount) == y.map(\.amount)
        default: false
        }
    }

    func includes(_ id: String) -> Bool {
        switch self {
        case .equal(let ids): ids.contains(id)
        case .amounts(let list): list.contains { $0.id == id && $0.amount > 0 }
        }
    }
}

nonisolated struct Currency: Identifiable, Hashable, Sendable {
    let code: String
    let label: String
    let symbol: String
    /// No fractional unit in everyday use (¥1500, not ¥1500.00).
    var whole = false
    var id: String { code }

    static let all: [Currency] = [
        Currency(code: "JPY", label: "日元", symbol: "円", whole: true),
        Currency(code: "USD", label: "美元", symbol: "$"),
        Currency(code: "EUR", label: "欧元", symbol: "€"),
        Currency(code: "HKD", label: "港币", symbol: "HK$"),
        Currency(code: "MOP", label: "澳门元", symbol: "MOP$"),
        Currency(code: "TWD", label: "新台币", symbol: "NT$", whole: true),
        Currency(code: "KRW", label: "韩元", symbol: "₩", whole: true),
        Currency(code: "THB", label: "泰铢", symbol: "฿"),
        Currency(code: "SGD", label: "新加坡元", symbol: "S$"),
        Currency(code: "MYR", label: "林吉特", symbol: "RM"),
        Currency(code: "VND", label: "越南盾", symbol: "₫", whole: true),
        Currency(code: "GBP", label: "英镑", symbol: "£"),
        Currency(code: "AUD", label: "澳元", symbol: "A$"),
        Currency(code: "CAD", label: "加元", symbol: "C$"),
        Currency(code: "CHF", label: "瑞士法郎", symbol: "CHF "),
    ]

    static let cny = Currency(code: "", label: "人民币", symbol: "¥")

    static func of(_ code: String?) -> Currency {
        guard let code, !code.isEmpty else { return cny }
        return all.first { $0.code == code } ?? Currency(code: code, label: code, symbol: code + " ")
    }
}

nonisolated enum MoneyMath {
    /// The largest amount the app handles, in hundredths: twelve digits of
    /// whole units. Keeps every sum and conversion far from Int's limits.
    static let limit = 999_999_999_999_99

    /// JavaScript's Math.round: halves go up. What cannot be an amount (not
    /// finite, or past `limit` many times over) is held at the edge instead
    /// of trapping.
    static func round(_ x: Double) -> Int {
        guard x.isFinite else { return 0 }
        let bound = Double(limit) * 1000
        return Int((min(max(x, -bound), bound) + 0.5).rounded(.down))
    }

    /// "1,234.50", or "1,234" when `whole`.
    static func grouped(_ amount: Int, decimals: Bool = true) -> String {
        let abs = Swift.abs(amount)
        let whole = (abs / 100).formatted(.number.grouping(.automatic).locale(Locale(identifier: "en_US")))
        return decimals ? whole + String(format: ".%02d", abs % 100) : whole
    }

    /// "1,500 円" / "$12.50" / "¥72.50": an amount in its own currency.
    static func format(_ amount: Int, _ code: String?) -> String {
        let c = Currency.of(code)
        let number = grouped(amount, decimals: !(c.whole && amount % 100 == 0))
        return (amount < 0 ? "-" : "") + (c.code == "JPY" ? number + " 円" : c.symbol + number)
    }

    /// "¥1,234.50", the sign before the currency.
    static func yuan(_ cents: Int) -> String { (cents < 0 ? "-" : "") + "¥" + grouped(cents) }

    /// Text for an amount field: 1250 → "12.5".
    static func text(_ amount: Int) -> String {
        var s = String(format: "%.2f", Double(amount) / 100)
        while s.hasSuffix("0") { s.removeLast() }
        if s.hasSuffix(".") { s.removeLast() }
        return s
    }

    /// What was typed ("12.5", "1,200", "12,5") in hundredths; nil when it is
    /// not an amount, or more than twelve digits of whole units.
    ///
    /// The last "." or "," followed by one or two digits is the decimal
    /// point, whichever the keyboard of the region types; one followed by
    /// three digits groups thousands, unless it is the region's own decimal
    /// point (then the amount has too many decimals). Every other separator
    /// groups thousands.
    static func parse(_ input: String, decimal: Character = Locale.current.decimalSeparator?.first ?? ".") -> Int? {
        let cleaned = String(input.compactMap { c -> Character? in
            if c == "，" { return "," }
            return "¥￥".contains(c) || c.isWhitespace ? nil : c
        })
        guard cleaned.wholeMatch(of: #/[\d.,]+/#) != nil, cleaned.first?.isNumber == true || cleaned.first == "." else { return nil }
        var whole = cleaned
        var fraction = ""
        if let last = cleaned.lastIndex(where: { $0 == "." || $0 == "," }) {
            let tail = cleaned[cleaned.index(after: last)...]
            if tail.count <= 2 {
                whole = String(cleaned[..<last])
                fraction = String(tail)
            } else if tail.count != 3 || cleaned[last] == decimal {
                return nil
            }
        }
        let digits = whole.filter(\.isNumber)
        guard digits.count <= 12, fraction.allSatisfy(\.isNumber), !(digits.isEmpty && fraction.isEmpty) else { return nil }
        let units = Int(digits.isEmpty ? "0" : digits) ?? 0
        let cents = Int((fraction + "00").prefix(2)) ?? 0
        return units * 100 + cents
    }

    /// An amount in `code` as CNY cents at `rate`; CNY passes through.
    static func toCny(_ amount: Int, _ code: String?, _ rate: Double) -> Int {
        (code ?? "").isEmpty ? amount : round(Double(amount) * rate)
    }

    /// Splits `total` into integer parts proportional to `weights`, summing to
    /// exactly `total` (largest remainder; ties go to the earlier weight).
    static func allocate(_ total: Int, _ weights: [Int]) -> [Int] {
        guard !weights.isEmpty else { return [] }
        let sum = weights.reduce(0, +)
        if sum <= 0 { return weights.indices.map { $0 == 0 ? total : 0 } }
        let exact = weights.map { Double(total) * Double($0) / Double(sum) }
        var parts = exact.map { Int($0.rounded(.down)) }
        var left = total - parts.reduce(0, +)
        let order = exact.indices.sorted {
            let (a, b) = (exact[$0] - exact[$0].rounded(.down), exact[$1] - exact[$1].rounded(.down))
            return a != b ? a > b : $0 < $1
        }
        var k = 0
        while left > 0 {
            parts[order[k]] += 1
            k = (k + 1) % order.count
            left -= 1
        }
        return parts
    }

    /// Each member's share of `amount`, in the bill's currency.
    static func shares(_ amount: Int, _ split: Split) -> [(id: String, amount: Int)] {
        switch split {
        case .amounts(let list):
            return list.filter { $0.amount > 0 }
        case .equal(let ids):
            var unique: [String] = []
            for id in ids where !unique.contains(id) { unique.append(id) }
            return Array(zip(unique, allocate(amount, unique.map { _ in 1 }))).map { (id: $0.0, amount: $0.1) }
        }
    }

    /// Each member's share in CNY cents; they sum to the bill's CNY total.
    static func cnyShares(_ amount: Int, _ code: String?, _ rate: Double, _ split: Split) -> [(id: String, amount: Int)] {
        let own = shares(amount, split)
        let parts = allocate(toCny(amount, code, rate), own.map(\.amount))
        return Array(zip(own, parts)).map { (id: $0.0.id, amount: $0.1) }
    }

    /// My share of a bill, CNY cents: what the ledger counts.
    static func mine(_ amount: Int, _ code: String?, _ rate: Double, _ split: Split) -> Int {
        cnyShares(amount, code, rate, split).first { $0.id == Member.me }?.amount ?? 0
    }

    /// A custom split is complete when its parts add up to the amount.
    static func splitError(_ amount: Int, _ split: Split) -> String? {
        switch split {
        case .equal(let ids):
            return ids.isEmpty ? "至少选一个人分摊" : nil
        case .amounts(let list):
            let sum = list.reduce(0) { $0 + $1.amount }
            if sum == 0 { return "填写每个人分摊的金额" }
            if sum != amount { return sum < amount ? "分摊合计少于总额" : "分摊合计超过总额" }
            return nil
        }
    }

    // MARK: Stored forms

    private static func quoted(_ s: String) -> String {
        guard let data = try? JSONSerialization.data(withJSONObject: [s], options: [.withoutEscapingSlashes]) else { return "\"\"" }
        return String(String(decoding: data, as: UTF8.self).dropFirst().dropLast())
    }

    /// The split as the Mac app writes it, keys in order.
    static func encode(_ split: Split) -> String {
        switch split {
        case .equal(let ids):
            "{\"mode\":\"equal\",\"ids\":[\(ids.map(quoted).joined(separator: ","))]}"
        case .amounts(let list):
            "{\"mode\":\"amount\",\"amounts\":{\(list.map { "\(quoted($0.id)):\($0.amount)" }.joined(separator: ","))}}"
        }
    }

    static func parseSplit(_ json: String?, fallback: [String] = [Member.me]) -> Split {
        guard let json, let object = try? JSONSerialization.jsonObject(with: Data(json.utf8)) as? [String: Any] else { return .equal(fallback) }
        if object["mode"] as? String == "equal", let ids = object["ids"] as? [String] { return .equal(ids) }
        if object["mode"] as? String == "amount", let amounts = object["amounts"] as? [String: Any] {
            // A dictionary forgets the order the shares were written in, and
            // the order decides who gets an odd cent: read it off the text.
            let place = { (id: String) in json.range(of: quoted(id) + ":")?.lowerBound ?? json.endIndex }
            let list = amounts.compactMap { id, value in (value as? NSNumber).map { (id: id, amount: $0.intValue) } }
            return .amounts(list.sorted { place($0.id) < place($1.id) })
        }
        return .equal(fallback)
    }

    static func encode(_ members: [Member]) -> String {
        "[" + members.map { "{\"id\":\(quoted($0.id)),\"name\":\(quoted($0.name))}" }.joined(separator: ",") + "]"
    }

    /// The people of a trip other than me.
    static func parseMembers(_ json: String?) -> [Member] {
        guard let json, let list = try? JSONSerialization.jsonObject(with: Data(json.utf8)) as? [Any] else { return [] }
        return list.compactMap { item in
            guard let m = item as? [String: Any], let id = m["id"] as? String, id != Member.me else { return nil }
            return Member(id: id, name: m["name"] as? String ?? "")
        }
    }

    // MARK: Settling up

    struct Bill: Sendable {
        let amount: Int
        let cur: String?
        let payer: String
        let split: Split
    }

    struct Transfer: Hashable, Sendable {
        let from: String
        let to: String
        /// CNY cents.
        let amount: Int
    }

    struct Balance: Identifiable, Hashable, Sendable {
        let id: String
        /// What they paid for the group, CNY cents.
        var paid = 0
        /// Their share of everything, CNY cents.
        var owed = 0
        /// Positive: the group owes them; negative: they owe. Settlements included.
        var net = 0
    }

    static func balances(_ ids: [String], _ bills: [Bill], _ settlements: [Transfer], rate: Double) -> [Balance] {
        var list = ids.map { Balance(id: $0) }
        func at(_ id: String) -> Int {
            if let i = list.firstIndex(where: { $0.id == id }) { return i }
            list.append(Balance(id: id))
            return list.count - 1
        }
        for bill in bills {
            list[at(bill.payer)].paid += toCny(bill.amount, bill.cur, rate)
            for share in cnyShares(bill.amount, bill.cur, rate, bill.split) { list[at(share.id)].owed += share.amount }
        }
        for i in list.indices { list[i].net = list[i].paid - list[i].owed }
        for s in settlements {
            list[at(s.from)].net += s.amount
            list[at(s.to)].net -= s.amount
        }
        return list
    }

    /// The fewest-ish transfers that zero every balance: the largest debtor
    /// pays the largest creditor until one side is even, repeated.
    static func settleUp(_ list: [Balance]) -> [Transfer] {
        var debt = list.filter { $0.net < 0 }.map { (id: $0.id, v: -$0.net) }
        var cred = list.filter { $0.net > 0 }.map { (id: $0.id, v: $0.net) }
        var out: [Transfer] = []
        while !debt.isEmpty, !cred.isEmpty {
            // A stable sort, as JavaScript's: equal amounts keep their order.
            debt = debt.enumerated().sorted { $0.element.v != $1.element.v ? $0.element.v > $1.element.v : $0.offset < $1.offset }.map(\.element)
            cred = cred.enumerated().sorted { $0.element.v != $1.element.v ? $0.element.v > $1.element.v : $0.offset < $1.offset }.map(\.element)
            let v = min(debt[0].v, cred[0].v)
            out.append(Transfer(from: debt[0].id, to: cred[0].id, amount: v))
            debt[0].v -= v
            cred[0].v -= v
            if debt[0].v == 0 { debt.removeFirst() }
            if cred[0].v == 0 { cred.removeFirst() }
        }
        return out
    }
}
