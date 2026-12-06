// 事项预算 and 订阅 in the database. The SQL follows the Mac app's
// src/db/repo.ts, so both write the same rows.
import Foundation

// MARK: - Records

struct Trip: Identifiable, Hashable {
    var id = newID()
    var name = ""
    var start: String?
    var end: String?
    /// The whole group's budget, CNY cents; 0 for none.
    var budget = 0
    /// Foreign currency code, "" for none.
    var cur = ""
    /// CNY per unit of `cur`.
    var rate = 1.0
    /// The people on it other than me.
    var members: [Member] = []
    var note = ""
    var archived = false

    /// The whole group's spending so far, CNY cents.
    var spent = 0
    /// My share of it.
    var mine = 0
    /// Sum of the plan, CNY cents.
    var planned = 0
    var count = 0

    var everyone: [Member] { [Member(id: Member.me, name: "我")] + members }
    var shared: Bool { !members.isEmpty }

    func name(of id: String) -> String { everyone.first { $0.id == id }?.name ?? "已移除" }
}

/// A trip's spending row: a transaction with the whole bill and its split.
struct TripExpense: Identifiable {
    var id = newID()
    var tripID: String
    var planID: String?
    /// My share, CNY cents.
    var mine = 0
    var category = "food"
    var note = ""
    var date: String
    /// "" for CNY, else the trip's currency.
    var cur = ""
    /// The whole bill in `cur`.
    var total = 0
    var payer = Member.me
    var split: Split
}

struct TripPlan: Identifiable, Hashable {
    var id = newID()
    var tripID: String
    var title = ""
    var category = "transport"
    var cur = ""
    var amount = 0
}

struct Settlement: Identifiable, Hashable {
    let id: String
    let from: String
    let to: String
    /// CNY cents.
    let amount: Int
    let date: String
}

struct Subscription: Identifiable, Hashable {
    var id = newID()
    var name = ""
    /// Per charge, in hundredths of `cur`.
    var amount = 0
    /// "" for CNY, else a currency code; `rate` is CNY per unit of it.
    var cur = ""
    var rate = 1.0
    var category = "software"
    var cycle = Cycle(unit: .month, every: 1)
    /// The first charge; later ones follow from it.
    var start: String
    var trackFrom = ""
    /// Stopped on this day; nil while running.
    var end: String?
    var note = ""

    /// What its recorded charges add up to, and how many.
    var paid = 0
    var count = 0
    var last: String?

    /// One charge in CNY cents.
    var charge: Int { MoneyMath.toCny(amount, cur, rate) }
    var monthly: Int { cycle.monthly(charge) }
    /// "¥25/月", or "$20/月" in its own currency.
    var perCycle: String { MoneyMath.format(amount, cur) + "/" + cycle.short }

    /// The next charge still to come; nil once stopped.
    func next(today: String) -> String? {
        end == nil ? cycle.upcoming(from: start, today: today, last: last) : nil
    }
}

struct Charge: Identifiable, Hashable {
    let id: String
    /// CNY cents.
    let amount: Int
    let date: String
    let cur: String
    let original: Int?
}

// MARK: - Store

extension Store {
    private static let cnyTotal = "CASE WHEN COALESCE(t.cur, '') = '' THEN t.orig_amount ELSE ROUND(t.orig_amount * tr.rate) END"
    private static let planCny = "CASE WHEN p.cur = '' THEN p.amount ELSE ROUND(p.amount * tr.rate) END"

    private var stamp: Int64 { Int64(Day.millis()) }

    // MARK: Trips

    private func trips(where filter: String, _ params: [SQLValue] = []) -> [Trip] {
        rows(
            """
            SELECT tr.*,
              COALESCE((SELECT SUM(\(Self.cnyTotal)) FROM transactions t WHERE t.trip_id = tr.id AND t.deleted_at IS NULL), 0) AS spent,
              COALESCE((SELECT SUM(t.amount) FROM transactions t WHERE t.trip_id = tr.id AND t.deleted_at IS NULL), 0) AS mine,
              COALESCE((SELECT COUNT(*) FROM transactions t WHERE t.trip_id = tr.id AND t.deleted_at IS NULL), 0) AS count,
              COALESCE((SELECT SUM(\(Self.planCny)) FROM trip_plans p WHERE p.trip_id = tr.id AND p.deleted_at IS NULL), 0) AS planned
            FROM trips tr WHERE tr.deleted_at IS NULL\(filter)
            ORDER BY tr.archived, COALESCE(tr.start_date, '9999') DESC, tr.created_at DESC
            """, params
        ).map { r in
            Trip(
                id: r.string("id"), name: r.string("name"), start: r.optString("start_date"), end: r.optString("end_date"), budget: r.int("budget"),
                cur: r.string("cur"), rate: r.double("rate") ?? 1, members: MoneyMath.parseMembers(r.optString("members")), note: r.string("note"),
                archived: r.int("archived") != 0, spent: r.int("spent"), mine: r.int("mine"), planned: r.int("planned"), count: r.int("count"))
        }
    }

    /// Running ones first, then by start date, newest first.
    func trips() -> [Trip] { trips(where: "") }

    func trip(_ id: String) -> Trip? { trips(where: " AND tr.id = ?", [.text(id)]).first }

    func saveTrip(_ trip: Trip, new: Bool) {
        let now = stamp
        let values: [SQLValue] = [
            .text(trip.name), SQLValue(trip.start), SQLValue(trip.end), .int(Int64(trip.budget)), .text(trip.cur), .real(trip.cur.isEmpty ? 1 : trip.rate),
            .text(MoneyMath.encode(trip.members)), .text(trip.note), .int(trip.archived ? 1 : 0),
        ]
        write {
            guard !new else {
                try db.execute(
                    """
                    INSERT INTO trips(id, name, start_date, end_date, budget, cur, rate, members, note, archived, created_at, updated_at)
                    VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
                    """, [.text(trip.id)] + values + [.int(now), .int(now)])
                return
            }
            try db.transaction {
                try db.execute(
                    """
                    UPDATE trips SET name = ?, start_date = ?, end_date = ?, budget = ?, cur = ?, rate = ?, members = ?, note = ?,
                      archived = ?, updated_at = ? WHERE id = ?
                    """, values + [.int(now), .text(trip.id)])
                // A new rate changes what my share of each bill is worth in CNY.
                let rate = trip.cur.isEmpty ? 1 : trip.rate
                for r in try db.query("SELECT id, amount, cur, orig_amount, split FROM transactions WHERE trip_id = ? AND \(Self.live)", [.text(trip.id)]) {
                    let mine = MoneyMath.mine(r.int("orig_amount"), r.optString("cur"), rate, MoneyMath.parseSplit(r.optString("split")))
                    if mine != r.int("amount") {
                        try db.execute("UPDATE transactions SET amount = ?, updated_at = ? WHERE id = ?", [.int(Int64(mine)), .int(now), .text(r.string("id"))])
                    }
                }
            }
        }
    }

    /// Removes a trip with its plan, settlements and spending.
    func deleteTrip(_ id: String) {
        let now = stamp
        write {
            try db.transaction {
                for (table, column) in [("trips", "id"), ("trip_plans", "trip_id"), ("trip_settlements", "trip_id"), ("transactions", "trip_id")] {
                    try db.execute("UPDATE \(table) SET deleted_at = ?, updated_at = ? WHERE \(column) = ? AND \(Self.live)", [.int(now), .int(now), .text(id)])
                }
            }
        }
    }

    private func expenses(where filter: String, _ params: [SQLValue]) -> [TripExpense] {
        rows(
            """
            SELECT id, trip_id, plan_id, amount, category, note, date, cur, orig_amount, payer, split FROM transactions
            WHERE \(filter) AND \(Self.live) ORDER BY date DESC, created_at DESC
            """, params
        ).map { r in
            TripExpense(
                id: r.string("id"), tripID: r.string("trip_id"), planID: r.optString("plan_id"), mine: r.int("amount"), category: r.string("category"),
                note: r.string("note"), date: r.string("date"), cur: r.string("cur"), total: r.optInt("orig_amount") ?? r.int("amount"),
                payer: r.optString("payer").flatMap { $0.isEmpty ? nil : $0 } ?? Member.me, split: MoneyMath.parseSplit(r.optString("split")))
        }
    }

    func tripExpenses(_ trip: String) -> [TripExpense] { expenses(where: "trip_id = ?", [.text(trip)]) }

    /// A record of the month list, if it is a trip's bill.
    func tripExpense(_ id: String) -> TripExpense? { expenses(where: "id = ? AND trip_id IS NOT NULL", [.text(id)]).first }

    func saveTripExpense(_ e: TripExpense, new: Bool) {
        guard e.total > 0 else { return }
        let rate = rows("SELECT rate FROM trips WHERE id = ?", [.text(e.tripID)]).first?.double("rate") ?? 1
        let now = stamp
        let values: [SQLValue] = [
            .int(Int64(MoneyMath.mine(e.total, e.cur, rate, e.split))), .text(e.category), .text(e.note.trimmingCharacters(in: .whitespacesAndNewlines)),
            .text(e.date), .text(e.tripID), SQLValue(e.planID), .text(e.cur), .int(Int64(e.total)), .text(e.payer), .text(MoneyMath.encode(e.split)),
        ]
        write {
            if new {
                try db.execute(
                    """
                    INSERT INTO transactions(id, type, amount, category, note, date, trip_id, plan_id, cur, orig_amount, payer, split,
                      created_at, updated_at) VALUES (?, 'expense', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
                    """, [.text(e.id)] + values + [.int(now), .int(now)])
            } else {
                try db.execute(
                    """
                    UPDATE transactions SET type = 'expense', amount = ?, category = ?, note = ?, date = ?, trip_id = ?, plan_id = ?,
                      cur = ?, orig_amount = ?, payer = ?, split = ?, updated_at = ? WHERE id = ?
                    """, values + [.int(now), .text(e.id)])
            }
        }
    }

    func plans(_ trip: String) -> [TripPlan] {
        rows("SELECT id, trip_id, title, category, cur, amount FROM trip_plans WHERE trip_id = ? AND \(Self.live) ORDER BY sort, created_at", [.text(trip)])
            .map {
                TripPlan(
                    id: $0.string("id"), tripID: $0.string("trip_id"), title: $0.string("title"), category: $0.string("category"), cur: $0.string("cur"),
                    amount: $0.int("amount"))
            }
    }

    func savePlan(_ p: TripPlan, new: Bool) {
        let now = stamp
        let title = p.title.trimmingCharacters(in: .whitespacesAndNewlines)
        write {
            if new {
                try db.execute(
                    "INSERT INTO trip_plans(id, trip_id, title, category, cur, amount, sort, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
                    [.text(p.id), .text(p.tripID), .text(title), .text(p.category), .text(p.cur), .int(Int64(p.amount)), .int(now), .int(now), .int(now)])
            } else {
                try db.execute(
                    "UPDATE trip_plans SET title = ?, category = ?, cur = ?, amount = ?, updated_at = ? WHERE id = ?",
                    [.text(title), .text(p.category), .text(p.cur), .int(Int64(p.amount)), .int(now), .text(p.id)])
            }
        }
    }

    /// Spending recorded against a deleted plan line counts as unplanned.
    func deletePlan(_ id: String) {
        let now = stamp
        write { try db.execute("UPDATE trip_plans SET deleted_at = ?, updated_at = ? WHERE id = ?", [.int(now), .int(now), .text(id)]) }
    }

    func settlements(_ trip: String) -> [Settlement] {
        rows(
            "SELECT id, from_id, to_id, amount, date FROM trip_settlements WHERE trip_id = ? AND \(Self.live) ORDER BY date DESC, created_at DESC",
            [.text(trip)]
        ).map { Settlement(id: $0.string("id"), from: $0.string("from_id"), to: $0.string("to_id"), amount: $0.int("amount"), date: $0.string("date")) }
    }

    func addSettlement(trip: String, _ transfer: MoneyMath.Transfer) {
        let now = stamp
        write {
            try db.execute(
                "INSERT INTO trip_settlements(id, trip_id, from_id, to_id, amount, date, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
                [.text(newID()), .text(trip), .text(transfer.from), .text(transfer.to), .int(Int64(transfer.amount)), .text(today), .int(now), .int(now)])
        }
    }

    func deleteSettlement(_ id: String) {
        let now = stamp
        write { try db.execute("UPDATE trip_settlements SET deleted_at = ?, updated_at = ? WHERE id = ?", [.int(now), .int(now), .text(id)]) }
    }

    // MARK: Subscriptions

    private func subscription(_ r: Row) -> Subscription {
        Subscription(
            id: r.string("id"), name: r.string("name"), amount: r.int("amount"), cur: r.string("cur"), rate: r.double("rate") ?? 1,
            category: r.string("category"), cycle: Cycle(unit: CycleUnit(rawValue: r.string("unit")) ?? .month, every: max(1, r.int("every"))),
            start: r.string("start_date"), trackFrom: r.string("track_from"), end: r.optString("end_date"), note: r.string("note"), paid: r.int("paid"),
            count: r.int("count"), last: r.optString("last_date"))
    }

    /// Records every charge that is due and not recorded yet. Runs before the
    /// ledger is read, so a charge shows up on its day without anyone entering
    /// it. Ids are derived from the charge: running it twice, or on two
    /// devices, writes each charge once. Writes nothing when nothing is due.
    func chargeDue() {
        let subs = rows("SELECT * FROM subscriptions WHERE \(Self.live)").map(subscription)
        guard !subs.isEmpty else { return }
        var last: [String: String] = [:]
        for r in rows("SELECT sub_id, MAX(date) AS last FROM transactions WHERE sub_id IS NOT NULL GROUP BY sub_id") { last[r.string("sub_id")] = r.optString("last") }
        let due = subs.flatMap { s in
            Charges.due(s.cycle, start: s.start, trackFrom: s.trackFrom, end: s.end, last: last[s.id], today: today).map { (s, $0) }
        }
        guard !due.isEmpty else { return }
        let now = stamp
        write {
            try db.transaction {
                for (s, date) in due {
                    try db.execute(
                        """
                        INSERT OR IGNORE INTO transactions(id, type, amount, category, note, date, sub_id, cur, orig_amount, created_at, updated_at)
                        VALUES (?, 'expense', ?, ?, ?, ?, ?, ?, ?, ?, ?)
                        """,
                        [
                            .text(Charges.id(s.id, date)), .int(Int64(s.charge)), .text(s.category), .text(s.name), .text(date), .text(s.id),
                            s.cur.isEmpty ? .null : .text(s.cur), s.cur.isEmpty ? .null : .int(Int64(s.amount)), .int(now), .int(now),
                        ])
                }
            }
        }
    }

    func subscriptions() -> [Subscription] {
        chargeDue()
        return rows(
            """
            SELECT s.*, COALESCE(SUM(t.amount), 0) AS paid, COUNT(t.id) AS count, MAX(t.date) AS last_date
            FROM subscriptions s LEFT JOIN transactions t ON t.sub_id = s.id AND t.deleted_at IS NULL
            WHERE s.deleted_at IS NULL GROUP BY s.id ORDER BY s.created_at
            """
        ).map(subscription)
    }

    /// A subscription's recorded charges, newest first.
    func charges(of id: String) -> [Charge] {
        chargeDue()
        return rows("SELECT id, amount, date, cur, orig_amount FROM transactions WHERE sub_id = ? AND \(Self.live) ORDER BY date DESC", [.text(id)]).map {
            Charge(id: $0.string("id"), amount: $0.int("amount"), date: $0.string("date"), cur: $0.string("cur"), original: $0.optInt("orig_amount"))
        }
    }

    /// `backfill` is for a new one: record the charges before today as well.
    func saveSubscription(_ s: Subscription, new: Bool, backfill: Bool = false) {
        let now = stamp
        let rate = s.cur.isEmpty ? 1 : s.rate
        let fields: [SQLValue] = [
            .text(s.name), .int(Int64(s.amount)), .text(s.cur), .real(rate), .text(s.category), .text(s.cycle.unit.rawValue), .int(Int64(s.cycle.every)),
            .text(s.start),
        ]
        write {
            guard !new else {
                try db.execute(
                    """
                    INSERT INTO subscriptions(id, name, amount, cur, rate, category, unit, every, start_date, track_from, end_date, note,
                      created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
                    """, [.text(s.id)] + fields + [.text(backfill ? s.start : today), SQLValue(s.end), .text(s.note), .int(now), .int(now)])
                return
            }
            try db.transaction {
                let old = try db.query("SELECT unit, every, start_date, track_from, end_date FROM subscriptions WHERE id = ?", [.text(s.id)]).first
                var trackFrom = old?.string("track_from") ?? today
                // A new schedule, or a restart, records from today on: the
                // charges already recorded stand, and the gap is not filled in.
                let rescheduled =
                    old.map { $0.string("unit") != s.cycle.unit.rawValue || $0.int("every") != s.cycle.every || $0.string("start_date") != s.start } ?? false
                let oldEnd = old?.optString("end_date")
                if (rescheduled || (oldEnd != nil && s.end == nil)) && trackFrom < today { trackFrom = today }
                try db.execute(
                    """
                    UPDATE subscriptions SET name = ?, amount = ?, cur = ?, rate = ?, category = ?, unit = ?, every = ?, start_date = ?,
                      track_from = ?, end_date = ?, note = ?, updated_at = ? WHERE id = ?
                    """, fields + [.text(trackFrom), SQLValue(s.end), .text(s.note), .int(now), .text(s.id)])
                // Stopped earlier than before (say, "I cancelled it last
                // month"): the charges recorded since then never happened.
                if let end = s.end, oldEnd == nil || end < oldEnd! {
                    try db.execute(
                        "UPDATE transactions SET deleted_at = ?, updated_at = ? WHERE sub_id = ? AND \(Self.live) AND date >= ?",
                        [.int(now), .int(now), .text(s.id), .text(end)])
                }
            }
        }
        chargeDue()
    }

    /// Stops it today, or starts it again (recording from today on).
    func setSubscriptionStopped(_ s: Subscription, _ stopped: Bool) {
        var s = s
        s.end = stopped ? today : nil
        saveSubscription(s, new: false)
    }

    /// Removes a subscription and its charges.
    func deleteSubscription(_ id: String) {
        let now = stamp
        write {
            try db.transaction {
                try db.execute("UPDATE subscriptions SET deleted_at = ?, updated_at = ? WHERE id = ?", [.int(now), .int(now), .text(id)])
                try db.execute("UPDATE transactions SET deleted_at = ?, updated_at = ? WHERE sub_id = ? AND \(Self.live)", [.int(now), .int(now), .text(id)])
            }
        }
    }
}
