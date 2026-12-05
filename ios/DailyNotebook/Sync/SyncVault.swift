// Where the sync configuration lives on this device: the secrets (the COS
// SecretKey and the derived encryption key, never the password itself) in the
// Keychain, the rest in sync-settings.json next to the database, as on the Mac.
import Foundation
import Security

nonisolated protocol SecretVault: Sendable {
    func get(_ name: String) throws -> Data?
    func set(_ name: String, _ value: Data) throws
    func delete(_ name: String)
}

nonisolated struct VaultError: Error, LocalizedError {
    let status: OSStatus
    var errorDescription: String? {
        "钥匙串出错：\(SecCopyErrorMessageString(status, nil) as String? ?? String(status))"
    }
}

/// Generic passwords of this app, kept on this device only (not in iCloud
/// Keychain or backups) and readable while it is locked, so a sync that
/// started before the screen went dark can finish. Debug builds are another
/// app (app.dailynotebook.ios.dev) with their own data and their own items.
nonisolated struct Keychain: SecretVault {
    var service = (Bundle.main.bundleIdentifier ?? "app.dailynotebook.ios") + ".sync"

    static let cosSecretKey = "cos-secret-key"
    static let encryptionKey = "sync-encryption-key"

    private func query(_ name: String) -> [CFString: Any] {
        [kSecClass: kSecClassGenericPassword, kSecAttrService: service, kSecAttrAccount: name]
    }

    func get(_ name: String) throws -> Data? {
        var q = query(name)
        q[kSecReturnData] = true
        q[kSecMatchLimit] = kSecMatchLimitOne
        var out: CFTypeRef?
        let status = SecItemCopyMatching(q as CFDictionary, &out)
        if status == errSecItemNotFound { return nil }
        guard status == errSecSuccess else { throw VaultError(status: status) }
        return out as? Data
    }

    func set(_ name: String, _ value: Data) throws {
        let attributes: [CFString: Any] = [kSecValueData: value, kSecAttrAccessible: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly]
        var status = SecItemUpdate(query(name) as CFDictionary, attributes as CFDictionary)
        if status == errSecItemNotFound {
            status = SecItemAdd(query(name).merging(attributes) { $1 } as CFDictionary, nil)
        }
        guard status == errSecSuccess else { throw VaultError(status: status) }
    }

    func delete(_ name: String) {
        SecItemDelete(query(name) as CFDictionary)
    }
}

/// sync-settings.json: bucket, region, prefix and SecretId. No secrets.
nonisolated struct SyncSettingsFile: Sendable {
    let url: URL

    static func standard() -> SyncSettingsFile {
        let dir = (try? FileManager.default.url(for: .applicationSupportDirectory, in: .userDomainMask, appropriateFor: nil, create: true))
            ?? FileManager.default.temporaryDirectory
        return SyncSettingsFile(url: dir.appending(path: "sync-settings.json"))
    }

    func load() -> CloudSettings? {
        guard let data = try? Data(contentsOf: url) else { return nil }
        return try? JSONDecoder().decode(CloudSettings.self, from: data)
    }

    func save(_ settings: CloudSettings) throws {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        try encoder.encode(settings).write(to: url, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
    }

    func remove() {
        try? FileManager.default.removeItem(at: url)
    }
}
