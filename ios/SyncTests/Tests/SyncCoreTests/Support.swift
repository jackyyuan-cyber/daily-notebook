import Foundation
import Testing

@testable import SyncCore

/// An in-memory bucket. Several backends can share one store, each under its
/// own prefix, like locations in one COS bucket (membackend_test.go).
nonisolated final class MemoryStore: @unchecked Sendable {
    private let lock = NSLock()
    private var objects: [String: Data] = [:]

    func read<T>(_ body: (inout [String: Data]) -> T) -> T {
        lock.lock()
        defer { lock.unlock() }
        return body(&objects)
    }

    var keys: [String] { read { $0.keys.sorted() } }
    subscript(key: String) -> Data? {
        get { read { $0[key] } }
        set { read { $0[key] = newValue } }
    }
}

nonisolated struct MemoryBackend: CloudBackend {
    var store = MemoryStore()
    var prefix = ""

    func at(_ prefix: String) -> MemoryBackend { MemoryBackend(store: store, prefix: prefix) }

    private static func etag(_ data: Data) -> String { "\(data.count)-\(data.hashValue)" }

    func list(_ sub: String) async throws -> [RemoteObject] {
        let full = prefix + sub
        return store.read { objects in
            objects.filter { $0.key.hasPrefix(full) }.map { RemoteObject(key: String($0.key.dropFirst(full.count)), etag: Self.etag($0.value)) }
        }
    }

    func get(_ key: String) async throws -> Data {
        guard let data = store[prefix + key] else { throw CloudError.notFound }
        return data
    }

    func put(_ key: String, _ data: Data) async throws -> String {
        store[prefix + key] = data
        return Self.etag(data)
    }

    func del(_ key: String) async throws {
        guard store[prefix + key] != nil else { throw CloudError.notFound }
        store[prefix + key] = nil
    }

    func putFile(_ key: String, from file: URL) async throws { _ = try await put(key, Data(contentsOf: file)) }
    func getFile(_ key: String, to file: URL) async throws { try await get(key).write(to: file) }
}

func fixture(_ name: String) throws -> Data {
    let url = try #require(Bundle.module.url(forResource: name, withExtension: "json", subdirectory: "Fixtures"))
    return try Data(contentsOf: url)
}

/// The bytes both sides generate for file tests (interopBytes in the Go test).
nonisolated func interopBytes(_ n: Int) -> Data { Data((0..<n).map { UInt8($0 * 7 % 251) }) }

func temporaryDirectory() throws -> URL {
    let dir = FileManager.default.temporaryDirectory.appending(path: "dn-sync-tests-\(UUID().uuidString)")
    try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    return dir
}

/// Where the cross-checks with the Mac app's code read and write their files;
/// see ios/SyncTests/README.md.
let interopIn = ProcessInfo.processInfo.environment["DN_IOS_INTEROP_IN"].map { URL(fileURLWithPath: $0) }
let interopOut = ProcessInfo.processInfo.environment["DN_IOS_INTEROP_OUT"].map { URL(fileURLWithPath: $0) }
