// 待办: the ring and the number answer "how much is left today"; the list
// below is filtered by 今天 / 计划 / 全部 / 已完成. New ones are written at
// the top of the list (or from ＋ in the bar); tap the circle to finish, the
// row to edit.
import SwiftUI

struct TodoHome: View {
    @Environment(Store.self) private var store
    @State private var filter = TodoFilter.today
    @State private var data = TodoHomeData()
    @State private var editing: Todo?
    @State private var newTitle = ""
    @FocusState private var adding: Bool

    private struct Reload: Hashable {
        let revision: Int
        let filter: TodoFilter
    }

    var body: some View {
        NavigationStack {
            WarmScreen {
                hero
            } summary: {
                HStack(alignment: .firstTextBaseline) {
                    Text("\(Day.weekday(store.today)) · \(Day.monthDay(store.today))").opacity(0.76)
                    Spacer(minLength: 8)
                    Text("还剩 \(Text("\(left)").font(.rounded(15))) 项").monospacedDigit()
                }
            } content: {
                WarmSegments(
                    selection: $filter,
                    items: [
                        (.today, "今天", nil), (.upcoming, "计划", nil), (.all, "全部", nil), (.done, "已完成", nil),
                    ]
                )
                .padding(.bottom, 4)
                if let due = newDue { newRow(due: due) }
                list
            }
            .warmTitle("待办")
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button("新建待办", systemImage: "plus") {
                        if filter == .done { filter = .today }
                        adding = true
                    }
                    .tint(.white)
                }
            }
            .task(id: Reload(revision: store.revision, filter: filter)) { data = store.todoHome(filter: filter) }
            .sheet(item: $editing) { TodoSheet(todo: $0).environment(\.hue, .todo) }
            .sensoryFeedback(.success, trigger: data.counts[.done])
        }
        .environment(\.hue, .todo)
    }

    private var left: Int { data.counts[.today] ?? 0 }

    /// The due date a todo written in this list gets; none in 已完成, where
    /// nothing is written.
    private var newDue: String?? {
        switch filter {
        case .today: .some(store.today)
        case .upcoming: .some(Day.add(store.today, days: 1))
        case .all: .some(nil)
        case .done: nil
        }
    }

    private var hero: some View {
        let total = left + data.doneToday.count
        return VStack(alignment: .leading, spacing: 16) {
            Text("\(Day.weekday(store.today)) · \(Day.monthDay(store.today))").font(.ui(15)).opacity(0.76)
            HStack(spacing: 20) {
                ZStack {
                    Circle().stroke(.white.opacity(0.22), lineWidth: 12)
                    Circle()
                        .trim(from: 0, to: total == 0 ? 0 : CGFloat(data.doneToday.count) / CGFloat(total))
                        .stroke(.white, style: StrokeStyle(lineWidth: 12, lineCap: .round))
                        .rotationEffect(.degrees(-90))
                        .animation(.snappy, value: data.doneToday.count)
                    Text("\(Text("\(data.doneToday.count)").font(.rounded(32)))\(Text("/ \(total)").font(.rounded(19, .semibold)).foregroundStyle(.white.opacity(0.75)))")
                        .monospacedDigit()
                }
                .frame(width: 112, height: 112)
                .padding(6)
                .accessibilityElement(children: .ignore)
                .accessibilityLabel("今天完成 \(data.doneToday.count) 项，共 \(total) 项")
                VStack(alignment: .leading, spacing: 2) {
                    Text("还剩").font(.ui(13)).opacity(0.76)
                    Text("\(Text("\(left)").font(.rounded(60)))\(Text(" 项").font(.ui(20, .medium)))").monospacedDigit()
                    HStack(spacing: 8) {
                        if data.overdue > 0 { pill("逾期", data.overdue) }
                        pill("计划", data.counts[.upcoming] ?? 0)
                    }
                    .padding(.top, 4)
                }
                Spacer(minLength: 0)
            }
        }
        .padding(.horizontal, 24)
        .padding(.top, 2)
        .padding(.bottom, 12)
    }

    private func pill(_ name: String, _ count: Int) -> some View {
        HStack(spacing: 4) {
            Text(name).font(.ui(13))
            Text("\(count)").font(.rounded(14, .bold))
        }
        .padding(.horizontal, 10)
        .frame(height: 28)
        .background(.white.opacity(0.16), in: Capsule())
    }

    @ViewBuilder private var list: some View {
        switch filter {
        case .today:
            let overdue = data.items.filter { ($0.due ?? "") < store.today }
            if !overdue.isEmpty {
                PanelLabel("逾期")
                ForEach(overdue) { row($0, showDue: true) }
            }
            PanelLabel("今天")
            ForEach(data.items.filter { $0.due == store.today }) { row($0, showDue: false) }
            ForEach(data.doneToday) { row($0, showDue: false) }
        case .upcoming:
            if data.items.isEmpty { EmptyHint("没有排到后面的待办") }
            ForEach(data.items) { row($0, showDue: true) }
        case .all:
            if data.items.isEmpty { EmptyHint("没有待办") }
            ForEach(data.items) { row($0, showDue: true) }
        case .done:
            if data.items.isEmpty { EmptyHint("还没有完成的待办") }
            ForEach(data.items) { row($0, showDue: false) }
        }
    }

    private func row(_ todo: Todo, showDue: Bool) -> some View {
        HStack(spacing: 12) {
            Button {
                withAnimation(.snappy) { store.setTodoDone(todo.id, !todo.done) }
            } label: {
                CheckCircle(on: todo.done).frame(width: 36, height: 40).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(todo.done ? "标为未完成" : "完成")
            Text("\(Text(todo.priority > 0 ? String(repeating: "!", count: todo.priority) + " " : "").font(.rounded(17, .bold)).foregroundStyle(Color.warmRed))\(Text(todo.title))")
                .font(.ui(17))
                .strikethrough(todo.done)
                .foregroundStyle(todo.done ? Color.label3 : Color.label1)
                .lineLimit(2)
            Spacer(minLength: 8)
            if showDue, let due = todo.due {
                Text(Day.friendly(due))
                    .font(.rounded(13, .semibold))
                    .monospacedDigit()
                    .foregroundStyle(due < store.today ? Color.warmRed : Color.label2)
            }
        }
        .padding(.leading, -6)
        .rowCard()
        .onTapGesture { editing = todo }
        .contextMenu {
            Button("删除", systemImage: "trash", role: .destructive) { store.deleteTodo(todo.id) }
        }
    }

    private func newRow(due: String?) -> some View {
        HStack(spacing: 12) {
            Image(systemName: "plus").font(.ui(17, .medium)).foregroundStyle(Color.label3).frame(width: 24)
            TextField("新建待办", text: $newTitle)
                .font(.ui(17))
                .focused($adding)
                .submitLabel(.return)
                .onSubmit {
                    // The keyboard stays for the next one; Return on an empty line puts it away.
                    guard !newTitle.trimmingCharacters(in: .whitespaces).isEmpty else { return }
                    store.createTodo(newTitle, due: due)
                    newTitle = ""
                    adding = true
                }
        }
        .rowCard()
    }
}

/// A todo's due date, priority and note.
struct TodoSheet: View {
    @Environment(Store.self) private var store
    @Environment(\.dismiss) private var dismiss
    @Environment(\.hue) private var hue
    @State private var todo: Todo
    @State private var confirmingDelete = false
    @State private var confirmingDiscard = false
    private let original: Todo

    init(todo: Todo) {
        _todo = State(initialValue: todo)
        original = todo
    }

    private var changed: Bool { todo != original }

    private var quickDays: [(String, String?)] {
        let today = store.today
        let nextMonday = Day.add(today, days: 7 - Day.weekdayIndex(today))
        return [("无", nil), ("今天", today), ("明天", Day.add(today, days: 1)), ("下周一", nextMonday)]
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 10) {
                    HStack(alignment: .firstTextBaseline, spacing: 12) {
                        Button {
                            todo.done.toggle()
                        } label: {
                            CheckCircle(on: todo.done)
                        }
                        .buttonStyle(.plain)
                        .alignmentGuide(.firstTextBaseline) { $0[.bottom] - 5 }
                        TextField("标题", text: $todo.title, axis: .vertical).font(.ui(20, .semibold))
                    }
                    .padding(.horizontal, 6)
                    .padding(.bottom, 8)

                    VStack(alignment: .leading, spacing: 4) {
                        HStack(spacing: 12) {
                            IconTile(symbol: "calendar")
                            Text("截止").font(.ui(17))
                            Spacer()
                            if let due = todo.due {
                                DatePicker("截止", selection: Binding(get: { Day.date(due) }, set: { todo.due = Day.iso($0) }), displayedComponents: .date)
                                    .labelsHidden()
                            }
                        }
                        .frame(minHeight: 44)
                        ScrollView(.horizontal) {
                            HStack(spacing: 8) {
                                ForEach(quickDays, id: \.0) { name, day in
                                    let on = todo.due == day
                                    Button(name) { todo.due = day }
                                        .font(.ui(15))
                                        .foregroundStyle(on ? Color.onInk : Color.label1)
                                        .padding(.horizontal, 12)
                                        .frame(height: 32)
                                        .background(on ? hue.ink : Color.quietFill, in: Capsule())
                                        .buttonStyle(.plain)
                                }
                            }
                        }
                        .scrollIndicators(.hidden)
                        .padding(.bottom, 6)
                    }
                    .rowCard()

                    HStack(spacing: 12) {
                        IconTile(symbol: "exclamationmark")
                        Text("优先级").font(.ui(17))
                        Spacer()
                        WarmSegments(selection: $todo.priority, items: [(0, "无", nil), (1, "!", nil), (2, "!!", nil), (3, "!!!", nil)])
                            .frame(width: 176)
                    }
                    .rowCard()

                    TextField("备注", text: $todo.note, axis: .vertical)
                        .font(.ui(17))
                        .lineLimit(3...8)
                        .padding(.vertical, 6)
                        .rowCard()

                    Button("删除", role: .destructive) { confirmingDelete = true }
                        .font(.ui(17))
                        .foregroundStyle(Color.warmRed)
                        .frame(maxWidth: .infinity)
                        .padding(.top, 10)
                        .confirmationDialog("删除这条待办？", isPresented: $confirmingDelete, titleVisibility: .visible) {
                            Button("删除", role: .destructive) {
                                store.deleteTodo(todo.id)
                                dismiss()
                            }
                        }
                }
                .foregroundStyle(Color.label1)
                .padding(.horizontal, 16)
                .padding(.top, 8)
            }
            .navigationTitle("待办")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消", systemImage: "xmark") {
                        if changed { confirmingDiscard = true } else { dismiss() }
                    }
                    .confirmationDialog("放弃更改？", isPresented: $confirmingDiscard) {
                        Button("放弃更改", role: .destructive) { dismiss() }
                        Button("继续编辑", role: .cancel) {}
                    }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("完成", systemImage: "checkmark") {
                        store.updateTodo(todo)
                        if todo.done != original.done { store.setTodoDone(todo.id, todo.done) }
                        dismiss()
                    }
                    .disabled(todo.title.trimmingCharacters(in: .whitespaces).isEmpty)
                }
            }
        }
        .tint(hue.ink)
        // A swipe down would lose what was changed: 取消 asks first.
        .interactiveDismissDisabled(changed)
        .presentationDetents([.medium, .large])
        .presentationBackground(Color.sheetFill)
    }
}
