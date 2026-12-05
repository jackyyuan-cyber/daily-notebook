// Draws a note's document: paragraphs, headings, lists, task lists, code,
// quotes, tables and images. Blocks only the Mac editor can show (PDFs,
// spreadsheets, videos, HTML) get a one-line stand-in.
import SwiftUI
import UIKit

struct DocBlocks: View {
    let nodes: [Doc.Node]

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            ForEach(Array(nodes.enumerated()), id: \.offset) { DocBlock(node: $0.element) }
        }
    }
}

struct DocBlock: View {
    @Environment(\.hue) private var hue
    @Environment(Store.self) private var store
    let node: Doc.Node

    var body: some View {
        let kids = Doc.children(node)
        switch Doc.type(node) {
        case "paragraph":
            if kids.isEmpty {
                Color.clear.frame(height: 6)
            } else {
                Text(inline(node)).font(.system(size: 17)).lineSpacing(5)
            }
        case "heading":
            let level: Int = Doc.attr(node, "level") ?? 1
            Text(inline(node))
                .font(.system(size: [24, 20, 17][min(max(level, 1), 3) - 1], weight: .semibold))
                .padding(.top, 8)
        case "bulletList", "orderedList":
            let first: Int = Doc.attr(node, "start") ?? 1
            VStack(alignment: .leading, spacing: 6) {
                ForEach(Array(kids.enumerated()), id: \.offset) { i, item in
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Text(Doc.type(node) == "orderedList" ? "\(first + i)." : "•")
                            .font(.system(size: 17))
                            .monospacedDigit()
                            .foregroundStyle(Color.label2)
                            .frame(minWidth: 18, alignment: .trailing)
                        DocBlocks(nodes: Doc.children(item))
                    }
                }
            }
        case "taskList":
            VStack(alignment: .leading, spacing: 8) {
                ForEach(Array(kids.enumerated()), id: \.offset) { _, item in
                    let checked: Bool = Doc.attr(item, "checked") ?? false
                    HStack(alignment: .firstTextBaseline, spacing: 10) {
                        CheckCircle(on: checked, size: 22).alignmentGuide(.firstTextBaseline) { $0[.bottom] - 5 }
                        DocBlocks(nodes: Doc.children(item))
                            .strikethrough(checked)
                            .foregroundStyle(checked ? Color.label3 : Color.label1)
                    }
                }
            }
        case "codeBlock":
            ScrollView(.horizontal) {
                Text(Doc.text(node)).font(.system(size: 13, design: .monospaced)).lineSpacing(4).padding(.horizontal, 14).padding(.vertical, 12)
            }
            .scrollIndicators(.hidden)
            .background(Color.quietFill, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
            .padding(.top, 4)
        case "blockquote":
            DocBlocks(nodes: kids)
                .foregroundStyle(Color.label2)
                .padding(.leading, 14)
                .overlay(alignment: .leading) { Capsule().fill(hue.ink.opacity(0.5)).frame(width: 3) }
        case "horizontalRule":
            Rectangle().fill(Color.hairline).frame(height: 1).padding(.vertical, 6)
        case "table":
            ScrollView(.horizontal) {
                Grid(alignment: .topLeading, horizontalSpacing: 16, verticalSpacing: 8) {
                    ForEach(Array(kids.enumerated()), id: \.offset) { _, row in
                        GridRow {
                            ForEach(Array(Doc.children(row).enumerated()), id: \.offset) { _, cell in
                                Text(Doc.text(cell))
                                    .font(.system(size: 15, weight: Doc.type(cell) == "tableHeader" ? .semibold : .regular))
                            }
                        }
                    }
                }
                .padding(14)
            }
            .scrollIndicators(.hidden)
            .background(Color.quietFill, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
        case "image":
            if let id: String = Doc.attr(node, "attachment"), let data = store.attachment(id), let image = UIImage(data: data) {
                Image(uiImage: image)
                    .resizable()
                    .scaledToFit()
                    .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
            } else {
                standIn("photo", "图片")
            }
        case "pdf": standIn("doc.richtext", "PDF")
        case "sheet": standIn("tablecells", "表格文件")
        case "video": standIn("play.rectangle", "视频")
        case "attachment": standIn("paperclip", "附件")
        case "htmlBlock": standIn("chevron.left.forwardslash.chevron.right", "HTML 块")
        case "linkCard":
            let href: String = Doc.attr(node, "href") ?? Doc.attr(node, "url") ?? ""
            standIn("link", href.isEmpty ? "链接" : href)
        default:
            if kids.isEmpty { EmptyView() } else { DocBlocks(nodes: kids) }
        }
    }

    /// A block this app cannot show yet, named so it is not silently missing.
    private func standIn(_ symbol: String, _ name: String) -> some View {
        HStack(spacing: 10) {
            Image(systemName: symbol).foregroundStyle(hue.ink)
            Text(name).lineLimit(1)
            Spacer()
            Text("在 Mac 上查看").foregroundStyle(Color.label3)
        }
        .font(.system(size: 15))
        .foregroundStyle(Color.label2)
        .padding(.horizontal, 14)
        .frame(height: 48)
        .background(Color.quietFill, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
    }

    /// The text of a block with its marks: bold, italic, code, links, #tags.
    private func inline(_ node: Doc.Node) -> AttributedString {
        var out = AttributedString()
        for child in Doc.children(node) {
            guard let text = child["text"] as? String else {
                out += AttributedString(Doc.text(child))
                continue
            }
            var piece = AttributedString(text)
            var intent = InlinePresentationIntent()
            for mark in child["marks"] as? [Doc.Node] ?? [] {
                switch Doc.type(mark) {
                case "bold": intent.insert(.stronglyEmphasized)
                case "italic": intent.insert(.emphasized)
                case "code": intent.insert(.code)
                case "strike": piece.strikethroughStyle = .single
                case "highlight": piece.backgroundColor = hue.ink.opacity(0.2)
                case "link":
                    if let href: String = Doc.attr(mark, "href"), let url = URL(string: href) { piece.link = url }
                default: break
                }
            }
            if !intent.isEmpty { piece.inlinePresentationIntent = intent }
            out += piece
        }
        for tag in Doc.tags(in: String(out.characters)) {
            if let range = out.range(of: "#" + tag) { out[range].foregroundColor = hue.ink }
        }
        return out
    }
}
