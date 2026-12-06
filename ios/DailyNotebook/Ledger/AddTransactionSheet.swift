// 记一笔: amount on its own number pad (with + and − for adding up a
// receipt), a category, then 完成. Date and note are optional, and so is the
// trip it belongs to. A trip's bill is entered here too, new or old: the row
// above the pad then also says its currency, who paid and who shares it, and
// the plan line it is for.
import SwiftUI

/// Who paid a trip's bill and how it is shared, while that is being chosen.
struct Sharing {
    var payer = Member.me
    var byAmount = false
    /// An even split: who is in.
    var ids: [String]
    /// By amount: what was typed for each member.
    var custom: [String: String] = [:]
    /// The order custom shares were written in: it decides who gets an odd cent.
    private var order: [String] = []

    /// I paid, everyone shares.
    init(_ trip: Trip) { ids = trip.everyone.map(\.id) }

    init(_ expense: TripExpense, _ trip: Trip) {
        self.init(trip)
        payer = expense.payer
        switch expense.split {
        case .equal(let ids): self.ids = ids
        case .amounts(let list):
            byAmount = true
            order = list.map(\.id)
            for share in list { custom[share.id] = MoneyMath.text(share.amount) }
        }
    }

    func split(_ trip: Trip) -> Split {
        guard trip.shared else { return .equal([Member.me]) }
        let known = trip.everyone.map(\.id)
        if !byAmount { return .equal(known.filter(ids.contains)) }
        return .amounts(
            (order.filter(known.contains) + known.filter { !order.contains($0) }).compactMap { id in
                MoneyMath.parse(custom[id] ?? "").flatMap { $0 > 0 ? (id: id, amount: $0) : nil }
            })
    }

    /// Why a bill of `total` cannot be shared this way, if it cannot.
    func problem(_ total: Int, _ trip: Trip) -> String? {
        guard trip.shared else { return nil }
        if byAmount, custom.values.contains(where: { !$0.trimmingCharacters(in: .whitespaces).isEmpty && MoneyMath.parse($0) == nil }) {
            return "分摊金额格式不对"
        }
        return MoneyMath.splitError(total, split(trip))
    }

    /// "我付 · 均分", or "我付 · 2 人均分" when not everyone is in.
    func label(_ trip: Trip) -> String {
        let n = trip.everyone.count { ids.contains($0.id) }
        return "\(trip.name(of: payer))付 · " + (byAmount ? "按金额" : n == trip.everyone.count ? "均分" : "\(n) 人均分")
    }
}

struct AddTransactionSheet: View {
    @Environment(Store.self) private var store
    @Environment(\.dismiss) private var dismiss
    @Environment(\.hue) private var hue
    /// The trip the bill is for, when opened for one; nil lets a running trip be picked.
    private let fixed: Trip?
    /// The bill being changed; nil for a new record.
    private let expense: TripExpense?
    /// The ordinary record being changed.
    private var record: Tx?
    /// 记实际: the plan line a new bill starts from.
    private let line: TripPlan?
    /// Called with the record's date once it is saved.
    private let saved: (String) -> Void

    @State private var income = false
    /// What was typed: digits, one dot per number, "+" and "−" between numbers.
    @State private var entry: String
    @State private var group: String
    @State private var sub: String?
    @State private var note: String
    @State private var date: Date
    /// Trips under way, and the one this record goes to ("" for none).
    @State private var trips: [Trip] = []
    @State private var tripID = ""
    /// The currency the amount is in: "" for CNY, else the trip's.
    @State private var cur: String
    @State private var plans: [TripPlan]
    @State private var planID: String
    @State private var sharing: Sharing?
    @State private var splitting = false
    @State private var confirmingDelete = false
    /// The usual category was put in once, as the sheet opened.
    @State private var startedUsual = false

    /// An ordinary record, or a bill of a trip picked on the way.
    init(saved: @escaping (String) -> Void = { _ in }) {
        fixed = nil
        expense = nil
        line = nil
        self.saved = saved
        _entry = State(initialValue: "")
        _group = State(initialValue: "food")
        _note = State(initialValue: "")
        _date = State(initialValue: .now)
        _cur = State(initialValue: "")
        _plans = State(initialValue: [])
        _planID = State(initialValue: "")
    }

    /// An ordinary record to change: its amount, kind, category, note, day.
    init(record: Tx, saved: @escaping (String) -> Void = { _ in }) {
        self.init(saved: saved)
        self.record = record
        let group = Categories.group(of: record.category).key
        _income = State(initialValue: record.income)
        _entry = State(initialValue: MoneyMath.text(record.amount))
        _group = State(initialValue: group)
        _sub = State(initialValue: record.category == group ? nil : record.category)
        _note = State(initialValue: record.note)
        _date = State(initialValue: Day.date(record.date))
    }

    /// A bill of `trip`: `expense` to change one, `plan` to start from a plan line.
    init(trip: Trip, plans: [TripPlan], expense: TripExpense? = nil, plan: TripPlan? = nil, saved: @escaping (String) -> Void = { _ in }) {
        fixed = trip
        self.expense = expense
        line = plan
        self.saved = saved
        let key = expense?.category ?? plan?.category ?? "food"
        let group = Categories.group(of: key).key
        _entry = State(initialValue: (expense?.total ?? plan?.amount).map(MoneyMath.text) ?? "")
        _group = State(initialValue: group)
        _sub = State(initialValue: key == group ? nil : key)
        _note = State(initialValue: expense?.note ?? plan?.title ?? "")
        _date = State(initialValue: expense.map { Day.date($0.date) } ?? .now)
        _cur = State(initialValue: expense?.cur ?? plan?.cur ?? trip.cur)
        _plans = State(initialValue: plans)
        _planID = State(initialValue: expense?.planID ?? plan?.id ?? "")
        _sharing = State(initialValue: expense.map { Sharing($0, trip) } ?? Sharing(trip))
    }

    private var total: Int { Self.evaluate(entry) ?? 0 }
    private var isSum: Bool { entry.dropFirst().contains { $0 == "+" || $0 == "−" } }
    private var trip: Trip? { fixed ?? (income ? nil : trips.first { $0.id == tripID }) }
    private var split: Split { trip.flatMap { t in sharing?.split(t) } ?? .equal([Member.me]) }
    /// Why the bill cannot be saved as it stands.
    private var problem: String? { total > 0 ? trip.flatMap { t in sharing?.problem(total, t) } : nil }
    private var canSave: Bool { total > 0 && problem == nil }

    private var title: String {
        if expense != nil { return "编辑支出" }
        if line != nil { return "记实际" }
        return fixed.map { $0.name.isEmpty ? "未命名事项" : $0.name } ?? ""
    }

    /// The line under the amount: the sum as typed, what a foreign amount
    /// comes to, and my share of a bill that is split.
    private var caption: String {
        var parts: [String] = []
        if isSum { parts.append(entry) }
        if let trip, total > 0 {
            if !cur.isEmpty { parts.append("≈ " + MoneyMath.yuan(MoneyMath.toCny(total, cur, trip.rate))) }
            if trip.shared {
                let mine = MoneyMath.mine(total, cur, trip.rate, split)
                parts.append(mine > 0 ? "我 " + MoneyMath.yuan(mine) : "我不参与")
            }
        }
        return parts.isEmpty ? " " : parts.joined(separator: "   ")
    }

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Button {
                    dismiss()
                } label: {
                    Image(systemName: "xmark").font(.ui(16, .semibold)).frame(width: 44, height: 44).background(Color.quietFill, in: Circle())
                }
                .accessibilityLabel("取消")
                Spacer()
                if fixed == nil {
                    WarmSegments(selection: $income, items: [(false, "支出", nil), (true, "收入", nil)]).frame(width: 168)
                } else {
                    Text(title).font(.ui(17, .semibold)).lineLimit(1)
                }
                Spacer()
                if expense != nil || record != nil {
                    Button {
                        confirmingDelete = true
                    } label: {
                        Image(systemName: "trash").font(.ui(16, .semibold)).foregroundStyle(Color.warmRed)
                            .frame(width: 44, height: 44).background(Color.quietFill, in: Circle())
                    }
                    .accessibilityLabel("删除")
                    .confirmationDialog(record?.income == true ? "删除这笔收入？" : "删除这笔支出？", isPresented: $confirmingDelete, titleVisibility: .visible) {
                        Button("删除", role: .destructive) {
                            if let id = expense?.id ?? record?.id { store.deleteTransaction(id) }
                            dismiss()
                        }
                    }
                } else {
                    Color.clear.frame(width: 44, height: 44)
                }
            }
            .buttonStyle(.plain)
            .padding(.top, 18)

            Group {
                if cur.isEmpty {
                    Money(cents: total, size: 56, symbol: true, small: 0.52)
                } else {
                    Text(MoneyMath.format(total, cur)).font(.rounded(48, .heavy)).monospacedDigit().lineLimit(1)
                }
            }
            .foregroundStyle(total == 0 ? Color.label3 : Color.label1)
            .minimumScaleFactor(0.6)
            .frame(height: 68)
            .padding(.top, 6)
            Text(problem ?? caption)
                .font(.rounded(15, .medium)).foregroundStyle(problem == nil ? Color.label2 : Color.warmRed).monospacedDigit().lineLimit(1).minimumScaleFactor(0.7)
            TextField("备注", text: $note)
                .font(.ui(15))
                .multilineTextAlignment(.center)
                .submitLabel(.done)
                .padding(.bottom, 8)

            ScrollView {
                    LazyVGrid(columns: Array(repeating: GridItem(.flexible(), spacing: 4), count: 4), spacing: 4) {
                        ForEach(Categories.groups(income: income)) { g in
                            let on = g.category.key == group
                            Button {
                                group = g.category.key
                                sub = nil
                            } label: {
                                VStack(spacing: 5) {
                                    Image(systemName: g.category.symbol).font(.ui(20)).frame(height: 24)
                                    Text(g.category.label).font(.ui(12))
                                }
                                .foregroundStyle(on ? hue.ink : Color.label2)
                                .frame(maxWidth: .infinity)
                                .frame(height: 58)
                                .background(on ? hue.soft : .clear, in: RoundedRectangle(cornerRadius: 18, style: .continuous))
                                .contentShape(Rectangle())
                            }
                            .accessibilityAddTraits(on ? .isSelected : [])
                        }
                    }
            }
            .scrollIndicators(.hidden)
            .buttonStyle(.plain)

            let subs = Categories.groups(income: income).first { $0.category.key == group }?.subs ?? []
            ScrollView(.horizontal) {
                HStack(spacing: 8) {
                    ForEach(subs) { s in
                        let on = sub == s.key
                        Button(s.label) { sub = on ? nil : s.key }
                            .font(.ui(15))
                            .foregroundStyle(on ? Color.onInk : Color.label1)
                            .padding(.horizontal, 12)
                            .frame(height: 32)
                            .background(on ? hue.ink : Color.rowFill, in: Capsule())
                    }
                }
                .padding(.horizontal, 16)
            }
            .scrollIndicators(.hidden)
            .buttonStyle(.plain)
            .frame(height: 32)
            .padding(.horizontal, -16)
            .padding(.top, 8)

            options

            pad
        }
        .padding(.horizontal, 16)
        .padding(.bottom, 8)
        .foregroundStyle(Color.label1)
        .tint(hue.ink)
        .presentationDetents([.large])
        .presentationDragIndicator(.visible)
        .presentationBackground(Color.sheetFill)
        .onChange(of: income) { _, now in
            // Switched by hand; a record opened as income starts there.
            guard record?.income != now else { return }
            group = store.usualGroup(income: now)
            sub = nil
        }
        .onChange(of: tripID) {
            // Another trip: its currency, its people, its plan.
            let picked = trips.first { $0.id == tripID }
            cur = picked?.cur ?? ""
            sharing = picked.map { Sharing($0) }
            plans = picked.map { store.plans($0.id) } ?? []
            planID = ""
        }
        .onChange(of: planID) { _, now in
            // Picking a plan line for a new bill fills in what it says.
            guard expense == nil, let p = plans.first(where: { $0.id == now }) else { return }
            group = Categories.group(of: p.category).key
            sub = p.category == group ? nil : p.category
            if note.trimmingCharacters(in: .whitespaces).isEmpty { note = p.title }
        }
        .onAppear {
            guard fixed == nil else { return }
            trips = store.trips().filter { !$0.archived }
            // A new record starts where most recent ones went.
            if record == nil, !startedUsual {
                startedUsual = true
                group = store.usualGroup(income: income)
            }
        }
        .sheet(isPresented: $splitting) {
            if let trip, let chosen = Binding($sharing) {
                SplitSheet(trip: trip, total: total, cur: cur, sharing: chosen).environment(\.hue, hue)
            }
        }
    }

    /// The row above the pad: the day, and for a trip's bill its currency,
    /// who shares it and the plan line it is for.
    private var options: some View {
        ScrollView(.horizontal) {
            HStack(spacing: 8) {
                DatePicker("日期", selection: $date, in: trip == nil ? Date.distantPast...Date.now : Date.distantPast...Date.distantFuture, displayedComponents: .date)
                    .labelsHidden()
                if fixed == nil, record == nil, !income, !trips.isEmpty {
                    Menu {
                        Picker("事项", selection: $tripID) {
                            Text("不记到事项").tag("")
                            ForEach(trips) { Text($0.name.isEmpty ? "未命名事项" : $0.name).tag($0.id) }
                        }
                    } label: {
                        option(trip.map { $0.name.isEmpty ? "未命名事项" : $0.name } ?? "事项", symbol: "suitcase", on: trip != nil)
                    }
                }
                if let trip {
                    if !plans.isEmpty {
                        Menu {
                            Picker("对应计划", selection: $planID) {
                                Text("计划外").tag("")
                                ForEach(plans) { p in
                                    Text("\(p.title.isEmpty ? Categories.find(p.category).label : p.title) · \(MoneyMath.format(p.amount, p.cur))").tag(p.id)
                                }
                            }
                        } label: {
                            option(
                                plans.first { $0.id == planID }.map { $0.title.isEmpty ? Categories.find($0.category).label : $0.title } ?? "计划外")
                        }
                    }
                    if !trip.cur.isEmpty {
                        Button {
                            cur = cur.isEmpty ? trip.cur : ""
                        } label: {
                            option(Currency.of(cur).label)
                        }
                        .accessibilityHint("换币种")
                    }
                    if trip.shared, let sharing {
                        Button {
                            splitting = true
                        } label: {
                            option(sharing.label(trip))
                        }
                    }
                }
            }
            .padding(.horizontal, 16)
        }
        .scrollIndicators(.hidden)
        .buttonStyle(.plain)
        .padding(.horizontal, -16)
        .padding(.vertical, 8)
    }

    private func option(_ title: String, symbol: String? = nil, on: Bool = false) -> some View {
        HStack(spacing: 6) {
            if let symbol { Image(systemName: symbol) }
            Text(title)
        }
            .font(.ui(15))
            .lineLimit(1)
            .foregroundStyle(on ? Color.onInk : Color.label1)
            .padding(.horizontal, 12)
            .frame(height: 34)
            .background(on ? hue.ink : Color.quietFill, in: Capsule())
            .contentShape(Capsule())
    }

    private func save() {
        let day = Day.iso(date)
        if let trip {
            var e = expense ?? TripExpense(tripID: trip.id, date: day, split: split)
            e.planID = planID.isEmpty ? nil : planID
            e.category = sub ?? group
            e.note = note
            e.date = day
            e.cur = cur
            e.total = total
            e.payer = sharing?.payer ?? Member.me
            e.split = split
            store.saveTripExpense(e, new: expense == nil)
        } else if let record {
            store.updateTransaction(record.id, income: income, amount: total, category: sub ?? group, note: note, date: day)
        } else {
            store.saveTransaction(income: income, amount: total, category: sub ?? group, note: note, date: day)
        }
        saved(day)
        dismiss()
    }

    private var pad: some View {
        Grid(horizontalSpacing: 8, verticalSpacing: 8) {
            ForEach([["1", "2", "3", "⌫"], ["4", "5", "6", "+"], ["7", "8", "9", "−"]], id: \.self) { row in
                GridRow {
                    ForEach(row, id: \.self) { padKey($0) }
                }
            }
            GridRow {
                padKey(".")
                padKey("0")
                Button(action: save) {
                    Text("完成")
                        .font(.ui(17, .semibold))
                        .foregroundStyle(Color.onInk)
                        .frame(maxWidth: .infinity)
                        .frame(height: 52)
                        .background(hue.ink, in: RoundedRectangle(cornerRadius: 18, style: .continuous))
                }
                .gridCellColumns(2)
                .disabled(!canSave)
                .opacity(canSave ? 1 : 0.4)
            }
        }
        .buttonStyle(.plain)
        .sensoryFeedback(.selection, trigger: entry)
    }

    private func padKey(_ key: String) -> some View {
        let quiet = ["⌫", "+", "−"].contains(key)
        return Button {
            press(key)
        } label: {
            Group {
                if key == "⌫" { Image(systemName: "delete.left").font(.ui(20)) } else { Text(key).font(.rounded(24, .semibold)) }
            }
            .foregroundStyle(quiet ? Color.label2 : Color.label1)
            .frame(maxWidth: .infinity)
            .frame(height: 52)
            .background(quiet ? Color.quietFill : Color.rowFill, in: RoundedRectangle(cornerRadius: 18, style: .continuous))
        }
        .accessibilityLabel(key == "⌫" ? "删除" : key == "−" ? "减" : key == "+" ? "加" : key)
    }

    private func press(_ key: String) {
        let last = entry.last
        let isOperator = { (c: Character?) in c == "+" || c == "−" }
        switch key {
        case "⌫":
            if !entry.isEmpty { entry.removeLast() }
        case "+", "−":
            guard !entry.isEmpty else { return }
            if isOperator(last) || last == "." { entry.removeLast() }
            entry += key
        default:
            // The number being typed: at most one dot, two decimals, 8 digits.
            let term = entry.split(omittingEmptySubsequences: false, whereSeparator: { isOperator($0) }).last.map(String.init) ?? ""
            if key == "." {
                if term.contains(".") { return }
                entry += term.isEmpty ? "0." : "."
            } else {
                if let dot = term.firstIndex(of: "."), term[dot...].count > 2 { return }
                if !term.contains("."), term.count >= 8 { return }
                if term == "0" { entry.removeLast() }
                entry += key
            }
        }
    }

    /// The typed sum in cents; nil while it does not parse.
    static func evaluate(_ entry: String) -> Int? {
        var total = Decimal(0)
        var sign = Decimal(1)
        var term = ""
        for ch in entry + "+" {
            if ch == "+" || ch == "−" {
                if !term.isEmpty {
                    guard let value = Decimal(string: term) else { return nil }
                    total += sign * value
                    term = ""
                }
                sign = ch == "+" ? 1 : -1
            } else {
                term.append(ch)
            }
        }
        return NSDecimalNumber(decimal: total * 100).intValue
    }
}

/// Who paid a trip's bill, and who shares it: evenly among those picked, or
/// each an amount of their own.
struct SplitSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.hue) private var hue
    let trip: Trip
    /// The bill, in `cur`.
    let total: Int
    let cur: String
    @Binding var sharing: Sharing

    var body: some View {
        let problem = total > 0 ? sharing.problem(total, trip) : nil
        let shares = total > 0 && problem == nil ? MoneyMath.cnyShares(total, cur, trip.rate, sharing.split(trip)) : []
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 10) {
                    heading("付款")
                    FlowLayout {
                        ForEach(trip.everyone) { m in
                            Chip(m.name, on: sharing.payer == m.id) { sharing.payer = m.id }
                        }
                    }
                    heading("分摊").padding(.top, 8)
                    WarmSegments(selection: $sharing.byAmount, items: [(false, "均分", nil), (true, "按金额", nil)])
                    if !sharing.byAmount {
                        FlowLayout {
                            ForEach(trip.everyone) { m in
                                let on = sharing.ids.contains(m.id)
                                Chip(on: on) {
                                    if on { sharing.ids.removeAll { $0 == m.id } } else { sharing.ids.append(m.id) }
                                } label: {
                                    HStack(spacing: 6) {
                                        Text(m.name)
                                        if on, let share = shares.first(where: { $0.id == m.id }) {
                                            Text(Money.plain(share.amount)).font(.rounded(13, .semibold)).monospacedDigit().opacity(0.8)
                                        }
                                    }
                                }
                            }
                        }
                    } else {
                        ForEach(trip.everyone) { m in
                            FormRow(m.name) {
                                AmountInput(text: Binding(get: { sharing.custom[m.id] ?? "" }, set: { sharing.custom[m.id] = $0 }), placeholder: "0")
                            }
                        }
                        if total > 0 {
                            let sum = sharing.custom.values.reduce(0) { $0 + (MoneyMath.parse($1) ?? 0) }
                            FormHint(
                                "已分 \(MoneyMath.format(sum, cur)) / \(MoneyMath.format(total, cur))"
                                    + (sum == total ? "" : "，\(sum < total ? "还差" : "多了") \(MoneyMath.format(abs(total - sum), cur))"),
                                warn: sum != total)
                        }
                    }
                    if let problem, !sharing.byAmount { FormHint(problem, warn: true) }
                }
                .foregroundStyle(Color.label1)
                .padding(.horizontal, 16)
                .padding(.top, 8)
                .padding(.bottom, 32)
            }
            .scrollDismissesKeyboard(.interactively)
            .navigationTitle("付款与分摊")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("完成", systemImage: "checkmark") { dismiss() }
                }
            }
        }
        .tint(hue.ink)
        .presentationDetents([.medium, .large])
        .presentationBackground(Color.sheetFill)
        .onChange(of: sharing.byAmount) { _, now in
            // Start from the even split, so only the odd one out needs typing.
            guard now, sharing.custom.isEmpty, total > 0 else { return }
            let known = trip.everyone.map(\.id)
            for share in MoneyMath.shares(total, .equal(known.filter(sharing.ids.contains))) { sharing.custom[share.id] = MoneyMath.text(share.amount) }
        }
    }

    private func heading(_ text: String) -> some View {
        Text(text).font(.ui(13, .medium)).foregroundStyle(Color.label2).padding(.horizontal, 6)
    }
}
