// A thin wrapper over the system SQLite: bind values, read rows by column name.
import Foundation
import SQLite3

enum SQLValue {
    case null
    case int(Int64)
    case real(Double)
    case text(String)
    case blob(Data)

    init(_ s: String?) { self = s.map(SQLValue.text) ?? .null }
    init(_ i: Int?) { self = i.map { .int(Int64($0)) } ?? .null }
}

extension SQLValue: ExpressibleByStringLiteral, ExpressibleByIntegerLiteral, ExpressibleByNilLiteral {
    init(stringLiteral value: String) { self = .text(value) }
    init(integerLiteral value: Int64) { self = .int(value) }
    init(nilLiteral: ()) { self = .null }
}

struct SQLError: Error, CustomStringConvertible {
    let message: String
    let sql: String
    var description: String { "\(message) — \(sql.prefix(120))" }
}

struct Row {
    fileprivate let values: [String: SQLValue]

    func optString(_ column: String) -> String? {
        if case .text(let s)? = values[column] { return s }
        return nil
    }

    func string(_ column: String) -> String { optString(column) ?? "" }

    func optInt(_ column: String) -> Int? {
        switch values[column] {
        case .int(let i)?: Int(i)
        // A synced value too large for Int reads as missing, not a crash.
        case .real(let d)?: d.isFinite && abs(d) < 9.2e18 ? Int(d) : nil
        default: nil
        }
    }

    func int(_ column: String) -> Int { optInt(column) ?? 0 }

    func double(_ column: String) -> Double? {
        switch values[column] {
        case .real(let d)?: d
        case .int(let i)?: Double(i)
        default: nil
        }
    }

    func data(_ column: String) -> Data? {
        if case .blob(let d)? = values[column] { return d }
        return nil
    }

    /// The value as stored, for code that handles any column (sync).
    func value(_ column: String) -> SQLValue { values[column] ?? .null }
}

/// SQLite copies bound text and blobs before the call returns.
private let transient = unsafeBitCast(-1, to: sqlite3_destructor_type.self)

final class Database {
    private var handle: OpaquePointer?

    /// Opens (creating if needed) the database file; ":memory:" for a throwaway one.
    init(path: String) throws {
        var flags = SQLITE_OPEN_READWRITE | SQLITE_OPEN_CREATE | SQLITE_OPEN_FULLMUTEX
        #if os(iOS)
            // The file and its journal are locked away with the phone, except
            // while open: a sync still running as the phone locks can finish.
            if path != ":memory:" { flags |= SQLITE_OPEN_FILEPROTECTION_COMPLETEUNLESSOPEN }
        #endif
        guard sqlite3_open_v2(path, &handle, flags, nil) == SQLITE_OK else {
            throw SQLError(message: handle.map { String(cString: sqlite3_errmsg($0)) } ?? "cannot open", sql: path)
        }
        try execute("PRAGMA journal_mode = WAL")
    }

    @discardableResult
    func query(_ sql: String, _ params: [SQLValue] = []) throws -> [Row] {
        var stmt: OpaquePointer?
        guard sqlite3_prepare_v2(handle, sql, -1, &stmt, nil) == SQLITE_OK else { throw failure(sql) }
        defer { sqlite3_finalize(stmt) }
        for (i, param) in params.enumerated() {
            let at = Int32(i + 1)
            let rc: Int32 =
                switch param {
                case .null: sqlite3_bind_null(stmt, at)
                case .int(let v): sqlite3_bind_int64(stmt, at, v)
                case .real(let v): sqlite3_bind_double(stmt, at, v)
                case .text(let v): sqlite3_bind_text(stmt, at, v, -1, transient)
                // An empty blob has no address, and a null one would bind NULL.
                case .blob(let v) where v.isEmpty: sqlite3_bind_zeroblob(stmt, at, 0)
                case .blob(let v): v.withUnsafeBytes { sqlite3_bind_blob(stmt, at, $0.baseAddress, Int32(v.count), transient) }
                }
            guard rc == SQLITE_OK else { throw failure(sql) }
        }
        let count = sqlite3_column_count(stmt)
        let names = (0..<count).map { String(cString: sqlite3_column_name(stmt, $0)) }
        var rows: [Row] = []
        while true {
            let rc = sqlite3_step(stmt)
            if rc == SQLITE_DONE { break }
            guard rc == SQLITE_ROW else { throw failure(sql) }
            var values: [String: SQLValue] = [:]
            for i in 0..<count {
                values[names[Int(i)]] =
                    switch sqlite3_column_type(stmt, i) {
                    case SQLITE_INTEGER: .int(sqlite3_column_int64(stmt, i))
                    case SQLITE_FLOAT: .real(sqlite3_column_double(stmt, i))
                    case SQLITE_TEXT: .text(String(cString: sqlite3_column_text(stmt, i)))
                    case SQLITE_BLOB:
                        .blob(sqlite3_column_blob(stmt, i).map { Data(bytes: $0, count: Int(sqlite3_column_bytes(stmt, i))) } ?? Data())
                    default: .null
                    }
            }
            rows.append(Row(values: values))
        }
        return rows
    }

    func execute(_ sql: String, _ params: [SQLValue] = []) throws {
        try query(sql, params)
    }

    /// Runs `body` in one transaction, rolled back if it throws.
    func transaction(_ body: () throws -> Void) throws {
        try execute("BEGIN IMMEDIATE")
        do {
            try body()
            try execute("COMMIT")
        } catch {
            try? execute("ROLLBACK")
            throw error
        }
    }

    private func failure(_ sql: String) -> SQLError {
        SQLError(message: String(cString: sqlite3_errmsg(handle)), sql: sql)
    }
}
