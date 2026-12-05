// 日记: how steadily you have been writing on top, today's thoughts below.
// "＋" raises an input bar on the keyboard; each line lands in today's entry
// led by the time.
import SwiftUI

struct JournalHome: View {
    @Environment(Store.self) private var store
    @State private var data = JournalHomeData()
    @State private var composing = false
    @State private var draft = ""
    @FocusState private var typing: Bool

    var body: some View {
        NavigationStack {
            WarmScreen(compact: composing) {
                // The keyboard takes the lower half; give the panel the rest.
                if !composing { hero }
            } summary: {
                if !composing { summary }
            } content: {
                PanelLabel("今天", trailing: data.entries.isEmpty ? nil : "\(data.entries.count) 条")
                if data.entries.isEmpty { EmptyHint("今天还没写") }
                ForEach(data.entries) { EntryRow(entry: $0) }
            }
            .safeAreaInset(edge: .bottom, spacing: 0) {
                if composing { composer }
            }
            .warmTitle("今天")
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button("写一句", systemImage: "plus") {
                        withAnimation(.snappy) { composing = true }
                    }
                    .tint(.white)
                }
            }
            .notebookDestinations()
            .task(id: store.revision) { data = store.journalHome() }
            .onChange(of: typing) { _, on in
                if !on { withAnimation(.snappy) { composing = false } }
            }
        }
        .environment(\.hue, .journal)
    }

    private var hero: some View {
        VStack(alignment: .leading, spacing: 18) {
            Text("\(Day.weekday(store.today)) · \(Day.monthDay(store.today))")
                .font(.system(size: 15))
                .opacity(0.76)
                .padding(.horizontal, 24)
            HStack(alignment: .center) {
                VStack(alignment: .leading, spacing: 2) {
                    Text("连续").font(.system(size: 13)).opacity(0.76)
                    Text("\(Text("\(data.streak)").font(.rounded(60)))\(Text(" 天").font(.system(size: 20, weight: .medium)))")
                        .monospacedDigit()
                    Text("近 5 周写了 \(data.daysWritten) 天").font(.system(size: 13)).opacity(0.76)
                }
                .accessibilityElement(children: .combine)
                Spacer(minLength: 12)
                HeatGrid(cells: data.heat)
            }
            .padding(.horizontal, 24)
            if !data.past.isEmpty {
                ScrollView(.horizontal) {
                    HStack(spacing: 10) {
                        ForEach(data.past) { day in
                            NavigationLink(value: DayRoute(date: day.date)) {
                                GlassCard {
                                    VStack(alignment: .leading, spacing: 4) {
                                        Text("\(Day.weekday(day.date)) · \(Day.dayNumber(day.date))日")
                                            .font(.system(size: 15, weight: .semibold))
                                        Text(day.snippet)
                                            .font(.system(size: 13))
                                            .opacity(0.8)
                                            .lineLimit(2, reservesSpace: true)
                                            .multilineTextAlignment(.leading)
                                    }
                                    .frame(width: 150, alignment: .leading)
                                }
                            }
                            .buttonStyle(.plain)
                        }
                    }
                    .padding(.horizontal, 16)
                }
                .scrollIndicators(.hidden)
            }
        }
        .padding(.top, 2)
        .padding(.bottom, 12)
        .transition(.opacity)
    }

    /// What is left of the hero once the panel is pulled over it.
    private var summary: some View {
        HStack(alignment: .firstTextBaseline) {
            Text("\(Day.weekday(store.today)) · \(Day.monthDay(store.today))").opacity(0.76)
            Spacer(minLength: 8)
            Text("连续 \(Text("\(data.streak)").font(.rounded(15))) 天").monospacedDigit()
        }
    }

    private var composer: some View {
        let empty = draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        return HStack(alignment: .bottom, spacing: 10) {
            TimelineView(.everyMinute) { context in
                Text(Day.clock(context.date))
                    .font(.rounded(14, .semibold))
                    .monospacedDigit()
                    .foregroundStyle(Hue.journal.ink)
            }
            .padding(.bottom, 9)
            TextField("写一句", text: $draft, axis: .vertical)
                .lineLimit(1...4)
                .focused($typing)
                .padding(.vertical, 7)
            Button {
                store.appendToJournal(draft)
                draft = ""
            } label: {
                Image(systemName: "arrow.up")
                    .font(.system(size: 15, weight: .bold))
                    .foregroundStyle(Color.onInk)
                    .frame(width: 36, height: 36)
                    .background(Hue.journal.ink, in: Circle())
            }
            .disabled(empty)
            .opacity(empty ? 0.4 : 1)
            .accessibilityLabel("记下")
        }
        .padding(.leading, 16)
        .padding(.trailing, 8)
        .padding(.vertical, 8)
        .glassEffect(.regular, in: .rect(cornerRadius: 26))
        .padding(.horizontal, 10)
        .padding(.bottom, 8)
        .onAppear { typing = true }
    }
}

/// Five weeks of writing, Monday first: the more written, the brighter.
struct HeatGrid: View {
    let cells: [HeatCell]

    var body: some View {
        Grid(horizontalSpacing: 7, verticalSpacing: 7) {
            GridRow {
                ForEach(Day.weekdayLetters, id: \.self) {
                    Text($0).font(.system(size: 11)).opacity(0.6)
                }
            }
            ForEach(0..<5, id: \.self) { week in
                GridRow {
                    ForEach(cells.dropFirst(week * 7).prefix(7)) { cell in
                        let shape = RoundedRectangle(cornerRadius: 8, style: .continuous)
                        Group {
                            if cell.isFuture {
                                shape.strokeBorder(.white.opacity(0.22), lineWidth: 1.5)
                            } else if cell.isToday {
                                shape.fill(.white.opacity(cell.level == 0 ? 0.3 : 1))
                                    .overlay { shape.inset(by: -3).stroke(.white.opacity(0.3), lineWidth: 3) }
                            } else {
                                shape.fill(.white.opacity([0.14, 0.55, 0.92][cell.level]))
                            }
                        }
                        .frame(width: 24, height: 24)
                    }
                }
            }
        }
        .accessibilityHidden(true)
    }
}

struct EntryRow: View {
    @Environment(\.hue) private var hue
    let entry: JournalEntry

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 0) {
            Text(entry.time ?? "")
                .font(.rounded(14, .semibold))
                .monospacedDigit()
                .foregroundStyle(hue.ink)
                .frame(width: 48, alignment: .leading)
            Text(entry.text)
                .font(.system(size: 16))
                .lineSpacing(3)
                .foregroundStyle(Color.label1)
        }
        .padding(.vertical, 6)
        .rowCard(minHeight: 0)
    }
}

/// One past day, read-only.
struct JournalDayView: View {
    @Environment(Store.self) private var store
    let date: String
    @State private var entries: [JournalEntry] = []

    var body: some View {
        WarmScreen {
            PanelLabel("\(Day.monthDay(date)) \(Day.weekday(date))", trailing: entries.isEmpty ? nil : "\(entries.count) 条")
            if entries.isEmpty { EmptyHint("这天没有写") }
            ForEach(entries) { EntryRow(entry: $0) }
        }
        .navigationTitle(Day.friendly(date))
        .task(id: store.revision) { entries = store.journalEntries(on: date) }
    }
}
