// 最近删除 and 导出, opened from the search page next to 同步: what was
// deleted and can still come back, and every note, day and record as files.
import SwiftUI
import UIKit

/// The row on the search page that opens 最近删除.
struct TrashEntryRow: View {
    var body: some View {
        NavigationLink {
            RecentlyDeleted()
        } label: {
            SettingsRow(symbol: "trash", title: "最近删除", value: nil)
        }
        .buttonStyle(.plain)
    }
}

/// The row that writes the export and hands it to the share sheet.
struct ExportRow: View {
    @Environment(Store.self) private var store
    @State private var busy = false
    @State private var file: ExportedFile?
    /// Where the export was written, to remove once it has been shared.
    @State private var folder: URL?
    @State private var failure: String?

    private struct ExportedFile: Identifiable {
        let id = UUID()
        let file: Store.ExportFile
    }

    var body: some View {
        Button {
            busy = true
            Task {
                do {
                    let exported = try await store.export()
                    folder = exported.folder
                    file = ExportedFile(file: exported)
                } catch {
                    failure = error.localizedDescription
                }
                busy = false
            }
        } label: {
            SettingsRow(symbol: "square.and.arrow.up", title: "导出全部数据", value: busy ? "正在整理…" : nil)
        }
        .buttonStyle(.plain)
        .disabled(busy)
        .sheet(item: $file, onDismiss: removeFiles) { exported in
            ShareSheet(items: [exported.file.zip]).ignoresSafeArea()
        }
        .alert("没能导出", isPresented: Binding(get: { failure != nil }, set: { if !$0 { failure = nil } })) {
            Button("好") {}
        } message: {
            Text(failure ?? "")
        }
    }

    private func removeFiles() {
        // The share sheet has copied or sent the zip by now.
        if let folder { try? FileManager.default.removeItem(at: folder) }
        folder = nil
    }
}

private struct ShareSheet: UIViewControllerRepresentable {
    let items: [Any]

    func makeUIViewController(context: Context) -> UIActivityViewController {
        UIActivityViewController(activityItems: items, applicationActivities: nil)
    }

    func updateUIViewController(_ controller: UIActivityViewController, context: Context) {}
}

/// What was deleted, newest first, each with a way back. Notes and days stay
/// until removed for good; todos and records are listed for 30 days.
struct RecentlyDeleted: View {
    @Environment(Store.self) private var store
    @State private var items: [DeletedItem] = []
    @State private var loaded = false
    @State private var purging: DeletedItem?

    private static let sections: [(DeletedItem.Kind, String, String)] = [
        (.note, "笔记", "doc.text"), (.journal, "日记", "book"), (.todo, "待办", "checkmark.circle"), (.record, "账目", "yensign.circle"),
    ]

    var body: some View {
        WarmScreen {
            if loaded, items.isEmpty { EmptyHint("没有删除的内容") }
            ForEach(Self.sections, id: \.1) { kind, title, symbol in
                let list = items.filter { $0.kind == kind }
                if !list.isEmpty {
                    PanelLabel(title, trailing: "\(list.count)")
                    ForEach(list) { row($0, symbol: symbol) }
                }
            }
            if !items.isEmpty {
                Text("笔记和日记会留在这里，直到永久删除；待办和账目列出最近 \(Store.trashDays) 天删除的。长按笔记可以永久删除。")
                    .font(.ui(13)).foregroundStyle(Color.label2).padding(.horizontal, 6).padding(.top, 8)
            }
        }
        .navigationTitle("最近删除")
        .task(id: store.revision) {
            items = store.recentlyDeleted()
            loaded = true
        }
        .confirmationDialog("永久删除「\(purging?.title ?? "")」？", isPresented: Binding(get: { purging != nil }, set: { if !$0 { purging = nil } }), titleVisibility: .visible) {
            Button("永久删除", role: .destructive) {
                if let purging { store.purgeNote(purging.rowID) }
            }
        } message: {
            Text("其他同步的设备上也会删掉，无法恢复")
        }
    }

    private func row(_ item: DeletedItem, symbol: String) -> some View {
        HStack(spacing: 12) {
            IconTile(symbol: item.symbol ?? symbol)
            VStack(alignment: .leading, spacing: 1) {
                Text(item.title).font(.ui(17)).foregroundStyle(Color.label1).lineLimit(1)
                Text(([deletedWhen(item.deleted)] + (item.detail.isEmpty ? [] : [item.detail])).joined(separator: " · "))
                    .font(.ui(13)).foregroundStyle(Color.label2).lineLimit(1)
            }
            Spacer(minLength: 8)
            if let amount = item.amount { Money(cents: amount, signed: true).foregroundStyle(Color.label1) }
            Button("恢复") { store.restore(item) }
                .font(.ui(15, .medium))
                .foregroundStyle(Color.label1)
                .padding(.horizontal, 14)
                .frame(height: 34)
                .background(Color.quietFill, in: Capsule())
                .buttonStyle(.plain)
        }
        .rowCard()
        .contextMenu {
            Button("恢复", systemImage: "arrow.uturn.backward") { store.restore(item) }
            if item.kind == .note || item.kind == .journal {
                Button("永久删除", systemImage: "trash", role: .destructive) { purging = item }
            }
        }
    }

    private func deletedWhen(_ date: Date) -> String {
        let days = Calendar.current.dateComponents([.day], from: Calendar.current.startOfDay(for: date), to: Calendar.current.startOfDay(for: .now)).day ?? 0
        return days <= 0 ? "今天删除" : days == 1 ? "昨天删除" : "\(days) 天前删除"
    }
}
