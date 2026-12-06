// A note's body is the Mac editor's document as JSON: {"type":"doc","content":
// [blocks]}, each block a node with a type, optional attrs and child content.
// Read and written here as plain dictionaries so nodes this app does not know
// (tables, PDFs, spreadsheets…) pass through untouched.
import Foundation

struct JournalEntry: Identifiable, Equatable {
    let id: Int
    /// "21:15" when the line was captured with a time.
    let time: String?
    let text: String
}

enum Doc {
    typealias Node = [String: Any]

    static func parse(_ content: String) -> Node {
        if let data = content.data(using: .utf8), let node = try? JSONSerialization.jsonObject(with: data) as? Node,
            node["type"] as? String == "doc"
        {
            return node
        }
        // Not a document: keep the text, one paragraph per line.
        return ["type": "doc", "content": content.isEmpty ? [] : content.split(separator: "\n", omittingEmptySubsequences: false).map { paragraph(String($0)) }]
    }

    static func blocks(_ content: String) -> [Node] { children(parse(content)) }

    static func children(_ node: Node) -> [Node] { node["content"] as? [Node] ?? [] }

    static func type(_ node: Node) -> String { node["type"] as? String ?? "" }

    static func attr<T>(_ node: Node, _ key: String) -> T? { (node["attrs"] as? Node)?[key] as? T }

    static func encode(_ doc: Node) -> String {
        guard let data = try? JSONSerialization.data(withJSONObject: doc, options: [.withoutEscapingSlashes]) else { return "" }
        return String(decoding: data, as: UTF8.self)
    }

    static func paragraph(_ text: String) -> Node {
        text.isEmpty ? ["type": "paragraph"] : ["type": "paragraph", "content": [["type": "text", "text": text]]]
    }

    /// All text under a node; blocks are separated by line breaks.
    static func text(_ node: Node) -> String {
        if let t = node["text"] as? String { return t }
        if type(node) == "hardBreak" { return "\n" }
        let kids = children(node)
        let inline = kids.contains { $0["text"] != nil }
        return kids.map(text).filter { inline || !$0.isEmpty }.joined(separator: inline ? "" : "\n")
    }

    private static let clockPrefix = #/^(\d{1,2}:\d{2})\s+/#

    /// A day's journal as the thoughts written into it: a block that starts
    /// with a time opens one, blocks after it belong to it.
    static func entries(_ content: String) -> [JournalEntry] {
        var out: [JournalEntry] = []
        for block in blocks(content) {
            let line = text(block).trimmingCharacters(in: .whitespacesAndNewlines)
            if line.isEmpty { continue }
            if let m = line.prefixMatch(of: clockPrefix) {
                out.append(JournalEntry(id: out.count, time: String(m.1), text: String(line[m.range.upperBound...])))
            } else if let last = out.last, last.time != nil {
                out[out.count - 1] = JournalEntry(id: last.id, time: last.time, text: last.text + "\n" + line)
            } else {
                out.append(JournalEntry(id: out.count, time: nil, text: line))
            }
        }
        return out
    }

    /// The document without entry `id` (as numbered by `entries`): the
    /// blocks of its text go, anything else in the day stays.
    static func removingEntry(_ id: Int, from content: String) -> Node {
        var doc = parse(content)
        var keep: [Node] = []
        var current = -1
        /// Whether the last entry opened had a time, so blocks after it join it.
        var timed = false
        for block in children(doc) {
            let line = text(block).trimmingCharacters(in: .whitespacesAndNewlines)
            if line.isEmpty {
                keep.append(block)
                continue
            }
            if line.prefixMatch(of: clockPrefix) != nil {
                current += 1
                timed = true
            } else if !(current >= 0 && timed) {
                current += 1
                timed = false
            }
            if current != id { keep.append(block) }
        }
        doc["content"] = keep
        return doc
    }

    /// The document with a thought added at its end, led by the time it was
    /// written — what the Mac's quick capture does (features/journal/quick.ts).
    static func appending(_ text: String, to content: String, at date: Date = .now) -> (content: String, plain: String) {
        var lines = text.trimmingCharacters(in: .whitespacesAndNewlines).components(separatedBy: "\n")
        lines[0] = Day.clock(date) + " " + lines[0]
        var doc = parse(content)
        var blocks = children(doc)
        while let last = blocks.last, type(last) == "paragraph", children(last).isEmpty { blocks.removeLast() }
        blocks.append(contentsOf: lines.map(paragraph))
        doc["content"] = blocks
        return (encode(doc), lines.filter { !$0.trimmingCharacters(in: .whitespaces).isEmpty }.joined(separator: "\n"))
    }

    // MARK: What is stored next to a document

    /// The columns kept beside a note's content, worked out the way the Mac
    /// editor does on save (src/components/editor/content.ts).
    struct Derived {
        let content: String
        /// All text, for search and previews.
        let plain: String
        let tags: [String]
        /// Unchecked task items.
        let openTasks: [String]
        /// The first image: "att:<id>" or its URL.
        let thumb: String?
        let imageCount: Int
    }

    static func derived(_ doc: Node) -> Derived {
        let plain = pieces(doc, prose: false).joined(separator: "\n")
            .replacing(#/\n{2,}/#, with: "\n")
            .trimmingCharacters(in: .whitespacesAndNewlines)
        var openTasks: [String] = []
        var thumb: String?
        var images = 0
        func walk(_ node: Node) {
            switch type(node) {
            case "taskItem":
                let text = taskText(node).trimmingCharacters(in: .whitespacesAndNewlines)
                if attr(node, "checked") != true, !text.isEmpty { openTasks.append(text) }
            case "image":
                images += 1
                if thumb == nil {
                    let attachment: String? = attr(node, "attachment")
                    let src: String? = attr(node, "src")
                    thumb = attachment.flatMap { $0.isEmpty ? nil : "att:\($0)" } ?? src.flatMap { $0.isEmpty ? nil : $0 }
                }
            default: break
            }
            children(node).forEach(walk)
        }
        walk(doc)
        return Derived(
            content: encode(doc), plain: plain, tags: tags(in: pieces(doc, prose: true).joined(separator: "\n")),
            openTasks: openTasks, thumb: thumb, imageCount: images)
    }

    /// A node's text, one piece per block. `prose` leaves out what is not the
    /// writing itself: spreadsheet cells, file names, link cards.
    private static func pieces(_ node: Node, prose: Bool) -> [String] {
        func string(_ key: String) -> String { attr(node, key) ?? "" }
        switch type(node) {
        case "pdf": return prose ? [] : [string("name") + "\n" + string("text")]
        case "attachment": return prose ? [] : [string("name")]
        case "linkCard": return prose ? [] : [["title", "href", "description"].map(string).filter { !$0.isEmpty }.joined(separator: "\n")]
        case "sheet": return prose ? [] : [sheetText(node)]
        default: break
        }
        let kids = children(node)
        if kids.contains(where: { $0["text"] != nil || type($0) == "hardBreak" }) {
            return [kids.map { $0["text"] as? String ?? (type($0) == "hardBreak" ? "\n" : "") }.joined()]
        }
        return kids.flatMap { pieces($0, prose: prose) }
    }

    /// A task item's own words: the tasks nested under it are items themselves.
    private static func taskText(_ node: Node) -> String {
        if type(node) == "taskList" { return "" }
        if let text = node["text"] as? String { return text }
        return children(node).map(taskText).joined()
    }

    /// The filled cells of a spreadsheet block, a row per line.
    private static func sheetText(_ node: Node, limit: Int = 20000) -> String {
        let data: Node = attr(node, "data") ?? [:]
        var lines: [String] = []
        var count = 0
        for sheet in data["sheets"] as? [Node] ?? [] {
            for row in sheet["rows"] as? [[Any]] ?? [] {
                let line = row.compactMap { $0 as? String }.filter { !$0.isEmpty }.joined(separator: " ")
                if line.isEmpty { continue }
                lines.append(line)
                count += line.count
                if count > limit { return lines.joined(separator: "\n") }
            }
        }
        return lines.joined(separator: "\n")
    }

    private static let tagPattern = #/(?:^|\s)#([^\s#.,，。、;；:：!！?？()（）\[\]【】《》〈〉「」『』"'“”‘’]+)/#

    /// Inline #tags; "#1234" is an issue number, not a tag.
    static func tags(in text: String) -> [String] {
        var seen: [String] = []
        for m in text.matches(of: tagPattern) {
            let name = String(m.1)
            if name.allSatisfy(\.isNumber) || seen.contains(name) { continue }
            seen.append(name)
        }
        return seen
    }
}
