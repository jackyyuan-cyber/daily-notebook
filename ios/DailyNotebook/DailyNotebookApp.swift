import SwiftUI

@main
struct DailyNotebookApp: App {
    @State private var store = Store.open()
    @State private var sync = SyncService()

    var body: some Scene {
        WindowGroup {
            RootView()
                .environment(store)
                .environment(sync)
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

    var body: some View {
        @Bindable var store = store
        TabView(selection: $tab) {
            Tab("日记", systemImage: "book", value: AppTab.journal) { JournalHome() }
            Tab("笔记", systemImage: "doc.text", value: AppTab.notes) { NotesHome() }
            Tab("待办", systemImage: "checkmark.circle", value: AppTab.todo) { TodoHome() }
            Tab("记账", systemImage: "yensign.circle", value: AppTab.ledger) { LedgerHome() }
            Tab(value: AppTab.search, role: .search) { SearchHome() }
        }
        .tint(tab.hue.ink)
        .onChange(of: scenePhase) { _, phase in
            if phase == .active { store.refreshDay() }
            sync.sceneChanged(phase)
        }
        .onChange(of: store.revision) { _, revision in sync.storeChanged(revision) }
        .task { sync.start(store) }
        .alert("出错了", isPresented: Binding(get: { store.problem != nil }, set: { if !$0 { store.problem = nil } })) {
            Button("好") {}
        } message: {
            Text(store.problem ?? "")
        }
    }
}
