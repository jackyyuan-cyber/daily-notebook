// 搜索: one field over notes, journal, todos and records. Results are grouped
// by module and wear that module's colour.
import SwiftUI

struct SearchHome: View {
    @Environment(Store.self) private var store
    @State private var query = ""
    @State private var sections: [SearchSection] = []
    @State private var todo: Todo?
    @State private var record: Tx?

    private struct Reload: Hashable {
        let revision: Int
        let query: String
    }

    private var trimmed: String { query.trimmingCharacters(in: .whitespacesAndNewlines) }

    var body: some View {
        NavigationStack {
            WarmScreen {
                if trimmed.isEmpty {
                    EmptyHint("搜笔记、日记、待办和账目")
                    SettingsEntryRow()
                } else if sections.isEmpty {
                    EmptyHint("没有找到「\(trimmed)」")
                }
                ForEach(sections) { section in
                    PanelLabel(section.title)
                    ForEach(section.hits) { hit in
                        switch hit.target {
                        case .note(let id): NavigationLink(value: NoteRoute(id: id)) { row(hit) }.buttonStyle(.plain)
                        case .day(let date): NavigationLink(value: DayRoute(date: date)) { row(hit) }.buttonStyle(.plain)
                        case .todo(let id): Button { todo = store.todo(id) } label: { row(hit) }.buttonStyle(.plain)
                        case .record(let id): Button { record = store.transaction(id) } label: { row(hit) }.buttonStyle(.plain)
                        case .none: row(hit)
                        }
                    }
                }
            }
            .warmTitle("搜索")
            .searchable(text: $query, prompt: "搜索")
            .notebookDestinations()
            .task(id: Reload(revision: store.revision, query: trimmed)) {
                // Typing on: search once the query holds still for a moment.
                if !trimmed.isEmpty { try? await Task.sleep(for: .milliseconds(120)) }
                guard !Task.isCancelled else { return }
                sections = store.search(trimmed)
            }
            .sheet(item: $todo) { TodoSheet(todo: $0).environment(\.hue, .todo) }
            .sheet(item: $record) { AddTransactionSheet(record: $0).environment(\.hue, .ledger) }
        }
        .environment(\.hue, .misc)
    }

    private func row(_ hit: SearchHit) -> some View {
        HStack(spacing: 12) {
            IconTile(symbol: hit.symbol)
            VStack(alignment: .leading, spacing: 1) {
                Text(marked(hit.title, hit.hue)).font(.ui(17)).foregroundStyle(Color.label1).lineLimit(1)
                if !hit.detail.isEmpty {
                    Text(marked(hit.detail, hit.hue)).font(.ui(13)).foregroundStyle(Color.label2).lineLimit(1)
                }
            }
            Spacer(minLength: 8)
            if let amount = hit.amount { Money(cents: amount, signed: true).foregroundStyle(Color.label1) }
        }
        .rowCard()
        .environment(\.hue, hit.hue)
    }

    /// The text with the first match of the query tinted.
    private func marked(_ text: String, _ hue: Hue) -> AttributedString {
        var out = AttributedString(text)
        if let range = out.range(of: trimmed, options: .caseInsensitive) { out[range].backgroundColor = hue.ink.opacity(0.2) }
        return out
    }
}
