// Two devices, one remote: the Mac app's src/sync/engine.test.ts, case for
// case, against the Swift engine. Run with `swift test` in ios/SyncTests.
import Foundation
import Testing

@testable import SyncCore

nonisolated final class MemoryRemote: SyncRemote {
    nonisolated(unsafe) static var count = 0
    let id: String
    var objects: [String: (body: Data, etag: String)] = [:]
    var files: Set<String> = []
    /// Files the syncing device does not hold.
    var absent: Set<String> = []
    var log: [String] = []
    private var n = 0

    init() {
        Self.count += 1
        id = "remote-\(Self.count)"
    }

    func pushFile(_ file: String) async throws -> Bool {
        if absent.contains(file) { return false }
        files.insert(file)
        log.append("file:\(file)")
        return true
    }

    func deleteFile(_ file: String) async throws { files.remove(file) }

    func list() async throws -> RemoteListing {
        RemoteListing(id: id, objects: objects.map { RemoteObject(key: $0.key, etag: $0.value.etag) })
    }

    func get(_ key: String) async throws -> Data {
        guard let o = objects[key] else { throw CloudError.message("not found \(key)") }
        await Task.yield()
        return o.body
    }

    func put(_ key: String, _ body: Data) async throws -> String {
        log.append("put:\(key)")
        n += 1
        objects[key] = (body, "e\(n)")
        return "e\(n)"
    }

    func del(_ key: String) async throws { objects[key] = nil }

    func text(_ key: String) -> String? { objects[key].map { String(decoding: $0.body, as: UTF8.self) } }
}

func device() throws -> Database {
    let db = try Database(path: ":memory:")
    try Schema.migrate(db)
    return db
}

func addNote(_ d: Database, _ id: String, _ title: String, _ plain: String, _ t: Int64, kind: String = "note", journalDate: String? = nil) throws {
    try d.execute(
        "INSERT INTO notes(id, kind, title, content, plain, journal_date, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
        [.text(id), .text(kind), .text(title), .text(plain), .text(plain), SQLValue(journalDate), .int(t), .int(t)])
}

func editNote(_ d: Database, _ id: String, _ plain: String, _ t: Int64) throws {
    try d.execute("UPDATE notes SET plain = ?, content = ?, updated_at = ? WHERE id = ?", [.text(plain), .text(plain), .int(t), .text(id)])
}

struct NoteRow: Equatable {
    var id: String
    var title: String
    var plain: String
    var deletedAt: Int?
}

func notes(_ d: Database) throws -> [NoteRow] {
    try d.query("SELECT id, title, plain, deleted_at FROM notes ORDER BY title, id").map {
        NoteRow(id: $0.string("id"), title: $0.string("title"), plain: $0.string("plain"), deletedAt: $0.optInt("deleted_at"))
    }
}

/// The counts of a run, without the ids.
func counts(_ r: SyncResult) -> [Int] { [r.pulled, r.pushed, r.deleted, r.conflicts] }

@Suite struct EngineTests {
    var remote = MemoryRemote()
    let a: Database
    let b: Database

    init() throws {
        a = try device()
        b = try device()
    }

    @discardableResult
    func sync(_ d: Database, _ remoteId: String = "r1") async throws -> SyncResult {
        try await SyncEngine.run(db: d, remote: remote, options: SyncOptions(remoteId: remoteId))
    }

    @Test func copiesEveryTableToANewDevice() async throws {
        try addNote(a, "n1", "Hello", "world", 1000)
        try a.execute("INSERT INTO todos(id, title, created_at, updated_at) VALUES ('t1', 'Buy milk', 1, 1)")
        try a.execute(
            "INSERT INTO transactions(id, type, amount, category, date, created_at, updated_at) VALUES ('x1', 'expense', 1250, 'food', '2026-11-29', 1, 1)")
        try a.execute("INSERT INTO folders(id, name, created_at, updated_at) VALUES ('f1', 'Work', 1, 1)")
        let r1 = try await sync(a)
        #expect(r1.pushed == 4)
        #expect(remote.objects["notes/n1.json"] != nil)

        let r2 = try await sync(b)
        #expect(r2.pulled == 4)
        #expect(r2.pushed == 0)
        #expect(try notes(b) == [NoteRow(id: "n1", title: "Hello", plain: "world", deletedAt: nil)])
        #expect(try b.query("SELECT amount FROM transactions").first?.int("amount") == 1250)
    }

    @Test func aSubscriptionChargeRecordedOnTwoDevicesStaysOneRecord() async throws {
        try a.execute(
            """
            INSERT INTO subscriptions(id, name, amount, category, unit, every, start_date, track_from, created_at, updated_at)
            VALUES ('sub1', 'iCloud+', 2100, 'cloud', 'month', 1, '2026-11-01', '2026-11-01', 1, 1)
            """)
        func charge(_ d: Database, _ date: String, _ t: Int64) throws {
            try d.execute(
                """
                INSERT OR IGNORE INTO transactions(id, type, amount, category, note, date, sub_id, created_at, updated_at)
                VALUES (?, 'expense', 2100, 'cloud', 'iCloud+', ?, 'sub1', ?, ?)
                """, [.text("sub1-\(date.replacing("-", with: ""))"), .text(date), .int(t), .int(t)])
        }
        try charge(a, "2026-11-01", 10)
        try await sync(a)
        try await sync(b)
        let sub = try #require(try b.query("SELECT name, unit, every, start_date FROM subscriptions").first)
        #expect([sub.string("name"), sub.string("unit"), sub.string("start_date")] == ["iCloud+", "month", "2026-11-01"])
        #expect(sub.int("every") == 1)
        // Both devices open on Dec 1 and record that day's charge, offline.
        try charge(a, "2026-12-01", 20)
        try charge(b, "2026-12-01", 30)
        try await sync(a)
        try await sync(b)
        try await sync(a)
        for d in [a, b] {
            let rows = try d.query("SELECT id, sub_id FROM transactions WHERE deleted_at IS NULL ORDER BY date")
            #expect(rows.map { $0.string("id") } == ["sub1-20261101", "sub1-20261201"])
            #expect(rows.map { $0.string("sub_id") } == ["sub1", "sub1"])
        }
    }

    @Test func tripsTheirPlanSettlementsAndSplitBillsReachTheOtherDevice() async throws {
        try a.execute(
            """
            INSERT INTO trips(id, name, budget, cur, rate, members, created_at, updated_at)
            VALUES ('tr1', '东京', 2000000, 'JPY', 0.048, '[{"id":"m1","name":"小王"}]', 1, 1)
            """)
        try a.execute(
            "INSERT INTO trip_plans(id, trip_id, title, cur, amount, created_at, updated_at) VALUES ('p1', 'tr1', '酒店', 'JPY', 6000000, 1, 1)")
        try a.execute(
            """
            INSERT INTO trip_settlements(id, trip_id, from_id, to_id, amount, date, created_at, updated_at)
            VALUES ('s1', 'tr1', 'me', 'm1', 500, '2026-12-27', 1, 1)
            """)
        try a.execute(
            """
            INSERT INTO transactions(id, type, amount, category, date, trip_id, plan_id, cur, orig_amount, payer, split, created_at, updated_at)
            VALUES ('x2', 'expense', 144000, 'housing', '2026-12-20', 'tr1', 'p1', 'JPY', 6000000, 'm1', '{"mode":"equal","ids":["me","m1"]}', 1, 1)
            """)
        #expect(try await sync(a).pushed == 4)
        #expect(try await sync(b).pulled == 4)
        let trip = try #require(try b.query("SELECT name, rate, members FROM trips").first)
        #expect(trip.string("name") == "东京")
        #expect(stored(trip.value("rate")) == "real 0.048")
        #expect(trip.string("members") == #"[{"id":"m1","name":"小王"}]"#)
        let tx = try #require(try b.query("SELECT amount, trip_id, plan_id, cur, orig_amount, payer, split FROM transactions").first)
        #expect(tx.int("amount") == 144000)
        #expect(tx.int("orig_amount") == 6_000_000)
        #expect([tx.string("trip_id"), tx.string("plan_id"), tx.string("cur"), tx.string("payer")] == ["tr1", "p1", "JPY", "m1"])
        #expect(tx.string("split") == #"{"mode":"equal","ids":["me","m1"]}"#)
        #expect(try b.query("SELECT COUNT(*) AS n FROM trip_plans").first?.int("n") == 1)
        #expect(try b.query("SELECT COUNT(*) AS n FROM trip_settlements").first?.int("n") == 1)
    }

    @Test func folderNestingReachesTheOtherDevice() async throws {
        try a.execute("INSERT INTO folders(id, name, created_at, updated_at) VALUES ('f1', 'Work', 1, 1)")
        try a.execute("INSERT INTO folders(id, name, parent_id, created_at, updated_at) VALUES ('f2', 'Plans', 'f1', 1, 1)")
        try await sync(a)
        try await sync(b)
        let rows = try b.query("SELECT id, parent_id FROM folders ORDER BY id")
        #expect(rows.map { $0.string("id") } == ["f1", "f2"])
        #expect(rows.map { $0.optString("parent_id") } == [nil, "f1"])
    }

    @Test func isIdempotent() async throws {
        try addNote(a, "n1", "Hello", "world", 1000)
        try await sync(a)
        try await sync(b)
        #expect(counts(try await sync(a)) == [0, 0, 0, 0])
        #expect(counts(try await sync(b)) == [0, 0, 0, 0])
    }

    @Test func anEditOnOneDeviceReachesTheOther() async throws {
        try addNote(a, "n1", "Hello", "v1", 1000)
        try await sync(a)
        try await sync(b)
        try editNote(b, "n1", "v2", 2000)
        try await sync(b)
        let r = try await sync(a)
        #expect(r.pulled == 1)
        #expect(r.conflicts == 0)
        #expect(r.changed.contains("n1"))
        #expect(try notes(a).first?.plain == "v2")
    }

    @Test func aConflictKeepsTheNewerVersionAndACopyOfTheOlder() async throws {
        try addNote(a, "n1", "Plan", "base", 1000)
        try await sync(a)
        try await sync(b)
        try editNote(a, "n1", "from A", 2000)
        try editNote(b, "n1", "from B", 3000)
        try await sync(a)
        let r = try await sync(b)  // B is newer: B wins, A's text becomes a copy on B
        #expect(r.conflicts == 1)
        try await sync(a)
        for d in [a, b] {
            let all = try notes(d)
            #expect(all.map(\.plain).sorted() == ["from A", "from B"])
            #expect(all.first { $0.id == "n1" }?.plain == "from B")
            #expect(all.first { $0.id != "n1" }?.title == "Plan（冲突副本）")
        }
    }

    @Test func anOlderRemoteLosesButIsKeptAsACopy() async throws {
        try addNote(a, "n1", "Plan", "base", 1000)
        try await sync(a)
        try await sync(b)
        try editNote(b, "n1", "from B (newer)", 3000)
        try editNote(a, "n1", "from A (older)", 2000)
        try await sync(a)
        try await sync(b)
        try await sync(a)
        for d in [a, b] {
            let all = try notes(d)
            #expect(all.first { $0.id == "n1" }?.plain == "from B (newer)")
            #expect(all.contains { $0.plain == "from A (older)" })
        }
    }

    @Test mutating func trashAndPurgePropagate() async throws {
        try addNote(a, "n1", "Gone", "bye", 1000)
        try await sync(a)
        try await sync(b)
        try a.execute("UPDATE notes SET deleted_at = 2000, updated_at = 2000 WHERE id = 'n1'")
        try await sync(a)
        try await sync(b)
        #expect(try notes(b).first?.deletedAt == 2000)

        // Permanently delete on B, as repo.purgeNote does.
        try b.execute("INSERT INTO sync_purged(tbl, id) VALUES ('notes', 'n1')")
        try b.execute("DELETE FROM notes WHERE id = 'n1'")
        try await sync(b)
        #expect(remote.objects["notes/n1.json"] == nil)
        let r = try await sync(a)
        #expect(r.deleted == 1)
        #expect(try notes(a) == [])
    }

    /// The data folder emptied in the console: nothing local goes until the
    /// user says so, and keeping re-uploads it all.
    @Test func anEditOnADeviceWhoseClockIsBehindStillGoesUp() async throws {
        // A's clock runs an hour ahead, so B's next edit is stamped earlier
        // than the row it edits.
        let ahead: Int64 = 3_600_000 + 1000
        try addNote(a, "n1", "Plan", "from A", ahead)
        try await sync(a)
        try await sync(b)
        try editNote(b, "n1", "from B, later", 2000)
        #expect(try b.query("SELECT updated_at FROM notes WHERE id = 'n1'").first?.int("updated_at") == Int(ahead) + 1)
        #expect(try await sync(b).pushed == 1)
        try await sync(a)
        #expect(try notes(a).map(\.plain) == ["from B, later"])
    }

    @Test func rowsTheSyncWritesKeepTheirTime() async throws {
        try addNote(a, "n1", "Plan", "v1", 5000)
        try await sync(a)
        try await sync(b)
        try editNote(a, "n1", "v2", 6000)
        try await sync(a)
        try await sync(b)
        // Replaced by the sync, not edited: no bump, so nothing to upload.
        #expect(try b.query("SELECT updated_at FROM notes WHERE id = 'n1'").first?.int("updated_at") == 6000)
        #expect(try await sync(b).pushed == 0)
    }

    @Test func fieldsOfANewerVersionTravelBackUntouched() async throws {
        // A newer version wrote a field, and a list, this one does not know.
        remote.objects["todos/t1.json"] = (
            Data(
                #"{"id":"t1","title":"Buy milk","note":"","done":0,"due_date":null,"priority":0,"completed_at":null,"sort":0,"created_at":1,"updated_at":1,"deleted_at":null,"remind_at":1700000000000,"tags":["a",{"b":1}]}"#
                    .utf8), "x1"
        )
        try await sync(b)
        try b.execute("UPDATE todos SET title = 'Buy oat milk', updated_at = 2 WHERE id = 't1'")
        #expect(try await sync(b).pushed == 1)
        let text = try #require(remote.text("todos/t1.json"))
        #expect(text.contains(#""title":"Buy oat milk""#))
        #expect(text.hasSuffix(#","remind_at":1700000000000,"tags":["a",{"b":1}]}"#))
    }

    @Test func aCarriedFieldThisVersionKnowsGoesIntoItsColumn() async throws {
        try b.execute("INSERT INTO todos(id, title, created_at, updated_at) VALUES ('t1', 'Buy milk', 1, 7)")
        try b.execute(#"INSERT INTO sync_extra(tbl, id, fields) VALUES ('todos', 't1', '{"note":"oat","zz":1}')"#)
        try await sync(b)
        let row = try #require(try b.query("SELECT note, updated_at FROM todos").first)
        #expect(row.string("note") == "oat")
        #expect(row.int("updated_at") == 7)
        #expect(try b.query("SELECT fields FROM sync_extra").first?.string("fields") == #"{"zz":1}"#)
    }

    @Test func aCloudThatLostEverythingAsksBeforeDeletingAndCanBeRefilled() async throws {
        for i in 1...4 { try addNote(a, "n\(i)", "Note \(i)", "text \(i)", 1000) }
        try await sync(a)
        remote.objects = [:]

        await #expect(throws: VanishedError(count: 4)) { try await self.sync(a) }
        #expect(try notes(a).count == 4)

        var keep = SyncOptions(remoteId: "r1")
        keep.vanished = .keep
        let r = try await SyncEngine.run(db: a, remote: remote, options: keep)
        #expect(r.pushed == 4)
        #expect(remote.objects.count == 4)
        #expect(try notes(a).count == 4)
    }

    @Test func manyPurgedElsewhereAreDeletedOnceConfirmed() async throws {
        for i in 1...12 { try addNote(a, "n\(i)", "Note \(i)", "text \(i)", 1000) }
        try await sync(a)
        for i in 1...12 { remote.objects["notes/n\(i).json"] = nil }

        await #expect(throws: VanishedError(count: 12)) { try await self.sync(a) }
        var delete = SyncOptions(remoteId: "r1")
        delete.vanished = .delete
        let r = try await SyncEngine.run(db: a, remote: remote, options: delete)
        #expect(r.deleted == 12)
        #expect(try notes(a) == [])
    }

    @Test func aFewPurgedElsewhereNeedNoQuestion() {
        #expect(!SyncEngine.tooManyVanished(0, of: 0))
        #expect(!SyncEngine.tooManyVanished(1, of: 1))
        #expect(!SyncEngine.tooManyVanished(9, of: 500))
        #expect(!SyncEngine.tooManyVanished(40, of: 500))
        #expect(SyncEngine.tooManyVanished(50, of: 500))
        #expect(SyncEngine.tooManyVanished(10, of: 20))
        #expect(SyncEngine.tooManyVanished(3, of: 3))
    }

    @Test func theSameDaysJournalWrittenOnTwoDevicesMerges() async throws {
        try addNote(a, "j-2026-11-29", "", "A's day", 1000, kind: "journal", journalDate: "2026-11-29")
        try addNote(b, "j-2026-11-29", "", "B's day", 2000, kind: "journal", journalDate: "2026-11-29")
        try await sync(a)
        try await sync(b)
        try await sync(a)
        for d in [a, b] {
            let rows = try d.query("SELECT id, kind, plain, title, journal_date FROM notes ORDER BY kind")
            #expect(rows.count == 2)
            #expect(rows.first { $0.string("kind") == "journal" }?.string("plain") == "B's day")
            let copy = try #require(rows.first { $0.string("kind") == "note" })
            #expect(copy.string("plain") == "A's day")
            #expect(copy.string("title") == "2026-11-29 的日记（冲突副本）")
            #expect(copy.optString("journal_date") == nil)
        }
    }

    @Test func imagesSyncByteForByteAndTheirDeletionToo() async throws {
        let bytes = Data((0..<70000).map { UInt8(($0 * 31) % 256) })
        try a.execute(
            "INSERT INTO attachments(id, mime, data, width, height, size, created_at, updated_at) VALUES ('img1', 'image/png', ?, 640, 480, ?, 1, 1)",
            [.blob(bytes), .int(Int64(bytes.count))])
        try addNote(a, "n1", "With image", "caption", 1000)
        try a.execute(
            "UPDATE notes SET content = ? WHERE id = 'n1'", [.text(#"{"type":"doc","content":[{"type":"image","attrs":{"attachment":"img1"}}]}"#)])
        try await sync(a)
        // The object is JSON with base64, not raw bytes.
        let object = try WireJSON.decode(try #require(remote.objects["attachments/img1.json"]?.body))
        #expect(object["data"] == .string(bytes.base64EncodedString()))

        try await sync(b)
        let got = try #require(try b.query("SELECT data, width FROM attachments WHERE id = 'img1'").first)
        #expect(got.int("width") == 640)
        #expect(got.data("data") == bytes)
        #expect(Array(counts(try await sync(b)).prefix(2)) == [0, 0])  // blobs compare equal

        // Retired on A (as gcAttachments does): bytes dropped, tombstone synced.
        try a.execute("UPDATE attachments SET deleted_at = 5, updated_at = 5, data = X'' WHERE id = 'img1'")
        try await sync(a)
        try await sync(b)
        let gone = try #require(try b.query("SELECT deleted_at, data FROM attachments WHERE id = 'img1'").first)
        #expect(gone.int("deleted_at") == 5)
        #expect(stored(gone.value("data")) == "blob 0")
    }

    @Test func aVideoFileUploadsBeforeItsRowOnceAndLeavesWithItsTombstone() async throws {
        try a.execute(
            "INSERT INTO media(id, name, mime, file, size, created_at, updated_at) VALUES ('v1', 'clip.mp4', 'video/mp4', 'v1.mp4', 1234, 1, 1)")
        try await sync(a)
        #expect(remote.files.contains("v1.mp4"))
        #expect(try #require(remote.log.firstIndex(of: "file:v1.mp4")) < (try #require(remote.log.firstIndex(of: "put:media/v1.json"))))

        try await sync(b)
        let row = try #require(try b.query("SELECT file, size FROM media WHERE id = 'v1'").first)
        #expect(row.string("file") == "v1.mp4")
        #expect(row.int("size") == 1234)

        // Renaming the row re-uploads the row, not the file.
        remote.log = []
        try a.execute("UPDATE media SET name = 'renamed.mp4', updated_at = 2 WHERE id = 'v1'")
        try await sync(a)
        #expect(remote.log == ["put:media/v1.json"])

        try a.execute("UPDATE media SET deleted_at = 3, updated_at = 3 WHERE id = 'v1'")
        try await sync(a)
        #expect(!remote.files.contains("v1.mp4"))
    }

    @Test mutating func aVideoRowWaitsForTheDeviceThatHoldsItsFile() async throws {
        // Both devices have the row, only A has the file. The remote is
        // re-created and B, without the file, is first to sync.
        let media = "INSERT INTO media(id, name, mime, file, size, created_at, updated_at) VALUES ('v1', 'clip.mp4', 'video/mp4', 'v1.mp4', 1234, 1, 1)"
        try a.execute(media)
        try b.execute(media)
        try addNote(b, "n1", "With a video", "clip", 1000)
        remote.absent = ["v1.mp4"]
        #expect(counts(try await sync(b)) == [0, 1, 0, 0])
        #expect(remote.objects.keys.sorted() == ["notes/n1.json"])
        #expect(counts(try await sync(b)) == [0, 0, 0, 0])

        // A uploads the file, then the row; B has nothing left to send.
        remote.absent = []
        #expect(counts(try await sync(a)) == [1, 1, 0, 0])
        #expect(remote.files == ["v1.mp4"])
        remote.absent = ["v1.mp4"]
        #expect(counts(try await sync(b)) == [0, 0, 0, 0])
        #expect(try b.query("SELECT 1 FROM sync_state WHERE tbl = 'media' AND id = 'v1'").count == 1)
    }

    @Test mutating func switchingToAnotherRemoteReUploadsInsteadOfDeleting() async throws {
        try addNote(a, "n1", "Keep", "me", 1000)
        try await sync(a, "bucket-1")
        remote = MemoryRemote()  // a brand new, empty bucket
        let r = try await sync(a, "bucket-2")
        #expect(r.deleted == 0)
        #expect(r.pushed == 1)
        #expect(try notes(a).count == 1)
    }

    @Test mutating func aWipedAndReCreatedRemoteDoesNotWipeTheDevice() async throws {
        try addNote(a, "n1", "Keep", "me", 1000)
        try await sync(a)
        remote = MemoryRemote()  // same settings, new sync.json id
        let r = try await sync(a)
        #expect(r.deleted == 0)
        #expect(r.pushed == 1)
    }

    // MARK: Beyond the Mac app's cases

    @Test func anEditElsewhereCancelsALocalPurge() async throws {
        try addNote(a, "n1", "Back", "v1", 1000)
        try await sync(a)
        try await sync(b)
        // B deletes it for good while A, offline, keeps writing.
        try b.execute("INSERT INTO sync_purged(tbl, id) VALUES ('notes', 'n1')")
        try b.execute("DELETE FROM notes WHERE id = 'n1'")
        try editNote(a, "n1", "v2", 2000)
        try await sync(a)
        let r = try await sync(b)
        #expect(r.pulled == 1)
        #expect(r.deleted == 0)
        #expect(try notes(b).first?.plain == "v2")
        #expect(try b.query("SELECT * FROM sync_purged").isEmpty)
        #expect(remote.objects["notes/n1.json"] != nil)
    }

    @Test func aTombstoneLosesToANewerEditAndWinsOverAnOlderOne() async throws {
        try addNote(a, "n1", "T", "base", 1000)
        try addNote(a, "n2", "U", "base", 1000)
        try await sync(a)
        try await sync(b)
        // n1: trashed on A, then edited on B. n2: edited on B, then trashed on A.
        try a.execute("UPDATE notes SET deleted_at = 2000, updated_at = 2000 WHERE id = 'n1'")
        try editNote(b, "n1", "kept", 3000)
        try editNote(b, "n2", "lost", 2000)
        try a.execute("UPDATE notes SET deleted_at = 3000, updated_at = 3000 WHERE id = 'n2'")
        try await sync(a)
        try await sync(b)
        try await sync(a)
        for d in [a, b] {
            let all = try notes(d)
            #expect(all.first { $0.id == "n1" } == NoteRow(id: "n1", title: "T", plain: "kept", deletedAt: nil))
            #expect(all.first { $0.id == "n2" }?.deletedAt == 3000)
            // The text the tombstone overwrote is kept as a copy.
            #expect(all.contains { $0.title == "U（冲突副本）" && $0.plain == "lost" })
        }
    }

    @Test func aFailedRunLeavesNothingHalfSyncedAndTheNextOneFinishes() async throws {
        for i in 0..<20 { try addNote(a, "n\(i)", "N\(i)", "text \(i)", 1000) }
        try await sync(a)
        let flaky = FlakyRemote(inner: remote, failAfter: 7)
        await #expect(throws: CloudError.self) {
            try await SyncEngine.run(db: b, remote: flaky, options: SyncOptions(remoteId: "r1"))
        }
        #expect(try notes(b).count < 20)
        let r = try await sync(b)
        #expect(try notes(b).count == 20)
        #expect(r.pushed == 0)
        #expect(counts(try await sync(a)) == [0, 0, 0, 0])
    }

    @Test func unknownTablesAndFieldsInTheRemoteAreIgnored() async throws {
        _ = try await remote.put("notes/n9.json", Data(#"{"id":"n9","kind":"note","title":"新","content":"","plain":"p","tags":"","open_tasks":"[]","folder_id":null,"journal_date":null,"pinned":0,"created_at":5,"updated_at":5,"deleted_at":null,"future":{"a":[1,2]}}"#.utf8))
        _ = try await remote.put("widgets/w1.json", Data("{}".utf8))
        _ = try await remote.put("notes/bad id.json", Data("{}".utf8))
        let r = try await sync(a)
        #expect(counts(r) == [1, 0, 0, 0])
        #expect(try notes(a) == [NoteRow(id: "n9", title: "新", plain: "p", deletedAt: nil)])
        // Columns the remote row lacks take the table's defaults.
        #expect(try a.query("SELECT image_count FROM notes").first.map { stored($0.value("image_count")) } == "null")
    }
}

/// Fails every download after the first few.
nonisolated final class FlakyRemote: SyncRemote {
    let inner: MemoryRemote
    var left: Int
    init(inner: MemoryRemote, failAfter: Int) {
        self.inner = inner
        left = failAfter
    }
    func list() async throws -> RemoteListing { try await inner.list() }
    func get(_ key: String) async throws -> Data {
        left -= 1
        if left < 0 { throw CloudError.message("offline") }
        return try await inner.get(key)
    }
    func put(_ key: String, _ body: Data) async throws -> String { try await inner.put(key, body) }
    func del(_ key: String) async throws { try await inner.del(key) }
    func pushFile(_ file: String) async throws -> Bool { true }
    func deleteFile(_ file: String) async throws {}
}

/// What a column holds, spelled out so a REAL is not mistaken for an INTEGER.
func stored(_ value: SQLValue) -> String {
    switch value {
    case .null: "null"
    case .int(let i): "int \(i)"
    case .real(let d): "real \(d)"
    case .text(let s): "text \(s)"
    case .blob(let d): "blob \(d.count)"
    }
}
