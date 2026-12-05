// 笔记: pinned notes on top, folders and tags below; a folder opens a list,
// a note opens as one sheet of paper to read and write on.
import SwiftUI

struct NoteRoute: Hashable {
    let id: String
    /// Just created: the title takes the keyboard.
    var isNew = false
}

struct DayRoute: Hashable {
    let date: String
}

extension View {
    /// A "＋" in the bar that starts a note in `folder` and opens it.
    func newNoteButton(in folder: String? = nil) -> some View { modifier(NewNote(folder: folder)) }

    /// Where notes, folders and journal days open, each in its module's colour.
    func notebookDestinations() -> some View {
        navigationDestination(for: NoteRoute.self) { NoteView(id: $0.id, isNew: $0.isNew).environment(\.hue, .notes) }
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

    var body: some View {
        NavigationStack {
            WarmScreen {
                hero
            } content: {
                PanelLabel("文件夹", trailing: data.folders.isEmpty ? nil : "\(data.folders.count)")
                NavigationLink(value: NoteScope.all) { folderRow("tray.full", "全部笔记", data.total) }.buttonStyle(.plain)
                ForEach(data.folders) { folder in
                    NavigationLink(value: NoteScope.folder(folder)) { folderRow("folder", folder.name, folder.count) }.buttonStyle(.plain)
                }
                if !data.tags.isEmpty {
                    PanelLabel("标签")
                    FlowLayout(spacing: 8) {
                        ForEach(data.tags) { tag in
                            NavigationLink(value: NoteScope.tag(tag.tag)) {
                                Text("#\(tag.tag)")
                                    .font(.system(size: 15))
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
        }
        .environment(\.hue, .notes)
    }

    private var hero: some View {
        VStack(alignment: .leading, spacing: 16) {
            Text(data.total == 0 ? "还没有笔记" : data.pinned > 0 ? "\(data.total) 篇 · 置顶 \(data.pinned)" : "\(data.total) 篇")
                .font(.system(size: 15))
                .opacity(0.76)
                .padding(.horizontal, 24)
            if !data.featured.isEmpty {
                ScrollView(.horizontal) {
                    HStack(spacing: 10) {
                        ForEach(data.featured) { note in
                            NavigationLink(value: NoteRoute(id: note.id)) { card(note) }.buttonStyle(.plain)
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
                Text(shownTitle(note.title)).font(.system(size: 15, weight: .semibold)).lineLimit(1)
                Text(note.snippet)
                    .font(.system(size: 13))
                    .opacity(0.8)
                    .lineLimit(3, reservesSpace: true)
                    .multilineTextAlignment(.leading)
                Spacer(minLength: 6)
                HStack {
                    if let tag = note.tags.first { Text("#\(tag)") }
                    Spacer()
                    Text(Day.stamp(note.updated)).monospacedDigit()
                }
                .font(.system(size: 12))
                .opacity(0.7)
            }
            .frame(width: 164, height: 112, alignment: .topLeading)
        }
    }

    private func folderRow(_ symbol: String, _ name: String, _ count: Int) -> some View {
        HStack(spacing: 12) {
            IconTile(symbol: symbol)
            Text(name).font(.system(size: 17)).foregroundStyle(Color.label1)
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
                    NavigationLink(value: NoteRoute(id: note.id)) { row(note) }.buttonStyle(.plain)
                }
            }
        }
        .navigationTitle(title)
        .newNoteButton(in: folderID)
        .task(id: store.revision) { notes = store.notes(in: scope) }
    }

    private func row(_ note: NoteSummary) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(shownTitle(note.title)).font(.system(size: 17, weight: .semibold)).foregroundStyle(Color.label1).lineLimit(1)
            HStack(spacing: 6) {
                Text(Day.stamp(note.updated)).monospacedDigit()
                Text(note.snippet.replacing("\n", with: " ")).lineLimit(1)
            }
            .font(.system(size: 13))
            .foregroundStyle(Color.label2)
        }
        .rowCard()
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
                    TitleField(
                        text: $title, editing: $titleEditing, focusOnAppear: isNew && title.isEmpty && model.isEmpty,
                        onReturn: { model.focusStart() }, redirect: { model.forwardIfLeaving($0) })
                    Text([Day.monthDay(Day.iso(note.updated)) + " " + Day.clock(note.updated), note.folder].compactMap { $0 }.joined(separator: " · "))
                        .font(.system(size: 13))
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
        .confirmationDialog("删除这篇笔记？", isPresented: $confirmingDelete, titleVisibility: .visible) {
            Button("删除", role: .destructive) {
                model?.dirty = false
                gone = true
                store.trashNote(id)
                dismiss()
            }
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

    private func menu(_ note: NoteDetail) -> some View {
        Menu("更多", systemImage: "ellipsis") {
            Button(note.pinned ? "取消置顶" : "置顶", systemImage: note.pinned ? "pin.slash" : "pin") { store.setNotePinned(id, !note.pinned) }
            Picker("移动到", systemImage: "folder", selection: Binding(get: { note.folderID ?? "" }, set: { store.moveNote(id, to: $0.isEmpty ? nil : $0) })) {
                Text("不放进文件夹").tag("")
                ForEach(folders) { Text($0.path).tag($0.id) }
            }
            .pickerStyle(.menu)
            Divider()
            Button("删除", systemImage: "trash", role: .destructive) { confirmingDelete = true }
        }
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
