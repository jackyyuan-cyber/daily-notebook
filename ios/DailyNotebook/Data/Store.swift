// Typed queries for every module; views never write SQL themselves. The SQL
// follows the Mac app's src/db/repo.ts so both mean the same by "today's
// todos" or "this month's spending".
import Foundation
import Observation
import os

// MARK: - Records

struct HeatCell: Identifiable {
    let id: Int
    let date: String
    /// 0 nothing written, 1 a little, 2 a lot.
    let level: Int
    let isToday: Bool
    let isFuture: Bool
}

struct DaySummary: Identifiable, Hashable {
    let date: String
    let snippet: String
    var id: String { date }
}

struct JournalHomeData {
    var entries: [JournalEntry] = []
    var heat: [HeatCell] = []
    var streak = 0
    var daysWritten = 0
    var past: [DaySummary] = []
}

struct NoteSummary: Identifiable, Hashable {
    let id: String
    let title: String
    let snippet: String
    let tags: [String]
    let pinned: Bool
    let updated: Date
    let hasImage: Bool
}

struct NoteDetail {
    let id: String
    let title: String
    let content: String
    let updated: Date
    let pinned: Bool
    let folderID: String?
    /// The folder's name.
    let folder: String?
    /// The day, when this is a day's journal rather than a note.
    var journalDate: String?
}

/// A folder a note can be moved into, named with the folders above it.
struct FolderChoice: Identifiable, Hashable {
    let id: String
    let path: String
}

struct FolderCount: Identifiable, Hashable {
    let id: String
    let name: String
    /// Notes in the folder and the folders inside it.
    let count: Int
    /// The folder's own id and those of every folder inside it.
    let subtree: [String]
}

struct TagCount: Identifiable, Hashable {
    let tag: String
    let count: Int
    var id: String { tag }
}

struct NotesHomeData {
    var total = 0
    var pinned = 0
    /// Pinned notes, or the latest ones when nothing is pinned.
    var featured: [NoteSummary] = []
    /// The latest notes not pinned, while pinned ones fill the cards.
    var recent: [NoteSummary] = []
    var folders: [FolderCount] = []
    var tags: [TagCount] = []
}

enum NoteScope: Hashable {
    case all
    case folder(FolderCount)
    case tag(String)
}

struct Todo: Identifiable, Hashable {
    let id: String
    var title: String
    var note: String
    var done: Bool
    var due: String?
    var priority: Int
}

enum TodoFilter: Hashable, CaseIterable {
    case today, upcoming, all, done
}

struct TodoHomeData {
    var counts: [TodoFilter: Int] = [:]
    var overdue = 0
    /// Finished today, whatever their due date: they still count for the ring.
    var doneToday: [Todo] = []
    var items: [Todo] = []
}

struct Tx: Identifiable, Hashable {
    let id: String
    let income: Bool
    /// CNY cents.
    let amount: Int
    let category: String
    let note: String
    let date: String
    /// The trip it belongs to and that trip's name, for the list's tag.
    var trip: String?
    var tripName: String?
    /// The subscription it is a charge of, and its name.
    var subscription: String?
    var subscriptionName: String?
}

struct LedgerMonthData {
    var month = ""
    var expense = 0
    var income = 0
    var txs: [Tx] = []
    /// Spending of each day of the month, in cents.
    var daily: [Int] = []
}

struct SearchHit: Identifiable, Hashable {
    enum Target: Hashable {
        case note(String)
        case day(String)
        case todo(String)
        case record(String)
        case none
    }
    let id: String
    let hue: Hue
    let symbol: String
    let title: String
    let detail: String
    var amount: Int?
    var target: Target = .none
}

struct SearchSection: Identifiable {
    let title: String
    let hits: [SearchHit]
    var id: String { title }
}

// MARK: - Store

@Observable
final class Store {
    @ObservationIgnored let db: Database
    /// Goes up after every write; views reload their data when it changes.
    private(set) var revision = 0
    private(set) var today = Day.today()
    /// A failure worth telling the user about, shown once.
    var problem: String?

    @ObservationIgnored private let log = Logger(subsystem: "app.dailynotebook.ios", category: "store")
    /// How each note open for writing saves what it holds.
    @ObservationIgnored private var editors: [UUID: () -> Void] = [:]

    /// What was just deleted, and how to bring it back; the bar at the
    /// bottom of the screen offers it for a few seconds.
    private(set) var undoOffer: UndoOffer?

    init(db: Database) {
        self.db = db
    }

    /// Why the notebook could not be opened, and where its file is.
    struct OpenFailure: Error {
        let message: String
        /// The database file, when there is one to save a copy of.
        let file: URL?
    }

    /// The notebook on this device. It never stands in for one that failed
    /// to open: writing to a stand-in would lose everything typed, and a sync
    /// would fill it from the cloud.
    static func open() -> Result<Store, OpenFailure> {
        var file: URL?
        do {
            let dir = try FileManager.default.url(for: .applicationSupportDirectory, in: .userDomainMask, appropriateFor: nil, create: true)
            let path = dir.appending(path: "notebook.db")
            file = FileManager.default.fileExists(atPath: path.path) ? path : nil
            let db = try Database(path: path.path)
            // Files made before the database asked for this at opening.
            for suffix in ["", "-wal", "-shm"] {
                try? FileManager.default.setAttributes(
                    [.protectionKey: FileProtectionType.completeUnlessOpen], ofItemAtPath: path.path + suffix)
            }
            try Schema.migrate(db)
            let store = Store(db: db)
            #if DEBUG && targetEnvironment(simulator)
                SampleData.fillIfEmpty(store)
            #endif
            return .success(store)
        } catch {
            return .failure(OpenFailure(message: String(describing: error), file: file))
        }
    }

    // MARK: Undo

    struct UndoOffer: Identifiable {
        let id = UUID()
        let title: String
        let undo: () -> Void
    }

    private func offerUndo(_ title: String, _ undo: @escaping () -> Void) {
        undoOffer = UndoOffer(title: title, undo: undo)
    }

    /// Brings back what `offer` deleted, if it is still the one on offer.
    func undo(_ offer: UndoOffer) {
        guard undoOffer?.id == offer.id else { return }
        undoOffer = nil
        offer.undo()
    }

    /// The offer timed out or was waved away.
    func dismissUndo(_ offer: UndoOffer) {
        if undoOffer?.id == offer.id { undoOffer = nil }
    }

    /// Whether this is the simulator's made-up notebook.
    var holdsSampleData: Bool { !rows("SELECT 1 FROM meta WHERE key = 'sample_data'").isEmpty }

    /// Call when the app comes back: the day may have changed.
    func refreshDay() {
        let now = Day.today()
        if now != today {
            today = now
            revision += 1
        }
    }

    /// Call after a sync wrote to the database: views reload what they show.
    func reloadAfterSync() { revision += 1 }

    /// An open note says how to save itself; nil once it closes.
    func setEditor(_ token: UUID, save: (() -> Void)?) { editors[token] = save }

    /// Writes what open notes hold. A sync starts with this, so it merges
    /// with the text on screen and not with a save still to come.
    func saveOpenEditors() {
        for save in editors.values { save() }
    }

    static let live = "deleted_at IS NULL"
    /// plain without surrounding blank lines (older rows kept them).
    private static let plain = "trim(plain, ' ' || char(10) || char(9))"
    /// A trip's spending I had no share in is not my ledger's.
    static let counted = "(trip_id IS NULL OR amount > 0)"

    func rows(_ sql: String, _ params: [SQLValue] = []) -> [Row] {
        do {
            return try db.query(sql, params)
        } catch {
            log.error("query failed: \(String(describing: error))")
            return []
        }
    }

    func write(_ body: () throws -> Void) {
        // Undo is for the last thing done: any later change ends the offer.
        undoOffer = nil
        do {
            try body()
            revision += 1
        } catch {
            log.error("write failed: \(String(describing: error))")
            problem = "没有保存成功。\(error)"
        }
    }

    // MARK: Journal

    func journalEntries(on date: String) -> [JournalEntry] {
        rows("SELECT content FROM notes WHERE \(Self.live) AND kind = 'journal' AND journal_date = ? LIMIT 1", [.text(date)])
            .first.map { Doc.entries($0.string("content")) } ?? []
    }

    /// The days of a month with something written (journalDatesInMonth).
    func journalDays(in month: String) -> Set<String> {
        Set(
            rows(
                """
                SELECT journal_date FROM notes WHERE \(Self.live) AND kind = 'journal' AND journal_date LIKE ?
                AND (\(Self.plain) <> '' OR image_count > 0)
                """, [.text("\(month)-%")]
            ).map { $0.string("journal_date") })
    }

    /// The day shown, with how steadily the writing has gone up to today.
    func journalHome(showing date: String) -> JournalHomeData {
        var data = JournalHomeData()
        data.entries = journalEntries(on: date)

        // Five weeks, Monday first, ending with this week.
        let start = Day.add(today, days: -Day.weekdayIndex(today) - 28)
        var size: [String: Int] = [:]
        for r in rows(
            """
            SELECT journal_date, length(\(Self.plain)) AS chars, COALESCE(image_count, 0) AS images FROM notes
            WHERE \(Self.live) AND kind = 'journal' AND journal_date >= ? AND journal_date <= ?
            """, [.text(start), .text(today)])
        {
            size[r.string("journal_date")] = r.int("chars") + r.int("images") * 120
        }
        data.heat = (0..<35).map { i in
            let date = Day.add(start, days: i)
            let chars = size[date] ?? 0
            return HeatCell(id: i, date: date, level: chars == 0 ? 0 : chars < 120 ? 1 : 2, isToday: date == today, isFuture: date > today)
        }
        data.daysWritten = data.heat.count { $0.level > 0 }

        let written = Set(
            rows(
                """
                SELECT journal_date FROM notes WHERE \(Self.live) AND kind = 'journal' AND journal_date <= ?
                AND (\(Self.plain) <> '' OR image_count > 0) ORDER BY journal_date DESC LIMIT 1000
                """, [.text(today)]
            ).map { $0.string("journal_date") })
        // Today not written yet does not break the run.
        var cursor = written.contains(today) ? today : Day.add(today, days: -1)
        while written.contains(cursor) {
            data.streak += 1
            cursor = Day.add(cursor, days: -1)
        }

        data.past = rows(
            """
            SELECT journal_date, substr(\(Self.plain), 1, 120) AS snippet FROM notes
            WHERE \(Self.live) AND kind = 'journal' AND journal_date < ? AND \(Self.plain) <> ''
            ORDER BY journal_date DESC LIMIT 7
            """, [.text(today)]
        ).map {
            DaySummary(date: $0.string("journal_date"), snippet: $0.string("snippet").replacing(#/(?m)^\d{1,2}:\d{2}\s+/#, with: ""))
        }
        return data
    }

    /// Adds a thought to today's journal, led by the time, creating the day's
    /// entry on first write. Its id derives from the date, so two devices
    /// writing the same day offline meet as one row.
    func appendToJournal(_ text: String) {
        guard !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
        let date = Day.today()
        write {
            try db.transaction {
                let find = "SELECT id, content, plain, tags FROM notes WHERE \(Self.live) AND kind = 'journal' AND journal_date = ? LIMIT 1"
                var entry = try db.query(find, [.text(date)]).first
                let now = Day.millis()
                if entry == nil {
                    try db.execute(
                        """
                        INSERT INTO notes(id, kind, journal_date, created_at, updated_at) VALUES (?, 'journal', ?, ?, ?)
                        ON CONFLICT(id) DO UPDATE SET deleted_at = NULL, content = '', plain = '', tags = '', open_tasks = '[]',
                          title = '', updated_at = excluded.updated_at
                        """, [.text("j-\(date)"), .text(date), .int(Int64(now)), .int(Int64(now))])
                    entry = try db.query(find, [.text(date)]).first
                }
                guard let entry else { return }
                let added = Doc.appending(text, to: entry.string("content"))
                let before = entry.string("plain").trimmingCharacters(in: .whitespacesAndNewlines)
                var tags = entry.string("tags").split(separator: " ").map(String.init)
                for tag in Doc.tags(in: added.plain) where !tags.contains(tag) { tags.append(tag) }
                try db.execute(
                    "UPDATE notes SET content = ?, plain = ?, tags = ?, updated_at = ? WHERE id = ?",
                    [
                        .text(added.content), .text([before, added.plain].filter { !$0.isEmpty }.joined(separator: "\n")),
                        .text(tags.joined(separator: " ")), .int(Int64(now)), .text(entry.string("id")),
                    ])
            }
        }
    }

    /// The row holding a day's journal, to open it in the editor.
    func journalID(on date: String) -> String? {
        rows("SELECT id FROM notes WHERE \(Self.live) AND kind = 'journal' AND journal_date = ? LIMIT 1", [.text(date)]).first?.string("id")
    }

    /// Takes one thought out of a day's journal, offering to put it back.
    func deleteJournalEntry(on date: String, _ entry: Int) {
        guard let row = rows("SELECT id, content FROM notes WHERE \(Self.live) AND kind = 'journal' AND journal_date = ? LIMIT 1", [.text(date)]).first
        else { return }
        let id = row.string("id")
        let before = row.string("content")
        let after = writeJournal(id, Doc.removingEntry(entry, from: before))
        offerUndo("已删除一条日记") { [weak self] in
            guard let self else { return }
            // A sync may have changed the day since: putting back the old
            // text would drop that change.
            guard rows("SELECT content FROM notes WHERE id = ?", [.text(id)]).first?.string("content") == after else {
                problem = "这一天在别处有了新改动，没能撤销"
                return
            }
            writeJournal(id, Doc.parse(before))
        }
    }

    /// Stores a day's document with the columns derived from it. Returns the
    /// stored content.
    @discardableResult
    func writeJournal(_ id: String, _ doc: Doc.Node) -> String {
        let d = Doc.derived(doc)
        let tasks = (try? JSONSerialization.data(withJSONObject: d.openTasks)).map { String(decoding: $0, as: UTF8.self) } ?? "[]"
        write {
            try db.execute(
                "UPDATE notes SET content = ?, plain = ?, tags = ?, open_tasks = ?, thumb = ?, image_count = ?, updated_at = ? WHERE id = ?",
                [
                    .text(d.content), .text(d.plain), .text(d.tags.joined(separator: " ")), .text(tasks), SQLValue(d.thumb),
                    .int(Int64(d.imageCount)), .int(Int64(Day.millis())), .text(id),
                ])
        }
        return d.content
    }

    // MARK: Notes

    private static let summaryColumns = "id, title, substr(\(plain), 1, 160) AS snippet, tags, pinned, thumb, updated_at"

    private func summary(_ r: Row) -> NoteSummary {
        NoteSummary(
            id: r.string("id"), title: r.string("title"), snippet: r.string("snippet"),
            tags: r.string("tags").split(separator: " ").map(String.init), pinned: r.int("pinned") != 0,
            updated: Date(timeIntervalSince1970: Double(r.int("updated_at")) / 1000), hasImage: r.optString("thumb") != nil)
    }

    func notes(in scope: NoteScope, limit: Int = 500) -> [NoteSummary] {
        var conditions = [Self.live, "kind = 'note'"]
        var params: [SQLValue] = []
        switch scope {
        case .all: break
        case .folder(let folder):
            conditions.append("folder_id IN (\(folder.subtree.map { _ in "?" }.joined(separator: ", ")))")
            params += folder.subtree.map(SQLValue.text)
        case .tag(let tag):
            conditions.append("(' ' || tags || ' ') LIKE ?")
            params.append(.text("% \(tag) %"))
        }
        params.append(.int(Int64(limit)))
        return rows(
            "SELECT \(Self.summaryColumns) FROM notes WHERE \(conditions.joined(separator: " AND ")) ORDER BY pinned DESC, updated_at DESC LIMIT ?",
            params
        ).map(summary)
    }

    func notesHome() -> NotesHomeData {
        var data = NotesHomeData()
        if let r = rows("SELECT COUNT(*) AS total, COALESCE(SUM(pinned != 0), 0) AS pinned FROM notes WHERE \(Self.live) AND kind = 'note'").first {
            data.total = r.int("total")
            data.pinned = r.int("pinned")
        }
        let all = notes(in: .all, limit: 8)
        data.featured = data.pinned > 0 ? all.filter(\.pinned) : Array(all.prefix(5))
        if data.pinned > 0 {
            data.recent = Array(rows(
                "SELECT \(Self.summaryColumns) FROM notes WHERE \(Self.live) AND kind = 'note' AND pinned = 0 ORDER BY updated_at DESC LIMIT 3"
            ).map(summary))
        }

        // Top-level folders, each counting the notes of everything inside it.
        // A parent that is missing or deleted leaves its folder at top level.
        let folders = rows("SELECT id, name, parent_id FROM folders WHERE \(Self.live) ORDER BY sort, name")
        let ids = Set(folders.map { $0.string("id") })
        var kids: [String: [String]] = [:]
        for f in folders {
            if let parent = f.optString("parent_id"), ids.contains(parent), parent != f.string("id") {
                kids[parent, default: []].append(f.string("id"))
            }
        }
        var own: [String: Int] = [:]
        for r in rows("SELECT folder_id, COUNT(*) AS n FROM notes WHERE \(Self.live) AND kind = 'note' AND folder_id IS NOT NULL GROUP BY folder_id") {
            own[r.string("folder_id")] = r.int("n")
        }
        func subtree(_ id: String, _ seen: inout Set<String>) -> [String] {
            guard seen.insert(id).inserted else { return [] }
            return [id] + (kids[id] ?? []).flatMap { subtree($0, &seen) }
        }
        let nested = Set(kids.values.joined())
        data.folders = folders.filter { !nested.contains($0.string("id")) }.map { f in
            var seen: Set<String> = []
            let tree = subtree(f.string("id"), &seen)
            return FolderCount(id: f.string("id"), name: f.string("name"), count: tree.reduce(0) { $0 + (own[$1] ?? 0) }, subtree: tree)
        }

        var tagCounts: [String: Int] = [:]
        for r in rows("SELECT tags FROM notes WHERE \(Self.live) AND kind = 'note' AND tags <> ''") {
            for tag in r.string("tags").split(separator: " ") { tagCounts[String(tag), default: 0] += 1 }
        }
        data.tags = tagCounts.map { TagCount(tag: $0.key, count: $0.value) }
            .sorted { ($0.count, $1.tag) > ($1.count, $0.tag) }.prefix(16).map { $0 }
        return data
    }

    func note(_ id: String) -> NoteDetail? {
        rows(
            """
            SELECT n.id, n.kind, n.journal_date, n.title, n.content, n.updated_at, n.pinned, f.id AS folder_id, f.name AS folder FROM notes n
            LEFT JOIN folders f ON f.id = n.folder_id AND f.deleted_at IS NULL WHERE n.id = ? AND n.deleted_at IS NULL
            """, [.text(id)]
        ).first.map {
            NoteDetail(
                id: $0.string("id"), title: $0.string("title"), content: $0.string("content"),
                updated: Date(timeIntervalSince1970: Double($0.int("updated_at")) / 1000), pinned: $0.int("pinned") != 0,
                folderID: $0.optString("folder_id"), folder: $0.optString("folder"),
                journalDate: $0.string("kind") == "journal" ? $0.optString("journal_date") : nil)
        }
    }

    /// Every folder, each named with the folders above it ("工作 / 周会").
    func folderChoices() -> [FolderChoice] {
        let folders = rows("SELECT id, name, parent_id FROM folders WHERE \(Self.live) ORDER BY sort, name")
        let byID = Dictionary(folders.map { ($0.string("id"), $0) }, uniquingKeysWith: { a, _ in a })
        func path(_ row: Row, _ seen: Set<String>) -> String {
            guard let parent = row.optString("parent_id").flatMap({ byID[$0] }), !seen.contains(parent.string("id")) else { return row.string("name") }
            return path(parent, seen.union([row.string("id")])) + " / " + row.string("name")
        }
        return folders.map { FolderChoice(id: $0.string("id"), path: path($0, [])) }.sorted { $0.path < $1.path }
    }

    // MARK: Folders

    /// A new folder at the top level, placed last (createFolder).
    func createFolder(_ name: String) {
        let name = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !name.isEmpty else { return }
        let now = Int64(Day.millis())
        write {
            try db.execute(
                "INSERT INTO folders(id, name, parent_id, sort, created_at, updated_at) VALUES (?, ?, NULL, ?, ?, ?)",
                [.text(newID()), .text(name), .int(now), .int(now), .int(now)])
        }
    }

    func renameFolder(_ id: String, _ name: String) {
        let name = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !name.isEmpty else { return }
        write { try db.execute("UPDATE folders SET name = ?, updated_at = ? WHERE id = ?", [.text(name), .int(Int64(Day.millis())), .text(id)]) }
    }

    /// Deletes a folder with the folders inside it; their notes go to 最近删除
    /// (deleteFolder). Undo brings back the folders and those notes.
    func deleteFolder(_ folder: FolderCount) {
        let ids = folder.subtree.isEmpty ? [folder.id] : folder.subtree
        let marks = ids.map { _ in "?" }.joined(separator: ", ")
        let now = Int64(Day.millis())
        let params = [SQLValue.int(now), .int(now)] + ids.map(SQLValue.text)
        write {
            try db.transaction {
                try db.execute("UPDATE notes SET deleted_at = ?, updated_at = ? WHERE folder_id IN (\(marks)) AND \(Self.live)", params)
                try db.execute("UPDATE folders SET deleted_at = ?, updated_at = ? WHERE id IN (\(marks))", params)
            }
        }
        offerUndo("已删除文件夹「\(folder.name)」") { [weak self] in
            guard let self else { return }
            let later = Int64(Day.millis())
            let back = [SQLValue.int(later), .int(now)] + ids.map(SQLValue.text)
            write {
                try db.transaction {
                    try db.execute("UPDATE folders SET deleted_at = NULL, updated_at = ? WHERE deleted_at = ? AND id IN (\(marks))", back)
                    try db.execute("UPDATE notes SET deleted_at = NULL, updated_at = ? WHERE deleted_at = ? AND folder_id IN (\(marks))", back)
                }
            }
        }
    }

    /// An empty note, in `folder` if given. Returns its id.
    func createNote(folder: String?) -> String? {
        let id = newID()
        let now = Int64(Day.millis())
        var created: String?
        write {
            try db.execute(
                "INSERT INTO notes(id, kind, title, folder_id, created_at, updated_at) VALUES (?, 'note', '', ?, ?, ?)",
                [.text(id), SQLValue(folder), .int(now), .int(now)])
            created = id
        }
        return created
    }

    /// Stores a note's title and document with the columns derived from it
    /// (search text, tags, open tasks, thumbnail). Returns the stored content.
    ///
    /// `base` is what the editor started from. A stored note that is no
    /// longer that was replaced by a sync while this one was being written:
    /// it is kept as a conflict copy before being written over, as the sync
    /// itself does when one note was edited on two devices.
    @discardableResult
    func saveNote(_ id: String, title: String, doc: Doc.Node, over base: (title: String, content: String)) -> String {
        let d = Doc.derived(doc)
        let tasks = (try? JSONSerialization.data(withJSONObject: d.openTasks)).map { String(decoding: $0, as: UTF8.self) } ?? "[]"
        let now = Int64(Day.millis())
        write {
            try db.transaction {
                let stored = try db.query("SELECT title, content FROM notes WHERE id = ? AND \(Self.live) AND \(Self.plain) <> ''", [.text(id)]).first
                if let stored, stored.string("title") != base.title || stored.string("content") != base.content {
                    let label = stored.string("title").isEmpty ? "无标题" : stored.string("title")
                    try db.execute(
                        """
                        INSERT INTO notes(id, kind, title, content, plain, tags, open_tasks, folder_id, thumb, image_count, created_at, updated_at)
                        SELECT ?, 'note', ?, content, plain, tags, open_tasks, folder_id, thumb, image_count, ?, ? FROM notes WHERE id = ?
                        """,
                        [.text(newID()), .text("\(label)（冲突副本）"), .int(now), .int(now), .text(id)])
                }
                try db.execute(
                    """
                    UPDATE notes SET title = ?, content = ?, plain = ?, tags = ?, open_tasks = ?, thumb = ?, image_count = ?, updated_at = ?
                    WHERE id = ?
                    """,
                    [
                        .text(title), .text(d.content), .text(d.plain), .text(d.tags.joined(separator: " ")), .text(tasks), SQLValue(d.thumb),
                        .int(Int64(d.imageCount)), .int(now), .text(id),
                    ])
            }
        }
        return d.content
    }

    func setNoteTitle(_ id: String, _ title: String) {
        write { try db.execute("UPDATE notes SET title = ?, updated_at = ? WHERE id = ?", [.text(title), .int(Int64(Day.millis())), .text(id)]) }
    }

    func setNotePinned(_ id: String, _ pinned: Bool) {
        write {
            try db.execute("UPDATE notes SET pinned = ?, updated_at = ? WHERE id = ?", [.int(pinned ? 1 : 0), .int(Int64(Day.millis())), .text(id)])
        }
    }

    func moveNote(_ id: String, to folder: String?) {
        write {
            try db.execute("UPDATE notes SET folder_id = ?, updated_at = ? WHERE id = ?", [SQLValue(folder), .int(Int64(Day.millis())), .text(id)])
        }
    }

    /// Moves a note to 最近删除.
    func trashNote(_ id: String) {
        let now = Int64(Day.millis())
        write { try db.execute("UPDATE notes SET deleted_at = ?, updated_at = ? WHERE id = ?", [.int(now), .int(now), .text(id)]) }
        offerUndo("已移到最近删除") { [weak self] in self?.restoreNote(id) }
    }

    /// Brings a note back from 最近删除 (restoreNote); one whose folder was
    /// deleted meanwhile comes back with no folder.
    func restoreNote(_ id: String) {
        write {
            try db.execute(
                """
                UPDATE notes SET deleted_at = NULL, updated_at = ?,
                  folder_id = CASE WHEN folder_id IN (SELECT id FROM folders WHERE \(Self.live)) THEN folder_id END
                WHERE id = ?
                """, [.int(Int64(Day.millis())), .text(id)])
        }
    }

    /// Removes a note in 最近删除 for good, here and in the cloud (purgeNote).
    func purgeNote(_ id: String) {
        write {
            try db.transaction {
                try db.execute(
                    "INSERT OR IGNORE INTO sync_purged(tbl, id) SELECT 'notes', id FROM notes WHERE id = ? AND deleted_at IS NOT NULL", [.text(id)])
                try db.execute("DELETE FROM notes WHERE id = ? AND deleted_at IS NOT NULL", [.text(id)])
            }
        }
    }

    /// Removes a note left completely empty (no title, no text, nothing
    /// embedded), as when a new note is abandoned. A synced one is purged
    /// remotely as well.
    @discardableResult
    func discardNoteIfEmpty(_ id: String) -> Bool {
        let empty = rows(
            """
            SELECT COUNT(*) AS n FROM notes WHERE id = ? AND kind = 'note' AND title = '' AND \(Self.plain) = ''
              AND content NOT LIKE '%"type":"image"%' AND content NOT LIKE '%"type":"video"%'
              AND content NOT LIKE '%"type":"htmlBlock"%' AND content NOT LIKE '%"type":"sheet"%'
              AND content NOT LIKE '%"type":"pdf"%' AND content NOT LIKE '%"type":"attachment"%'
              AND deleted_at IS NULL
            """, [.text(id)]
        ).first?.int("n") ?? 0
        guard empty > 0 else { return false }
        write {
            try db.transaction {
                try db.execute("INSERT OR IGNORE INTO sync_purged(tbl, id) SELECT tbl, id FROM sync_state WHERE tbl = 'notes' AND id = ?", [.text(id)])
                try db.execute("DELETE FROM notes WHERE id = ?", [.text(id)])
            }
        }
        return true
    }

    /// The bytes of an image a note refers to as "att:<id>".
    func attachment(_ id: String) -> Data? {
        rows("SELECT data FROM attachments WHERE id = ? AND \(Self.live)", [.text(id)]).first?.data("data")
    }

    // MARK: Todos

    private func todo(_ r: Row) -> Todo {
        Todo(
            id: r.string("id"), title: r.string("title"), note: r.string("note"), done: r.int("done") != 0,
            due: r.optString("due_date"), priority: r.int("priority"))
    }

    func todoHome(filter: TodoFilter) -> TodoHomeData {
        var data = TodoHomeData()
        let t = SQLValue.text(today)
        if let r = rows(
            """
            SELECT SUM(done = 0 AND due_date IS NOT NULL AND due_date <= ?) AS today, SUM(done = 0 AND due_date > ?) AS upcoming,
              SUM(done = 0) AS "all", SUM(done = 1) AS done, SUM(done = 0 AND due_date < ?) AS overdue
            FROM todos WHERE \(Self.live)
            """, [t, t, t]
        ).first {
            data.counts = [.today: r.int("today"), .upcoming: r.int("upcoming"), .all: r.int("all"), .done: r.int("done")]
            data.overdue = r.int("overdue")
        }
        data.doneToday = rows(
            "SELECT * FROM todos WHERE \(Self.live) AND done = 1 AND completed_at >= ? ORDER BY completed_at",
            [.int(Int64(Day.millis(Day.date(today))))]
        ).map(todo)
        let list =
            switch filter {
            case .today:
                rows(
                    "SELECT * FROM todos WHERE \(Self.live) AND done = 0 AND due_date IS NOT NULL AND due_date <= ? ORDER BY due_date, priority DESC, sort",
                    [t])
            case .upcoming:
                rows("SELECT * FROM todos WHERE \(Self.live) AND done = 0 AND due_date > ? ORDER BY due_date, priority DESC, sort", [t])
            case .all:
                rows("SELECT * FROM todos WHERE \(Self.live) AND done = 0 ORDER BY due_date IS NULL, due_date, priority DESC, sort")
            case .done:
                rows("SELECT * FROM todos WHERE \(Self.live) AND done = 1 ORDER BY completed_at DESC LIMIT 200")
            }
        data.items = list.map(todo)
        return data
    }

    func todo(_ id: String) -> Todo? {
        rows("SELECT * FROM todos WHERE id = ? AND \(Self.live)", [.text(id)]).first.map(todo)
    }

    func createTodo(_ title: String, due: String?) {
        let title = title.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !title.isEmpty else { return }
        let now = Int64(Day.millis())
        write {
            try db.execute(
                "INSERT INTO todos(id, title, due_date, sort, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)",
                [.text(newID()), .text(title), SQLValue(due), .int(now), .int(now), .int(now)])
        }
    }

    func setTodoDone(_ id: String, _ done: Bool) {
        let now = Int64(Day.millis())
        write {
            try db.execute(
                "UPDATE todos SET done = ?, completed_at = ?, updated_at = ? WHERE id = ?",
                [.int(done ? 1 : 0), done ? .int(now) : .null, .int(now), .text(id)])
        }
    }

    func updateTodo(_ todo: Todo) {
        write {
            try db.execute(
                "UPDATE todos SET title = ?, note = ?, due_date = ?, priority = ?, updated_at = ? WHERE id = ?",
                [.text(todo.title), .text(todo.note), SQLValue(todo.due), .int(Int64(todo.priority)), .int(Int64(Day.millis())), .text(todo.id)])
        }
    }

    func deleteTodo(_ id: String) {
        let now = Int64(Day.millis())
        write { try db.execute("UPDATE todos SET deleted_at = ?, updated_at = ? WHERE id = ?", [.int(now), .int(now), .text(id)]) }
        offerUndo("已删除待办") { [weak self] in self?.restoreTodo(id) }
    }

    func restoreTodo(_ id: String) {
        write { try db.execute("UPDATE todos SET deleted_at = NULL, updated_at = ? WHERE id = ?", [.int(Int64(Day.millis())), .text(id)]) }
    }

    // MARK: Ledger

    private func tx(_ r: Row) -> Tx {
        Tx(
            id: r.string("id"), income: r.string("type") == "income", amount: r.int("amount"), category: r.string("category"),
            note: r.string("note"), date: r.string("date"), trip: r.optString("trip_id"), tripName: r.optString("trip_name"),
            subscription: r.optString("sub_id"), subscriptionName: r.optString("sub_name"))
    }

    /// One ordinary record, as the ledger lists it.
    func transaction(_ id: String) -> Tx? {
        rows(
            "SELECT id, type, amount, category, note, date, trip_id, sub_id FROM transactions WHERE id = ? AND \(Self.live)", [.text(id)]
        ).first.map(tx)
    }

    func ledger(month: String) -> LedgerMonthData {
        chargeDue()
        var data = LedgerMonthData(month: month)
        data.txs = rows(
            """
            SELECT t.id, t.type, t.amount, t.category, t.note, t.date, t.trip_id, tr.name AS trip_name, t.sub_id, su.name AS sub_name
            FROM transactions t LEFT JOIN trips tr ON tr.id = t.trip_id AND tr.deleted_at IS NULL
              LEFT JOIN subscriptions su ON su.id = t.sub_id AND su.deleted_at IS NULL
            WHERE t.deleted_at IS NULL AND (t.trip_id IS NULL OR t.amount > 0) AND t.date LIKE ? ORDER BY t.date DESC, t.created_at DESC
            """, [.text("\(month)-%")]
        ).map(tx)
        data.daily = Array(repeating: 0, count: Day.days(in: month))
        for t in data.txs {
            if t.income {
                data.income += t.amount
            } else {
                data.expense += t.amount
                let day = Day.dayNumber(t.date)
                if data.daily.indices.contains(day - 1) { data.daily[day - 1] += t.amount }
            }
        }
        return data
    }

    /// Months that have records, newest first, always with the current one.
    func ledgerMonths() -> [String] {
        var months = rows("SELECT DISTINCT substr(date, 1, 7) AS m FROM transactions WHERE \(Self.live) ORDER BY m DESC LIMIT 36").map { $0.string("m") }
        let current = Day.month(today)
        if !months.contains(current) { months.insert(current, at: 0) }
        return months.sorted(by: >)
    }

    /// The category group of most records of the kind in the last 30 days,
    /// trips' bills and subscriptions' charges aside: where a new record most
    /// likely goes.
    func usualGroup(income: Bool) -> String {
        var counts: [String: Int] = [:]
        for r in rows(
            """
            SELECT category, COUNT(*) AS n FROM transactions
            WHERE \(Self.live) AND type = ? AND date >= ? AND trip_id IS NULL AND sub_id IS NULL GROUP BY category
            """, [.text(income ? "income" : "expense"), .text(Day.add(today, days: -30))]
        ) {
            counts[Categories.group(of: r.string("category")).key, default: 0] += r.int("n")
        }
        return counts.max { ($0.value, $1.key) < ($1.value, $0.key) }?.key ?? (income ? "work" : "food")
    }

    func saveTransaction(income: Bool, amount: Int, category: String, note: String, date: String) {
        guard amount > 0 else { return }
        let now = Int64(Day.millis())
        write {
            try db.execute(
                "INSERT INTO transactions(id, type, amount, category, note, date, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
                [
                    .text(newID()), .text(income ? "income" : "expense"), .int(Int64(amount)), .text(category),
                    .text(note.trimmingCharacters(in: .whitespacesAndNewlines)), .text(date), .int(now), .int(now),
                ])
        }
    }

    /// Changes an ordinary record (not a trip's bill or a subscription's charge).
    func updateTransaction(_ id: String, income: Bool, amount: Int, category: String, note: String, date: String) {
        guard amount > 0 else { return }
        write {
            try db.execute(
                "UPDATE transactions SET type = ?, amount = ?, category = ?, note = ?, date = ?, updated_at = ? WHERE id = ?",
                [
                    .text(income ? "income" : "expense"), .int(Int64(amount)), .text(category),
                    .text(note.trimmingCharacters(in: .whitespacesAndNewlines)), .text(date), .int(Int64(Day.millis())), .text(id),
                ])
        }
    }

    func deleteTransaction(_ id: String) {
        let now = Int64(Day.millis())
        write { try db.execute("UPDATE transactions SET deleted_at = ?, updated_at = ? WHERE id = ?", [.int(now), .int(now), .text(id)]) }
        offerUndo("已删除记录") { [weak self] in self?.restoreTransaction(id) }
    }

    func restoreTransaction(_ id: String) {
        write { try db.execute("UPDATE transactions SET deleted_at = NULL, updated_at = ? WHERE id = ?", [.int(Int64(Day.millis())), .text(id)]) }
    }

    // MARK: Search

    func search(_ query: String) -> [SearchSection] {
        let q = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !q.isEmpty else { return [] }
        let like = SQLValue.text("%" + q.replacing("\\", with: "\\\\").replacing("%", with: "\\%").replacing("_", with: "\\_") + "%")
        let esc = "ESCAPE '\\'"

        /// The text around the first match, so the hit is on screen.
        func around(_ text: String) -> String {
            let flat = text.replacing("\n", with: " ")
            guard let hit = flat.range(of: q, options: .caseInsensitive) else { return String(flat.prefix(60)) }
            let from = flat.index(hit.lowerBound, offsetBy: -12, limitedBy: flat.startIndex) ?? flat.startIndex
            return (from > flat.startIndex ? "…" : "") + flat[from...].prefix(60)
        }

        let found = rows(
            """
            SELECT id, kind, title, plain, journal_date, updated_at FROM notes
            WHERE \(Self.live) AND (title LIKE ? \(esc) OR plain LIKE ? \(esc)) ORDER BY updated_at DESC LIMIT 60
            """, [like, like])
        let notes = found.filter { $0.string("kind") == "note" }.map {
            SearchHit(
                id: "n" + $0.string("id"), hue: .notes, symbol: "doc.text", title: $0.string("title").isEmpty ? "无标题" : $0.string("title"),
                detail: around($0.string("plain")), target: .note($0.string("id")))
        }
        let days = found.filter { $0.string("kind") == "journal" }.map {
            let date = $0.string("journal_date")
            return SearchHit(
                id: "j" + $0.string("id"), hue: .journal, symbol: "book", title: "\(Day.friendly(date)) \(Day.weekday(date))",
                detail: around($0.string("plain")), target: .day(date))
        }
        let todos = rows(
            "SELECT * FROM todos WHERE \(Self.live) AND (title LIKE ? \(esc) OR note LIKE ? \(esc)) ORDER BY done, updated_at DESC LIMIT 30",
            [like, like]
        ).map {
            SearchHit(
                id: "t" + $0.string("id"), hue: .todo, symbol: $0.int("done") != 0 ? "checkmark.circle.fill" : "circle",
                title: $0.string("title"), detail: $0.optString("due_date").map(Day.friendly) ?? "", target: .todo($0.string("id")))
        }
        // A record matches by its note or by the name of its category.
        let named = (Categories.expense + Categories.income).flatMap { [$0.category] + $0.subs }
            .filter { $0.label.localizedCaseInsensitiveContains(q) }.map(\.key)
        let byName = named.isEmpty ? "" : " OR category IN (\(named.map { _ in "?" }.joined(separator: ", ")))"
        let txs = rows(
            """
            SELECT id, type, amount, category, note, date, trip_id, sub_id FROM transactions
            WHERE \(Self.live) AND \(Self.counted) AND (note LIKE ? \(esc)\(byName)) ORDER BY date DESC LIMIT 30
            """, [like] + named.map(SQLValue.text)
        ).map(tx).map {
            let category = Categories.find($0.category)
            return SearchHit(
                id: "x" + $0.id, hue: .ledger, symbol: category.symbol, title: $0.note.isEmpty ? category.label : $0.note,
                detail: "\(Categories.group(of: $0.category).label) · \(Day.friendly($0.date))", amount: $0.income ? $0.amount : -$0.amount,
                // A trip's bill or a subscription's charge is changed where it belongs.
                target: $0.trip == nil && $0.subscription == nil ? .record($0.id) : .none)
        }
        return [("笔记", notes), ("日记", days), ("待办", todos), ("账目", txs)]
            .filter { !$0.1.isEmpty }.map { SearchSection(title: $0.0, hits: $0.1) }
    }
}
