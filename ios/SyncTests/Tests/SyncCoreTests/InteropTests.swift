// Cross-checks with the Mac app's own code. The fixtures were produced by it:
//   - mac-objects.json: rows of every table uploaded by internal/syncer
//     (written by Tools/macdevice);
//   - go-fixture.json: sync.json, a sealed record, sealed files and request
//     signatures from cloud.go, cloudfile.go and the COS SDK.
// With DN_IOS_INTEROP_OUT set, the tests also write what iOS produces, for the
// Mac app's code to read back (see ios/SyncTests/README.md).
import Foundation
import Testing

@testable import SyncCore

private struct GoFixture: Decodable {
    struct Signature: Decodable {
        var method: String
        var url: String
        var auth: String
    }
    var passphrase: String
    var keyHex: String
    var syncJson: Data
    var plainSyncJson: Data
    var record: String
    var sealed: Data
    var streams: [String: Data]
    var sigs: [Signature]
    var secretId: String
    var secretKey: String
    var signStart: Int
    var signEnd: Int
}

private func hex(_ data: Data) -> String { data.map { String(format: "%02x", $0) }.joined() }

@Suite struct InteropTests {
    // MARK: Rows

    @Test func rowsWrittenByTheMacEngineComeBackByteForByte() async throws {
        let bodies = try JSONDecoder().decode([String: String].self, from: fixture("mac-objects"))
        let mac = MemoryRemote()
        for (key, body) in bodies { _ = try await mac.put(key, Data(body.utf8)) }

        let db = try device()
        let first = try await SyncEngine.run(db: db, remote: mac, options: SyncOptions(remoteId: "mac"))
        #expect(counts(first) == [bodies.count, 0, 0, 0])
        // Every row compares equal to what the Mac wrote: nothing to do.
        #expect(counts(try await SyncEngine.run(db: db, remote: mac, options: SyncOptions(remoteId: "mac"))) == [0, 0, 0, 0])

        // Uploaded again from this device, each object has the same bytes.
        let fresh = MemoryRemote()
        let again = try await SyncEngine.run(db: db, remote: fresh, options: SyncOptions(remoteId: "elsewhere"))
        #expect(again.pushed == bodies.count)
        for (key, body) in bodies { #expect(fresh.text(key) == body, "\(key)") }
    }

    /// Rows made the way the iOS app makes them, for the Mac engine to pull.
    @Test func rowsWrittenHereForTheMacEngine() async throws {
        let db = try device()
        let now = Int64(1_764_900_123_456)
        // As Store.createTodo: sort is a timestamp in a REAL column.
        try db.execute(
            "INSERT INTO todos(id, title, due_date, sort, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)",
            [.text(newID()), .text("订\"东京\"机票 \\ ✈️\n第二行"), "2026-12-08", .int(now), .int(now), .int(now)])
        try db.execute(
            "UPDATE todos SET done = 1, completed_at = ?, note = ?, priority = 2", [.int(now + 1), .text("tab\there \u{01}\u{1f}\u{7f}\u{2028} </x>")])
        // As Store.saveTransaction and appendToJournal.
        try db.execute(
            "INSERT INTO transactions(id, type, amount, category, note, date, created_at, updated_at) VALUES (?, 'expense', 3200, 'food', '午饭 和阿哲', '2026-12-04', ?, ?)",
            [.text(newID()), .int(now), .int(now)])
        try db.execute(
            "INSERT INTO notes(id, kind, journal_date, created_at, updated_at) VALUES ('j-2026-12-04', 'journal', '2026-12-04', ?, ?)", [.int(now), .int(now)])
        try db.execute(
            "UPDATE notes SET content = ?, plain = ?, tags = ? WHERE id = 'j-2026-12-04'",
            [.text(#"{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"21:08 今天 #旅行"}]}]}"#), .text("21:08 今天 #旅行"), .text("旅行")])
        try db.execute("UPDATE transactions SET deleted_at = ?, updated_at = ?", [.int(now + 5), .int(now + 5)])
        try db.execute("INSERT INTO folders(id, name, sort, created_at, updated_at) VALUES ('f1', '工作', 0.5, ?, ?)", [.int(now), .int(now)])
        try db.execute("INSERT INTO trips(id, name, rate, created_at, updated_at) VALUES ('tr1', '东京', 0.048, ?, ?)", [.int(now), .int(now)])
        let image = interopBytes(4099)
        try db.execute(
            "INSERT INTO attachments(id, mime, data, width, height, size, created_at, updated_at) VALUES ('img1', 'image/jpeg', ?, 3, 2, ?, ?, ?)",
            [.blob(image), .int(Int64(image.count)), .int(now), .int(now)])
        try db.execute(
            "INSERT INTO attachments(id, mime, data, created_at, updated_at, deleted_at) VALUES ('img2', 'image/png', ?, ?, ?, ?)",
            [.blob(Data()), .int(now), .int(now), .int(now)])

        let remote = MemoryRemote()
        let run = try await SyncEngine.run(db: db, remote: remote, options: SyncOptions(remoteId: "ios"))
        #expect(run.pushed == 7)
        let image1 = try WireJSON.decode(try #require(remote.objects["attachments/img1.json"]?.body))
        #expect(image1["data"] == .string(image.base64EncodedString()))
        #expect(remote.text("attachments/img2.json")?.contains(#""data":"","#) == true)
        #expect(remote.text("folders/f1.json") == #"{"id":"f1","name":"工作","parent_id":null,"sort":0.5,"created_at":1764900123456,"updated_at":1764900123456,"deleted_at":null}"#)

        if let interopOut {
            let bodies = Dictionary(uniqueKeysWithValues: remote.objects.map { ($0.key, String(decoding: $0.value.body, as: UTF8.self)) })
            try JSONEncoder().encode(bodies).write(to: interopOut.appending(path: "objects.json"))
        }
    }

    // MARK: Encryption

    private func go() throws -> GoFixture { try JSONDecoder().decode(GoFixture.self, from: fixture("go-fixture")) }

    @Test func aLocationEncryptedByTheMacOpensWithItsPassword() async throws {
        let go = try go()
        let backend = MemoryBackend()
        _ = try await backend.put(Cloud.metaKey, go.syncJson)
        let key = try #require(try await Cloud.setupEncryption(backend, passphrase: go.passphrase))
        #expect(hex(key) == go.keyHex)
        #expect(String(decoding: try SyncCrypto.open(key: key, go.sealed), as: UTF8.self) == go.record)

        await #expect(throws: CloudError.message("加密密码不正确")) { try await Cloud.setupEncryption(backend, passphrase: go.passphrase + "x") }
        await #expect(throws: CloudError.message("云端数据已加密，请输入加密密码")) { try await Cloud.setupEncryption(backend, passphrase: "") }
        // sync.json is only read, never rewritten.
        #expect(backend.store[Cloud.metaKey] == go.syncJson)

        // Read as a sync would: through the transport, from data/.
        _ = try await backend.put("data/notes/n1.json", go.sealed)
        let cloud = Cloud(backend: backend, key: key, mediaDir: try temporaryDirectory())
        #expect(String(decoding: try await cloud.get("notes/n1.json"), as: UTF8.self) == go.record)
    }

    @Test func aPlainLocationMadeByTheMacStaysPlain() async throws {
        let go = try go()
        let backend = MemoryBackend()
        _ = try await backend.put(Cloud.metaKey, go.plainSyncJson)
        #expect(try await Cloud.setupEncryption(backend, passphrase: "") == nil)
        await #expect(throws: CloudError.self) { try await Cloud.setupEncryption(backend, passphrase: "late") }
    }

    @Test func filesSealedByTheMacOpen() throws {
        let go = try go()
        let key = Data(stride(from: 0, to: go.keyHex.count, by: 2).map { i in
            UInt8(go.keyHex.dropFirst(i).prefix(2), radix: 16)!
        })
        let dir = try temporaryDirectory()
        var sealed = go.streams.map { (size: Int($0.key)!, data: $0.value) }
        if let big = interopIn.flatMap({ try? Data(contentsOf: $0.appending(path: "stream-big.bin")) }) {
            sealed.append((2 * SyncCrypto.fileChunk + 17, big))
        }
        for (size, data) in sealed {
            #expect(data.count == SyncCrypto.sealedSize(size))
            let (from, to) = (dir.appending(path: "sealed-\(size)"), dir.appending(path: "opened-\(size)"))
            try data.write(to: from)
            try SyncCrypto.openFile(key: key, from: from, to: to)
            #expect(try Data(contentsOf: to) == interopBytes(size), "\(size) bytes")
        }
    }

    @Test func sealedFilesRoundTripAndResistTampering() throws {
        let key = Data((0..<32).map { _ in UInt8.random(in: .min ... .max) })
        let dir = try temporaryDirectory()
        let chunk = SyncCrypto.fileChunk
        func sealed(_ size: Int) throws -> Data {
            try interopBytes(size).write(to: dir.appending(path: "plain"))
            try SyncCrypto.sealFile(key: key, from: dir.appending(path: "plain"), to: dir.appending(path: "sealed"))
            return try Data(contentsOf: dir.appending(path: "sealed"))
        }
        func open(_ data: Data) throws -> Data {
            try data.write(to: dir.appending(path: "in"))
            try SyncCrypto.openFile(key: key, from: dir.appending(path: "in"), to: dir.appending(path: "out"))
            return try Data(contentsOf: dir.appending(path: "out"))
        }
        for size in [0, 1, chunk - 1, chunk, chunk + 1, 3 * chunk + 17] {
            let data = try sealed(size)
            #expect(data.count == SyncCrypto.sealedSize(size))
            #expect(try open(data) == interopBytes(size), "\(size) bytes")
        }
        // As cloudfile_test.go: cut after a full chunk, flip a byte, swap chunks.
        let data = try sealed(2 * chunk + 100)
        let (magic, one) = (SyncCrypto.fileMagic.count, chunk + 32)
        #expect(throws: CryptoError.self) { try open(data.prefix(magic + one)) }
        var bad = data
        bad[magic + one + 50] ^= 1
        #expect(throws: CryptoError.self) { try open(bad) }
        let swapped = data.prefix(magic) + data[(magic + one)..<(magic + 2 * one)] + data[magic..<(magic + one)] + data[(magic + 2 * one)...]
        #expect(throws: CryptoError.self) { try open(swapped) }
        #expect(throws: CryptoError.self) { try open(Data("plain".utf8)) }
        var other = key
        other[0] ^= 1
        try data.write(to: dir.appending(path: "in"))
        #expect(throws: CryptoError.self) { try SyncCrypto.openFile(key: other, from: dir.appending(path: "in"), to: dir.appending(path: "out")) }
    }

    @Test func recordsSealAndOpen() throws {
        let key = try SyncCrypto.deriveKey(passphrase: "correct horse", salt: Data("0123456789abcdef".utf8))
        let sealed = try SyncCrypto.seal(key: key, Data(#"{"id":"1"}"#.utf8))
        #expect(sealed.prefix(4) == Data("DNE1".utf8))
        #expect(sealed.count == 4 + 12 + 10 + 16)
        #expect(try SyncCrypto.open(key: key, sealed) == Data(#"{"id":"1"}"#.utf8))
        let other = try SyncCrypto.deriveKey(passphrase: "wrong", salt: Data("0123456789abcdef".utf8))
        #expect(throws: (any Error).self) { try SyncCrypto.open(key: other, sealed) }
        #expect(throws: CryptoError.self) { try SyncCrypto.open(key: key, Data(#"{"id":"1"}"#.utf8)) }
        #expect(throws: CryptoError.self) { try SyncCrypto.open(key: key, Data("DNE1short".utf8)) }
    }

    /// What iOS writes, for cloud.go to read: a location it set up, a record
    /// and files it sealed.
    @Test func aLocationEncryptedHereForTheMac() async throws {
        let passphrase = "correct horse 密码"
        let record = #"{"id":"n1","title":"来自 iOS \"引号\"","updated_at":1764900000000}"#
        let backend = MemoryBackend()
        let key = try #require(try await Cloud.setupEncryption(backend, passphrase: passphrase))
        let cloud = Cloud(backend: backend, key: key, mediaDir: try temporaryDirectory())
        _ = try await cloud.put("notes/n1.json", Data(record.utf8))
        let plain = MemoryBackend()
        #expect(try await Cloud.setupEncryption(plain, passphrase: "") == nil)

        let meta = try JSONDecoder().decode(RemoteMeta.self, from: try #require(backend.store[Cloud.metaKey]))
        #expect(meta.encryption == "aes-256-gcm")
        #expect(meta.id?.count == 24)
        #expect(Data(base64Encoded: meta.salt ?? "")?.count == 16)

        guard let interopOut else { return }
        try JSONEncoder().encode(["passphrase": passphrase, "record": record]).write(to: interopOut.appending(path: "meta.json"))
        try #require(backend.store[Cloud.metaKey]).write(to: interopOut.appending(path: "sync.json"))
        try #require(plain.store[Cloud.metaKey]).write(to: interopOut.appending(path: "sync-plain.json"))
        try #require(backend.store["data/notes/n1.json"]).write(to: interopOut.appending(path: "record.bin"))
        let dir = try temporaryDirectory()
        for (name, size) in [("0", 0), ("5", 5), ("big", 2 * SyncCrypto.fileChunk + 17)] {
            try interopBytes(size).write(to: dir.appending(path: "plain"))
            try SyncCrypto.sealFile(key: key, from: dir.appending(path: "plain"), to: interopOut.appending(path: "stream-\(name).bin"))
        }
    }

    // MARK: Request signatures

    @Test func requestsAreSignedAsTheCOSSDKSignsThem() throws {
        let go = try go()
        #expect(go.sigs.count == 6)
        for sig in go.sigs {
            let parts = try #require(URLComponents(string: sig.url))
            let host = try #require(parts.host) + (parts.port.map { ":\($0)" } ?? "")
            let query = (parts.queryItems ?? []).map { ($0.name, $0.value ?? "") }
            let auth = COSBackend.authorization(
                method: sig.method, path: parts.path, query: query, host: host, secretId: go.secretId, secretKey: go.secretKey, from: go.signStart,
                to: go.signEnd)
            #expect(auth == sig.auth, "\(sig.method) \(sig.url)")
        }
    }
}
