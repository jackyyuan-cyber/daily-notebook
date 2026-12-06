import SwiftUI

@main
struct DailyNotebookApp: App {
    @State private var opened = Store.open()
    @State private var sync = SyncService()

    var body: some Scene {
        WindowGroup {
            Group {
                switch opened {
            case .success(let store):
                RootView()
                    .environment(store)
                    .environment(sync)
            case .failure(let failure):
                // Nothing runs on a notebook that is not there: no stand-in
                // to type into and lose, no sync to fill it from the cloud.
                DatabaseProblem(failure: failure) { opened = Store.open() }
                }
            }
            // Text follows the reader's size up to the largest of the
            // ordinary sizes; the accessibility sizes would need other layouts.
            .dynamicTypeSize(...DynamicTypeSize.xxxLarge)
        }
    }
}

enum AppTab: Hashable {
    case journal, notes, todo, ledger, search

    var hue: Hue {
        switch self {
        case .journal: .journal
        case .notes: .notes
        case .todo: .todo
        case .ledger: .ledger
        case .search: .misc
        }
    }
}

/// One tab per module, search on its own at the trailing edge.
struct RootView: View {
    @Environment(Store.self) private var store
    @Environment(SyncService.self) private var sync
    @Environment(\.scenePhase) private var scenePhase
    @State private var tab = AppTab.journal
    /// The count of vanished rows last asked about, so a paused sync that
    /// retries does not ask again.
    @State private var askedVanished: Int?

    var body: some View {
        @Bindable var store = store
        TabView(selection: $tab) {
            Tab("日记", systemImage: "book", value: AppTab.journal) { JournalHome() }
            Tab("笔记", systemImage: "doc.text", value: AppTab.notes) { NotesHome() }
            Tab("待办", systemImage: "checkmark.circle", value: AppTab.todo) { TodoHome() }
            Tab("记账", systemImage: "yensign.circle", value: AppTab.ledger) { LedgerHome() }
            // Sync that stopped until the key is given again is worth a mark;
            // a failure that the next run may clear is not.
            Tab(value: AppTab.search, role: .search) { SearchHome() }
                .badge(sync.settings != nil && !sync.connected ? Text("!") : nil)
        }
        .tint(tab.hue.ink)
        .overlay(alignment: .bottom) {
            if let offer = store.undoOffer {
                UndoBar(offer: offer).id(offer.id).padding(.bottom, 92)
            }
        }
        .animation(.snappy, value: store.undoOffer?.id)
        .onChange(of: scenePhase) { _, phase in
            if phase == .active { store.refreshDay() }
            sync.sceneChanged(phase)
        }
        .onChange(of: store.revision) { _, revision in sync.storeChanged(revision) }
        // Midnight, or a new time zone, while the app is open.
        .task {
            for await _ in NotificationCenter.default.notifications(named: .NSCalendarDayChanged) { store.refreshDay() }
        }
        .task {
            for await _ in NotificationCenter.default.notifications(named: .NSSystemTimeZoneDidChange) { store.refreshDay() }
        }
        .task { sync.start(store) }
        .alert("出错了", isPresented: Binding(get: { store.problem != nil }, set: { if !$0 { store.problem = nil } })) {
            Button("好") {}
        } message: {
            Text(store.problem ?? "")
        }
        .alert(
            "云端少了 \(sync.vanished ?? 0) 条内容",
            isPresented: Binding(get: { sync.vanished != nil && sync.vanished != askedVanished }, set: { if !$0 { askedVanished = sync.vanished } })
        ) {
            Button("保留，并重新上传") { Task { await sync.resolveVanished(deleteHere: false) } }
            Button("在这台设备上也删除", role: .destructive) { Task { await sync.resolveVanished(deleteHere: true) } }
            Button("以后再说", role: .cancel) {}
        } message: {
            Text("可能是在另一台设备上永久删除了，也可能是云端的文件被清掉了。这台设备上的这些内容还在，同步先暂停。")
        }
    }
}

/// "已删除记录  撤销", for a few seconds after a delete.
private struct UndoBar: View {
    @Environment(Store.self) private var store
    let offer: Store.UndoOffer

    var body: some View {
        HStack(spacing: 14) {
            Text(offer.title).font(.ui(15)).foregroundStyle(Color.label1)
            Button("撤销") { store.undo(offer) }
                .font(.ui(15, .semibold))
                .foregroundStyle(Color.label1)
        }
        .padding(.leading, 20)
        .padding(.trailing, 16)
        .frame(height: 46)
        .glassEffect(.regular, in: Capsule())
        .transition(.move(edge: .bottom).combined(with: .opacity))
        .task {
            try? await Task.sleep(for: .seconds(5))
            store.dismissUndo(offer)
        }
        .accessibilityElement(children: .contain)
        .accessibilityAction(named: "撤销") { store.undo(offer) }
    }
}

/// The notebook could not be opened. Nothing is written until it can be:
/// save a copy of the file, then try again.
private struct DatabaseProblem: View {
    let failure: Store.OpenFailure
    let retry: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Image(systemName: "exclamationmark.triangle").font(.ui(34, .medium)).foregroundStyle(.white)
            Text("打不开笔记本").font(.rounded(30)).foregroundStyle(.white)
            Text("这台设备上的内容还在文件里，先别删除这个 App。可以先存一份数据库文件，再重试；重试不行，把文件和下面的错误发给开发者。")
                .font(.ui(16)).foregroundStyle(.white.opacity(0.85))
            Text(failure.message)
                .font(.ui(13).monospaced()).foregroundStyle(.white.opacity(0.6))
                .textSelection(.enabled)
                .lineLimit(6)
            Spacer()
            if let file = failure.file {
                ShareLink(item: file) {
                    Text("存一份数据库文件").frame(maxWidth: .infinity, minHeight: 50)
                }
                .buttonStyle(.glass)
            }
            Button(action: retry) {
                Text("重试").frame(maxWidth: .infinity, minHeight: 50)
            }
            .buttonStyle(.glassProminent)
        }
        .font(.ui(17, .semibold))
        .padding(24)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .background { Hue.misc.gradient(compact: false).ignoresSafeArea() }
        .environment(\.colorScheme, .dark)
        .tint(Hue.misc.ink)
    }
}
