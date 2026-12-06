// The sync algorithm, independent of where the data goes: a port of the Mac
// app's src/sync/engine.ts, kept step for step so both apps agree on every
// merge.
//
// Remote layout: one object per row, "<table>/<id>.json", holding the row as
// JSON (encrypted by the transport when enabled). There is no shared index
// file, so two devices syncing at once cannot overwrite each other's list.
// Video files are separate binary objects, moved with pushFile.
//
// One run:
//   1. list remote objects; those whose ETag differs from what we last saw
//      are downloaded and merged row by row;
//   2. local rows changed since their last sync (updated_at > base) upload;
//   3. rows purged locally have their objects deleted, and objects that
//      vanished remotely (purged on another device) are deleted here.
// A row changed on both sides keeps the newer version; for notes the older
// one is kept as a "conflict copy" so no writing is ever lost.
//
// Two things keep devices that disagree from losing edits (migration 11):
// a local edit always moves updated_at past what the row held (a trigger),
// so one made after pulling a row stamped by a clock that runs ahead still
// counts as unsynced; and fields a newer version wrote that this one does not
// know are kept in sync_extra and sent back with the row.
import Foundation

nonisolated struct RemoteObject: Sendable, Equatable {
    let key: String
    let etag: String
}

nonisolated struct RemoteListing: Sendable {
    /// Changes when the remote is wiped and re-created.
    let id: String
    let objects: [RemoteObject]
}

/// Where rows are stored. Bodies are the JSON text of a row, as UTF-8.
nonisolated protocol SyncRemote {
    func list() async throws -> RemoteListing
    func get(_ key: String) async throws -> Data
    /// Uploads an object and returns its new ETag.
    func put(_ key: String, _ body: Data) async throws -> String
    func del(_ key: String) async throws
    /// Uploads a media file (by its name in the media folder). False when
    /// this device does not hold the file: it has nothing to send.
    func pushFile(_ file: String) async throws -> Bool
    /// Removes a media file remotely; a missing one is fine.
    func deleteFile(_ file: String) async throws
}

nonisolated struct SyncTable: Sendable, Hashable {
    let name: String
    let columns: [String]

    func key(_ id: String) -> String { "\(name)/\(id).json" }

    /// The synced tables and their columns, in upload order. Remote fields
    /// not listed are carried along unread (sync_extra).
    static let all: [SyncTable] = [
        // Images first: a note never arrives on another device before its images.
        SyncTable(name: "attachments", columns: ["id", "mime", "data", "width", "height", "size", "created_at", "updated_at", "deleted_at"]),
        // Video rows; their files move with pushFile, before the row.
        SyncTable(name: "media", columns: ["id", "name", "mime", "file", "size", "width", "height", "created_at", "updated_at", "deleted_at"]),
        SyncTable(name: "folders", columns: ["id", "name", "parent_id", "sort", "created_at", "updated_at", "deleted_at"]),
        SyncTable(
            name: "notes",
            columns: [
                "id", "kind", "title", "content", "plain", "tags", "open_tasks", "folder_id", "journal_date", "pinned", "thumb", "image_count",
                "created_at", "updated_at", "deleted_at",
            ]),
        SyncTable(
            name: "todos",
            columns: ["id", "title", "note", "done", "due_date", "priority", "completed_at", "sort", "created_at", "updated_at", "deleted_at"]),
        SyncTable(
            name: "trips",
            columns: [
                "id", "name", "start_date", "end_date", "budget", "cur", "rate", "members", "note", "archived", "created_at", "updated_at",
                "deleted_at",
            ]),
        SyncTable(name: "trip_plans", columns: ["id", "trip_id", "title", "category", "cur", "amount", "sort", "created_at", "updated_at", "deleted_at"]),
        SyncTable(
            name: "trip_settlements", columns: ["id", "trip_id", "from_id", "to_id", "amount", "date", "created_at", "updated_at", "deleted_at"]),
        SyncTable(
            name: "transactions",
            columns: [
                "id", "type", "amount", "category", "note", "date", "trip_id", "plan_id", "cur", "orig_amount", "payer", "split", "sub_id",
                "created_at", "updated_at", "deleted_at",
            ]),
        SyncTable(
            name: "subscriptions",
            columns: [
                "id", "name", "amount", "category", "unit", "every", "start_date", "track_from", "end_date", "note", "cur", "rate", "created_at",
                "updated_at", "deleted_at",
            ]),
        SyncTable(name: "shares", columns: ["id", "slug", "public", "auto", "published_at", "created_at", "updated_at", "deleted_at"]),
    ]

    static let named: [String: SyncTable] = Dictionary(uniqueKeysWithValues: all.map { ($0.name, $0) })

    /// Splits "<table>/<id>.json"; nil for anything else in the data folder.
    static func parse(key: String) -> (table: SyncTable, id: String)? {
        guard key.hasSuffix(".json"), let slash = key.firstIndex(of: "/"), let table = named[String(key[..<slash])] else { return nil }
        let id = key[key.index(after: slash)...].dropLast(5)
        guard isID(id) else { return nil }
        return (table, String(id))
    }

    static func isID(_ id: some StringProtocol) -> Bool {
        !id.isEmpty && id.utf8.allSatisfy { ($0 >= 48 && $0 <= 57) || ($0 >= 65 && $0 <= 90) || ($0 >= 97 && $0 <= 122) || $0 == 95 || $0 == 45 }
    }
}

nonisolated struct SyncResult: Sendable, Equatable {
    var pulled = 0
    var pushed = 0
    var deleted = 0
    var conflicts = 0
    /// Ids of rows changed by this run, so open editors can reload them.
    var changed: [String] = []
}

/// What a run does with rows synced before whose objects are no longer in the
/// listing, when there are too many of them to take as purges made elsewhere
/// (`SyncEngine.tooManyVanished`).
nonisolated enum VanishedRows: Sendable {
    /// Stop with `VanishedError` before changing anything.
    case ask
    /// They were purged elsewhere: delete them here too.
    case delete
    /// The cloud lost them: keep them and upload them again.
    case keep
}

/// Many rows vanished from the cloud at once: the run stopped to ask.
nonisolated struct VanishedError: Error, LocalizedError, Equatable {
    let count: Int
    var errorDescription: String? { "云端少了 \(count) 条内容，同步已暂停，等你决定怎么处理" }
}

struct SyncOptions {
    var vanished = VanishedRows.ask
    /// Identifies the configured remote (bucket, region, prefix). Together with the
    /// listing's id it scopes the per-row sync state: when either changes the
    /// state resets and everything re-uploads; nothing local is deleted.
    var remoteId: String
    var concurrency = 6
    var onProgress: ((_ done: Int, _ total: Int) -> Void)?
    /// Called after each upload with the count so far.
    var onPushed: ((Int) -> Void)?
}

/// One run of the algorithm. Everything that touches the database stays on
/// the main actor, between awaits, so a merge is never interleaved with an
/// edit; downloads, uploads and JSON work happen off it.
final class SyncEngine {
    static func run(db: Database, remote: any SyncRemote, options: SyncOptions) async throws -> SyncResult {
        let engine = SyncEngine(db: db, remote: remote, options: options)
        try await engine.run()
        return engine.result
    }

    /// Whether `count` of `known` synced rows vanishing in one run is more
    /// than purges on another device would explain: all of them (three or
    /// more), or at least ten and a tenth of them.
    static func tooManyVanished(_ count: Int, of known: Int) -> Bool {
        count > 0 && ((count == known && known >= 3) || count >= max(10, known / 10))
    }

    private struct State {
        var etag: String
        var base: Int64
    }

    private struct Listed: Sendable {
        let table: SyncTable
        let id: String
        let etag: String
        var stateKey: String { "\(table.name)/\(id)" }
    }

    private struct Dirty: Sendable {
        let id: String
        let synced: Bool
    }

    private struct Purged: Sendable {
        let table: String
        let id: String
    }

    private let db: Database
    private let remote: any SyncRemote
    private let options: SyncOptions
    private var result = SyncResult()
    private var state: [String: State] = [:]
    private var purged: Set<String> = []

    private init(db: Database, remote: any SyncRemote, options: SyncOptions) {
        self.db = db
        self.remote = remote
        self.options = options
    }

    private func run() async throws {
        let conc = options.concurrency
        let listing = try await remote.list()
        let remoteId = "\(options.remoteId)#\(listing.id)"

        // A different remote means the stored ETags and bases mean nothing.
        let known = try db.query("SELECT value FROM meta WHERE key = 'sync_remote'").first?.string("value")
        if known != remoteId {
            try db.transaction {
                try db.execute("DELETE FROM sync_state")
                try db.execute(
                    "INSERT INTO meta(key, value) VALUES ('sync_remote', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value", [.text(remoteId)])
            }
        }

        let listed = listing.objects.compactMap { o in
            SyncTable.parse(key: o.key).map { Listed(table: $0.table, id: $0.id, etag: o.etag) }
        }
        for s in try db.query("SELECT tbl, id, etag, base FROM sync_state") {
            state["\(s.string("tbl"))/\(s.string("id"))"] = State(etag: s.string("etag"), base: Int64(s.int("base")))
        }
        for p in try db.query("SELECT tbl, id FROM sync_purged") { purged.insert("\(p.string("tbl"))/\(p.string("id"))") }
        try adoptKnownExtras()

        // 0. Rows synced before whose objects are gone were purged on another
        // device (3a deletes them here too), unless the cloud lost them: a
        // folder emptied, a lifecycle rule. Too many at once to be purges is
        // asked about first, before anything changes.
        let listedKeys = Set(listed.map(\.stateKey))
        let vanished = state.keys.filter { !listedKeys.contains($0) }
        if Self.tooManyVanished(vanished.count, of: state.count) {
            switch options.vanished {
            case .ask:
                throw VanishedError(count: vanished.count)
            case .keep:
                // Unsynced again, so step 2 uploads them as new.
                try db.transaction {
                    for key in vanished {
                        let parts = key.split(separator: "/", maxSplits: 1).map(String.init)
                        guard parts.count == 2 else { continue }
                        try db.execute("DELETE FROM sync_state WHERE tbl = ? AND id = ?", [.text(parts[0]), .text(parts[1])])
                    }
                }
                for key in vanished { state[key] = nil }
            case .delete:
                break
            }
        }

        // 1. Pull.
        let toPull = listed.filter { state[$0.stateKey]?.etag != $0.etag }
        var done = 0
        try await Self.pool(toPull, conc) { [self] o in
            let body = try await remote.get(o.table.key(o.id))
            let (remoteRow, extra) = try await Self.parse(body, o.table)
            try db.transaction {
                try merge(o, remoteRow)
                try setExtra(o.table, o.id, extra)
            }
            done += 1
            options.onProgress?(done, toPull.count)
        }

        // 3a. Objects gone remotely were purged on another device.
        let present = Set(listed.map(\.stateKey))
        for key in state.keys.sorted() where !present.contains(key) {
            let parts = key.split(separator: "/", maxSplits: 1).map(String.init)
            guard parts.count == 2, let table = SyncTable.named[parts[0]] else { continue }
            try db.transaction {
                try db.execute("DELETE FROM \(table.name) WHERE id = ?", [.text(parts[1])])
                try db.execute("DELETE FROM sync_state WHERE tbl = ? AND id = ?", [.text(table.name), .text(parts[1])])
                try db.execute("DELETE FROM sync_extra WHERE tbl = ? AND id = ?", [.text(table.name), .text(parts[1])])
            }
            state[key] = nil
            result.deleted += 1
            result.changed.append(parts[1])
        }

        // 2. Push. Only ids are listed up front; each row is read when its turn
        // comes, so a first upload never holds every image in memory.
        for table in SyncTable.all {
            let dirty = try db.query(
                """
                SELECT t.id AS id, s.id IS NOT NULL AS synced FROM \(table.name) t LEFT JOIN sync_state s ON s.tbl = ? AND s.id = t.id
                WHERE s.id IS NULL OR t.updated_at > s.base
                """, [.text(table.name)]
            ).map { Dirty(id: $0.string("id"), synced: $0.int("synced") != 0) }
            try await Self.pool(dirty, table.name == "media" ? 2 : conc) { [self] item in
                guard let stored = try db.query("SELECT * FROM \(table.name) WHERE id = ?", [.text(item.id)]).first else { return }
                let row = Self.wire(stored, table)
                if table.name == "media", case .string(let file)? = row["file"] {
                    // The file goes up before the row that points at it, and away with
                    // the row's tombstone.
                    if row["deleted_at"]?.isTruthy == true {
                        try await remote.deleteFile(file)
                    } else if !item.synced {
                        // Files are fetched on demand, so a row can be here without
                        // its file. Then the row waits too: the device that holds the
                        // file uploads both. A row uploaded alone would look synced
                        // to that device, and the file would never go up. (The Mac
                        // app fails the run here; this app rarely has the file.)
                        guard try await remote.pushFile(file) else { return }
                    }
                }
                let extra = try db.query("SELECT fields FROM sync_extra WHERE tbl = ? AND id = ?", [.text(table.name), .text(item.id)]).first
                    .map { try WireJSON.decode(Data($0.string("fields").utf8)) } ?? [:]
                let etag = try await remote.put(table.key(item.id), await Self.encode(row, table, extra))
                try setState(table, item.id, State(etag: etag, base: Int64(stored.int("updated_at"))))
                result.pushed += 1
                options.onPushed?(result.pushed)
            }
        }

        // 3b. Purged locally: delete their objects.
        let doomed = try db.query("SELECT tbl, id FROM sync_purged").map { Purged(table: $0.string("tbl"), id: $0.string("id")) }
        try await Self.pool(doomed, conc) { [self] p in
            if let table = SyncTable.named[p.table], SyncTable.isID(p.id) { try await remote.del(table.key(p.id)) }
            try db.transaction {
                try db.execute("DELETE FROM sync_purged WHERE tbl = ? AND id = ?", [.text(p.table), .text(p.id)])
                try db.execute("DELETE FROM sync_state WHERE tbl = ? AND id = ?", [.text(p.table), .text(p.id)])
                try db.execute("DELETE FROM sync_extra WHERE tbl = ? AND id = ?", [.text(p.table), .text(p.id)])
            }
            result.deleted += 1
        }

        try db.execute(
            "INSERT INTO meta(key, value) VALUES ('last_sync_at', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
            [.text(String(Day.millis()))])
    }

    /// Settles one downloaded row against the local one.
    private func merge(_ o: Listed, _ remoteRow: WireRow) throws {
        let table = o.table
        let local = try db.query("SELECT * FROM \(table.name) WHERE id = ?", [.text(o.id)]).first.map { Self.wire($0, table) }
        let base = state[o.stateKey]?.base
        let rUpdated = Self.number(remoteRow["updated_at"])

        if let local {
            if !Self.same(table, local, remoteRow) {
                let lUpdated = Self.number(local["updated_at"])
                let localDirty = base.map { lUpdated > Double($0) } ?? true
                if !localDirty {
                    try upsert(table, remoteRow)
                    result.pulled += 1
                    result.changed.append(o.id)
                } else {
                    result.conflicts += 1
                    if rUpdated >= lUpdated {
                        if table.name == "notes", local["deleted_at"]?.isTruthy != true, local["plain"]?.isTruthy == true { try conflictCopy(local) }
                        try upsert(table, remoteRow)
                        result.pulled += 1
                        result.changed.append(o.id)
                    } else if table.name == "notes", remoteRow["deleted_at"]?.isTruthy != true, remoteRow["plain"]?.isTruthy == true {
                        // Local wins and uploads below; keep the remote text as a copy.
                        try conflictCopy(remoteRow)
                    }
                }
            }
            // The same on both sides: nothing to do but remember the ETag.
        } else {
            // Edited elsewhere after we purged it: the edit wins, cancel the purge.
            if purged.remove(o.stateKey) != nil {
                try db.execute("DELETE FROM sync_purged WHERE tbl = ? AND id = ?", [.text(table.name), .text(o.id)])
            }
            try upsert(table, remoteRow)
            result.pulled += 1
            result.changed.append(o.id)
        }
        guard rUpdated.isFinite else { throw WireError(message: "云端记录 \(table.key(o.id)) 的 updated_at 不是数字") }
        // Base is what the remote holds now: a newer local row still uploads.
        let next = State(etag: o.etag, base: Int64(rUpdated))
        try setState(table, o.id, next)
    }

    private func setState(_ table: SyncTable, _ id: String, _ s: State) throws {
        try db.execute(
            """
            INSERT INTO sync_state(tbl, id, etag, base) VALUES (?, ?, ?, ?)
            ON CONFLICT(tbl, id) DO UPDATE SET etag = excluded.etag, base = excluded.base
            """, [.text(table.name), .text(id), .text(s.etag), .int(s.base)])
        state["\(table.name)/\(id)"] = s
    }

    /// Fields kept unread by an older version that this one knows: they go
    /// into their columns, so the row does not upload without them. Writing
    /// them is not an edit (updated_at stays).
    private func adoptKnownExtras() throws {
        for r in try db.query("SELECT tbl, id, fields FROM sync_extra") {
            guard let table = SyncTable.named[r.string("tbl")] else { continue }
            var extra = try WireJSON.decode(Data(r.string("fields").utf8))
            let known = table.columns.filter { extra[$0] != nil }
            guard !known.isEmpty else { continue }
            let values = known.map { Self.bound(extra.removeValue(forKey: $0)!) }
            let id = r.string("id")
            try db.transaction {
                try db.execute(
                    "UPDATE \(table.name) SET \(known.map { "\($0) = ?" }.joined(separator: ", ")) WHERE id = ?", values + [.text(id)])
                try setExtra(table, id, extra)
            }
        }
    }

    /// Keeps the fields of the remote row this version does not know, the
    /// newest ones whichever side won: they cannot have been edited here.
    private func setExtra(_ table: SyncTable, _ id: String, _ extra: WireRow) throws {
        if extra.isEmpty {
            try db.execute("DELETE FROM sync_extra WHERE tbl = ? AND id = ?", [.text(table.name), .text(id)])
        } else {
            let fields = String(decoding: WireJSON.encode([:], columns: [], extra: extra), as: UTF8.self)
            try db.execute(
                """
                INSERT INTO sync_extra(tbl, id, fields) VALUES (?, ?, ?)
                ON CONFLICT(tbl, id) DO UPDATE SET fields = excluded.fields
                """, [.text(table.name), .text(id), .text(fields)])
        }
    }

    private func upsert(_ table: SyncTable, _ row: WireRow) throws {
        let columns = table.columns
        try db.execute(
            "INSERT OR REPLACE INTO \(table.name)(\(columns.joined(separator: ", "))) VALUES (\(columns.map { _ in "?" }.joined(separator: ", ")))",
            columns.map { Self.bound(row[$0] ?? .null) })
    }

    /// Saves the losing side of a note conflict as a new, ordinary note.
    private func conflictCopy(_ note: WireRow) throws {
        let now = Double(Day.millis())
        var label = "无标题"
        if case .string(let title)? = note["title"], !title.isEmpty {
            label = title
        } else if note["kind"] == .string("journal"), case .string(let date)? = note["journal_date"] {
            label = "\(date) 的日记"
        }
        var copy = note
        copy["id"] = .string(newID())
        copy["kind"] = .string("note")
        copy["journal_date"] = .null
        copy["title"] = .string("\(label)（冲突副本）")
        copy["pinned"] = .number(0)
        copy["created_at"] = .number(now)
        copy["updated_at"] = .number(now)
        copy["deleted_at"] = .null
        try upsert(SyncTable.named["notes"]!, copy)
    }

    // MARK: Rows

    /// A stored row as it is compared and uploaded: the table's columns only.
    private static func wire(_ row: Row, _ table: SyncTable) -> WireRow {
        var out: WireRow = [:]
        for column in table.columns {
            out[column] =
                switch row.value(column) {
                case .null: .null
                case .int(let i): .number(Double(i))
                case .real(let d): .number(d)
                case .text(let s): .string(s)
                case .blob(let d): .bytes(d)
                }
        }
        return out
    }

    private static func bound(_ value: WireValue) -> SQLValue {
        switch value {
        case .null, .raw: .null
        case .bool(let b): .int(b ? 1 : 0)
        case .number(let n): !n.isFinite ? .null : n == n.rounded() && abs(n) < 9.2e18 ? .int(Int64(n)) : .real(n)
        case .string(let s): .text(s)
        case .bytes(let d): .blob(d)
        }
    }

    /// JavaScript's Number(): what the Mac app makes of an updated_at.
    private static func number(_ value: WireValue?) -> Double {
        switch value {
        case .number(let n): n
        case .string(let s): s.isEmpty ? 0 : Double(s) ?? .nan
        case .bool(let b): b ? 1 : 0
        case .null, nil: 0
        default: .nan
        }
    }

    /// Whether both sides would print the same JSON.
    private static func same(_ table: SyncTable, _ a: WireRow, _ b: WireRow) -> Bool {
        table.columns.allSatisfy { column in
            switch (a[column] ?? .null, b[column] ?? .null) {
            case (.bytes(let x), .string(let y)), (.string(let y), .bytes(let x)): x.base64EncodedString() == y
            case (.number(let x), .null), (.null, .number(let x)): !x.isFinite
            case (let x, let y): x == y
            }
        }
    }

    /// A remote object as a row (the table's columns, image bytes decoded)
    /// and the fields left over.
    @concurrent private nonisolated static func parse(_ body: Data, _ table: SyncTable) async throws -> (WireRow, WireRow) {
        var extra = try WireJSON.decode(body)
        var row: WireRow = [:]
        for column in table.columns { row[column] = extra.removeValue(forKey: column) ?? .null }
        if table.name == "attachments", case .string(let text)? = row["data"] {
            guard let bytes = Data(base64Encoded: text, options: .ignoreUnknownCharacters) else {
                throw WireError(message: "云端图片 \(table.name) 的数据不是 base64")
            }
            row["data"] = .bytes(bytes)
        }
        return (row, extra)
    }

    @concurrent private nonisolated static func encode(_ row: WireRow, _ table: SyncTable, _ extra: WireRow) async -> Data {
        WireJSON.encode(row, columns: table.columns, extra: extra)
    }

    // MARK: Concurrency

    private final class Pool {
        var next = 0
        var tasks: [Task<Void, any Error>] = []
    }

    /// Runs `body` over the items, at most `size` at a time. The first failure
    /// stops the rest and is thrown.
    private static func pool<T: Sendable>(_ items: [T], _ size: Int, _ body: @escaping @MainActor (T) async throws -> Void) async throws {
        guard !items.isEmpty else { return }
        let pool = Pool()
        pool.tasks = (0..<min(max(size, 1), items.count)).map { _ in
            Task {
                do {
                    while pool.next < items.count {
                        try Task.checkCancellation()
                        let item = items[pool.next]
                        pool.next += 1
                        try await body(item)
                    }
                } catch {
                    for task in pool.tasks { task.cancel() }
                    throw error
                }
            }
        }
        let tasks = pool.tasks
        try await withTaskCancellationHandler {
            var failure: (any Error)?
            for task in tasks {
                do {
                    try await task.value
                } catch {
                    // The worker that failed first, not the ones it cancelled.
                    if failure == nil || failure is CancellationError { failure = error }
                }
            }
            if let failure { throw failure }
        } onCancel: {
            for task in tasks { task.cancel() }
        }
    }
}
