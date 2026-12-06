// Subscriptions: a fixed amount charged on a schedule. Each charge becomes an
// ordinary ledger record (transactions.sub_id), so the month counts it. A
// port of the Mac app's src/lib/subscription.ts: both devices must agree on
// which days are charge days, or they would record different ones.
import Foundation

enum CycleUnit: String, Sendable {
    case week, month, year
}

struct Cycle: Hashable, Sendable {
    var unit: CycleUnit
    /// Every how many units: 3 months is a quarter.
    var every: Int

    /// The cycles the form offers.
    static let presets: [(label: String, cycle: Cycle)] = [
        ("每周", Cycle(unit: .week, every: 1)),
        ("每月", Cycle(unit: .month, every: 1)),
        ("每季度", Cycle(unit: .month, every: 3)),
        ("每半年", Cycle(unit: .month, every: 6)),
        ("每年", Cycle(unit: .year, every: 1)),
    ]

    var label: String {
        if let preset = Self.presets.first(where: { $0.cycle == self }) { return preset.label }
        return "每 \(every) \(unit == .week ? "周" : unit == .month ? "个月" : "年")"
    }

    /// "月" / "季" / "年": what one charge pays for, for "¥25/月".
    var short: String {
        switch unit {
        case .week: every == 1 ? "周" : "\(every)周"
        case .year: every == 1 ? "年" : "\(every)年"
        case .month: every == 1 ? "月" : every == 3 ? "季" : every == 6 ? "半年" : "\(every)个月"
        }
    }

    /// The k-th charge (k = 0 is the first). Monthly and yearly charges keep
    /// the first one's day of month, falling back to the month's last day: a
    /// plan started on Jan 31 charges Feb 28, then Mar 31.
    func charge(from start: String, _ k: Int) -> String {
        if unit == .week { return Day.add(start, days: 7 * every * k) }
        let p = start.split(separator: "-").compactMap { Int($0) }
        guard p.count == 3 else { return start }
        let total = p[1] - 1 + (unit == .year ? 12 : 1) * every * k
        let month = String(format: "%04d-%02d", p[0] + total / 12, total % 12 + 1)
        return month + String(format: "-%02d", min(p[2], Day.days(in: month)))
    }

    /// Charges from `from` through `to`, both included, oldest first.
    func charges(from start: String, between from: String, and to: String) -> [String] {
        var out: [String] = []
        for k in 0..<5000 {
            let d = charge(from: start, k)
            if d > to { break }
            if d >= from { out.append(d) }
        }
        return out
    }

    /// The first charge on or after `day`.
    func next(from start: String, onOrAfter day: String) -> String {
        var k = 0
        while true {
            let d = charge(from: start, k)
            if d >= day || k > 5000 { return d }
            k += 1
        }
    }

    /// The next charge still to come: from today on, but after `last` (the
    /// latest recorded one), so a charge already recorded today points to the
    /// one after.
    func upcoming(from start: String, today: String, last: String?) -> String {
        next(from: start, onOrAfter: last.map { $0 >= today ? Day.add($0, days: 1) : today } ?? today)
    }

    /// What it costs per month on average, in hundredths.
    func monthly(_ amount: Int) -> Int {
        let a = Double(amount)
        let perUnit = unit == .week ? a * 52 / 12 : unit == .year ? a / 12 : a
        return MoneyMath.round(perUnit / Double(every))
    }

    func yearly(_ amount: Int) -> Int {
        let a = Double(amount)
        let perUnit = unit == .week ? a * 52 : unit == .year ? a : a * 12
        return MoneyMath.round(perUnit / Double(every))
    }
}

enum Charges {
    /// Charges that are due by `today` and not recorded yet. `last` is the
    /// latest charge ever recorded for it, deleted ones included, so a charge
    /// the user removed never comes back and a changed schedule never doubles
    /// up. Charges before `trackFrom` are not recorded automatically, and none
    /// on or after `end`, the day it was stopped.
    static func due(_ cycle: Cycle, start: String, trackFrom: String, end: String?, last: String?, today: String) -> [String] {
        var to = today
        if let end, end <= to { to = Day.add(end, days: -1) }
        return cycle.charges(from: start, between: max(start, trackFrom), and: to).filter { last == nil || $0 > last! }
    }

    /// The id of the record for one charge. The same on every device, so two
    /// devices recording the same charge before they sync make one row.
    static func id(_ subscription: String, _ date: String) -> String {
        subscription + "-" + date.replacingOccurrences(of: "-", with: "")
    }

    static func days(from a: String, to b: String) -> Int {
        Day.calendar.dateComponents([.day], from: Day.date(a), to: Day.date(b)).day ?? 0
    }

    /// "今天" / "明天" / "3 天后" / "12 天前".
    static func distance(from today: String, to day: String) -> String {
        let n = days(from: today, to: day)
        if n == 0 { return "今天" }
        if n == 1 { return "明天" }
        return n > 0 ? "\(n) 天后" : "\(-n) 天前"
    }

    /// How long since the first charge: "3 年 2 个月", "5 个月", "12 天".
    static func since(_ start: String, today: String) -> String {
        let a = start.split(separator: "-").compactMap { Int($0) }
        let b = today.split(separator: "-").compactMap { Int($0) }
        guard a.count == 3, b.count == 3 else { return "" }
        var months = (b[0] - a[0]) * 12 + b[1] - a[1]
        if b[2] < a[2] { months -= 1 }
        if months < 1 { return "\(max(0, days(from: start, to: today))) 天" }
        return [months / 12 > 0 ? "\(months / 12) 年" : nil, months % 12 > 0 ? "\(months % 12) 个月" : nil].compactMap { $0 }.joined(separator: " ")
    }
}
