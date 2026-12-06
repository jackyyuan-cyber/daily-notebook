// 导出: everything in the notebook as files anyone can open, in one zip.
//   笔记/<folders>/<title>.md   日记/<date>.md   附件/<images>
//   待办.csv   账目.csv   notebook.db (a full copy of the database)
// The Markdown and CSV are for reading and moving elsewhere; the database
// copy holds everything, videos excepted.
import Foundation

extension Store {
    /// A file to hand to the share sheet; the caller removes its folder after.
    struct ExportFile: Sendable {
        let zip: URL
        /// The folder the zip and its sources live in.
        let folder: URL
    }

    /// Writes the export. Reads happen here on the main actor; writing files
    /// and zipping them do not.
    func export() async throws -> ExportFile {
        let name = "Notebook 导出 \(today)"
        let temporary = FileManager.default.temporaryDirectory
        // An earlier export the app was closed on before it could be cleared.
        for old in (try? FileManager.default.contentsOfDirectory(at: temporary, includingPropertiesForKeys: nil)) ?? []
        where old.lastPathComponent.hasPrefix("export-") {
            try? FileManager.default.removeItem(at: old)
        }
        let folder = temporary.appending(path: "export-\(UUID().uuidString)")
        let root = folder.appending(path: name)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)

        // The database first, as one consistent copy.
        let copy = root.appending(path: "notebook.db").path
        try db.execute("VACUUM INTO '\(copy.replacing("'", with: "''"))'")

        var files: [(path: String, data: Data)] = []
        var images: [String: String] = [:]
        /// "附件/<id>.<ext>" for an image stored in the database.
        func image(_ node: Doc.Node) -> String? {
            let attachment: String? = Doc.attr(node, "attachment")
            guard let id = attachment, !id.isEmpty else { return Doc.attr(node, "src") }
            if let known = images[id] { return known }
            guard let row = rows("SELECT mime, data FROM attachments WHERE id = ?", [.text(id)]).first, let data = row.data("data") else { return nil }
            let ext = row.string("mime").split(separator: "/").last.map { $0 == "jpeg" ? "jpg" : String($0) } ?? "bin"
            let path = "附件/\(ExportNames.safe(id)).\(ExportNames.safe(ext))"
            files.append((path, data))
            images[id] = path
            return path
        }

        // Notes, in their folders.
        let folders = rows("SELECT id, name, parent_id FROM folders WHERE \(Self.live)")
        let byID = Dictionary(folders.map { ($0.string("id"), $0) }, uniquingKeysWith: { a, _ in a })
        func path(_ id: String?) -> [String] {
            var out: [String] = []
            var seen: Set<String> = []
            var at = id.flatMap { byID[$0] }
            while let f = at, seen.insert(f.string("id")).inserted {
                out.insert(ExportNames.safe(f.string("name")), at: 0)
                at = f.optString("parent_id").flatMap { byID[$0] }
            }
            return out
        }
        var names = ExportNames()
        for r in rows("SELECT title, content, folder_id, updated_at FROM notes WHERE \(Self.live) AND kind = 'note' ORDER BY updated_at DESC") {
            let dir = (["笔记"] + path(r.optString("folder_id"))).joined(separator: "/")
            let title = r.string("title").isEmpty ? "无标题" : r.string("title")
            let depth = dir.split(separator: "/").count
            let body = Markdown.render(Doc.parse(r.string("content"))) { image($0).map { Self.relative($0, depth: depth) } }
            let text = "# \(title)\n\n" + body
            files.append((names.unique(dir, ExportNames.safe(title)) + ".md", Data(text.utf8)))
        }
        for r in rows("SELECT journal_date, content FROM notes WHERE \(Self.live) AND kind = 'journal' AND trim(plain) <> '' ORDER BY journal_date") {
            let day = r.string("journal_date")
            let body = Markdown.render(Doc.parse(r.string("content"))) { image($0).map { Self.relative($0, depth: 1) } }
            files.append((names.unique("日记", ExportNames.safe(day)) + ".md", Data("# \(day) \(Day.weekday(day))\n\n\(body)".utf8)))
        }

        var todos = [["标题", "备注", "截止", "优先级", "已完成", "完成时间", "创建时间"]]
        for r in rows("SELECT * FROM todos WHERE \(Self.live) ORDER BY done, due_date IS NULL, due_date, created_at") {
            todos.append([
                r.string("title"), r.string("note"), r.optString("due_date") ?? "", "\(r.int("priority"))", r.int("done") != 0 ? "是" : "否",
                r.optInt("completed_at").map(Self.stamp) ?? "", Self.stamp(r.int("created_at")),
            ])
        }
        files.append(("待办.csv", CSV.encode(todos)))

        var records = [["日期", "类型", "分类", "大类", "金额", "备注", "事项", "订阅"]]
        for r in rows(
            """
            SELECT t.*, tr.name AS trip_name, su.name AS sub_name FROM transactions t
              LEFT JOIN trips tr ON tr.id = t.trip_id LEFT JOIN subscriptions su ON su.id = t.sub_id
            WHERE t.deleted_at IS NULL AND (t.trip_id IS NULL OR t.amount > 0) ORDER BY t.date, t.created_at
            """)
        {
            let key = r.string("category")
            records.append([
                r.string("date"), r.string("type") == "income" ? "收入" : "支出", Categories.find(key).label, Categories.group(of: key).label,
                String(format: "%d.%02d", r.int("amount") / 100, abs(r.int("amount") % 100)), r.string("note"), r.optString("trip_name") ?? "", r.optString("sub_name") ?? "",
            ])
        }
        files.append(("账目.csv", CSV.encode(records)))

        let zip = try await Self.pack(files, into: root, zipName: name)
        return ExportFile(zip: zip, folder: folder)
    }

    /// `path` as seen from a Markdown file `depth` folders down.
    private static func relative(_ path: String, depth: Int) -> String {
        path.contains("://") ? path : String(repeating: "../", count: depth) + path
    }

    /// "2026-12-05 21:15", in this device's time.
    private static func stamp(_ millis: Int) -> String {
        let date = Date(timeIntervalSince1970: Double(millis) / 1000)
        return Day.iso(date) + " " + Day.clock(date)
    }

    /// Writes the files next to the database copy and zips the folder.
    @concurrent private static func pack(_ files: [(path: String, data: Data)], into root: URL, zipName: String) async throws -> URL {
        for file in files {
            let url = root.appending(path: file.path)
            try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
            try file.data.write(to: url)
        }
        let zip = root.deletingLastPathComponent().appending(path: zipName + ".zip")
        var coordination: NSError?
        var failure: (any Error)?
        // Reading a folder "for uploading" hands back a zip of it, which is
        // gone once the block returns: it is moved out inside.
        NSFileCoordinator().coordinate(readingItemAt: root, options: .forUploading, error: &coordination) { zipped in
            do {
                try FileManager.default.moveItem(at: zipped, to: zip)
            } catch {
                failure = error
            }
        }
        if let failure = coordination ?? failure { throw failure }
        return zip
    }
}

/// File names that are safe on any system and do not collide.
nonisolated struct ExportNames {
    private var taken: Set<String> = []

    static func safe(_ name: String) -> String {
        let cleaned = String(name.map { "/\\:*?\"<>|\n\r\t".contains($0) ? "_" : $0 })
            .trimmingCharacters(in: .whitespaces.union(CharacterSet(charactersIn: ".")))
        return cleaned.isEmpty ? "无标题" : String(cleaned.prefix(80))
    }

    /// "<dir>/<name>", or "<dir>/<name> 2" when that is taken.
    mutating func unique(_ dir: String, _ name: String) -> String {
        var candidate = "\(dir)/\(name)"
        var n = 2
        while !taken.insert(candidate.lowercased()).inserted {
            candidate = "\(dir)/\(name) \(n)"
            n += 1
        }
        return candidate
    }
}

nonisolated enum CSV {
    /// UTF-8 with a byte order mark, so Excel reads the Chinese right.
    static func encode(_ rows: [[String]]) -> Data {
        let text = rows.map { $0.map(field).joined(separator: ",") }.joined(separator: "\r\n") + "\r\n"
        return Data([0xEF, 0xBB, 0xBF]) + Data(text.utf8)
    }

    private static func field(_ value: String) -> String {
        // A leading = + - @ would run as a formula in a spreadsheet.
        let safe = value.first.map { "=+-@".contains($0) } == true ? "'" + value : value
        guard safe.contains(where: { $0 == "," || $0 == "\"" || $0 == "\n" || $0 == "\r" }) else { return safe }
        return "\"" + safe.replacing("\"", with: "\"\"") + "\""
    }
}

/// A note's document as Markdown.
enum Markdown {
    /// `image` gives the path or URL an image node points to.
    static func render(_ doc: Doc.Node, image: (Doc.Node) -> String?) -> String {
        blocks(Doc.children(doc), image).joined(separator: "\n\n") + "\n"
    }

    private static func blocks(_ nodes: [Doc.Node], _ image: (Doc.Node) -> String?) -> [String] {
        nodes.compactMap { block($0, image) }
    }

    private static func block(_ node: Doc.Node, _ image: (Doc.Node) -> String?) -> String? {
        let kids = Doc.children(node)
        switch Doc.type(node) {
        case "paragraph": return inline(kids)
        case "heading":
            let level: Int = Doc.attr(node, "level") ?? 1
            return String(repeating: "#", count: min(max(level, 1), 6)) + " " + inline(kids)
        case "blockquote":
            return blocks(kids, image).joined(separator: "\n\n").split(separator: "\n", omittingEmptySubsequences: false).map { "> " + $0 }.joined(separator: "\n")
        case "bulletList": return list(kids, image) { _, _ in "- " }
        case "orderedList":
            let start: Int = Doc.attr(node, "start") ?? 1
            return list(kids, image) { i, _ in "\(start + i). " }
        case "taskList": return list(kids, image) { _, item in Doc.attr(item, "checked") == true ? "- [x] " : "- [ ] " }
        case "codeBlock":
            let language: String = Doc.attr(node, "language") ?? ""
            return "```\(language)\n\(Doc.text(node))\n```"
        case "horizontalRule": return "---"
        case "image":
            guard let src = image(node) else { return nil }
            let alt: String = Doc.attr(node, "alt") ?? ""
            return "![\(alt)](\(src.replacing(" ", with: "%20")))"
        case "table": return table(kids)
        case "linkCard":
            let href: String = Doc.attr(node, "href") ?? ""
            let title: String = Doc.attr(node, "title") ?? href
            return href.isEmpty ? nil : "[\(title)](\(href))"
        case "pdf", "attachment", "video":
            let name: String = Doc.attr(node, "name") ?? Doc.type(node)
            return "[附件：\(name)]"
        default:
            let text = Doc.text(node).trimmingCharacters(in: .whitespacesAndNewlines)
            return text.isEmpty ? nil : text
        }
    }

    private static func list(_ items: [Doc.Node], _ image: (Doc.Node) -> String?, marker: (Int, Doc.Node) -> String) -> String {
        items.enumerated().map { i, item in
            let lead = marker(i, item)
            let pad = String(repeating: " ", count: lead.count)
            let body = blocks(Doc.children(item), image).joined(separator: "\n")
            return lead + body.split(separator: "\n", omittingEmptySubsequences: false).enumerated().map { $0 == 0 ? String($1) : pad + $1 }.joined(separator: "\n")
        }.joined(separator: "\n")
    }

    private static func table(_ rows: [Doc.Node]) -> String? {
        let cells = rows.map { Doc.children($0).map { Doc.text($0).replacing("\n", with: " ").replacing("|", with: "\\|") } }
        guard let width = cells.map(\.count).max(), width > 0 else { return nil }
        let padded = cells.map { $0 + Array(repeating: "", count: width - $0.count) }
        let line = { (row: [String]) in "| " + row.joined(separator: " | ") + " |" }
        return ([line(padded[0]), line(Array(repeating: "---", count: width))] + padded.dropFirst().map(line)).joined(separator: "\n")
    }

    private static func inline(_ nodes: [Doc.Node]) -> String {
        nodes.map { node in
            if Doc.type(node) == "hardBreak" { return "  \n" }
            guard var text = node["text"] as? String else { return Doc.text(node) }
            let marks = (node["marks"] as? [Doc.Node]) ?? []
            let has = { (name: String) in marks.contains { Doc.type($0) == name } }
            if has("code") { text = "`" + text + "`" }
            if has("bold") { text = "**" + text + "**" }
            if has("italic") { text = "*" + text + "*" }
            if has("strike") { text = "~~" + text + "~~" }
            if has("highlight") { text = "==" + text + "==" }
            if let link = marks.first(where: { Doc.type($0) == "link" }), let href: String = Doc.attr(link, "href") { text = "[\(text)](\(href))" }
            return text
        }.joined()
    }
}
