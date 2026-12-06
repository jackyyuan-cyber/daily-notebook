// 最近删除: what was deleted and can still come back. Notes and journal days
// stay here until removed for good (as in the Mac app's trash); todos and
// records deleted in the last 30 days are listed too, since a delete is only
// marked and putting one back is just clearing the mark.
import Foundation

struct DeletedItem: Identifiable, Hashable {
    enum Kind: Hashable {
        case note, journal, todo, record
    }

    let kind: Kind
    let rowID: String
    let title: String
    let detail: String
    let deleted: Date
    /// A record's amount, signed: spending is negative.
    var amount: Int?
    /// A record's category icon.
    var symbol: String?

    var id: String { "\(kind)-\(rowID)" }
}

extension Store {
    /// How long deleted todos and records are listed.
    static let trashDays = 30

    func recentlyDeleted() -> [DeletedItem] {
        let since = SQLValue.int(Int64(Day.millis()) - Int64(Self.trashDays) * 86_400_000)
        func date(_ r: Row) -> Date { Date(timeIntervalSince1970: Double(r.int("deleted_at")) / 1000) }

        let notes = rows(
            """
            SELECT id, kind, title, journal_date, substr(plain, 1, 120) AS snippet, deleted_at FROM notes
            WHERE deleted_at IS NOT NULL ORDER BY deleted_at DESC LIMIT 500
            """
        ).map { r in
            let journal = r.string("kind") == "journal"
            let day = r.string("journal_date")
            let snippet = r.string("snippet").replacing("\n", with: " ").trimmingCharacters(in: .whitespaces)
            return DeletedItem(
                kind: journal ? .journal : .note, rowID: r.string("id"),
                title: journal ? "\(Day.friendly(day)) \(Day.weekday(day))" : r.string("title").isEmpty ? "无标题" : r.string("title"),
                detail: snippet, deleted: date(r))
        }
        let todos = rows(
            "SELECT id, title, due_date, deleted_at FROM todos WHERE deleted_at >= ? ORDER BY deleted_at DESC LIMIT 200", [since]
        ).map { r in
            DeletedItem(
                kind: .todo, rowID: r.string("id"), title: r.string("title").isEmpty ? "无标题" : r.string("title"),
                detail: r.optString("due_date").map { "截止 " + Day.friendly($0) } ?? "", deleted: date(r))
        }
        // A bill of a deleted trip or a charge of a deleted subscription went
        // with it, and would come back without it: those are not listed.
        let records = rows(
            """
            SELECT id, type, amount, category, note, date, deleted_at FROM transactions
            WHERE deleted_at >= ? AND \(Self.counted)
              AND (trip_id IS NULL OR trip_id IN (SELECT id FROM trips WHERE \(Self.live)))
              AND (sub_id IS NULL OR sub_id IN (SELECT id FROM subscriptions WHERE \(Self.live)))
            ORDER BY deleted_at DESC LIMIT 200
            """, [since]
        ).map { r in
            let category = Categories.find(r.string("category"))
            let income = r.string("type") == "income"
            return DeletedItem(
                kind: .record, rowID: r.string("id"), title: r.string("note").isEmpty ? category.label : r.string("note"),
                detail: "\(category.label) · \(Day.friendly(r.string("date")))", deleted: date(r),
                amount: income ? r.int("amount") : -r.int("amount"), symbol: category.symbol)
        }
        return (notes + todos + records).sorted { $0.deleted > $1.deleted }
    }

    func restore(_ item: DeletedItem) {
        switch item.kind {
        case .journal:
            // The day was written again since: what comes back joins it.
            let trashed = rows("SELECT journal_date, content FROM notes WHERE id = ?", [.text(item.rowID)]).first
            if let trashed, let live = rows(
                "SELECT id, content FROM notes WHERE \(Self.live) AND kind = 'journal' AND journal_date = ? AND id <> ? LIMIT 1",
                [.text(trashed.string("journal_date")), .text(item.rowID)]
            ).first {
                var doc = Doc.parse(live.string("content"))
                doc["content"] = Doc.children(doc) + Doc.blocks(trashed.string("content"))
                writeJournal(live.string("id"), doc)
                purgeNote(item.rowID)
            } else {
                restoreNote(item.rowID)
            }
        case .note: restoreNote(item.rowID)
        case .todo: restoreTodo(item.rowID)
        case .record: restoreTransaction(item.rowID)
        }
    }
}
