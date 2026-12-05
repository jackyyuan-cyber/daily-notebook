// A note being edited, as lines: a paragraph, a heading, one list item, one
// line of a quote, a code block. The Mac editor's document (nested lists,
// marks on runs of text) is flattened into them on opening and rebuilt on
// saving. Whatever does not fit a line — tables, images, files, a list item
// holding more than text — stays the node it was and is shown, not edited.
import Foundation
import Observation
import UIKit

extension NSAttributedString.Key {
    /// The marks of a run of text (bold, link…), as the JSON of the
    /// document's "marks" array. Kept verbatim so marks this app has no
    /// button for survive an edit.
    static let marks = NSAttributedString.Key("notebook.marks")
}

/// A soft line break inside a paragraph (the document's hardBreak).
private let softBreak = "\u{2028}"

enum LineKind: Equatable {
    case paragraph
    case heading(Int)
    case bullet
    case ordered
    case task(Bool)
    case quote
    /// With its language, if one is set.
    case code(String?)
    /// A block shown as it is.
    case opaque

    var isList: Bool { listType != nil }

    var listType: String? {
        switch self {
        case .bullet: "bulletList"
        case .ordered: "orderedList"
        case .task: "taskList"
        default: nil
        }
    }

    var isCode: Bool {
        if case .code = self { true } else { false }
    }

    var isTask: Bool {
        if case .task = self { true } else { false }
    }

    /// Whether `other` is the same kind of line, whatever its checkbox or
    /// language says.
    func matches(_ other: LineKind) -> Bool {
        switch (self, other) {
        case (.task, .task), (.code, .code): true
        default: self == other
        }
    }

    /// What Return continues with.
    var next: LineKind {
        switch self {
        case .heading: .paragraph
        case .task: .task(false)
        default: self
        }
    }
}

@Observable
final class EditorLine: Identifiable {
    let id = UUID()
    var kind: LineKind
    /// How deep a list item is nested.
    var indent: Int
    /// Bumped when the model replaces `text`: the line's text view then takes
    /// it over. Typing changes `text` without it.
    var revision = 0
    @ObservationIgnored var text: NSAttributedString
    /// The node of a block shown as it is.
    @ObservationIgnored let node: Doc.Node?

    init(kind: LineKind, indent: Int = 0, text: NSAttributedString = NSAttributedString(), node: Doc.Node? = nil) {
        self.kind = kind
        self.indent = indent
        self.text = text
        self.node = node
    }
}

enum Marks {
    static func decode(_ json: String?) -> [Doc.Node] {
        guard let data = json?.data(using: .utf8) else { return [] }
        return (try? JSONSerialization.jsonObject(with: data)) as? [Doc.Node] ?? []
    }

    /// nil for no marks. Sorted, so equal sets of marks read the same.
    static func encode(_ marks: [Doc.Node]) -> String? {
        if marks.isEmpty { return nil }
        let sorted = marks.sorted { Doc.type($0) < Doc.type($1) }
        guard let data = try? JSONSerialization.data(withJSONObject: sorted, options: [.sortedKeys, .withoutEscapingSlashes]) else { return nil }
        return String(decoding: data, as: UTF8.self)
    }

    static func names(_ json: String?) -> Set<String> { Set(decode(json).map(Doc.type)) }

    static func setting(_ name: String, _ on: Bool, in json: String?) -> String? {
        var marks = decode(json).filter { Doc.type($0) != name }
        if on { marks.append(["type": name]) }
        return encode(marks)
    }
}

enum Inline {
    /// A block's text with its marks; nil when it holds something other than
    /// text and line breaks.
    static func attributed(_ block: Doc.Node) -> NSAttributedString? {
        let out = NSMutableAttributedString()
        for child in Doc.children(block) {
            if let text = child["text"] as? String {
                let marks = Marks.encode(child["marks"] as? [Doc.Node] ?? [])
                out.append(NSAttributedString(string: text, attributes: marks.map { [.marks: $0] } ?? [:]))
            } else if Doc.type(child) == "hardBreak" {
                out.append(NSAttributedString(string: softBreak))
            } else {
                return nil
            }
        }
        return out
    }

    /// The text nodes of a line.
    static func nodes(_ text: NSAttributedString) -> [Doc.Node] {
        var out: [Doc.Node] = []
        text.enumerateAttribute(.marks, in: NSRange(location: 0, length: text.length)) { value, range, _ in
            let marks = Marks.decode(value as? String)
            let run = (text.string as NSString).substring(with: range).replacing("\n", with: softBreak)
            for (i, piece) in run.components(separatedBy: softBreak).enumerated() {
                if i > 0 { out.append(["type": "hardBreak"]) }
                if piece.isEmpty { continue }
                var node: Doc.Node = ["type": "text", "text": piece]
                if !marks.isEmpty { node["marks"] = marks }
                out.append(node)
            }
        }
        return out
    }

    static func block(_ type: String, _ text: NSAttributedString, attrs: Doc.Node? = nil) -> Doc.Node {
        var node: Doc.Node = ["type": type]
        if let attrs { node["attrs"] = attrs }
        let content = nodes(text)
        if !content.isEmpty { node["content"] = content }
        return node
    }
}

@Observable
final class EditorModel {
    private(set) var lines: [EditorLine]
    /// The line being typed in.
    var focused: EditorLine.ID?
    /// The marks typing would take on now, for the format bar.
    var activeMarks: Set<String> = []

    /// Whether the text changed since the last save.
    @ObservationIgnored var dirty = false
    /// Called a moment after the last change.
    @ObservationIgnored var onSave: () -> Void = {}
    @ObservationIgnored private var saving: Task<Void, Never>?
    /// The caret a line is to take: at once if its text view is there and up
    /// to date, else when it appears or catches up.
    @ObservationIgnored private var pendingFocus: (id: EditorLine.ID, offset: Int)?
    /// A line that a shortcut ("- ", "## "…) has just turned into something
    /// else, with the shortcut's characters still at its start.
    @ObservationIgnored private var pendingTrim: (line: EditorLine, typed: String)?
    /// A text view is in the middle of taking the caret.
    @ObservationIgnored private var handing = false
    @ObservationIgnored private var views: [EditorLine.ID: Weak] = [:]
    /// An empty paragraph added so there is somewhere to type after the last
    /// block; left out again on saving if nothing was written in it.
    @ObservationIgnored private var tail: EditorLine?

    private struct Weak {
        weak var view: LineUITextView?
    }

    init(content: String) {
        lines = Self.load(content)
        ensureTail()
    }

    var focusedLine: EditorLine? { focused.flatMap { id in lines.first { $0.id == id } } }

    private func index(of line: EditorLine) -> Int? { lines.firstIndex { $0 === line } }

    // MARK: Opening

    private static let listTypes: Set<String> = ["bulletList", "orderedList", "taskList"]

    private static func load(_ content: String) -> [EditorLine] {
        var out: [EditorLine] = []
        for block in Doc.blocks(content) {
            let asIs = EditorLine(kind: .opaque, node: block)
            switch Doc.type(block) {
            case "paragraph":
                out.append(Inline.attributed(block).map { EditorLine(kind: .paragraph, text: $0) } ?? asIs)
            case "heading":
                let level: Int = Doc.attr(block, "level") ?? 1
                out.append(Inline.attributed(block).map { EditorLine(kind: .heading(min(max(level, 1), 3)), text: $0) } ?? asIs)
            case "codeBlock":
                let kids = Doc.children(block)
                if kids.allSatisfy({ $0["text"] is String }) {
                    let text = kids.compactMap { $0["text"] as? String }.joined()
                    out.append(EditorLine(kind: .code(Doc.attr(block, "language")), text: NSAttributedString(string: text)))
                } else {
                    out.append(asIs)
                }
            case "blockquote":
                let kids = Doc.children(block)
                let texts = kids.compactMap { Doc.type($0) == "paragraph" ? Inline.attributed($0) : nil }
                if !kids.isEmpty, texts.count == kids.count {
                    out += texts.map { EditorLine(kind: .quote, text: $0) }
                } else {
                    out.append(asIs)
                }
            case let type where listTypes.contains(type):
                if let items = flatten(block, indent: 0) { out += items } else { out.append(asIs) }
            default:
                out.append(asIs)
            }
        }
        return out
    }

    /// A list as lines, nested items indented; nil if an item holds more than
    /// its text and the lists under it.
    private static func flatten(_ list: Doc.Node, indent: Int) -> [EditorLine]? {
        let type = Doc.type(list)
        // A list numbered from elsewhere than 1 would lose its start.
        if type == "orderedList", let start: Int = Doc.attr(list, "start"), start != 1 { return nil }
        var out: [EditorLine] = []
        for item in Doc.children(list) {
            let kids = Doc.children(item)
            guard let first = kids.first, Doc.type(first) == "paragraph", let text = Inline.attributed(first) else { return nil }
            let kind: LineKind = type == "bulletList" ? .bullet : type == "orderedList" ? .ordered : .task(Doc.attr(item, "checked") ?? false)
            out.append(EditorLine(kind: kind, indent: indent, text: text))
            for sub in kids.dropFirst() {
                guard listTypes.contains(Doc.type(sub)), let nested = flatten(sub, indent: indent + 1) else { return nil }
                out += nested
            }
        }
        return out.isEmpty ? nil : out
    }

    // MARK: Saving

    /// The document the lines stand for.
    func document() -> Doc.Node {
        trimShortcut()
        var kept = lines[...]
        if let tail, kept.last === tail, tail.kind == .paragraph, tail.text.length == 0 { kept.removeLast() }
        var blocks: [Doc.Node] = []
        var i = kept.startIndex
        while i < kept.endIndex {
            let line = kept[i]
            var j = i + 1
            switch line.kind {
            case .opaque:
                if let node = line.node { blocks.append(node) }
            case .paragraph:
                blocks.append(Inline.block("paragraph", line.text))
            case .heading(let level):
                blocks.append(Inline.block("heading", line.text, attrs: ["level": level]))
            case .code(let language):
                var node: Doc.Node = ["type": "codeBlock", "attrs": ["language": language.map { $0 as Any } ?? NSNull()]]
                if line.text.length > 0 { node["content"] = [["type": "text", "text": line.text.string] as Doc.Node] }
                blocks.append(node)
            case .quote:
                while j < kept.endIndex, kept[j].kind == .quote { j += 1 }
                blocks.append(["type": "blockquote", "content": kept[i..<j].map { Inline.block("paragraph", $0.text) }])
            case .bullet, .ordered, .task:
                while j < kept.endIndex, kept[j].kind.isList { j += 1 }
                blocks += Self.lists(kept[i..<j], level: 0)
            }
            i = j
        }
        return ["type": "doc", "content": blocks]
    }

    /// The lists a run of list lines makes at one level of nesting: a new one
    /// wherever the kind changes, deeper lines under the item before them.
    private static func lists(_ items: ArraySlice<EditorLine>, level: Int) -> [Doc.Node] {
        var out: [Doc.Node] = []
        var type: String?
        var content: [Doc.Node] = []
        func flush() {
            if let type, !content.isEmpty { out.append(["type": type, "content": content]) }
            content = []
        }
        var i = items.startIndex
        while i < items.endIndex {
            let line = items[i]
            var j = i + 1
            while j < items.endIndex, items[j].indent > level { j += 1 }
            var item: Doc.Node = [
                "type": line.kind.isTask ? "taskItem" : "listItem",
                "content": [Inline.block("paragraph", line.text)] + lists(items[(i + 1)..<j], level: level + 1),
            ]
            if case .task(let checked) = line.kind { item["attrs"] = ["checked": checked] }
            if line.kind.listType != type {
                flush()
                type = line.kind.listType
            }
            content.append(item)
            i = j
        }
        flush()
        return out
    }

    /// Whether the keyboard is in the middle of composing a word (pinyin not
    /// yet turned into characters): text the lines do not hold yet.
    var composing: Bool { focusedLine.flatMap { view(of: $0) }?.markedTextRange != nil }

    /// Whether the note holds nothing at all.
    var isEmpty: Bool { lines.allSatisfy { $0.kind != .opaque && $0.text.length == 0 } }

    // MARK: Changes

    /// The text changed: save in a moment.
    func changed() {
        dirty = true
        saveSoon()
    }

    /// Asks for a save once typing pauses.
    func saveSoon() {
        saving?.cancel()
        saving = Task { [weak self] in
            try? await Task.sleep(for: .seconds(1.5))
            if !Task.isCancelled { self?.onSave() }
        }
    }

    /// After the last block there is always a line to type in.
    private func ensureTail() {
        if let last = lines.last, last.kind != .opaque, !last.kind.isCode { return }
        let line = EditorLine(kind: .paragraph)
        tail = line
        lines.append(line)
    }

    /// The number each line of a numbered list shows.
    func numbers() -> [EditorLine.ID: Int] {
        var out: [EditorLine.ID: Int] = [:]
        var counters: [Int: Int] = [:]
        for line in lines {
            guard line.kind.isList else {
                counters = [:]
                continue
            }
            counters = counters.filter { $0.key <= line.indent }
            if line.kind == .ordered {
                counters[line.indent, default: 0] += 1
                out[line.id] = counters[line.indent]
            } else {
                counters[line.indent] = nil
            }
        }
        return out
    }

    // MARK: Focus

    func register(_ view: LineUITextView, for line: EditorLine) {
        views = views.filter { $0.value.view != nil }
        views[line.id] = Weak(view: view)
    }

    private func view(of line: EditorLine) -> LineUITextView? { views[line.id]?.view }

    /// Puts the caret in `line` at `offset`.
    func focus(_ line: EditorLine, at offset: Int) {
        pendingFocus = (line.id, offset)
        // A line whose view is not there yet takes the caret when it appears.
        guard let view = view(of: line) else { return }
        view.show(line)
        view.place(offset)
        takeFocus(view, line)
    }

    /// Replaces a line's text from here. Its text view takes it at once: left
    /// for the next update, a callback from the keyboard in between would
    /// write the old text back.
    private func setText(_ text: NSAttributedString, of line: EditorLine) {
        line.text = text
        line.revision += 1
        view(of: line)?.show(line)
    }

    /// Hands a waiting caret to a line's view once the view is on screen and
    /// shows the line's current text.
    func takeFocus(_ view: LineUITextView, _ line: EditorLine) {
        guard !handing, let pending = pendingFocus, pending.id == line.id, view.window != nil, view.appliedRevision == line.revision else { return }
        // The caret is put in place first. Keys still queued arrive inside
        // becomeFirstResponder: at the line being left, and are passed on
        // (see `forward`, which moves this caret along), or already here,
        // where they are typed at the caret and move it themselves.
        view.place(pending.offset)
        handing = true
        if !view.isFirstResponder { view.becomeFirstResponder() }
        handing = false
        guard let now = pendingFocus else { return }
        if now.id == line.id {
            pendingFocus = nil
        } else if let next = lines.first(where: { $0.id == now.id }), let nextView = self.view(of: next) {
            // One of those keys was Return.
            takeFocus(nextView, next)
        }
    }

    /// The first line, from the title. The caret moves once the title's key
    /// has been dealt with — moved from inside the keyboard's own callback,
    /// the keyboard carries its autocorrection of the title into the line.
    /// What is typed until then is passed on (`forwardIfLeaving`).
    func focusStart() {
        guard let first = lines.first(where: { $0.kind != .opaque }) else { return }
        pendingFocus = (first.id, 0)
        DispatchQueue.main.async { [weak self] in
            guard let self, let pending = pendingFocus, let line = lines.first(where: { $0.id == pending.id }) else { return }
            focus(line, at: pending.offset)
        }
    }

    /// The end of the note, from a tap below the text.
    func focusEnd() {
        if let last = lines.last, last.kind != .opaque { focus(last, at: last.text.length) }
    }

    func endEditing() {
        if let line = focusedLine { view(of: line)?.resignFirstResponder() }
    }

    // MARK: Typing

    /// Return, or pasted text with line breaks in it: the line is cut at the
    /// caret and what follows moves to new lines.
    func breakLine(_ line: EditorLine, at range: NSRange, inserting text: String, current: NSAttributedString) {
        guard let i = index(of: line) else { return }
        let parts = text.replacing("\r\n", with: "\n").components(separatedBy: "\n")
        let isReturn = parts.count == 2 && parts.allSatisfy(\.isEmpty)
        // Return on an empty list item or quote line leaves the list.
        if isReturn, current.length == 0, line.kind.isList || line.kind == .quote {
            lift(line)
            return
        }
        let head = current.attributedSubstring(from: NSRange(location: 0, length: range.location))
        let tail = current.attributedSubstring(from: NSRange(location: NSMaxRange(range), length: current.length - NSMaxRange(range)))
        // Return before a line's text pushes the line down.
        if isReturn, head.length == 0, tail.length > 0 {
            lines.insert(EditorLine(kind: line.kind.next, indent: line.indent), at: i)
            changed()
            return
        }
        let first = NSMutableAttributedString(attributedString: head)
        first.append(NSAttributedString(string: parts[0]))
        setText(first, of: line)
        var added: [EditorLine] = []
        for part in parts.dropFirst() {
            added.append(EditorLine(kind: line.kind.next, indent: line.indent, text: NSAttributedString(string: part)))
        }
        if let last = added.last {
            let joined = NSMutableAttributedString(attributedString: last.text)
            joined.append(tail)
            last.text = joined
            lines.insert(contentsOf: added, at: i + 1)
            focus(last, at: (parts[parts.count - 1] as NSString).length)
        }
        changed()
    }

    /// Whether the caret is on its way to a line whose text view is not there
    /// yet. What is typed meanwhile still arrives at the line it left.
    func caretIsLeaving(_ line: EditorLine) -> Bool {
        guard let pending = pendingFocus, pending.id != line.id else { return false }
        if lines.contains(where: { $0.id == pending.id }) { return true }
        pendingFocus = nil
        return false
    }

    /// Passes on text typed into the line the caret is leaving to the line it
    /// is going to, so nothing typed right after Return lands a line too high.
    func forward(_ text: String) {
        guard let pending = pendingFocus, let target = lines.first(where: { $0.id == pending.id }), !text.isEmpty else { return }
        let caret = min(pending.offset, target.text.length)
        if handle(text, in: target, range: NSRange(location: caret, length: 0), current: target.text) { return }
        let joined = NSMutableAttributedString(attributedString: target.text)
        joined.insert(NSAttributedString(string: text), at: caret)
        setText(joined, of: target)
        pendingFocus = (target.id, caret + (text as NSString).length)
        view(of: target)?.place(caret + (text as NSString).length)
        // No keyboard in this line yet to be careful with.
        if pendingTrim?.line === target { trimShortcut() }
        changed()
    }

    /// The same for a field outside the lines (the title): true if the caret
    /// was on its way into a line and the text went there.
    func forwardIfLeaving(_ text: String) -> Bool {
        guard pendingFocus != nil else { return false }
        forward(text)
        return true
    }

    /// Text about to go into a line at `range`. Returns whether it was dealt
    /// with here: Return and pasted line breaks split the line, "- " and the
    /// like at the start of a paragraph make it a list item, a heading…
    func handle(_ text: String, in line: EditorLine, range: NSRange, current: NSAttributedString) -> Bool {
        if line.kind.isCode { return false }
        if text.contains("\n") {
            // The characters of a shortcut go first (see below).
            let dropped = pendingTrim?.line === line ? trimShortcut() : 0
            let range = NSRange(location: max(range.location - dropped, 0), length: range.length)
            breakLine(line, at: range, inserting: text, current: dropped > 0 ? line.text : current)
            return true
        }
        if text == " ", line.kind == .paragraph, range.length == 0, range.location <= 3 {
            let typed = (current.string as NSString).substring(to: range.location)
            if let kind = Self.shortcut(typed) {
                // The line changes kind now; the space goes in like any other,
                // and "- " leaves the text once the keyboard is done with the
                // key (`typed`). Text replaced under the keyboard, in its own
                // callback, is not noticed by it: it goes on correcting what
                // it remembers.
                trimShortcut()
                line.kind = kind
                pendingTrim = (line, typed + " ")
                ensureTail()
            }
        }
        return false
    }

    /// A line's text view has taken what was typed. If that was the space
    /// ending a shortcut, its characters go as soon as the key is done with.
    func typed(in line: EditorLine) {
        if pendingTrim?.line === line {
            DispatchQueue.main.async { [weak self] in
                if self?.pendingTrim?.line === line { self?.trimShortcut() }
            }
        }
        changed()
    }

    /// Takes the characters of a shortcut out of the line they turned into a
    /// list item, a heading… Returns how many went.
    @discardableResult private func trimShortcut() -> Int {
        guard let (line, typed) = pendingTrim else { return 0 }
        pendingTrim = nil
        let view = view(of: line)
        let current = view.map { NSAttributedString(attributedString: $0.attributedText) } ?? line.text
        guard index(of: line) != nil, current.string.hasPrefix(typed) else { return 0 }
        let count = (typed as NSString).length
        let waiting = pendingFocus.flatMap { $0.id == line.id ? $0.offset : nil }
        let caret = waiting ?? view?.selectedRange.location ?? count
        let rest = current.attributedSubstring(from: NSRange(location: count, length: current.length - count))
        setText(line.kind.isCode ? NSAttributedString(string: rest.string) : rest, of: line)
        // Not if the caret has gone on to another line since.
        if waiting != nil || view?.isFirstResponder == true { focus(line, at: max(caret - count, 0)) }
        changed()
        return count
    }

    /// A list item moves out one level; at the top it, like a heading or a
    /// quote line, becomes a paragraph.
    private func lift(_ line: EditorLine) {
        if line.kind.isList, line.indent > 0 {
            line.indent -= 1
        } else {
            line.kind = .paragraph
            line.indent = 0
        }
        changed()
    }

    /// Backspace with the caret before a line's first character. Returns
    /// whether it was dealt with here.
    func deleteAtStart(_ line: EditorLine) -> Bool {
        trimShortcut()
        guard let i = index(of: line) else { return false }
        switch line.kind {
        case .paragraph: break
        case .code:
            if line.text.length > 0 { return false }
            line.kind = .paragraph
            changed()
            return true
        default:
            lift(line)
            return true
        }
        guard i > 0 else { return false }
        let before = lines[i - 1]
        if before.kind == .opaque || before.kind.isCode {
            // A block is not deleted from the keyboard; an empty line after it is.
            guard line.text.length == 0, i < lines.count - 1 else { return true }
            if before.kind.isCode {
                focus(before, at: before.text.length)
            } else {
                let after = lines[i + 1]
                if after.kind != .opaque { focus(after, at: 0) }
            }
            lines.remove(at: i)
        } else {
            let seam = before.text.length
            let joined = NSMutableAttributedString(attributedString: before.text)
            joined.append(line.text)
            setText(joined, of: before)
            focus(before, at: seam)
            lines.remove(at: i)
        }
        changed()
        return true
    }

    /// "- ", "1. ", "# "… typed at the start of a paragraph.
    static func shortcut(_ typed: String) -> LineKind? {
        switch typed {
        case "-", "*", "+": .bullet
        case "1.", "1、": .ordered
        case "[]", "[ ]", "【】": .task(false)
        case "#": .heading(1)
        case "##": .heading(2)
        case "###": .heading(3)
        case ">", "》": .quote
        case "```", "···": .code(nil)
        default: nil
        }
    }

    // MARK: Format bar

    /// Makes the focused line a `kind`; asking for what it already is makes
    /// it a paragraph again.
    func setKind(_ kind: LineKind) {
        guard let line = focusedLine, line.kind != .opaque else { return }
        let target: LineKind = line.kind.matches(kind) ? .paragraph : kind
        let caret = view(of: line)?.selectedRange.location ?? 0
        if target.isCode != line.kind.isCode {
            // Code is plain text with real line breaks; a paragraph keeps them as soft ones.
            let plain = line.text.string
            line.kind = target
            setText(NSAttributedString(string: target.isCode ? plain.replacing(softBreak, with: "\n") : plain.replacing("\n", with: softBreak)), of: line)
            focus(line, at: caret)
        }
        line.kind = target
        if !target.isList { line.indent = 0 }
        ensureTail()
        changed()
    }

    func toggleTask(_ line: EditorLine) {
        guard case .task(let checked) = line.kind else { return }
        line.kind = .task(!checked)
        changed()
    }

    /// Whether the focused list item can move in (it needs an item above to
    /// go under) or out.
    func canIndent(by step: Int) -> Bool {
        guard let line = focusedLine, line.kind.isList, let i = index(of: line) else { return false }
        if step < 0 { return line.indent > 0 }
        return i > 0 && lines[i - 1].kind.isList && line.indent <= lines[i - 1].indent
    }

    func indent(by step: Int) {
        guard canIndent(by: step), let line = focusedLine else { return }
        line.indent += step
        changed()
    }

    func toggleMark(_ name: String) {
        guard let line = focusedLine, !line.kind.isCode, let view = view(of: line) else { return }
        view.toggleMark(name)
    }

    // MARK: Blocks

    /// Removes a block shown as it is.
    func remove(_ line: EditorLine) {
        guard let i = index(of: line) else { return }
        lines.remove(at: i)
        ensureTail()
        changed()
    }

    /// An empty paragraph under a block, to write between two of them.
    func insertParagraph(after line: EditorLine) {
        guard let i = index(of: line) else { return }
        let added = EditorLine(kind: .paragraph)
        lines.insert(added, at: i + 1)
        focus(added, at: 0)
        changed()
    }
}
