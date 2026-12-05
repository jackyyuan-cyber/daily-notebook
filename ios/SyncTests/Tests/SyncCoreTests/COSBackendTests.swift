// The COS client over real HTTP, against a local stand-in for a bucket that
// checks every signature with the official SDK's signing code (see
// ios/SyncTests/README.md for how to start it). Skipped unless DN_FAKE_COS
// holds its address.
import Foundation
import Testing

@testable import SyncCore

private nonisolated let fakeCOS = ProcessInfo.processInfo.environment["DN_FAKE_COS"].flatMap { URL(string: $0) }

@Suite struct COSListingTests {
    private func page(_ xml: String) throws -> (objects: [[String: String]], next: String?) { try COSBackend.page(Data(xml.utf8)) }
    private let object = "<Contents><Key>p/data/notes/n1.json</Key><ETag>&quot;abc&quot;</ETag><Owner><ID>1</ID></Owner></Contents>"

    @Test func aWholePageIsRead() throws {
        let last = try page("<ListBucketResult><Name>b</Name><IsTruncated>false</IsTruncated>\(object)</ListBucketResult>")
        #expect(last.objects == [["Key": "p/data/notes/n1.json", "ETag": "\"abc\""]])
        #expect(last.next == nil)
        #expect(try page("<ListBucketResult><IsTruncated>false</IsTruncated></ListBucketResult>").objects.isEmpty)
        #expect(try page("<ListBucketResult><IsTruncated>true</IsTruncated><NextMarker>p/x</NextMarker>\(object)</ListBucketResult>").next == "p/x")
        #expect(try page("<ListBucketResult><IsTruncated>true</IsTruncated>\(object)</ListBucketResult>").next == "p/data/notes/n1.json")
    }

    /// An object left out of a listing reads as deleted elsewhere, so a reply
    /// that is not a whole page must fail the sync.
    @Test func anythingElseIsAnErrorAndNeverAShortList() {
        for reply in [
            "",
            "<html><body>Sign in to the network</body></html>",
            "<ListBucketResult><IsTruncated>false</IsTruncated>\(object)",
            "<ListBucketResult>\(object)</ListBucketResult>",
            "<ListBucketResult><IsTruncated>true</IsTruncated></ListBucketResult>",
        ] {
            #expect(throws: CloudError.self, "\(reply)") { try page(reply) }
        }
    }
}

@Suite(.enabled(if: fakeCOS != nil)) struct COSBackendTests {
    let endpoint = fakeCOS!
    /// A new location each run; the awkward characters must survive the URL.
    let prefix = "my notes/笔记+a~b(1)/\(UUID().uuidString.prefix(8))"

    func settings(_ prefix: String? = nil) -> CloudSettings {
        CloudSettings(bucket: "fake-1250000000", region: "ap-shanghai", prefix: Cloud.normPrefix(prefix ?? self.prefix), secretId: "AKIDfakefakefakefake")
    }

    func backend(secretKey: String = "fakeSecretKey0123456789") throws -> COSBackend {
        try COSBackend(settings: settings(), secretKey: secretKey, endpoint: endpoint)
    }

    @Test func objectsGoUpAreListedAcrossPagesAndComeBack() async throws {
        let cos = try backend()
        await #expect(throws: CloudError.notFound) { try await cos.get("sync.json") }
        #expect(try await cos.list("data/").isEmpty)

        var etags: [String: String] = [:]
        for i in 0..<8 {
            let body = Data(#"{"id":"n\#(i)","title":"第 \#(i) 条"}"#.utf8)
            etags["notes/n\(i).json"] = try await cos.put("data/notes/n\(i).json", body)
        }
        _ = try await cos.put("sync.json", Data("{}".utf8))
        // The server pages by three, and leaves NextMarker out of every other page.
        let listed = try await cos.list("data/")
        #expect(Dictionary(uniqueKeysWithValues: listed.map { ($0.key, $0.etag) }) == etags)
        #expect(etags.values.allSatisfy { $0.count == 32 && !$0.contains("\"") })
        #expect(try await cos.get("data/notes/n3.json") == Data(#"{"id":"n3","title":"第 3 条"}"#.utf8))

        try await cos.del("data/notes/n3.json")
        await #expect(throws: CloudError.notFound) { try await cos.get("data/notes/n3.json") }
        try await cos.del("data/notes/n3.json")  // COS answers 204 for a missing object
        #expect(try await cos.list("data/").count == 7)
    }

    @Test func filesStreamBothWays() async throws {
        let cos = try backend()
        let dir = try temporaryDirectory()
        let bytes = interopBytes(300_000)
        try bytes.write(to: dir.appending(path: "up"))
        try await cos.putFile("files/abcdef012345", from: dir.appending(path: "up"))
        try await cos.getFile("files/abcdef012345", to: dir.appending(path: "down"))
        #expect(try Data(contentsOf: dir.appending(path: "down")) == bytes)
        await #expect(throws: CloudError.notFound) { try await cos.getFile("files/missing", to: dir.appending(path: "none")) }
    }

    @Test func aWrongKeyIsSaidPlainly() async throws {
        let cos = try backend(secretKey: "wrong")
        await #expect(throws: CloudError.message("SecretId 或 SecretKey 不正确")) { try await cos.list("data/") }
        await #expect(throws: CloudError.message("SecretId 或 SecretKey 不正确")) { try await cos.put("x", Data()) }
        var other = settings()
        other.secretId = "AKIDsomeoneelse"
        let stranger = try COSBackend(settings: other, secretKey: "fakeSecretKey0123456789", endpoint: endpoint)
        await #expect(throws: CloudError.message("SecretId 或 SecretKey 不正确")) { try await stranger.get("sync.json") }
    }

    @Test func badBucketNamesNeverReachTheNetwork() {
        for (bucket, region) in [("nohyphen", "ap-shanghai"), ("a-1/evil.com", "ap-shanghai"), ("notes-125", "ap shanghai"), ("notes-125", "")] {
            #expect(throws: CloudError.self) {
                try COSBackend(settings: CloudSettings(bucket: bucket, region: region, secretId: "id"), secretKey: "k")
            }
        }
    }

    @Test func twoDevicesSyncEncryptedOverHTTP() async throws {
        let endpoint = endpoint
        let setup = CloudSetup(
            bucket: "fake-1250000000", region: "ap-shanghai", prefix: prefix + "/e2e", secretId: "AKIDfakefakefakefake", secretKey: "fakeSecretKey0123456789",
            passphrase: "correct horse")
        let factory: @Sendable (CloudSettings, String) throws -> any CloudBackend = { try COSBackend(settings: $0, secretKey: $1, endpoint: endpoint) }
        let first = try await Cloud.connect(setup, savedSecretKey: nil, backendFor: factory)
        let second = try await Cloud.connect(setup, savedSecretKey: nil, backendFor: factory)
        #expect(first.settings.encrypted && second.key == first.key)
        let dir = try temporaryDirectory()
        let cloudA = Cloud(backend: first.backend, key: first.key, mediaDir: dir)
        let cloudB = Cloud(backend: second.backend, key: second.key, mediaDir: dir)

        let (a, b) = (try device(), try device())
        for i in 0..<25 { try addNote(a, "n\(i)", "标题 \(i)", "正文 \(i)", 1000) }
        let image = interopBytes(200_000)
        try a.execute(
            "INSERT INTO attachments(id, mime, data, size, created_at, updated_at) VALUES ('img1', 'image/png', ?, ?, 1, 1)",
            [.blob(image), .int(Int64(image.count))])
        let options = SyncOptions(remoteId: first.settings.remoteId)
        #expect(counts(try await SyncEngine.run(db: a, remote: cloudA, options: options)) == [0, 26, 0, 0])
        #expect(counts(try await SyncEngine.run(db: b, remote: cloudB, options: options)) == [26, 0, 0, 0])
        #expect(try b.query("SELECT data FROM attachments").first?.data("data") == image)

        // An edit, a conflict and a purge, each across the wire.
        try editNote(b, "n1", "B 改的", 3000)
        try editNote(a, "n1", "A 改的", 2000)
        try b.execute("INSERT INTO sync_purged(tbl, id) VALUES ('notes', 'n2')")
        try b.execute("DELETE FROM notes WHERE id = 'n2'")
        _ = try await SyncEngine.run(db: b, remote: cloudB, options: options)
        let merged = try await SyncEngine.run(db: a, remote: cloudA, options: options)
        #expect(merged.conflicts == 1)
        #expect(merged.deleted == 1)
        _ = try await SyncEngine.run(db: b, remote: cloudB, options: options)
        for d in [a, b] {
            let all = try notes(d)
            #expect(all.count == 25)  // 25 notes, minus the purged one, plus the conflict copy
            #expect(all.first { $0.id == "n1" }?.plain == "B 改的")
            #expect(all.contains { $0.title == "标题 1（冲突副本）" && $0.plain == "A 改的" })
        }
        #expect(counts(try await SyncEngine.run(db: a, remote: cloudA, options: options)) == [0, 0, 0, 0])
        #expect(counts(try await SyncEngine.run(db: b, remote: cloudB, options: options)) == [0, 0, 0, 0])
    }
}
