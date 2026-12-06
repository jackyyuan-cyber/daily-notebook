// 日记: how steadily you have been writing on top, a day's thoughts below.
// It opens on today; the title opens a month to pick another day from, and a
// square of the grid or a card of the last days goes straight to that day.
// "＋" raises an input bar on the keyboard; each line lands in today's entry
// led by the time.
import SwiftUI

struct JournalHome: View {
    @Environment(Store.self) private var store
    @State private var data = JournalHomeData()
    /// The day shown when it is not today.
    @State private var date: String?
    @State private var picking = false
    @State private var composing = false
    @State private var draft = ""
    @FocusState private var typing: Bool

    private var shown: String { date ?? store.today }

    private struct Reload: Hashable {
        let revision: Int
        let date: String
    }

    private func show(_ day: String) {
        date = day == store.today ? nil : day
    }

    var body: some View {
        NavigationStack {
            WarmScreen(compact: composing) {
                // The keyboard takes the lower half; give the panel the rest.
                if !composing { hero }
            } summary: {
                if !composing { summary }
            } content: {
                PanelLabel(Day.friendly(shown), trailing: data.entries.isEmpty ? nil : "\(data.entries.count) 条")
                if data.entries.isEmpty { EmptyHint(date == nil ? "今天还没写" : "这天没有写") }
                JournalEntryList(date: shown, entries: data.entries)
            }
            .safeAreaInset(edge: .bottom, spacing: 0) {
                if composing { composer }
            }
            .warmTitle {
                Button {
                    picking = true
                } label: {
                    HStack(spacing: 6) {
                        Text(Day.friendly(shown))
                        Image(systemName: "chevron.down").font(.ui(14, .bold)).opacity(0.6)
                    }
                }
                .buttonStyle(.plain)
                .accessibilityHint("选择日期")
            }
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    // Thoughts are written into today.
                    Button("写一句", systemImage: "plus") {
                        date = nil
                        withAnimation(.snappy) { composing = true }
                    }
                    .tint(.white)
                }
            }
            .notebookDestinations()
            .task(id: Reload(revision: store.revision, date: shown)) { data = store.journalHome(showing: shown) }
            .sheet(isPresented: $picking) {
                JournalCalendar(selected: shown, pick: show).environment(\.hue, .journal)
            }
            .onChange(of: typing) { _, on in
                if !on { withAnimation(.snappy) { composing = false } }
            }
        }
        .environment(\.hue, .journal)
    }

    private var hero: some View {
        VStack(alignment: .leading, spacing: 18) {
            Text(dayLine)
                .font(.ui(15))
                .opacity(0.76)
                .padding(.horizontal, 24)
            HStack(alignment: .center) {
                VStack(alignment: .leading, spacing: 2) {
                    Text("连续").font(.ui(13)).opacity(0.76)
                    Text("\(Text("\(data.streak)").font(.rounded(60)))\(Text(" 天").font(.ui(20, .medium)))")
                        .monospacedDigit()
                    Text("近 5 周写了 \(data.daysWritten) 天").font(.ui(13)).opacity(0.76)
                }
                .accessibilityElement(children: .combine)
                Spacer(minLength: 12)
                // Its squares reach a little past what is drawn, to be easy to hit.
                HeatGrid(cells: data.heat, selected: shown, pick: show).padding(.trailing, -3.5)
            }
            .padding(.horizontal, 24)
            if !data.past.isEmpty {
                ScrollView(.horizontal) {
                    HStack(spacing: 10) {
                        ForEach(data.past) { day in
                            Button {
                                show(day.date)
                            } label: {
                                GlassCard {
                                    VStack(alignment: .leading, spacing: 4) {
                                        Text("\(Day.weekday(day.date)) · \(Day.dayNumber(day.date))日")
                                            .font(.ui(15, .semibold))
                                        Text(day.snippet)
                                            .font(.ui(13))
                                            .opacity(0.8)
                                            .lineLimit(2, reservesSpace: true)
                                            .multilineTextAlignment(.leading)
                                    }
                                    .frame(width: 150, alignment: .leading)
                                }
                                .overlay {
                                    if day.date == shown {
                                        RoundedRectangle(cornerRadius: 22, style: .continuous).strokeBorder(.white.opacity(0.7), lineWidth: 1.5)
                                    }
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

    /// The weekday of the day shown, and its date where the title names the
    /// day another way (今天, 昨天).
    private var dayLine: String {
        shown < Day.add(store.today, days: -1) ? Day.weekday(shown) : "\(Day.weekday(shown)) · \(Day.monthDay(shown))"
    }

    /// What is left of the hero once the panel is pulled over it.
    private var summary: some View {
        HStack(alignment: .firstTextBaseline) {
            Text(dayLine).opacity(0.76)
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
                    .font(.ui(15, .bold))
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

/// Five weeks of writing, Monday first: the more written, the brighter. The
/// day shown wears the ring, and a square shows its day.
struct HeatGrid: View {
    let cells: [HeatCell]
    let selected: String
    let pick: (String) -> Void

    var body: some View {
        Grid(horizontalSpacing: 0, verticalSpacing: 0) {
            GridRow {
                ForEach(Day.weekdayLetters, id: \.self) {
                    Text($0).font(.ui(11)).opacity(0.6).padding(.bottom, 3)
                }
            }
            .accessibilityHidden(true)
            ForEach(0..<5, id: \.self) { week in
                GridRow {
                    ForEach(cells.dropFirst(week * 7).prefix(7)) { cell in
                        Button {
                            pick(cell.date)
                        } label: {
                            square(cell)
                                .frame(width: 24, height: 24)
                                .padding(3.5)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .disabled(cell.isFuture)
                        .accessibilityLabel(Day.friendly(cell.date))
                    }
                }
            }
        }
    }

    @ViewBuilder private func square(_ cell: HeatCell) -> some View {
        let shape = RoundedRectangle(cornerRadius: 8, style: .continuous)
        if cell.isFuture {
            shape.strokeBorder(.white.opacity(0.22), lineWidth: 1.5)
        } else {
            shape.fill(.white.opacity(cell.isToday ? (cell.level == 0 ? 0.3 : 1) : [0.14, 0.55, 0.92][cell.level]))
                .overlay {
                    if cell.date == selected { shape.inset(by: -3).stroke(.white.opacity(0.3), lineWidth: 3) }
                }
        }
    }
}

/// A month to pick a day from. The days written carry a dot.
struct JournalCalendar: View {
    @Environment(Store.self) private var store
    @Environment(\.hue) private var hue
    @Environment(\.dismiss) private var dismiss
    let selected: String
    let pick: (String) -> Void
    @State private var month: String
    @State private var written: Set<String> = []

    init(selected: String, pick: @escaping (String) -> Void) {
        self.selected = selected
        self.pick = pick
        _month = State(initialValue: Day.month(selected))
    }

    private struct Reload: Hashable {
        let revision: Int
        let month: String
    }

    /// Six weeks, Monday first; nil where the month has no day.
    private var days: [String?] {
        let lead = Day.weekdayIndex(month + "-01")
        return (0..<42).map { i in
            let n = i - lead + 1
            return n >= 1 && n <= Day.days(in: month) ? month + String(format: "-%02d", n) : nil
        }
    }

    private var title: String {
        let name = "\(Int(month.suffix(2)) ?? 1)月"
        return month.prefix(4) == store.today.prefix(4) ? name : "\(month.prefix(4))年\(name)"
    }

    var body: some View {
        let today = store.today
        let days = days
        VStack(spacing: 16) {
            HStack(spacing: 8) {
                Text(title).font(.rounded(24)).foregroundStyle(Color.label1)
                Spacer(minLength: 8)
                if selected != today || month != Day.month(today) {
                    Button("今天") { choose(today) }
                        .font(.ui(15, .medium))
                        .foregroundStyle(hue.ink)
                        .padding(.horizontal, 14)
                        .frame(height: 36)
                        .background(hue.soft, in: Capsule())
                }
                step("chevron.left", "上个月", -1)
                step("chevron.right", "下个月", 1).disabled(month >= Day.month(today))
            }
            .buttonStyle(.plain)
            Grid(horizontalSpacing: 0, verticalSpacing: 4) {
                GridRow {
                    ForEach(Day.weekdayLetters, id: \.self) {
                        Text($0).font(.ui(13)).foregroundStyle(Color.label3).frame(maxWidth: .infinity)
                    }
                }
                .accessibilityHidden(true)
                ForEach(0..<6, id: \.self) { week in
                    GridRow {
                        ForEach(0..<7, id: \.self) { column in
                            if let day = days[week * 7 + column] {
                                cell(day, today: today)
                            } else {
                                Color.clear.frame(height: 44)
                            }
                        }
                    }
                }
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 18)
        .padding(.top, 30)
        .presentationDetents([.height(410)])
        .presentationDragIndicator(.visible)
        .presentationBackground(Color.sheetFill)
        .task(id: Reload(revision: store.revision, month: month)) { written = store.journalDays(in: month) }
    }

    private func choose(_ day: String) {
        pick(day)
        dismiss()
    }

    private func step(_ symbol: String, _ label: String, _ delta: Int) -> some View {
        Button {
            month = Day.add(month: month, delta)
        } label: {
            Image(systemName: symbol)
                .font(.ui(14, .semibold))
                .foregroundStyle(Color.label1)
                .frame(width: 36, height: 36)
                .background(Color.quietFill, in: Circle())
        }
        .accessibilityLabel(label)
    }

    private func cell(_ day: String, today: String) -> some View {
        let on = day == selected
        return Button {
            choose(day)
        } label: {
            VStack(spacing: 3) {
                Text("\(Day.dayNumber(day))")
                    .font(.rounded(17, on || day == today ? .bold : .medium))
                    .monospacedDigit()
                    .foregroundStyle(on ? Color.onInk : day > today ? Color.label3 : day == today ? hue.ink : Color.label1)
                Circle().fill(on ? Color.onInk : hue.ink).frame(width: 4, height: 4).opacity(written.contains(day) ? 1 : 0)
            }
            .frame(width: 44, height: 44)
            .background { if on { Circle().fill(hue.ink) } }
            .frame(maxWidth: .infinity)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(day > today)
        .accessibilityLabel(Day.friendly(day) + (written.contains(day) ? "，写过" : ""))
    }
}

/// A day's thoughts. A tap opens the day to edit; a long press copies or
/// deletes one.
struct JournalEntryList: View {
    @Environment(Store.self) private var store
    let date: String
    let entries: [JournalEntry]

    var body: some View {
        let day = entries.isEmpty ? nil : store.journalID(on: date)
        ForEach(entries) { entry in
            Group {
                if let day {
                    NavigationLink(value: NoteRoute(id: day, journal: true)) { EntryRow(entry: entry) }.buttonStyle(.plain)
                } else {
                    EntryRow(entry: entry)
                }
            }
            .contextMenu {
                Button("拷贝", systemImage: "doc.on.doc") { UIPasteboard.general.string = entry.text }
                Button("删除这一条", systemImage: "trash", role: .destructive) { store.deleteJournalEntry(on: date, entry.id) }
            }
        }
    }
}

struct EntryRow: View {
    @Environment(\.hue) private var hue
    let entry: JournalEntry
    /// Room for "08:30", which grows with the text.
    @ScaledMetric(relativeTo: .footnote) private var timeWidth: CGFloat = 48

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 0) {
            Text(entry.time ?? "")
                .font(.rounded(14, .semibold))
                .monospacedDigit()
                .foregroundStyle(hue.ink)
                .frame(width: timeWidth, alignment: .leading)
            Text(entry.text)
                .font(.ui(16))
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
            JournalEntryList(date: date, entries: entries)
        }
        .navigationTitle(Day.friendly(date))
        .task(id: store.revision) { entries = store.journalEntries(on: date) }
    }
}
