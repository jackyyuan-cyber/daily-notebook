// The body of a note while it is open: its lines one under another, each with
// its bullet, number or checkbox, and the format bar that sits on the keyboard.
import SwiftUI

struct NoteEditor: View {
    let model: EditorModel

    var body: some View {
        let numbers = model.numbers()
        VStack(alignment: .leading, spacing: 0) {
            ForEach(model.lines) { line in
                LineRow(line: line, model: model, number: numbers[line.id])
            }
        }
    }
}

private struct LineRow: View {
    @Environment(\.hue) private var hue
    let line: EditorLine
    let model: EditorModel
    /// Its place in a numbered list.
    let number: Int?

    var body: some View {
        let kind = line.kind
        if kind == .opaque, let node = line.node {
            DocBlock(node: node)
                .contentShape(.contextMenuPreview, RoundedRectangle(cornerRadius: 14, style: .continuous))
                .contextMenu {
                    Button("在下方写", systemImage: "text.insert") { model.insertParagraph(after: line) }
                    Button("删除", systemImage: "trash", role: .destructive) { model.remove(line) }
                }
                .padding(.vertical, 5)
        } else {
            HStack(alignment: .top, spacing: 8) {
                marker(kind)
                LineTextView(line: line, model: model, kind: kind, revision: line.revision)
            }
            .padding(.leading, CGFloat(line.indent) * 26)
            .modifier(Dress(kind: kind))
        }
    }

    @ViewBuilder private func marker(_ kind: LineKind) -> some View {
        switch kind {
        case .bullet:
            Text("•").font(.system(size: 17)).foregroundStyle(Color.label2).frame(width: 18, alignment: .trailing)
        case .ordered:
            Text("\(number ?? 1).").font(.system(size: 17)).monospacedDigit().foregroundStyle(Color.label2).frame(minWidth: 18, alignment: .trailing)
        case .task(let checked):
            Button {
                model.toggleTask(line)
            } label: {
                CheckCircle(on: checked, size: 22).frame(width: 30, height: 30)
            }
            .buttonStyle(.plain)
            .padding(.vertical, -5)
            .padding(.horizontal, -4)
            .accessibilityLabel(checked ? "已完成" : "未完成")
        default:
            EmptyView()
        }
    }

    /// The space around a line, and the ground under code and quotes. One
    /// chain for every kind: a branch per kind would rebuild the text view,
    /// and drop the keyboard, whenever a line changed kind.
    private struct Dress: ViewModifier {
        @Environment(\.hue) private var hue
        let kind: LineKind

        private var space: (top: CGFloat, bottom: CGFloat) {
            switch kind {
            case .heading: (14, 4)
            case .bullet, .ordered, .task: (4, 4)
            case .quote: (3, 3)
            default: (5, 5)
            }
        }

        func body(content: Content) -> some View {
            let code = kind.isCode
            let quote = kind == .quote
            content
                .padding(.horizontal, code ? 14 : 0)
                .padding(.vertical, code ? 12 : 0)
                .background {
                    if code { RoundedRectangle(cornerRadius: 14, style: .continuous).fill(Color.quietFill) }
                }
                .padding(.top, space.top)
                .padding(.bottom, space.bottom)
                .padding(.leading, quote ? 14 : 0)
                .overlay(alignment: .leading) {
                    if quote { Rectangle().fill(hue.ink.opacity(0.5)).frame(width: 3) }
                }
        }
    }
}

/// Above the keyboard: the line's style, lists, emphasis, nesting.
struct FormatBar: View {
    @Environment(\.hue) private var hue
    let model: EditorModel

    var body: some View {
        let kind = model.focusedLine?.kind ?? .paragraph
        let marks = model.activeMarks
        HStack(spacing: 0) {
            Menu {
                style("正文", "text.alignleft", .paragraph, kind)
                style("大标题", "textformat.size.larger", .heading(1), kind)
                style("中标题", "textformat.size", .heading(2), kind)
                style("小标题", "textformat.size.smaller", .heading(3), kind)
                Divider()
                style("编号列表", "list.number", .ordered, kind)
                style("引用", "text.quote", .quote, kind)
                style("代码块", "chevron.left.forwardslash.chevron.right", .code(nil), kind)
                ControlGroup {
                    mark("删除线", "strikethrough", "strike", marks)
                    mark("行内代码", "curlybraces", "code", marks)
                    mark("高亮", "highlighter", "highlight", marks)
                }
            } label: {
                Text("Aa").font(.system(size: 17, weight: .semibold)).frame(maxWidth: .infinity, maxHeight: .infinity).contentShape(Rectangle())
            }
            .accessibilityLabel("样式")
            key("待办", "checklist", on: kind.isTask) { model.setKind(.task(false)) }
            key("列表", "list.bullet", on: kind == .bullet) { model.setKind(.bullet) }
            key("粗体", "bold", on: marks.contains("bold")) { model.toggleMark("bold") }.disabled(kind.isCode)
            key("斜体", "italic", on: marks.contains("italic")) { model.toggleMark("italic") }.disabled(kind.isCode)
            key("减少缩进", "decrease.indent", on: false) { model.indent(by: -1) }.disabled(!model.canIndent(by: -1))
            key("增加缩进", "increase.indent", on: false) { model.indent(by: 1) }.disabled(!model.canIndent(by: 1))
            Rectangle().fill(Color.hairline).frame(width: 1, height: 22).padding(.horizontal, 2)
            key("收起键盘", "keyboard.chevron.compact.down", on: false) { model.endEditing() }
        }
        .buttonStyle(.plain)
        .foregroundStyle(Color.label1)
        .padding(.horizontal, 8)
        .frame(height: 48)
        .glassEffect(.regular, in: .rect(cornerRadius: 24))
        .padding(.horizontal, 10)
        .padding(.bottom, 8)
    }

    private func key(_ name: String, _ symbol: String, on: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: symbol)
                .font(.system(size: 17, weight: on ? .semibold : .regular))
                .foregroundStyle(on ? hue.ink : Color.label1)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background {
                    if on { RoundedRectangle(cornerRadius: 10, style: .continuous).fill(hue.soft).padding(.vertical, 7).padding(.horizontal, 2) }
                }
                .contentShape(Rectangle())
        }
        .accessibilityLabel(name)
        .accessibilityAddTraits(on ? .isSelected : [])
    }

    private func style(_ name: String, _ symbol: String, _ target: LineKind, _ current: LineKind) -> some View {
        Toggle(name, systemImage: symbol, isOn: Binding(get: { current.matches(target) }, set: { _ in model.setKind(target) }))
    }

    private func mark(_ name: String, _ symbol: String, _ key: String, _ marks: Set<String>) -> some View {
        Toggle(name, systemImage: symbol, isOn: Binding(get: { marks.contains(key) }, set: { _ in model.toggleMark(key) }))
    }
}
