// The sync transport: where objects live in the storage and how they are
// sealed. A port of the Mac app's cloud.go, cloudfile.go and the parts of
// rekey.go a second device needs, so both apps share one location:
//
//   <prefix>sync.json          what this location is: id, encryption, salt
//   <prefix>data/<table>/<id>.json   one row each (see SyncEngine)
//   <prefix>files/<file>       videos; without their extension when encrypted
//   <prefix>moved.json         left behind when the data moved elsewhere
import Foundation

nonisolated enum CloudError: Error, LocalizedError, Equatable {
    case notFound
    /// The password was changed on another device: the data lives at `to` now.
    case moved(to: String)
    case message(String)

    var errorDescription: String? {
        switch self {
        case .notFound: "云端没有这个对象"
        case .moved(let to): "加密密码已在另一台设备上修改，数据迁到了「\(Cloud.displayPrefix(to))」，请在同步设置里输入新密码"
        case .message(let text): text
        }
    }
}

/// An object store, already pointed at a bucket and a path prefix. Keys are
/// relative to that prefix.
nonisolated protocol CloudBackend: Sendable {
    /// Every object under `sub`, keys relative to it, ETags without quotes.
    func list(_ sub: String) async throws -> [RemoteObject]
    /// Throws `CloudError.notFound` for a missing object.
    func get(_ key: String) async throws -> Data
    func put(_ key: String, _ data: Data) async throws -> String
    func del(_ key: String) async throws
    func putFile(_ key: String, from file: URL) async throws
    func getFile(_ key: String, to file: URL) async throws
}

/// The sync configuration without secrets, as saved on this device.
nonisolated struct CloudSettings: Codable, Sendable, Equatable {
    var provider = "cos"
    var bucket = ""
    var region = ""
    var prefix = ""
    var secretId = ""
    var encrypted = false
    /// The location moved after the password was changed on another device:
    /// `prefix` is the new one, and the form asks for the new password.
    var moved = false

    /// Scopes the per-row sync state (see SyncOptions.remoteId).
    var remoteId: String { "cos:\(bucket):\(region):\(prefix)" }
}

/// What the settings form submits to connect.
nonisolated struct CloudSetup: Sendable {
    var bucket = ""
    var region = ""
    var prefix = ""
    var secretId = ""
    var secretKey = ""
    var passphrase = ""
}

/// sync.json. It tells other devices whether the data is encrypted, and lets
/// them check the password.
nonisolated struct RemoteMeta: Codable, Sendable {
    var id: String?
    var version: Int?
    var encryption: String?
    var salt: String?
    var check: String?
    var createdAt: String?

    /// The bytes the Mac app writes (json.MarshalIndent, fields in this order).
    func encoded() -> Data {
        var lines = ["  \"id\": \"\(id ?? "")\"", "  \"version\": \(version ?? 1)", "  \"encryption\": \"\(encryption ?? "none")\""]
        if let salt, !salt.isEmpty { lines.append("  \"salt\": \"\(salt)\"") }
        if let check, !check.isEmpty { lines.append("  \"check\": \"\(check)\"") }
        lines.append("  \"createdAt\": \"\(createdAt ?? "")\"")
        return Data(("{\n" + lines.joined(separator: ",\n") + "\n}").utf8)
    }
}

/// A location in use: the storage, and the key when its data is encrypted.
nonisolated final class Cloud: SyncRemote, Sendable {
    static let metaKey = "sync.json"
    static let movedKey = "moved.json"
    static let dataDir = "data/"
    static let fileDir = "files/"
    /// Where the Mac app publishes its updates; never a sync location.
    static let releasePrefix = "releases/"

    let backend: any CloudBackend
    /// The AES key when the location is encrypted.
    let key: Data?
    /// Where this device keeps video files.
    let mediaDir: URL

    init(backend: any CloudBackend, key: Data?, mediaDir: URL) {
        self.backend = backend
        self.key = key
        self.mediaDir = mediaDir
    }

    // MARK: Connecting

    struct Connection: Sendable {
        var settings: CloudSettings
        var secretKey: String
        var key: Data?
        var backend: any CloudBackend
    }

    static func normPrefix(_ p: String) -> String {
        let trimmed = p.trimmingCharacters(in: .whitespaces).trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        return trimmed.isEmpty ? "" : trimmed + "/"
    }

    static func displayPrefix(_ p: String) -> String {
        p.isEmpty ? "根目录" : p.hasSuffix("/") ? String(p.dropLast()) : p
    }

    /// Where an encrypted copy of a plaintext prefix goes.
    static func encryptedPrefix(_ plain: String) -> String {
        plain.isEmpty ? "daily-notebook-enc/" : (plain.hasSuffix("/") ? String(plain.dropLast()) : plain) + "-enc/"
    }

    /// Checks the storage, sets up or verifies encryption, and returns what to
    /// save. `savedSecretKey` stands in when the form leaves the key blank.
    /// Derives the key from the password, so it runs off the main thread.
    @concurrent static func connect(
        _ setup: CloudSetup, savedSecretKey: String?, backendFor: @escaping @Sendable (CloudSettings, String) throws -> any CloudBackend
    ) async throws -> Connection {
        var s = CloudSettings()
        s.bucket = setup.bucket.trimmingCharacters(in: .whitespaces)
        s.region = setup.region.trimmingCharacters(in: .whitespaces)
        s.prefix = normPrefix(setup.prefix)
        s.secretId = setup.secretId.trimmingCharacters(in: .whitespaces)
        var secretKey = setup.secretKey.trimmingCharacters(in: .whitespaces)
        guard !s.bucket.isEmpty, !s.region.isEmpty, !s.secretId.isEmpty else { throw CloudError.message("请填写存储桶、地域和 SecretId") }
        if secretKey.isEmpty { secretKey = savedSecretKey ?? "" }
        guard !secretKey.isEmpty else { throw CloudError.message("请填写 SecretKey") }

        let typed = s.prefix
        let at: (String) throws -> any CloudBackend = { prefix in
            var alt = s
            alt.prefix = prefix
            return try backendFor(alt, secretKey)
        }
        var backend = try at(s.prefix)
        // A location whose data moved is followed rather than started afresh:
        // after a password change its moved.json names the new place, and after
        // "enable encryption" on the Mac the data lives at <prefix>-enc/.
        if try await missing(backend, metaKey) {
            if let to = try? await followMoves(at, from: s.prefix) {
                s.prefix = to
                backend = try at(to)
            } else if let alt = try? at(encryptedPrefix(s.prefix)), (try? await alt.get(metaKey)) != nil {
                s.prefix = encryptedPrefix(s.prefix)
                backend = alt
            }
        }
        for prefix in [typed, s.prefix] where prefix == releasePrefix {
            throw CloudError.message("「\(releasePrefix)」是软件更新的发布目录，请换一个路径前缀")
        }

        let key = try await setupEncryption(backend, passphrase: setup.passphrase)
        s.encrypted = key != nil
        return Connection(settings: s, secretKey: secretKey, key: key, backend: backend)
    }

    private static func missing(_ backend: any CloudBackend, _ key: String) async throws -> Bool {
        do {
            _ = try await backend.get(key)
            return false
        } catch CloudError.notFound {
            return true
        }
    }

    /// Reads sync.json, creating it on first connect, and returns the key of an
    /// encrypted location. When sync.json exists the remote's choice wins: an
    /// encrypted remote needs the password, and a plain one cannot gain a
    /// password without re-uploading everything.
    static func setupEncryption(_ backend: any CloudBackend, passphrase: String) async throws -> Data? {
        let raw: Data
        do {
            raw = try await backend.get(metaKey)
        } catch CloudError.notFound {
            var meta = RemoteMeta(id: randomBytes(12).map { String(format: "%02x", $0) }.joined(), version: 1, encryption: "none")
            let stamp = ISO8601DateFormatter()
            stamp.formatOptions = [.withInternetDateTime]
            meta.createdAt = stamp.string(from: Date())
            var key: Data?
            if !passphrase.isEmpty {
                let salt = randomBytes(16)
                let derived = try SyncCrypto.deriveKey(passphrase: passphrase, salt: salt)
                meta.encryption = "aes-256-gcm"
                meta.salt = salt.base64EncodedString()
                meta.check = try SyncCrypto.seal(key: derived, SyncCrypto.checkPlaintext).base64EncodedString()
                key = derived
            }
            _ = try await backend.put(metaKey, meta.encoded())
            return key
        }
        guard let meta = try? JSONDecoder().decode(RemoteMeta.self, from: raw) else { throw CloudError.message("云端 sync.json 无法解析") }
        switch meta.encryption ?? "" {
        case "none", "":
            guard passphrase.isEmpty else {
                throw CloudError.message("云端已有未加密的数据，不能再设置加密密码。请留空密码，或换一个路径前缀")
            }
            return nil
        case "aes-256-gcm":
            guard !passphrase.isEmpty else { throw CloudError.message("云端数据已加密，请输入加密密码") }
            let salt = Data(base64Encoded: meta.salt ?? "") ?? Data()
            let check = Data(base64Encoded: meta.check ?? "") ?? Data()
            let key = try SyncCrypto.deriveKey(passphrase: passphrase, salt: salt)
            guard (try? SyncCrypto.open(key: key, check)) == SyncCrypto.checkPlaintext else { throw CloudError.message("加密密码不正确") }
            return key
        case let other:
            throw CloudError.message("不支持的加密方式：\(other)")
        }
    }

    private struct MovedNote: Codable {
        var movedTo: String?
    }

    /// Where a location's moved.json points, if it has one.
    private static func movedTarget(_ backend: any CloudBackend) async throws -> String? {
        let raw: Data
        do {
            raw = try await backend.get(movedKey)
        } catch CloudError.notFound {
            return nil
        }
        guard let to = (try? JSONDecoder().decode(MovedNote.self, from: raw))?.movedTo, !to.isEmpty else { return nil }
        return normPrefix(to)
    }

    /// Where the data of `prefix` lives now: the prefix itself when it has
    /// sync.json, else the location its moved.json names, hop by hop. Nil when
    /// it has neither.
    static func followMoves(_ at: (String) throws -> any CloudBackend, from prefix: String) async throws -> String? {
        var prefix = prefix
        for _ in 0..<8 {
            let backend = try at(prefix)
            if try await !missing(backend, metaKey) { return prefix }
            guard let to = try await movedTarget(backend) else { return nil }
            prefix = to
        }
        throw CloudError.message("迁移记录形成了循环")
    }

    private static func randomBytes(_ count: Int) -> Data {
        Data((0..<count).map { _ in UInt8.random(in: .min ... .max) })
    }

    // MARK: Records

    /// Every synced object and the remote's id. It fails when sync.json is
    /// gone, so a wiped bucket never reads as "everything deleted".
    func list() async throws -> RemoteListing {
        let raw: Data
        do {
            raw = try await backend.get(Self.metaKey)
        } catch CloudError.notFound {
            if let to = try? await Self.movedTarget(backend) { throw CloudError.moved(to: to) }
            throw CloudError.message("云端的 sync.json 不见了（存储被清空或路径变了），请在同步设置里重新连接")
        }
        guard let meta = try? JSONDecoder().decode(RemoteMeta.self, from: raw) else { throw CloudError.message("云端 sync.json 无法解析") }
        let objects = try await backend.list(Self.dataDir)
        return RemoteListing(id: meta.id.flatMap { $0.isEmpty ? nil : $0 } ?? meta.createdAt ?? "", objects: objects)
    }

    func get(_ key: String) async throws -> Data {
        let data = try await backend.get(Self.dataDir + key)
        guard let secret = self.key else { return data }
        do {
            return try await Self.open(secret, data)
        } catch {
            throw CloudError.message("解密 \(key) 失败：\(error.localizedDescription)")
        }
    }

    func put(_ key: String, _ body: Data) async throws -> String {
        let data = if let secret = self.key { try await Self.seal(secret, body) } else { body }
        return try await backend.put(Self.dataDir + key, data)
    }

    /// Removes an object; a missing one is not an error.
    func del(_ key: String) async throws {
        do {
            try await backend.del(Self.dataDir + key)
        } catch CloudError.notFound {}
    }

    @concurrent private static func seal(_ key: Data, _ data: Data) async throws -> Data { try SyncCrypto.seal(key: key, data) }
    @concurrent private static func open(_ key: Data, _ data: Data) async throws -> Data { try SyncCrypto.open(key: key, data) }

    // MARK: Files

    /// A media file's object key. Encrypted remotes drop the extension, so the
    /// storage shows only same-looking ciphertext and never what kind of file
    /// each one is (the extension stays in the encrypted row).
    static func fileObject(_ file: String, encrypted: Bool) -> String {
        guard encrypted, let dot = file.lastIndex(of: ".") else { return fileDir + file }
        return fileDir + file[..<dot]
    }

    /// File names are "<id>.<extension>", lower case, as the Mac app makes them.
    static func isMediaFile(_ file: String) -> Bool {
        file.wholeMatch(of: #/[a-z0-9]{8,40}\.[a-z0-9]{1,8}/#) != nil
    }

    private func mediaPath(_ file: String) throws -> URL {
        guard Self.isMediaFile(file) else { throw CloudError.message("非法文件名：\(file)") }
        return mediaDir.appending(path: file)
    }

    /// Uploads a media file. A row can reach this device without its video
    /// (they are fetched on demand), and then there is nothing to send:
    /// false, and the device that has the file uploads it with its row.
    func pushFile(_ file: String) async throws -> Bool {
        let source = try mediaPath(file)
        guard FileManager.default.fileExists(atPath: source.path) else { return false }
        guard let secret = key else {
            try await backend.putFile(Self.fileObject(file, encrypted: false), from: source)
            return true
        }
        let sealed = FileManager.default.temporaryDirectory.appending(path: "push-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: sealed) }
        try await Self.sealFile(secret, source, sealed)
        try await backend.putFile(Self.fileObject(file, encrypted: true), from: sealed)
        return true
    }

    /// Downloads a media file into the media folder.
    func pullFile(_ file: String) async throws {
        let destination = try mediaPath(file)
        try FileManager.default.createDirectory(at: mediaDir, withIntermediateDirectories: true)
        let fetched = mediaDir.appending(path: ".pull-\(UUID().uuidString)")
        let opened = mediaDir.appending(path: ".open-\(UUID().uuidString)")
        defer {
            try? FileManager.default.removeItem(at: fetched)
            try? FileManager.default.removeItem(at: opened)
        }
        do {
            try await backend.getFile(Self.fileObject(file, encrypted: key != nil), to: fetched)
        } catch CloudError.notFound {
            throw CloudError.message("云端还没有这个视频（可能另一台设备尚未上传完）")
        }
        var ready = fetched
        if let secret = key {
            try await Self.openFile(secret, fetched, opened)
            ready = opened
        }
        _ = try FileManager.default.replaceItemAt(destination, withItemAt: ready)
    }

    func deleteFile(_ file: String) async throws {
        guard !file.contains("/"), !file.contains("\\") else { throw CloudError.message("非法文件名：\(file)") }
        do {
            try await backend.del(Self.fileObject(file, encrypted: key != nil))
        } catch CloudError.notFound {}
    }

    @concurrent private static func sealFile(_ key: Data, _ from: URL, _ to: URL) async throws { try SyncCrypto.sealFile(key: key, from: from, to: to) }
    @concurrent private static func openFile(_ key: Data, _ from: URL, _ to: URL) async throws { try SyncCrypto.openFile(key: key, from: from, to: to) }
}
