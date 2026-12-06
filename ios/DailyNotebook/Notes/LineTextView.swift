// One line of the note editor: a text view as tall as its text. It reports
// Return and a backspace at its start to the model, which splits and joins
// lines; how the text looks is worked out from the line's kind and the marks
// on each run.
import SwiftUI
import UIKit

enum LineStyle {
    /// Drawn at 17 points for the default text size, and scaled with the
    /// reader's setting as body text is.
    static func font(_ kind: LineKind) -> UIFont {
        let base: UIFont =
            switch kind {
            case .heading(let level): .systemFont(ofSize: [24, 20, 17][min(max(level, 1), 3) - 1], weight: .semibold)
            case .code: .monospacedSystemFont(ofSize: 14, weight: .regular)
            default: .systemFont(ofSize: 17)
            }
        return UIFontMetrics(forTextStyle: .body).scaledFont(for: base)
    }

    /// The note's title, scaled as titles are.
    static var title: UIFont { UIFontMetrics(forTextStyle: .title1).scaledFont(for: .systemFont(ofSize: 28, weight: .bold)) }

    static func color(_ kind: LineKind) -> UIColor {
        switch kind {
        case .quote: .label2
        case .task(true): .label3
        default: .label1
        }
    }

    private static func paragraph(_ kind: LineKind) -> NSParagraphStyle {
        let style = NSMutableParagraphStyle()
        style.lineSpacing = kind.isCode ? 4 : 5
        return style
    }

    /// What a run of text with these marks looks like in a line of this kind.
    static func attributes(_ kind: LineKind, marks: String?, ink: UIColor) -> [NSAttributedString.Key: Any] {
        var font = Self.font(kind)
        var out: [NSAttributedString.Key: Any] = [.paragraphStyle: paragraph(kind), .foregroundColor: color(kind)]
        let names = Marks.names(marks)
        if names.contains("bold"), let bold = font.fontDescriptor.withSymbolicTraits(font.fontDescriptor.symbolicTraits.union(.traitBold)) {
            font = UIFont(descriptor: bold, size: font.pointSize)
        }
        if names.contains("code") {
            font = .monospacedSystemFont(ofSize: font.pointSize - 2, weight: names.contains("bold") ? .semibold : .regular)
            out[.backgroundColor] = UIColor.quietFill
        }
        // The same face, slanted: the italic one has no Chinese glyphs.
        if names.contains("italic") {
            font = UIFont(descriptor: font.fontDescriptor.withMatrix(CGAffineTransform(a: 1, b: 0, c: 0.2, d: 1, tx: 0, ty: 0)), size: font.pointSize)
        }
        if names.contains("strike") || kind == .task(true) { out[.strikethroughStyle] = NSUnderlineStyle.single.rawValue }
        if names.contains("underline") || names.contains("link") { out[.underlineStyle] = NSUnderlineStyle.single.rawValue }
        if names.contains("link") { out[.foregroundColor] = ink }
        if names.contains("highlight") { out[.backgroundColor] = ink.withAlphaComponent(0.2) }
        out[.font] = font
        if let marks { out[.marks] = marks }
        return out
    }

    private static let tag = try? NSRegularExpression(pattern: #"(?:^|\s)(#[^\s#.,，。、;；:：!！?？()（）\[\]【】《》〈〉「」『』"'“”‘’]+)"#)

    /// Dresses the whole line again from its marks, and tints its #tags.
    static func restyle(_ storage: NSTextStorage, kind: LineKind, ink: UIColor) {
        let all = NSRange(location: 0, length: storage.length)
        guard all.length > 0 else { return }
        var runs: [(range: NSRange, marks: String?)] = []
        storage.enumerateAttribute(.marks, in: all) { value, range, _ in runs.append((range, value as? String)) }
        storage.beginEditing()
        for run in runs { storage.setAttributes(attributes(kind, marks: run.marks, ink: ink), range: run.range) }
        if !kind.isCode {
            for match in tag?.matches(in: storage.string, range: all) ?? [] {
                let range = match.range(at: 1)
                let name = (storage.string as NSString).substring(with: range).dropFirst()
                if !name.allSatisfy(\.isNumber) { storage.addAttribute(.foregroundColor, value: ink, range: range) }
            }
        }
        storage.endEditing()
    }
}

final class LineUITextView: UITextView {
    /// Backspace before the first character; true if it was dealt with.
    var onDeleteAtStart: () -> Bool = { false }
    var onAppear: () -> Void = {}
    /// The revision of its line that this view shows.
    var appliedRevision = -1
    var kind: LineKind = .paragraph
    var hue: Hue?
    var ink: UIColor = .label1
    var onMarksChanged: () -> Void = {}

    override func deleteBackward() {
        if selectedRange.location == 0, selectedRange.length == 0, markedTextRange == nil, onDeleteAtStart() { return }
        super.deleteBackward()
    }

    override func didMoveToWindow() {
        super.didMoveToWindow()
        if window != nil { onAppear() }
    }

    /// The marks of what is typed next. Kept here: the text view's own typing
    /// attributes forget them after the first character.
    var typingMarks: String?

    /// The marks at the caret, or on the first selected character.
    var currentMarks: Set<String> {
        if selectedRange.length > 0, selectedRange.location < textStorage.length {
            return Marks.names(marks(at: selectedRange.location))
        }
        return Marks.names(typingMarks)
    }

    private func marks(at index: Int) -> String? {
        index >= 0 && index < textStorage.length ? textStorage.attribute(.marks, at: index, effectiveRange: nil) as? String : nil
    }

    /// The caret moved: it types like the character before it. A link stops
    /// where it ends.
    func followCaret() {
        let caret = selectedRange.location
        var marks = caret > 0 ? marks(at: caret - 1) : marks(at: 0)
        if Marks.names(marks).contains("link"), !Marks.names(self.marks(at: caret)).contains("link") {
            marks = Marks.setting("link", false, in: marks)
        }
        typingMarks = marks
    }

    /// After an edit: what was typed takes the typing marks. `before` is the
    /// text as it was.
    func markTyped(since before: String) {
        let old = before as NSString
        let new = textStorage.string as NSString
        let caret = min(selectedRange.location, new.length)
        // The text after the caret is as it was; what differs ends there.
        let tail = new.length - caret
        guard selectedRange.length == 0, tail <= old.length, old.substring(from: old.length - tail) == new.substring(from: caret) else {
            followCaret()
            return
        }
        var head = 0
        let limit = min(old.length - tail, caret)
        while head < limit, old.character(at: head) == new.character(at: head) { head += 1 }
        guard caret > head else {
            // Only a deletion.
            followCaret()
            return
        }
        let typed = NSRange(location: head, length: caret - head)
        if let typingMarks {
            textStorage.addAttribute(.marks, value: typingMarks, range: typed)
        } else {
            textStorage.removeAttribute(.marks, range: typed)
        }
    }

    func restyle() {
        LineStyle.restyle(textStorage, kind: kind, ink: ink)
    }

    /// Takes over the line's text, if the model replaced it, and its kind.
    func show(_ line: EditorLine, force: Bool = false) {
        var changed = force || kind != line.kind
        kind = line.kind
        if appliedRevision != line.revision {
            attributedText = line.text
            appliedRevision = line.revision
            changed = true
        }
        guard changed else { return }
        if textStorage.length == 0 {
            // What an empty line is as tall as, and types in.
            font = LineStyle.font(kind)
            textColor = LineStyle.color(kind)
        }
        restyle()
        followCaret()
        typingAttributes = LineStyle.attributes(kind, marks: typingMarks, ink: ink)
        invalidateIntrinsicContentSize()
    }

    /// Puts the caret at `offset`.
    func place(_ offset: Int) {
        let range = NSRange(location: min(max(offset, 0), textStorage.length), length: 0)
        if selectedRange != range { selectedRange = range }
    }

    /// Bold, italic… on the selection, or on what is typed next.
    func toggleMark(_ name: String) {
        let range = selectedRange
        if range.length == 0 {
            typingMarks = Marks.setting(name, !Marks.names(typingMarks).contains(name), in: typingMarks)
            typingAttributes = LineStyle.attributes(kind, marks: typingMarks, ink: ink)
        } else {
            var runs: [(range: NSRange, marks: String?)] = []
            textStorage.enumerateAttribute(.marks, in: range) { value, range, _ in runs.append((range, value as? String)) }
            // On, unless all of the selection has it already.
            let on = !runs.allSatisfy { Marks.names($0.marks).contains(name) }
            textStorage.beginEditing()
            for run in runs {
                if let marks = Marks.setting(name, on, in: run.marks) {
                    textStorage.addAttribute(.marks, value: marks, range: run.range)
                } else {
                    textStorage.removeAttribute(.marks, range: run.range)
                }
            }
            textStorage.endEditing()
            restyle()
            delegate?.textViewDidChange?(self)
        }
        onMarksChanged()
    }
}

struct LineTextView: UIViewRepresentable {
    @Environment(\.hue) private var hue
    let line: EditorLine
    let model: EditorModel
    // Read in the row's body, so a change to either reaches updateUIView.
    let kind: LineKind
    let revision: Int

    func makeCoordinator() -> Coordinator { Coordinator(line: line, model: model) }

    func makeUIView(context: Context) -> LineUITextView {
        let view = LineUITextView()
        view.delegate = context.coordinator
        view.backgroundColor = .clear
        view.isScrollEnabled = false
        view.textContainerInset = .zero
        view.textContainer.lineFragmentPadding = 0
        view.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        view.onDeleteAtStart = { [model, line] in model.deleteAtStart(line) }
        view.onAppear = { [model, line, weak view] in
            if let view { model.takeFocus(view, line) }
        }
        // The model's observed state is set a turn later: these callbacks can
        // arrive in the middle of a SwiftUI update (a line taking the caret
        // as it appears).
        view.onMarksChanged = { [model, weak view] in
            DispatchQueue.main.async {
                if let view, view.isFirstResponder, model.activeMarks != view.currentMarks { model.activeMarks = view.currentMarks }
            }
        }
        model.register(view, for: line)
        return view
    }

    func updateUIView(_ view: LineUITextView, context: Context) {
        let recolour = view.hue != hue
        if recolour {
            view.hue = hue
            view.ink = hue.uiInk
            view.tintColor = view.ink
        }
        view.show(line, force: recolour)
        model.takeFocus(view, line)
    }

    func sizeThatFits(_ proposal: ProposedViewSize, uiView: LineUITextView, context: Context) -> CGSize? {
        guard let width = proposal.width, width.isFinite, width > 0 else { return nil }
        let fitted = uiView.sizeThatFits(CGSize(width: width, height: .greatestFiniteMagnitude))
        return CGSize(width: width, height: ceil(fitted.height))
    }

    final class Coordinator: NSObject, UITextViewDelegate {
        let line: EditorLine
        let model: EditorModel

        init(line: EditorLine, model: EditorModel) {
            self.line = line
            self.model = model
        }

        func textView(_ textView: UITextView, shouldChangeTextIn range: NSRange, replacementText text: String) -> Bool {
            if model.caretIsLeaving(line) {
                model.forward(text)
                return false
            }
            return !model.handle(text, in: line, range: range, current: textView.attributedText)
        }

        func textViewDidChange(_ textView: UITextView) {
            textView.invalidateIntrinsicContentSize()
            // While an input method is composing, the text is not final.
            guard textView.markedTextRange == nil, let view = textView as? LineUITextView else { return }
            view.markTyped(since: line.text.string)
            view.restyle()
            line.text = NSAttributedString(attributedString: view.attributedText)
            model.typed(in: line)
        }

        func textViewDidChangeSelection(_ textView: UITextView) {
            guard let view = textView as? LineUITextView else { return }
            // With an edit under way the caret is only keeping up with it.
            if view.markedTextRange == nil, view.textStorage.string == line.text.string { view.followCaret() }
            if view.isFirstResponder { view.onMarksChanged() }
        }

        func textViewDidBeginEditing(_ textView: UITextView) {
            DispatchQueue.main.async { [model, line] in model.focused = line.id }
            (textView as? LineUITextView)?.onMarksChanged()
        }

        func textViewDidEndEditing(_ textView: UITextView) {
            DispatchQueue.main.async { [model, line] in
                if model.focused == line.id { model.focused = nil }
            }
        }
    }
}

/// The note's title: it wraps like a paragraph, and Return goes on to the text.
struct TitleField: UIViewRepresentable {
    @Environment(\.hue) private var hue
    @Binding var text: String
    @Binding var editing: Bool
    /// A new note opens with the keyboard on its title.
    var focusOnAppear = false
    var onReturn: () -> Void
    /// Offered what is typed first; true if it went elsewhere (the caret is
    /// already on its way into the text).
    var redirect: (String) -> Bool = { _ in false }

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    func makeUIView(context: Context) -> TitleUITextView {
        let view = TitleUITextView()
        view.delegate = context.coordinator
        view.backgroundColor = .clear
        view.isScrollEnabled = false
        view.textContainerInset = .zero
        view.textContainer.lineFragmentPadding = 0
        view.font = LineStyle.title
        view.textColor = .label1
        view.returnKeyType = .next
        view.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        view.focusOnAppear = focusOnAppear
        return view
    }

    func updateUIView(_ view: TitleUITextView, context: Context) {
        context.coordinator.parent = self
        view.tintColor = hue.uiInk
        if view.text != text, view.markedTextRange == nil {
            view.text = text
            view.invalidateIntrinsicContentSize()
        }
        view.placeholder.isHidden = !view.text.isEmpty
    }

    func sizeThatFits(_ proposal: ProposedViewSize, uiView: TitleUITextView, context: Context) -> CGSize? {
        guard let width = proposal.width, width.isFinite, width > 0 else { return nil }
        let fitted = uiView.sizeThatFits(CGSize(width: width, height: .greatestFiniteMagnitude))
        return CGSize(width: width, height: ceil(fitted.height))
    }

    final class Coordinator: NSObject, UITextViewDelegate {
        var parent: TitleField

        init(_ parent: TitleField) { self.parent = parent }

        func textView(_ textView: UITextView, shouldChangeTextIn range: NSRange, replacementText text: String) -> Bool {
            if parent.redirect(text) { return false }
            guard text.contains("\n") else { return true }
            if text == "\n" {
                parent.onReturn()
            } else {
                // Pasted lines: a title is one line.
                textView.insertText(text.replacing("\r\n", with: " ").replacing("\n", with: " "))
            }
            return false
        }

        func textViewDidChange(_ textView: UITextView) {
            (textView as? TitleUITextView)?.placeholder.isHidden = !textView.text.isEmpty
            textView.invalidateIntrinsicContentSize()
            // While an input method is composing, the text is not final.
            if textView.markedTextRange == nil { parent.text = textView.text }
        }

        func textViewDidBeginEditing(_ textView: UITextView) {
            DispatchQueue.main.async { self.parent.editing = true }
        }

        func textViewDidEndEditing(_ textView: UITextView) {
            parent.text = textView.text
            DispatchQueue.main.async { self.parent.editing = false }
        }
    }
}

final class TitleUITextView: UITextView {
    let placeholder = UILabel()
    var focusOnAppear = false

    override init(frame: CGRect, textContainer: NSTextContainer?) {
        super.init(frame: frame, textContainer: textContainer)
        placeholder.text = "标题"
        placeholder.font = LineStyle.title
        placeholder.textColor = .label3
        addSubview(placeholder)
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) { fatalError("not used") }

    override func layoutSubviews() {
        super.layoutSubviews()
        placeholder.frame = CGRect(origin: .zero, size: placeholder.intrinsicContentSize)
    }

    override func didMoveToWindow() {
        super.didMoveToWindow()
        if window != nil, focusOnAppear {
            focusOnAppear = false
            becomeFirstResponder()
        }
    }
}
