// Calendar days are "YYYY-MM-DD" strings in local time, as the Mac app
// stores them (src/lib/date.ts); months are "YYYY-MM".
import Foundation

enum Day {
    static let calendar: Calendar = {
        var c = Calendar(identifier: .gregorian)
        c.firstWeekday = 2
        // Follows the phone into another time zone; a fixed one would keep
        // the day of wherever the app was opened.
        c.timeZone = .autoupdatingCurrent
        return c
    }()

    static func iso(_ date: Date = .now) -> String {
        let c = calendar.dateComponents([.year, .month, .day], from: date)
        return String(format: "%04d-%02d-%02d", c.year ?? 0, c.month ?? 1, c.day ?? 1)
    }

    static func date(_ iso: String) -> Date {
        let p = iso.split(separator: "-").compactMap { Int($0) }
        let c = DateComponents(year: p.first ?? 1970, month: p.count > 1 ? p[1] : 1, day: p.count > 2 ? p[2] : 1)
        return calendar.date(from: c) ?? .now
    }

    static func today() -> String { iso() }

    static func add(_ iso: String, days: Int) -> String {
        self.iso(calendar.date(byAdding: .day, value: days, to: date(iso)) ?? .now)
    }

    static func month(_ iso: String) -> String { String(iso.prefix(7)) }

    static func add(month: String, _ delta: Int) -> String {
        Day.month(iso(calendar.date(byAdding: .month, value: delta, to: date(month + "-01")) ?? .now))
    }

    static func days(in month: String) -> Int {
        calendar.range(of: .day, in: .month, for: date(month + "-01"))?.count ?? 30
    }

    /// Day of the month, 1…31.
    static func dayNumber(_ iso: String) -> Int { Int(iso.suffix(2)) ?? 1 }

    /// 0 for Monday … 6 for Sunday.
    static func weekdayIndex(_ iso: String) -> Int {
        (calendar.component(.weekday, from: date(iso)) + 5) % 7
    }

    static let weekdayLetters = ["一", "二", "三", "四", "五", "六", "日"]

    /// 周五
    static func weekday(_ iso: String) -> String { "周" + weekdayLetters[weekdayIndex(iso)] }

    /// 12月4日
    static func monthDay(_ iso: String) -> String {
        let p = iso.split(separator: "-").compactMap { Int($0) }
        return p.count == 3 ? "\(p[1])月\(p[2])日" : iso
    }

    /// 今天 / 昨天 / 明天 / 12月4日 / 2025年12月4日
    static func friendly(_ iso: String) -> String {
        let t = today()
        if iso == t { return "今天" }
        if iso == add(t, days: -1) { return "昨天" }
        if iso == add(t, days: 1) { return "明天" }
        return iso.prefix(4) == t.prefix(4) ? monthDay(iso) : "\(iso.prefix(4))年\(monthDay(iso))"
    }

    /// 21:08
    static func clock(_ date: Date = .now) -> String {
        let c = calendar.dateComponents([.hour, .minute], from: date)
        return String(format: "%02d:%02d", c.hour ?? 0, c.minute ?? 0)
    }

    /// When a record was last changed, for lists: 21:08 today, else the day.
    static func stamp(_ date: Date) -> String {
        let day = iso(date)
        return day == today() ? clock(date) : friendly(day)
    }

    static func millis(_ date: Date = .now) -> Int { Int(date.timeIntervalSince1970 * 1000) }
}

/// A sortable, collision-resistant id: time prefix + random suffix (src/lib/id.ts).
func newID() -> String {
    let time = String(Day.millis(), radix: 36)
    let padded = String(repeating: "0", count: max(0, 9 - time.count)) + time
    let random = (0..<8).map { _ -> String in
        let s = String(UInt8.random(in: .min ... .max), radix: 36)
        return s.count < 2 ? "0" + s : s
    }
    return padded + random.joined().prefix(12)
}
