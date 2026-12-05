// Tencent Cloud COS over its XML API: signed requests for the handful of
// calls sync needs (list, get, put, delete). The Mac app goes through the
// official Go SDK; this speaks the same protocol with URLSession.
import CryptoKit
import Foundation

nonisolated struct COSBackend: CloudBackend {
    /// Scheme and host of the bucket.
    let base: URL
    /// Path prefix inside the bucket: "" or ending in "/".
    let prefix: String
    let secretId: String
    let secretKey: String

    private static let session: URLSession = {
        let config = URLSessionConfiguration.ephemeral
        config.timeoutIntervalForRequest = 60
        config.httpMaximumConnectionsPerHost = 6
        return URLSession(configuration: config)
    }()

    /// `endpoint` replaces the bucket's address; tests point it at a local server.
    init(settings: CloudSettings, secretKey: String, endpoint: URL? = nil) throws {
        let names = #/[A-Za-z0-9-]+/#
        guard settings.bucket.contains("-"), settings.bucket.wholeMatch(of: names) != nil, settings.region.wholeMatch(of: #/[a-z0-9-]+/#) != nil,
            let url = endpoint ?? URL(string: "https://\(settings.bucket).cos.\(settings.region).myqcloud.com")
        else { throw CloudError.message("存储桶或地域格式不正确") }
        base = url
        prefix = Cloud.normPrefix(settings.prefix)
        secretId = settings.secretId
        self.secretKey = secretKey
    }

    // MARK: Signing

    /// RFC 3986 percent-encoding as COS signs it: only letters, digits and -_.~ stay.
    static func encode(_ s: String, keepSlash: Bool = false) -> String {
        var out = ""
        for byte in s.utf8 {
            switch byte {
            case UInt8(ascii: "a")...UInt8(ascii: "z"), UInt8(ascii: "A")...UInt8(ascii: "Z"), UInt8(ascii: "0")...UInt8(ascii: "9"),
                UInt8(ascii: "-"), UInt8(ascii: "_"), UInt8(ascii: "."), UInt8(ascii: "~"):
                out.unicodeScalars.append(UnicodeScalar(byte))
            case UInt8(ascii: "/") where keepSlash: out.append("/")
            default: out += String(format: "%%%02X", byte)
            }
        }
        return out
    }

    private static func hex(_ bytes: some Sequence<UInt8>) -> String { bytes.map { String(format: "%02x", $0) }.joined() }

    private static func hmac(_ key: String, _ message: String) -> String {
        hex(HMAC<Insecure.SHA1>.authenticationCode(for: Data(message.utf8), using: SymmetricKey(data: Data(key.utf8))))
    }

    /// The Authorization header of a request (COS signature, "q-sign-algorithm=sha1").
    /// `path` is the unescaped URL path; times are Unix seconds.
    static func authorization(
        method: String, path: String, query: [(String, String)], host: String, secretId: String, secretKey: String, from start: Int, to end: Int
    ) -> String {
        let keyTime = "\(start);\(end)"
        let params = query.map { (encode($0.0).lowercased(), encode($0.1)) }.sorted { ($0.0, $0.1) < ($1.0, $1.1) }
        let formatted = "\(method.lowercased())\n\(path)\n\(params.map { "\($0.0)=\($0.1)" }.joined(separator: "&"))\nhost=\(encode(host))\n"
        let toSign = "sha1\n\(keyTime)\n\(hex(Insecure.SHA1.hash(data: Data(formatted.utf8))))\n"
        let signature = hmac(hmac(secretKey, keyTime), toSign)
        return [
            "q-sign-algorithm=sha1", "q-ak=\(secretId)", "q-sign-time=\(keyTime)", "q-key-time=\(keyTime)", "q-header-list=host",
            "q-url-param-list=\(params.map(\.0).joined(separator: ";"))", "q-signature=\(signature)",
        ].joined(separator: "&")
    }

    private func request(_ method: String, _ key: String, query: [(String, String)] = []) throws -> URLRequest {
        let path = "/" + key
        guard var parts = URLComponents(url: base, resolvingAgainstBaseURL: false) else { throw CloudError.message("存储桶或地域格式不正确") }
        parts.percentEncodedPath = Self.encode(path, keepSlash: true)
        if !query.isEmpty { parts.percentEncodedQuery = query.map { "\(Self.encode($0.0))=\(Self.encode($0.1))" }.joined(separator: "&") }
        guard let url = parts.url, let hostName = url.host else { throw CloudError.message("存储桶或地域格式不正确") }
        let host = url.port.map { "\(hostName):\($0)" } ?? hostName
        var request = URLRequest(url: url)
        request.httpMethod = method
        // A little slack for a clock that runs fast.
        let now = Int(Date().timeIntervalSince1970)
        request.setValue(
            Self.authorization(
                method: method, path: path, query: query, host: host, secretId: secretId, secretKey: secretKey, from: now - 60, to: now + 3600),
            forHTTPHeaderField: "Authorization")
        return request
    }

    // MARK: Errors

    /// Turns a failed response into words for the user, as the Mac app does.
    private static func failure(_ response: HTTPURLResponse, _ body: Data) -> CloudError {
        let fields = (try? XMLFields.parse(body, collecting: ["Code", "Message"]))?.first ?? [:]
        let code = fields["Code"] ?? ""
        if code == "NoSuchBucket" { return .message("存储桶不存在：检查存储桶名称（含 APPID）和地域") }
        if code == "SignatureDoesNotMatch" || code == "InvalidAccessKeyId" { return .message("SecretId 或 SecretKey 不正确") }
        if response.statusCode == 403 { return .message("没有访问权限：检查密钥对这个存储桶的读写权限") }
        return .message(code.isEmpty ? "COS 错误 HTTP \(response.statusCode)" : "COS 错误 \(code)：\(fields["Message"] ?? "")")
    }

    private static func checked(_ response: URLResponse, _ body: Data, missingIsNotFound: Bool) throws -> HTTPURLResponse {
        guard let http = response as? HTTPURLResponse else { throw CloudError.message("COS 没有返回 HTTP 响应") }
        if missingIsNotFound, http.statusCode == 404 { throw CloudError.notFound }
        guard (200..<300).contains(http.statusCode) else { throw failure(http, body) }
        return http
    }

    private static func unquoted(_ etag: String) -> String { etag.trimmingCharacters(in: CharacterSet(charactersIn: "\"")) }

    // MARK: CloudBackend

    func list(_ sub: String) async throws -> [RemoteObject] {
        let full = prefix + sub
        var out: [RemoteObject] = []
        var marker = ""
        while true {
            var query = [("prefix", full), ("max-keys", "1000")]
            if !marker.isEmpty { query.append(("marker", marker)) }
            let (body, response) = try await Self.session.data(for: request("GET", "", query: query))
            _ = try Self.checked(response, body, missingIsNotFound: false)
            let page = try Self.page(body)
            for object in page.objects {
                guard let key = object["Key"], !key.hasSuffix("/"), key.hasPrefix(full) else { continue }
                out.append(RemoteObject(key: String(key.dropFirst(full.count)), etag: Self.unquoted(object["ETag"] ?? "")))
            }
            guard let next = page.next else { return out }
            marker = next
        }
    }

    /// One page of a listing: its objects, and where the next page starts
    /// when there is one. A reply that cannot be read as a whole page is an
    /// error and never a short list: sync takes an object missing from the
    /// listing as deleted on another device, and deletes the row here.
    static func page(_ body: Data) throws -> (objects: [[String: String]], next: String?) {
        let unreadable = CloudError.message("COS 返回的文件列表不完整，稍后会重试")
        let objects = try XMLFields.parse(body, collecting: ["Key", "ETag"], in: "Contents")
        let top = try XMLFields.parse(body, collecting: ["IsTruncated", "NextMarker"]).first ?? [:]
        switch top["IsTruncated"] {
        case "false": return (objects, nil)
        case "true":
            // NextMarker is left out unless a delimiter was sent; the last key stands in.
            guard let next = [top["NextMarker"], objects.last?["Key"]].compactMap({ $0 }).first(where: { !$0.isEmpty }) else { throw unreadable }
            return (objects, next)
        default: throw unreadable
        }
    }

    func get(_ key: String) async throws -> Data {
        let (body, response) = try await Self.session.data(for: request("GET", prefix + key))
        _ = try Self.checked(response, body, missingIsNotFound: true)
        return body
    }

    func put(_ key: String, _ data: Data) async throws -> String {
        var request = try request("PUT", prefix + key)
        request.setValue("application/octet-stream", forHTTPHeaderField: "Content-Type")
        let (body, response) = try await Self.session.upload(for: request, from: data)
        return Self.unquoted(try Self.checked(response, body, missingIsNotFound: false).value(forHTTPHeaderField: "ETag") ?? "")
    }

    func del(_ key: String) async throws {
        let (body, response) = try await Self.session.data(for: request("DELETE", prefix + key))
        _ = try Self.checked(response, body, missingIsNotFound: true)
    }

    func putFile(_ key: String, from file: URL) async throws {
        var request = try request("PUT", prefix + key)
        request.setValue("application/octet-stream", forHTTPHeaderField: "Content-Type")
        let (body, response) = try await Self.session.upload(for: request, fromFile: file)
        _ = try Self.checked(response, body, missingIsNotFound: false)
    }

    func getFile(_ key: String, to file: URL) async throws {
        let (fetched, response) = try await Self.session.download(for: request("GET", prefix + key))
        defer { try? FileManager.default.removeItem(at: fetched) }
        // An error's body is small; a video is not read into memory.
        let failed = (response as? HTTPURLResponse).map { !(200..<300).contains($0.statusCode) } ?? true
        _ = try Self.checked(response, failed ? (try? Data(contentsOf: fetched)) ?? Data() : Data(), missingIsNotFound: true)
        try? FileManager.default.removeItem(at: file)
        try FileManager.default.moveItem(at: fetched, to: file)
    }
}

/// Reads the text of a few named elements out of a COS XML reply.
nonisolated final class XMLFields: NSObject, XMLParserDelegate {
    private let wanted: Set<String>
    private let container: String?
    private var records: [[String: String]] = []
    private var current: [String: String]?
    private var path: [String] = []
    private var text = ""

    private init(wanted: Set<String>, container: String?) {
        self.wanted = wanted
        self.container = container
    }

    /// With `container`, one record per such element, made of its direct
    /// children; without, a single record of the root's direct children.
    static func parse(_ data: Data, collecting wanted: Set<String>, in container: String? = nil) throws -> [[String: String]] {
        let reader = XMLFields(wanted: wanted, container: container)
        let parser = XMLParser(data: data)
        parser.delegate = reader
        guard parser.parse() else { throw CloudError.message("COS 的应答不是完整的 XML") }
        return reader.records
    }

    func parser(_ parser: XMLParser, didStartElement name: String, namespaceURI: String?, qualifiedName: String?, attributes: [String: String] = [:]) {
        if container == nil ? path.isEmpty : name == container { current = [:] }
        path.append(name)
        text = ""
    }

    func parser(_ parser: XMLParser, foundCharacters string: String) { text += string }

    func parser(_ parser: XMLParser, didEndElement name: String, namespaceURI: String?, qualifiedName: String?) {
        path.removeLast()
        // Only direct children of the record's element count.
        let isField = container == nil ? path.count == 1 : path.last == container
        if isField, wanted.contains(name) { current?[name] = text }
        let closes = container == nil ? path.isEmpty : name == container
        if closes, let record = current {
            records.append(record)
            current = nil
        }
        text = ""
    }
}
