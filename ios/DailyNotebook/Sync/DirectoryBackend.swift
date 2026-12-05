// A folder on disk standing in for a bucket, for tests and for trying sync in
// the simulator without real credentials. Debug builds only.
#if DEBUG
    import CryptoKit
    import Foundation

    nonisolated struct DirectoryBackend: CloudBackend {
        let root: URL
        /// Path prefix inside the "bucket": "" or ending in "/".
        let prefix: String

        private func url(_ key: String) -> URL { root.appending(path: prefix + key) }

        private static func etag(_ data: Data) -> String {
            Insecure.MD5.hash(data: data).map { String(format: "%02x", $0) }.joined()
        }

        func list(_ sub: String) async throws -> [RemoteObject] {
            let base = url(sub).standardizedFileURL.path
            guard let walker = FileManager.default.enumerator(at: URL(fileURLWithPath: base), includingPropertiesForKeys: [.isRegularFileKey]) else { return [] }
            var out: [RemoteObject] = []
            while let file = walker.nextObject() as? URL {
                guard try file.resourceValues(forKeys: [.isRegularFileKey]).isRegularFile == true else { continue }
                let path = file.standardizedFileURL.path
                guard path.hasPrefix(base), !file.lastPathComponent.hasPrefix(".") else { continue }
                let key = path.dropFirst(base.count).drop { $0 == "/" }
                out.append(RemoteObject(key: String(key), etag: Self.etag(try Data(contentsOf: file))))
            }
            return out.sorted { $0.key < $1.key }
        }

        func get(_ key: String) async throws -> Data {
            guard let data = try? Data(contentsOf: url(key)) else { throw CloudError.notFound }
            return data
        }

        func put(_ key: String, _ data: Data) async throws -> String {
            let file = url(key)
            try FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
            try data.write(to: file, options: .atomic)
            return Self.etag(data)
        }

        func del(_ key: String) async throws {
            guard FileManager.default.fileExists(atPath: url(key).path) else { throw CloudError.notFound }
            try FileManager.default.removeItem(at: url(key))
        }

        func putFile(_ key: String, from file: URL) async throws {
            _ = try await put(key, Data(contentsOf: file))
        }

        func getFile(_ key: String, to file: URL) async throws {
            try await get(key).write(to: file, options: .atomic)
        }
    }
#endif
