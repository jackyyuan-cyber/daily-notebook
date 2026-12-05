// End-to-end encryption of synced data, in the formats the Mac app writes
// (cloud.go, cloudfile.go):
//   - the key is PBKDF2-HMAC-SHA256 of the password, 600 000 rounds, 32 bytes;
//   - a record is "DNE1", a 12-byte nonce, then AES-256-GCM ciphertext and tag;
//   - a file is "DNF1" followed by sealed chunks of up to 1 MB, each a 4-byte
//     big-endian length, a nonce, ciphertext and tag. A chunk's index and a
//     last-chunk flag are authenticated, so chunks cannot be reordered,
//     dropped or cut off unnoticed.
import CommonCrypto
import CryptoKit
import Foundation

nonisolated struct CryptoError: Error, LocalizedError {
    let message: String
    var errorDescription: String? { message }
}

nonisolated enum SyncCrypto {
    static let sealedMagic = Data("DNE1".utf8)
    static let fileMagic = Data("DNF1".utf8)
    static let fileChunk = 1 << 20
    static let pbkdfRounds: UInt32 = 600_000
    /// What sync.json's `check` decrypts to when the password is right.
    static let checkPlaintext = Data("daily-notebook".utf8)

    private static let nonceSize = 12
    private static let tagSize = 16

    /// Takes a noticeable fraction of a second: call it off the main thread.
    static func deriveKey(passphrase: String, salt: Data) throws -> Data {
        var key = Data(count: 32)
        let password = Array(passphrase.utf8)
        let status = key.withUnsafeMutableBytes { out in
            salt.withUnsafeBytes { saltBytes in
                password.withUnsafeBufferPointer { pass in
                    CCKeyDerivationPBKDF(
                        CCPBKDFAlgorithm(kCCPBKDF2),
                        // CommonCrypto rejects a null password even when its length is 0.
                        UnsafeRawPointer(pass.baseAddress ?? UnsafePointer(bitPattern: 1)!).assumingMemoryBound(to: CChar.self), password.count,
                        saltBytes.bindMemory(to: UInt8.self).baseAddress, salt.count,
                        CCPseudoRandomAlgorithm(kCCPRFHmacAlgSHA256), pbkdfRounds,
                        out.bindMemory(to: UInt8.self).baseAddress, 32)
                }
            }
        }
        guard status == kCCSuccess else { throw CryptoError(message: "无法从密码生成密钥（\(status)）") }
        return key
    }

    static func seal(key: Data, _ plaintext: Data) throws -> Data {
        let box = try AES.GCM.seal(plaintext, using: SymmetricKey(data: key))
        // combined is nonce + ciphertext + tag, the order the Mac app writes.
        guard let combined = box.combined else { throw CryptoError(message: "加密失败") }
        return sealedMagic + combined
    }

    static func open(key: Data, _ data: Data) throws -> Data {
        guard data.starts(with: sealedMagic) else { throw CryptoError(message: "数据未加密或格式不正确") }
        let sealed = data.dropFirst(sealedMagic.count)
        guard sealed.count >= nonceSize + tagSize else { throw CryptoError(message: "数据过短") }
        return try AES.GCM.open(AES.GCM.SealedBox(combined: sealed), using: SymmetricKey(data: key))
    }

    // MARK: Files

    static func sealedSize(_ plain: Int) -> Int {
        fileMagic.count + plain + (plain + fileChunk - 1) / fileChunk * (4 + nonceSize + tagSize)
    }

    private static func chunkAAD(_ index: UInt64, last: Bool) -> Data {
        withUnsafeBytes(of: index.bigEndian) { Data($0) } + [last ? 1 : 0]
    }

    /// Encrypts the file at `source` into `destination`, a chunk at a time.
    static func sealFile(key: Data, from source: URL, to destination: URL) throws {
        let size = try FileManager.default.attributesOfItem(atPath: source.path)[.size] as? Int ?? 0
        let input = try FileHandle(forReadingFrom: source)
        defer { try? input.close() }
        FileManager.default.createFile(atPath: destination.path, contents: nil)
        let output = try FileHandle(forWritingTo: destination)
        defer { try? output.close() }

        let symmetric = SymmetricKey(data: key)
        try output.write(contentsOf: fileMagic)
        var remaining = size
        var index: UInt64 = 0
        while remaining > 0 {
            let n = min(fileChunk, remaining)
            guard let plain = try input.read(upToCount: n), plain.count == n else { throw CryptoError(message: "文件读取不完整") }
            remaining -= n
            let box = try AES.GCM.seal(plain, using: symmetric, authenticating: chunkAAD(index, last: remaining == 0))
            var chunk = withUnsafeBytes(of: UInt32(n).bigEndian) { Data($0) }
            chunk.append(contentsOf: box.nonce)
            chunk.append(box.ciphertext)
            chunk.append(box.tag)
            try output.write(contentsOf: chunk)
            index += 1
        }
    }

    /// Decrypts a file written by `sealFile` (or the Mac app's sealStream).
    static func openFile(key: Data, from source: URL, to destination: URL) throws {
        let size = try FileManager.default.attributesOfItem(atPath: source.path)[.size] as? Int ?? 0
        let input = try FileHandle(forReadingFrom: source)
        defer { try? input.close() }
        FileManager.default.createFile(atPath: destination.path, contents: nil)
        let output = try FileHandle(forWritingTo: destination)
        defer { try? output.close() }

        var at = 0
        func read(_ n: Int) throws -> Data {
            guard let data = try input.read(upToCount: n), data.count == n else { throw CryptoError(message: "文件被截断") }
            at += n
            return data
        }
        guard size >= fileMagic.count, try read(fileMagic.count) == fileMagic else { throw CryptoError(message: "文件未加密或格式不正确") }
        let symmetric = SymmetricKey(data: key)
        var index: UInt64 = 0
        // An empty file is the magic alone.
        while at < size {
            let head = try read(4)
            let n = Int(head.reduce(UInt32(0)) { $0 << 8 | UInt32($1) })
            guard n > 0, n <= fileChunk else { throw CryptoError(message: "文件块长度不正确") }
            let nonce = try read(nonceSize)
            let sealed = try read(n + tagSize)
            let last = at == size
            do {
                let box = try AES.GCM.SealedBox(nonce: AES.GCM.Nonce(data: nonce), ciphertext: sealed.dropLast(tagSize), tag: sealed.suffix(tagSize))
                try output.write(contentsOf: AES.GCM.open(box, using: symmetric, authenticating: chunkAAD(index, last: last)))
            } catch {
                throw CryptoError(message: "解密第 \(index) 块失败")
            }
            index += 1
        }
    }
}
