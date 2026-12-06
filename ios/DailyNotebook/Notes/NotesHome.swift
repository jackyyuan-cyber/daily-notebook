// 笔记: pinned notes on top, the latest ones, folders and tags below; a
// folder opens a list, a note opens as one sheet of paper to read and write
// on. Long-press a note to pin or delete it, a folder to rename or delete it.
import SwiftUI

struct NoteRoute: Hashable {
    let id: String
    /// Just created: the title takes the keyboard.
    var isNew = false
    /// A day's journal, opened to edit.
    var journal = false
}

struct DayRoute: Hashable {
    let date: String
}

extension View {
    /// A "＋" in the bar that starts a note in `folder` and opens it.
    func newNoteButton(in folder: String? = nil) -> some View { modifier(NewNote(folder: folder)) }

    /// Where notes, folders and journal days open, each in its module's colour.
    func notebookDestinations() -> some View {
        navigationDestination(for: NoteRoute.self) { NoteView(id: $0.id, isNew: $0.isNew).environment(\.hue, $0.journal ? .journal : .notes) }
            .navigationDestination(for: NoteScope.self) { NotesList(scope: $0).environment(\.hue, .notes) }
            .navigationDestination(for: DayRoute.self) { JournalDayView(date: $0.date).environment(\.hue, .journal) }
    }
}

private func shownTitle(_ title: String) -> String { title.isEmpty ? "无标题" : title }

private struct NewNote: ViewModifier {
    @Environment(Store.self) private var store
    let folder: String?
    @State private var created: NoteRoute?

    func body(content: Content) -> some View {
        content
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button("新建笔记", systemImage: "plus") {
                        created = store.createNote(folder: folder).map { NoteRoute(id: $0, isNew: true) }
                    }
                    .tint(.white)
                }
            }
            .navigationDestination(item: $created) { NoteView(id: $0.id, isNew: true).environment(\.hue, .notes) }
    }
}

struct NotesHome: View {
    @Environment(Store.self) private var store
    @State private var data = NotesHomeData()
    @ScaledMetric(relativeTo: .footnote) private var cardWidth: CGFloat = 164
    /// The folder being named: a new one (nil id) or one renamed.
    @State private var naming: FolderName?
    @State private var deleting: FolderCount?

    private struct FolderName: Identifiable {
        var id: String?
        var name: String
    }

    var body: some View {
        NavigationStack {
            WarmScreen {
                hero
            } content: {
                if !data.recent.isEmpty {
                    PanelLabel("最近")
                    ForEach(data.recent) { note in
                        NavigationLink(value: NoteRoute(id: note.id)) { NoteRow(note: note) }.buttonStyle(.plain).noteActions(note)
                    }
                }
                PanelLabel("文件夹", trailing: data.folders.isEmpty ? nil : "\(data.folders.count)")
                NavigationLink(value: NoteScope.all) { folderRow("tray.full", "全部笔记", data.total) }.buttonStyle(.plain)
                ForEach(data.folders) { folder in
                    NavigationLink(value: NoteScope.folder(folder)) { folderRow("folder", folder.name, folder.count) }
                        .buttonStyle(.plain)
                        .contextMenu {
                            Button("重命名", systemImage: "pencil") { naming = FolderName(id: folder.id, name: folder.name) }
                            Button("删除", systemImage: "trash", role: .destructive) { deleting = folder }
                        }
                }
                Button {
                    naming = FolderName(name: "")
                } label: {
                    HStack(spacing: 12) {
                        Image(systemName: "folder.badge.plus").font(.ui(17, .medium)).foregroundStyle(Color.label3).frame(width: 36)
                        Text("新建文件夹").font(.ui(17)).foregroundStyle(Color.label2)
                    }
                    .rowCard()
                }
                .buttonStyle(.plain)
                if !data.tags.isEmpty {
                    PanelLabel("标签")
                    FlowLayout(spacing: 8) {
                        ForEach(data.tags) { tag in
                            NavigationLink(value: NoteScope.tag(tag.tag)) {
                                Text("#\(tag.tag)")
                                    .font(.ui(15))
                                    .foregroundStyle(Color.label1)
                                    .padding(.horizontal, 12)
                                    .frame(height: 34)
                                    .background(Color.rowFill, in: Capsule())
                            }
                            .buttonStyle(.plain)
                        }
                    }
                    .padding(.top, 2)
                }
            }
            .warmTitle("笔记")
            .newNoteButton()
            .notebookDestinations()
            .task(id: store.revision) { data = store.notesHome() }
            .alert(naming?.id == nil ? "新建文件夹" : "重命名文件夹", isPresented: Binding(get: { naming != nil }, set: { if !$0 { naming = nil } })) {
                TextField("名称", text: Binding(get: { naming?.name ?? "" }, set: { naming?.name = $0 }))
                Button("取消", role: .cancel) {}
                Button(naming?.id == nil ? "新建" : "好") {
                    guard let naming else { return }
                    if let id = naming.id { store.renameFolder(id, naming.name) } else { store.createFolder(naming.name) }
                }
            }
            .confirmationDialog(
                "删除文件夹「\(deleting?.name ?? "")」？", isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }),
                titleVisibility: .visible
            ) {
                Button("删除", role: .destructive) {
                    if let deleting { store.deleteFolder(deleting) }
                }
            } message: {
                if let deleting, deleting.count > 0 { Text("里面的 \(deleting.count) 篇笔记会移到「最近删除」") }
            }
        }
        .environment(\.hue, .notes)
    }

    private var hero: some View {
        VStack(alignment: .leading, spacing: 16) {
            Text(data.total == 0 ? "还没有笔记" : data.pinned > 0 ? "\(data.total) 篇 · 置顶 \(data.pinned)" : "\(data.total) 篇")
                .font(.ui(15))
                .opacity(0.76)
                .padding(.horizontal, 24)
            if !data.featured.isEmpty {
                ScrollView(.horizontal) {
                    HStack(spacing: 10) {
                        ForEach(data.featured) { note in
                            NavigationLink(value: NoteRoute(id: note.id)) { card(note) }.buttonStyle(.plain).noteActions(note)
                        }
                    }
                    .padding(.horizontal, 16)
                }
                .scrollIndicators(.hidden)
            }
        }
        .padding(.top, 2)
        .padding(.bottom, 12)
    }

    private func card(_ note: NoteSummary) -> some View {
        GlassCard {
            VStack(alignment: .leading, spacing: 4) {
                Text(shownTitle(note.title)).font(.ui(15, .semibold)).lineLimit(1)
                Text(note.snippet)
                    .font(.ui(13))
                    .opacity(0.8)
                    .lineLimit(3, reservesSpace: true)
                    .multilineTextAlignment(.leading)
                Spacer(minLength: 6)
                HStack {
                    if let tag = note.tags.first { Text("#\(tag)") }
                    Spacer()
                    Text(Day.stamp(note.updated)).monospacedDigit()
                }
                .font(.ui(12))
                .opacity(0.7)
            }
            .frame(width: cardWidth, alignment: .topLeading)
        }
    }

    private func folderRow(_ symbol: String, _ name: String, _ count: Int) -> some View {
        HStack(spacing: 12) {
            IconTile(symbol: symbol)
            Text(name).font(.ui(17)).foregroundStyle(Color.label1)
            Spacer()
            Text("\(count)").font(.rounded(17, .bold)).foregroundStyle(Color.label2)
        }
        .rowCard()
    }
}

/// The notes of a folder (and the folders inside it), a tag, or all of them.
struct NotesList: View {
    @Environment(Store.self) private var store
    let scope: NoteScope
    @State private var notes: [NoteSummary] = []

    private var title: String {
        switch scope {
        case .all: "全部笔记"
        case .folder(let folder): folder.name
        case .tag(let tag): "#\(tag)"
        }
    }

    private var folderID: String? {
        if case .folder(let folder) = scope { folder.id } else { nil }
    }

    /// 置顶, then 本周, then one group per month.
    private var groups: [(title: String, notes: [NoteSummary])] {
        let monday = Day.add(store.today, days: -Day.weekdayIndex(store.today))
        var order: [String] = []
        var byTitle: [String: [NoteSummary]] = [:]
        for note in notes {
            let day = Day.iso(note.updated)
            let month = Day.monthDay(day).prefix { $0 != "月" } + "月"
            let key =
                note.pinned ? "置顶" : day >= monday ? "本周" : day.prefix(4) == store.today.prefix(4) ? String(month) : "\(day.prefix(4))年\(month)"
            if byTitle[key] == nil { order.append(key) }
            byTitle[key, default: []].append(note)
        }
        return order.map { ($0, byTitle[$0] ?? []) }
    }

    var body: some View {
        WarmScreen {
            if notes.isEmpty { EmptyHint("这里没有笔记") }
            ForEach(groups, id: \.title) { group in
                PanelLabel(group.title)
                ForEach(group.notes) { note in
                    NavigationLink(value: NoteRoute(id: note.id)) { NoteRow(note: note) }.buttonStyle(.plain).noteActions(note)
                }
            }
        }
        .navigationTitle(title)
        .newNoteButton(in: folderID)
        .task(id: store.revision) { notes = store.notes(in: scope) }
    }
}

/// A note in a list: its title, when it was written to, and how it begins.
struct NoteRow: View {
    let note: NoteSummary

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(shownTitle(note.title)).font(.ui(17, .semibold)).foregroundStyle(Color.label1).lineLimit(1)
            HStack(spacing: 6) {
                Text(Day.stamp(note.updated)).monospacedDigit()
                Text(note.snippet.replacing("\n", with: " ")).lineLimit(1)
            }
            .font(.ui(13))
            .foregroundStyle(Color.label2)
        }
        .rowCard()
    }
}

extension View {
    /// Long-press a note to pin it or move it to 最近删除.
    func noteActions(_ note: NoteSummary) -> some View { modifier(NoteActions(note: note)) }
}

private struct NoteActions: ViewModifier {
    @Environment(Store.self) private var store
    let note: NoteSummary

    func body(content: Content) -> some View {
        content.contextMenu {
            Button(note.pinned ? "取消置顶" : "置顶", systemImage: note.pinned ? "pin.slash" : "pin") { store.setNotePinned(note.id, !note.pinned) }
            Button("删除", systemImage: "trash", role: .destructive) { store.trashNote(note.id) }
        }
    }
}

/// A note, open: tap anywhere in it to write.
struct NoteView: View {
    @Environment(Store.self) private var store
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var scenePhase
    let id: String
    var isNew = false
    @State private var note: NoteDetail?
    @State private var model: EditorModel?
    @State private var title = ""
    /// What the database holds, to tell an edit made here from one made elsewhere.
    @State private var saved = (title: "", content: "")
    @State private var folders: [FolderChoice] = []
    @State private var confirmingDelete = false
    /// The note was deleted and the page is closing.
    @State private var gone = false
    /// Names this page to the store while it is open.
    @State private var token = UUID()
    @State private var titleEditing = false

    private var editing: Bool { titleEditing || model?.focused != nil }

    var body: some View {
        WarmScreen {
            if let note, let model {
                VStack(alignment: .leading, spacing: 0) {
                    if let day = note.journalDate {
                        // A day's journal has the day for a title.
                        Text("\(Day.friendly(day)) \(Day.weekday(day))").font(.ui(28, .bold))
                    } else {
                        TitleField(
                            text: $title, editing: $titleEditing, focusOnAppear: isNew && title.isEmpty && model.isEmpty,
                            onReturn: { model.focusStart() }, redirect: { model.forwardIfLeaving($0) })
                    }
                    Text(
                        [Day.monthDay(Day.iso(note.updated)) + " " + Day.clock(note.updated), note.journalDate == nil ? note.folder : "日记"].compactMap { $0 }
                            .joined(separator: " · ")
                    )
                        .font(.ui(13))
                        .foregroundStyle(Color.label2)
                        .monospacedDigit()
                        .padding(.top, 4)
                        .padding(.bottom, 14)
                    NoteEditor(model: model)
                    // The rest of the page: a tap there writes on at the end.
                    Color.clear.frame(height: 280).contentShape(Rectangle()).onTapGesture { model.focusEnd() }
                }
                .foregroundStyle(Color.label1)
                .padding(.horizontal, 10)
            }
        }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            if let model, model.focused != nil { FormatBar(model: model) }
        }
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                if editing {
                    Button("完成", systemImage: "checkmark") {
                        // Whichever field has the keyboard gives it up, which also settles text still being composed.
                        UIApplication.shared.sendAction(#selector(UIResponder.resignFirstResponder), to: nil, from: nil, for: nil)
                        save()
                    }
                    .tint(.white)
                } else if let note {
                    menu(note).tint(.white)
                }
            }
        }
        .confirmationDialog(note?.journalDate == nil ? "删除这篇笔记？" : "删除这一天的日记？", isPresented: $confirmingDelete, titleVisibility: .visible) {
            Button("删除", role: .destructive) {
                // What was just typed goes with it, so restoring brings it back whole.
                save()
                gone = true
                store.trashNote(id)
                dismiss()
            }
        } message: {
            Text("可以在「最近删除」里找回")
        }
        .task(id: store.revision) { load() }
        .onChange(of: title) { _, now in
            if now != saved.title { model?.saveSoon() }
        }
        .onChange(of: scenePhase) { _, phase in
            if phase != .active { save() }
        }
        .onAppear { store.setEditor(token) { save() } }
        .onDisappear {
            store.setEditor(token, save: nil)
            if gone { return }
            save()
            store.discardNoteIfEmpty(id)
        }
    }

    @ViewBuilder private func menu(_ note: NoteDetail) -> some View {
        if note.journalDate != nil {
            Menu("更多", systemImage: "ellipsis") {
                Button("删除这一天", systemImage: "trash", role: .destructive) { confirmingDelete = true }
            }
        } else {
            noteMenu(note)
        }
    }

    private func noteMenu(_ note: NoteDetail) -> some View {
        Menu("更多", systemImage: "ellipsis") {
            Button(note.pinned ? "取消置顶" : "置顶", systemImage: note.pinned ? "pin.slash" : "pin") { store.setNotePinned(id, !note.pinned) }
            Picker("移动到", systemImage: "folder", selection: Binding(get: { note.folderID ?? "" }, set: { store.moveNote(id, to: $0.isEmpty ? nil : $0) })) {
                Text("不放进文件夹").tag("")
                ForEach(folders) { Text($0.path).tag($0.id) }
            }
            .pickerStyle(.menu)
            ShareLink(item: shared(note), subject: Text(shownTitle(note.title)), preview: SharePreview(shownTitle(note.title))) {
                Label("分享", systemImage: "square.and.arrow.up")
            }
            Divider()
            Button("删除", systemImage: "trash", role: .destructive) { confirmingDelete = true }
        }
    }

    /// The note as Markdown, its title as the heading. Images go along only
    /// as links to where they are on the web.
    private func shared(_ note: NoteDetail) -> String {
        let body = Markdown.render(model?.document() ?? Doc.parse(note.content)) { node in
            let src: String = Doc.attr(node, "src") ?? ""
            return src.hasPrefix("http") ? src : nil
        }
        return title.isEmpty ? body : "# \(title)\n\n" + body
    }

    /// Reads the note. Once it is open, a change from elsewhere (a sync)
    /// replaces what is shown, keyboard up or not, unless something here is
    /// unsaved or being typed: that stays, and saving it keeps the version
    /// from elsewhere as a conflict copy (Store.saveNote).
    private func load() {
        guard let fresh = store.note(id) else {
            // Deleted, here or elsewhere: nothing left to show.
            if !gone { dismiss() }
            gone = true
            return
        }
        note = fresh
        folders = store.folderChoices()
        if let model {
            let writing = model.dirty || model.composing || titleEditing || title != saved.title
            guard !writing, fresh.title != saved.title || fresh.content != saved.content else { return }
        }
        title = fresh.title
        saved = (fresh.title, fresh.content)
        let opened = EditorModel(content: fresh.content)
        opened.onSave = { save() }
        model = opened
    }

    private func save() {
        guard let model, !gone else { return }
        if model.dirty {
            model.dirty = false
            saved = (title, store.saveNote(id, title: title, doc: model.document(), over: saved))
        } else if title != saved.title {
            // The title alone: the stored document stays as it is.
            store.setNoteTitle(id, title)
            saved.title = title
        }
    }
}
