// The transport over an in-memory bucket: connecting, encryption set-up,
// following a moved location, and two devices syncing through it sealed.
// Follows cloud_test.go and rekey_test.go where they apply to a second device.
import Foundation
import Testing

@testable import SyncCore

@Suite struct CloudTests {
    let bucket = MemoryBackend()

    func setup(prefix: String = "daily-notebook", secretKey: String = "sk", passphrase: String = "") -> CloudSetup {
        CloudSetup(bucket: " notes-1250000000 ", region: "ap-shanghai", prefix: prefix, secretId: " AKID ", secretKey: secretKey, passphrase: passphrase)
    }

    func connect(_ setup: CloudSetup, saved: String? = nil) async throws -> Cloud.Connection {
        let bucket = bucket
        return try await Cloud.connect(setup, savedSecretKey: saved) { settings, _ in bucket.at(settings.prefix) }
    }

    @Test func theFirstDeviceCreatesTheLocationAndTheSecondMustGiveTheSamePassword() async throws {
        let first = try await connect(setup(passphrase: "secret"))
        #expect(first.settings == CloudSettings(bucket: "notes-1250000000", region: "ap-shanghai", prefix: "daily-notebook/", secretId: "AKID", encrypted: true))
        #expect(first.key?.count == 32)
        #expect(bucket.store.keys == ["daily-notebook/sync.json"])

        await #expect(throws: CloudError.message("云端数据已加密，请输入加密密码")) { try await connect(setup()) }
        await #expect(throws: CloudError.message("加密密码不正确")) { try await connect(setup(passphrase: "nope")) }
        let second = try await connect(setup(passphrase: "secret"))
        #expect(second.key == first.key)
        #expect(second.settings == first.settings)
    }

    @Test func aPlainLocationCannotGainAPasswordLater() async throws {
        let first = try await connect(setup())
        #expect(first.key == nil)
        #expect(!first.settings.encrypted)
        await #expect(throws: CloudError.self) { try await connect(setup(passphrase: "late")) }
        #expect(try await connect(setup()).settings == first.settings)
    }

    @Test func theFormIsChecked() async throws {
        await #expect(throws: CloudError.message("请填写存储桶、地域和 SecretId")) {
            try await connect(CloudSetup(bucket: "", region: "ap-shanghai", prefix: "p", secretId: "id", secretKey: "sk"))
        }
        await #expect(throws: CloudError.message("请填写 SecretKey")) { try await connect(setup(secretKey: " ")) }
        // A blank key keeps the saved one.
        #expect(try await connect(setup(secretKey: ""), saved: "kept").secretKey == "kept")
        await #expect(throws: CloudError.self) { try await connect(setup(prefix: "/releases/")) }
        // Prefixes are normalised; the bucket root is allowed.
        #expect(try await connect(setup(prefix: " /a/b// ")).settings.prefix == "a/b/")
        #expect(try await connect(setup(prefix: "")).settings.prefix == "")
        #expect(bucket.store.keys.contains("sync.json"))
    }

    @Test func aPrefixWhoseDataWasEncryptedOnTheMacIsFollowed() async throws {
        // After "enable encryption" on the Mac the data lives at <prefix>-enc/,
        // and the plaintext location may already be gone.
        _ = try await connect(setup(prefix: "daily-notebook-enc", passphrase: "secret"))
        let followed = try await connect(setup(prefix: "daily-notebook", passphrase: "secret"))
        #expect(followed.settings.prefix == "daily-notebook-enc/")
        #expect(followed.settings.encrypted)
        #expect(!bucket.store.keys.contains("daily-notebook/sync.json"))
    }

    @Test func aChangedPasswordLeadsToTheNewLocation() async throws {
        // As rekey.go leaves things: the old location holds only moved.json.
        _ = try await connect(setup(prefix: "daily-notebook-enc2", passphrase: "new password"))
        bucket.store["daily-notebook-enc/moved.json"] = Data(#"{"movedTo":"daily-notebook-enc2/","movedAt":"2026-12-01T00:00:00Z","reason":"passphrase-changed"}"#.utf8)

        // A device still on the old location is told where the data went…
        let stale = Cloud(backend: bucket.at("daily-notebook-enc/"), key: Data(count: 32), mediaDir: try temporaryDirectory())
        await #expect(throws: CloudError.moved(to: "daily-notebook-enc2/")) { try await stale.list() }
        // …and connecting to the old prefix lands on the new one.
        let moved = try await connect(setup(prefix: "daily-notebook-enc", passphrase: "new password"))
        #expect(moved.settings.prefix == "daily-notebook-enc2/")
        await #expect(throws: CloudError.message("加密密码不正确")) { try await connect(setup(prefix: "daily-notebook-enc", passphrase: "old password")) }
    }

    @Test func aWipedLocationIsNotReadAsEverythingDeleted() async throws {
        let cloud = Cloud(backend: bucket.at("gone/"), key: nil, mediaDir: try temporaryDirectory())
        await #expect(throws: CloudError.self) { try await cloud.list() }
        // And a sync through it fails before touching local rows.
        let db = try device()
        try addNote(db, "n1", "Keep", "me", 1000)
        await #expect(throws: CloudError.self) { try await SyncEngine.run(db: db, remote: cloud, options: SyncOptions(remoteId: "r")) }
        #expect(try notes(db).count == 1)
    }

    @Test func twoDevicesSyncThroughAnEncryptedLocation() async throws {
        let first = try await connect(setup(passphrase: "secret"))
        let second = try await connect(setup(passphrase: "secret"))
        let (dirA, dirB) = (try temporaryDirectory(), try temporaryDirectory())
        let cloudA = Cloud(backend: first.backend, key: first.key, mediaDir: dirA)
        let cloudB = Cloud(backend: second.backend, key: second.key, mediaDir: dirB)
        let (a, b) = (try device(), try device())

        try addNote(a, "n1", "秘密", "只有我能看", 1000)
        let image = interopBytes(50_000)
        try a.execute(
            "INSERT INTO attachments(id, mime, data, size, created_at, updated_at) VALUES ('img1', 'image/png', ?, ?, 1, 1)",
            [.blob(image), .int(Int64(image.count))])
        try a.execute(
            "INSERT INTO media(id, name, mime, file, size, created_at, updated_at) VALUES ('v1', 'clip.mp4', 'video/mp4', 'abcdef012345.mp4', 3000000, 1, 1)")
        let video = interopBytes(SyncCrypto.fileChunk + 4321)
        try video.write(to: dirA.appending(path: "abcdef012345.mp4"))

        let options = SyncOptions(remoteId: first.settings.remoteId)
        #expect(counts(try await SyncEngine.run(db: a, remote: cloudA, options: options)) == [0, 3, 0, 0])
        #expect(counts(try await SyncEngine.run(db: b, remote: cloudB, options: options)) == [3, 0, 0, 0])
        #expect(try notes(b) == [NoteRow(id: "n1", title: "秘密", plain: "只有我能看", deletedAt: nil)])
        #expect(try b.query("SELECT data FROM attachments").first?.data("data") == image)
        #expect(counts(try await SyncEngine.run(db: a, remote: cloudA, options: options)) == [0, 0, 0, 0])

        // The storage holds only ciphertext, and a video's name hides its kind.
        #expect(
            bucket.store.keys == [
                "daily-notebook/data/attachments/img1.json", "daily-notebook/data/media/v1.json", "daily-notebook/data/notes/n1.json",
                "daily-notebook/files/abcdef012345", "daily-notebook/sync.json",
            ])
        for key in bucket.store.keys where key.contains("/data/") {
            let object = try #require(bucket.store[key])
            #expect(object.prefix(4) == Data("DNE1".utf8))
            #expect(object.range(of: Data("秘密".utf8)) == nil)
        }
        #expect(bucket.store["daily-notebook/files/abcdef012345"]?.count == SyncCrypto.sealedSize(video.count))

        // The other device fetches the video when it wants it.
        try await cloudB.pullFile("abcdef012345.mp4")
        #expect(try Data(contentsOf: dirB.appending(path: "abcdef012345.mp4")) == video)
        await #expect(throws: CloudError.self) { try await cloudB.pullFile("ffffffffffff.mp4") }
        await #expect(throws: CloudError.self) { try await cloudB.pullFile("../../etc/passwd") }

        // Its tombstone takes the file away.
        try a.execute("UPDATE media SET deleted_at = 9, updated_at = 9 WHERE id = 'v1'")
        _ = try await SyncEngine.run(db: a, remote: cloudA, options: options)
        #expect(!bucket.store.keys.contains("daily-notebook/files/abcdef012345"))

        // The wrong key cannot read the rows.
        let intruder = Cloud(backend: first.backend, key: Data(count: 32), mediaDir: dirB)
        await #expect(throws: CloudError.self) { try await SyncEngine.run(db: try device(), remote: intruder, options: options) }
    }

    @Test func aVideoRowWithoutItsFileWaitsForTheDeviceThatHasIt() async throws {
        // This device received the row but never fetched the video; after the
        // remote is re-created it uploads neither. A row uploaded alone would
        // read as synced to the device with the file, which then never sends it.
        let plain = try await connect(setup())
        let options = SyncOptions(remoteId: "r")
        let without = Cloud(backend: plain.backend, key: nil, mediaDir: try temporaryDirectory())
        let media = "INSERT INTO media(id, name, mime, file, size, created_at, updated_at) VALUES ('v1', 'clip.mp4', 'video/mp4', 'abcdef012345.mp4', 9, 1, 1)"
        let phone = try device()
        try phone.execute(media)
        #expect(try await SyncEngine.run(db: phone, remote: without, options: options).pushed == 0)
        #expect(bucket.store.keys == ["daily-notebook/sync.json"])

        let dir = try temporaryDirectory()
        try Data("the video".utf8).write(to: dir.appending(path: "abcdef012345.mp4"))
        let mac = try device()
        try mac.execute(media)
        #expect(try await SyncEngine.run(db: mac, remote: Cloud(backend: plain.backend, key: nil, mediaDir: dir), options: options).pushed == 1)
        #expect(bucket.store.keys == ["daily-notebook/data/media/v1.json", "daily-notebook/files/abcdef012345.mp4", "daily-notebook/sync.json"])
        #expect(try await SyncEngine.run(db: phone, remote: without, options: options) == SyncResult())
    }

    @Test func fileObjectsAndPrefixes() {
        #expect(Cloud.fileObject("abcdef012345.mp4", encrypted: false) == "files/abcdef012345.mp4")
        #expect(Cloud.fileObject("abcdef012345.mp4", encrypted: true) == "files/abcdef012345")
        #expect(Cloud.encryptedPrefix("") == "daily-notebook-enc/")
        #expect(Cloud.encryptedPrefix("notes/") == "notes-enc/")
        #expect(Cloud.normPrefix(" /a/ ") == "a/")
        #expect(Cloud.isMediaFile("abcdef012345.mp4"))
        #expect(!Cloud.isMediaFile("ABC.mp4"))
        #expect(!Cloud.isMediaFile("abcdef012345"))
    }

    #if DEBUG
        @Test func aFolderStandsInForABucket() async throws {
            let root = try temporaryDirectory()
            let backend = DirectoryBackend(root: root, prefix: "p/")
            await #expect(throws: CloudError.notFound) { try await backend.get("sync.json") }
            let etag = try await backend.put("data/notes/n1.json", Data("{}".utf8))
            _ = try await backend.put("sync.json", Data("x".utf8))
            #expect(try await backend.list("data/") == [RemoteObject(key: "notes/n1.json", etag: etag)])
            #expect(try await backend.get("data/notes/n1.json") == Data("{}".utf8))
            try await backend.del("data/notes/n1.json")
            await #expect(throws: CloudError.notFound) { try await backend.del("data/notes/n1.json") }
            #expect(try await backend.list("data/").isEmpty)
        }
    #endif
}
