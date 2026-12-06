// 事项预算: trips and other budgeted occasions. A plan, the bills as they
// come (split AA when travelling with others), and who owes whom at the end.
// My share of each bill is an ordinary ledger record, so the month counts it.
import SwiftUI

/// "12/20 – 12/27 · 8 天", or what there is of it.
private func dateRange(_ trip: Trip) -> String {
    func md(_ d: String) -> String {
        let p = d.split(separator: "-").compactMap { Int($0) }
        return p.count == 3 ? "\(p[1])/\(p[2])" : d
    }
    guard let start = trip.start else { return "" }
    guard let end = trip.end, end != start else { return md(start) }
    return "\(md(start)) – \(md(end)) · \(Charges.days(from: start, to: end) + 1) 天"
}

// MARK: - List

struct TripsHome: View {
    @Environment(Store.self) private var store
    @Environment(\.hue) private var hue
    @State private var trips: [Trip] = []
    @State private var loaded = false
    @State private var adding = false

    var body: some View {
        WarmScreen {
            if loaded, trips.isEmpty { EmptyHint("没有事项") }
            ForEach(trips.filter { !$0.archived }) { row($0) }
            let done = trips.filter(\.archived)
            if !done.isEmpty {
                PanelLabel("已结束")
                ForEach(done) { row($0) }
            }
        }
        .navigationTitle("事项预算")
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Button("新事项", systemImage: "plus") { adding = true }.tint(.white)
            }
        }
        .task(id: store.revision) {
            trips = store.trips()
            loaded = true
        }
        .sheet(isPresented: $adding) { TripForm(trip: nil) }
    }

    private func row(_ t: Trip) -> some View {
        let range = dateRange(t)
        return NavigationLink(value: TripRoute(id: t.id)) {
            VStack(alignment: .leading, spacing: 8) {
                HStack(alignment: .firstTextBaseline, spacing: 12) {
                    VStack(alignment: .leading, spacing: 1) {
                        Text(t.name.isEmpty ? "未命名事项" : t.name).font(.ui(17)).foregroundStyle(Color.label1).lineLimit(1)
                        if !range.isEmpty { Text(range).font(.ui(13)).monospacedDigit().foregroundStyle(Color.label2) }
                    }
                    Spacer(minLength: 8)
                    VStack(alignment: .trailing, spacing: 1) {
                        Money(cents: t.spent, symbol: true).foregroundStyle(t.budget > 0 && t.spent > t.budget ? Color.warmRed : Color.label1)
                        if t.budget > 0 { Text("/ " + MoneyMath.yuan(t.budget)).font(.ui(13)).monospacedDigit().foregroundStyle(Color.label2) }
                    }
                }
                if t.budget > 0 {
                    Meter(value: t.spent, total: t.budget, tick: t.planned, track: Color.quietFill, fill: hue.ink, over: Color.warmRed)
                }
            }
            .padding(.vertical, 4)
            .rowCard()
        }
        .buttonStyle(.plain)
    }
}

// MARK: - One trip

private enum TripSheet: Identifiable {
    case edit
    case plan(TripPlan?)
    case expense(TripExpense?, plan: TripPlan?)

    var id: String {
        switch self {
        case .edit: "edit"
        case .plan(let p): "plan-\(p?.id ?? "")"
        case .expense(let e, let p): "expense-\(e?.id ?? "")-\(p?.id ?? "")"
        }
    }
}

struct TripPage: View {
    @Environment(Store.self) private var store
    @Environment(\.dismiss) private var dismiss
    @Environment(\.hue) private var hue
    let id: String
    @State private var trip: Trip?
    @State private var plans: [TripPlan] = []
    @State private var expenses: [TripExpense] = []
    @State private var settlements: [Settlement] = []
    @State private var loaded = false
    @State private var sheet: TripSheet?
    @State private var tab = Tab.expenses

    private enum Tab {
        case expenses, plans, settle
    }

    /// What the page adds up from the trip's rows.
    private struct Sums {
        var planned = 0
        var byPlan: [String: Int] = [:]
        var unplanned = 0
        var balances: [MoneyMath.Balance] = []
        var transfers: [MoneyMath.Transfer] = []
    }

    private func bill(_ e: TripExpense, _ trip: Trip) -> Int { MoneyMath.toCny(e.total, e.cur, trip.rate) }

    private func sums(_ trip: Trip) -> Sums {
        var s = Sums()
        s.planned = plans.reduce(0) { $0 + MoneyMath.toCny($1.amount, $1.cur, trip.rate) }
        for e in expenses {
            if let plan = e.planID, plans.contains(where: { $0.id == plan }) {
                s.byPlan[plan, default: 0] += bill(e, trip)
            } else {
                s.unplanned += bill(e, trip)
            }
        }
        s.balances = MoneyMath.balances(
            trip.everyone.map(\.id), expenses.map { .init(amount: $0.total, cur: $0.cur, payer: $0.payer, split: $0.split) },
            settlements.map { .init(from: $0.from, to: $0.to, amount: $0.amount) }, rate: trip.rate)
        s.transfers = MoneyMath.settleUp(s.balances)
        return s
    }

    var body: some View {
        Group {
            if let trip {
                page(trip, sums(trip))
            } else {
                WarmScreen { if loaded { EmptyHint("这个事项已删除") } }
            }
        }
        .task(id: store.revision) {
            trip = store.trip(id)
            plans = store.plans(id)
            expenses = store.tripExpenses(id)
            settlements = store.settlements(id)
            loaded = true
        }
    }

    private func page(_ trip: Trip, _ sums: Sums) -> some View {
        WarmScreen {
            hero(trip, sums)
        } summary: {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Text(trip.shared ? "全组已花" : "已花").opacity(0.76)
                Money(cents: trip.spent, symbol: true)
                Spacer(minLength: 8)
                if trip.budget > 0 { Text("剩余 \(MoneyMath.yuan(trip.budget - trip.spent))").monospacedDigit().opacity(0.76) }
            }
        } content: {
            WarmSegments(selection: $tab, items: tabs(trip, sums))
            switch trip.shared || tab != .settle ? tab : .expenses {
            case .expenses: expenseSection(trip)
            case .plans: planSection(trip, sums)
            case .settle: settleSection(trip, sums)
            }
        }
        .navigationTitle(trip.name.isEmpty ? "未命名事项" : trip.name)
        .toolbar {
            ToolbarItemGroup(placement: .topBarTrailing) {
                Button("编辑事项", systemImage: "pencil") { sheet = .edit }
                Button("记一笔", systemImage: "plus") { sheet = .expense(nil, plan: nil) }
            }
        }
        .tint(.white)
        .sheet(item: $sheet) { sheet in
            Group {
                switch sheet {
                case .edit:
                    TripForm(trip: trip, expenses: expenses, plans: plans, settlements: settlements) { dismiss() }
                case .plan(let plan):
                    PlanForm(trip: trip, plan: plan) { self.sheet = .expense(nil, plan: $0) }
                case .expense(let expense, let plan):
                    AddTransactionSheet(trip: trip, plans: plans, expense: expense, plan: plan)
                }
            }
            .environment(\.hue, hue)
        }
    }

    /// 结算 only when there is someone to settle with; its count is what is still owed.
    private func tabs(_ trip: Trip, _ sums: Sums) -> [(value: Tab, title: String, count: Int?)] {
        var list: [(value: Tab, title: String, count: Int?)] = [(.expenses, "支出", nil), (.plans, "计划", nil)]
        if trip.shared { list.append((.settle, "结算", sums.transfers.count)) }
        return list
    }

    private func hero(_ trip: Trip, _ sums: Sums) -> some View {
        let caption = [dateRange(trip), trip.shared ? "\(trip.everyone.count) 人" : ""].filter { !$0.isEmpty }.joined(separator: " · ")
        return VStack(alignment: .leading, spacing: 4) {
            Text(trip.shared ? "全组已花" : "已花").font(.ui(13)).opacity(0.76)
            Money(cents: trip.spent, size: 56, symbol: true, small: 0.52).minimumScaleFactor(0.6)
            if !caption.isEmpty { Text(caption).font(.ui(13)).monospacedDigit().opacity(0.76).lineLimit(1) }
            if trip.budget > 0 {
                let left = trip.budget - trip.spent
                Meter(value: trip.spent, total: trip.budget, tick: sums.planned).padding(.top, 10)
                HStack(alignment: .firstTextBaseline) {
                    Text(left >= 0 ? "剩余 \(MoneyMath.yuan(left))" : "超支 \(MoneyMath.yuan(-left))").font(.rounded(15, .semibold))
                    Spacer(minLength: 8)
                    Text("预算 \(MoneyMath.yuan(trip.budget))").font(.ui(13)).opacity(0.76)
                }
                .monospacedDigit()
                .padding(.top, 4)
            }
        }
        .padding(.horizontal, 24)
        .padding(.top, 2)
        .padding(.bottom, 16)
    }

    // MARK: Plan

    @ViewBuilder private func planSection(_ trip: Trip, _ sums: Sums) -> some View {
        if plans.isEmpty { EmptyHint("没有计划") } else { PanelLabel("合计 \(MoneyMath.yuan(sums.planned))") }
        ForEach(plans) { p in
            let category = Categories.find(p.category)
            let planned = MoneyMath.toCny(p.amount, p.cur, trip.rate)
            let actual = sums.byPlan[p.id] ?? 0
            Button {
                sheet = .plan(p)
            } label: {
                HStack(spacing: 12) {
                    IconTile(symbol: category.symbol)
                    VStack(alignment: .leading, spacing: 1) {
                        Text(p.title.isEmpty ? category.label : p.title).font(.ui(17)).foregroundStyle(Color.label1).lineLimit(1)
                        Text(actual > 0 ? "实际 \(MoneyMath.yuan(actual))" : "还没花")
                            .font(.ui(13)).monospacedDigit().foregroundStyle(actual > planned ? Color.warmRed : Color.label2)
                    }
                    Spacer(minLength: 8)
                    VStack(alignment: .trailing, spacing: 1) {
                        Money(cents: planned, symbol: true).foregroundStyle(Color.label1)
                        if !p.cur.isEmpty {
                            Text(MoneyMath.format(p.amount, p.cur)).font(.ui(13)).monospacedDigit().foregroundStyle(Color.label2)
                        }
                    }
                }
                .rowCard()
            }
            .buttonStyle(.plain)
            .contextMenu {
                Button("记实际", systemImage: "plus") { sheet = .expense(nil, plan: p) }
                Button("删除", systemImage: "trash", role: .destructive) { store.deletePlan(p.id) }
            }
        }
        if sums.unplanned > 0, !plans.isEmpty {
            HStack(spacing: 12) {
                Text("计划外").font(.ui(17)).foregroundStyle(Color.label2)
                Spacer(minLength: 8)
                Money(cents: sums.unplanned, symbol: true).foregroundStyle(Color.label1)
            }
            .rowCard(minHeight: 48)
        }
        Button {
            sheet = .plan(nil)
        } label: {
            Label("添加计划", systemImage: "plus").font(.ui(15, .medium)).foregroundStyle(hue.ink).frame(maxWidth: .infinity).frame(height: 44)
                .background(Color.quietFill, in: RoundedRectangle(cornerRadius: 20, style: .continuous))
        }
        .buttonStyle(.plain)
    }

    // MARK: Spending

    @ViewBuilder private func expenseSection(_ trip: Trip) -> some View {
        if expenses.isEmpty {
            EmptyHint("没有支出")
        } else if trip.shared {
            PanelLabel("我的份额 \(MoneyMath.yuan(trip.mine))")
        }
        ForEach(expenses) { e in
            let category = Categories.find(e.category)
            let title = !e.note.isEmpty ? e.note : plans.first { $0.id == e.planID }.flatMap { $0.title.isEmpty ? nil : $0.title } ?? category.label
            Button {
                sheet = .expense(e, plan: nil)
            } label: {
                HStack(spacing: 12) {
                    IconTile(symbol: category.symbol)
                    VStack(alignment: .leading, spacing: 1) {
                        Text(title).font(.ui(17)).foregroundStyle(Color.label1).lineLimit(1)
                        Text(
                            [Day.friendly(e.date), trip.shared ? "\(trip.name(of: e.payer))付" : nil, e.cur.isEmpty ? nil : MoneyMath.format(e.total, e.cur)]
                                .compactMap { $0 }.joined(separator: " · ")
                        )
                        .font(.ui(13)).monospacedDigit().foregroundStyle(Color.label2).lineLimit(1).minimumScaleFactor(0.85)
                    }
                    Spacer(minLength: 8)
                    VStack(alignment: .trailing, spacing: 1) {
                        Money(cents: bill(e, trip), symbol: true).foregroundStyle(Color.label1)
                        if trip.shared {
                            Text(e.mine > 0 ? "我 \(MoneyMath.yuan(e.mine))" : "不参与").font(.ui(13)).monospacedDigit().foregroundStyle(Color.label2)
                        }
                    }
                }
                .rowCard()
            }
            .buttonStyle(.plain)
            .contextMenu {
                Button("删除", systemImage: "trash", role: .destructive) { store.deleteTransaction(e.id) }
            }
        }
    }

    // MARK: Settling up

    @ViewBuilder private func settleSection(_ trip: Trip, _ sums: Sums) -> some View {
        if expenses.isEmpty {
            EmptyHint("没有支出")
        } else if sums.transfers.isEmpty {
            EmptyHint("已两清")
        }
        ForEach(sums.transfers, id: \.self) { t in
            HStack(spacing: 8) {
                Text(trip.name(of: t.from)).lineLimit(1)
                Image(systemName: "arrow.right").font(.ui(13, .semibold)).foregroundStyle(Color.label2)
                Text(trip.name(of: t.to)).lineLimit(1)
                Spacer(minLength: 8)
                Text(MoneyMath.yuan(t.amount)).font(.rounded(17, .bold)).monospacedDigit()
                SettleButton(question: "\(trip.name(of: t.from))已付给\(trip.name(of: t.to)) \(MoneyMath.yuan(t.amount))？") {
                    store.addSettlement(trip: trip.id, t)
                }
            }
            .font(.ui(17))
            .foregroundStyle(Color.label1)
            .rowCard()
        }
        if !expenses.isEmpty {
            PanelLabel("每个人")
            ForEach(sums.balances) { b in
                HStack(spacing: 12) {
                    VStack(alignment: .leading, spacing: 1) {
                        Text(trip.name(of: b.id)).font(.ui(17)).foregroundStyle(Color.label1).lineLimit(1)
                        Text("已付 \(Money.plain(b.paid)) · 应摊 \(Money.plain(b.owed))")
                            .font(.ui(13)).monospacedDigit().foregroundStyle(Color.label2).lineLimit(1).minimumScaleFactor(0.85)
                    }
                    Spacer(minLength: 8)
                    Text(b.net == 0 ? "两清" : (b.net > 0 ? "收 " : "付 ") + MoneyMath.yuan(abs(b.net)))
                        .font(.rounded(17, .bold)).monospacedDigit()
                        .foregroundStyle(b.net > 0 ? hue.ink : b.net < 0 ? Color.warmRed : Color.label2)
                }
                .rowCard()
            }
        }
        if !settlements.isEmpty {
            PanelLabel("结清记录", trailing: "不计入支出")
            ForEach(settlements) { s in
                HStack(spacing: 12) {
                    VStack(alignment: .leading, spacing: 1) {
                        Text("\(trip.name(of: s.from)) → \(trip.name(of: s.to))").font(.ui(17)).foregroundStyle(Color.label1).lineLimit(1)
                        Text(Day.friendly(s.date)).font(.ui(13)).foregroundStyle(Color.label2)
                    }
                    Spacer(minLength: 8)
                    Money(cents: s.amount, symbol: true).foregroundStyle(Color.label1)
                }
                .rowCard()
                .contextMenu {
                    Button("删除", systemImage: "trash", role: .destructive) { store.deleteSettlement(s.id) }
                }
            }
        }
    }
}

/// 结清 on a transfer: it records the payment, so it asks first.
private struct SettleButton: View {
    @Environment(\.hue) private var hue
    let question: String
    let action: () -> Void
    @State private var asking = false

    var body: some View {
        Button("结清") { asking = true }
            .font(.ui(15, .medium))
            .foregroundStyle(hue.ink)
            .padding(.horizontal, 12)
            .frame(height: 32)
            .background(hue.soft, in: Capsule())
            .buttonStyle(.plain)
            .confirmationDialog(question, isPresented: $asking, titleVisibility: .visible) {
                Button("结清", action: action)
            }
    }
}

// MARK: - Trip form

struct TripForm: View {
    @Environment(Store.self) private var store
    @Environment(\.dismiss) private var dismiss
    /// The one being edited, with its rows; nil for a new one.
    let trip: Trip?
    var expenses: [TripExpense] = []
    var plans: [TripPlan] = []
    var settlements: [Settlement] = []
    /// Called after the trip is deleted.
    var deleted: () -> Void = {}

    @State private var name: String
    @State private var start: String?
    @State private var end: String?
    @State private var budget: String
    @State private var cur: String
    @State private var rate: String
    @State private var members: [Member]
    @State private var newMember = ""
    @State private var archived: Bool
    /// Why the last tap did nothing.
    @State private var refusal: String?
    @FocusState private var naming: Bool
    @FocusState private var addingMember: Bool

    init(trip: Trip?, expenses: [TripExpense] = [], plans: [TripPlan] = [], settlements: [Settlement] = [], deleted: @escaping () -> Void = {}) {
        self.trip = trip
        self.expenses = expenses
        self.plans = plans
        self.settlements = settlements
        self.deleted = deleted
        _name = State(initialValue: trip?.name ?? "")
        _start = State(initialValue: trip?.start)
        _end = State(initialValue: trip?.end)
        _budget = State(initialValue: trip.flatMap { $0.budget > 0 ? MoneyMath.text($0.budget) : nil } ?? "")
        _cur = State(initialValue: trip?.cur ?? "")
        _rate = State(initialValue: trip.flatMap { $0.cur.isEmpty ? nil : Rate.text($0.rate) } ?? "")
        _members = State(initialValue: trip?.members ?? [])
        _archived = State(initialValue: trip?.archived ?? false)
    }

    /// Records in the trip currency would change meaning with another one.
    private var curLocked: Bool { expenses.contains { !$0.cur.isEmpty } || plans.contains { !$0.cur.isEmpty } }
    private var budgetCents: Int? { budget.trimmingCharacters(in: .whitespaces).isEmpty ? 0 : MoneyMath.parse(budget) }
    private var rateValue: Double? { cur.isEmpty ? 1 : Rate.parse(rate) }
    private var valid: Bool {
        !name.trimmingCharacters(in: .whitespaces).isEmpty && budgetCents != nil && rateValue != nil && (start == nil || end == nil || end! >= start!)
    }

    private func used(_ id: String) -> Bool {
        expenses.contains { $0.payer == id || $0.split.includes(id) } || settlements.contains { $0.from == id || $0.to == id }
    }

    private func addMember() {
        let n = newMember.trimmingCharacters(in: .whitespaces)
        guard !n.isEmpty else { return }
        if n == "我" || members.contains(where: { $0.name == n }) {
            refusal = "已经有「\(n)」了"
            return
        }
        members.append(Member(id: newID(), name: n))
        newMember = ""
        refusal = nil
    }

    var body: some View {
        FormSheet(title: trip == nil ? "新事项" : "编辑事项", canSave: valid, save: save) {
            TextField("名称，比如 东京 · 12 月", text: $name)
                .font(.ui(20, .semibold))
                .focused($naming)
                .rowCard(minHeight: 52)

            FormRow("开始") { OptionalDay(day: $start, initial: store.today) }
            FormRow("结束") { OptionalDay(day: $end, initial: start ?? store.today, from: start) }
            if let start, let end, end < start { FormHint("结束不能早于开始", warn: true) }

            FormRow("预算") { AmountInput(text: $budget, placeholder: "可留空") }

            VStack(alignment: .leading, spacing: 10) {
                Text("同行").font(.ui(17))
                FlowLayout {
                    Text("我").font(.ui(15)).padding(.horizontal, 12).frame(height: 34).background(Color.quietFill, in: Capsule())
                    ForEach(members) { m in
                        Button {
                            if used(m.id) {
                                refusal = "\(m.name)还有账目，不能移除"
                            } else {
                                members.removeAll { $0.id == m.id }
                                refusal = nil
                            }
                        } label: {
                            HStack(spacing: 5) {
                                Text(m.name)
                                Image(systemName: "xmark").font(.ui(10, .bold)).foregroundStyle(Color.label2)
                            }
                            .font(.ui(15))
                            .padding(.horizontal, 12)
                            .frame(height: 34)
                            .background(Color.quietFill, in: Capsule())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel("移除\(m.name)")
                    }
                }
                TextField("添加成员", text: $newMember)
                    .font(.ui(17))
                    .submitLabel(.done)
                    .focused($addingMember)
                    .onSubmit {
                        // The next name can follow at once.
                        addMember()
                        addingMember = true
                    }
            }
            .padding(.vertical, 6)
            .rowCard()
            if let refusal { FormHint(refusal, warn: true) }

            FormRow("外币") { CurrencyMenu(selection: $cur, none: "不用").disabled(curLocked) }
            if curLocked { FormHint("已有\(Currency.of(cur).label)记录，不能更换币种") }
            if !cur.isEmpty {
                let c = Currency.of(cur)
                FormRow("1 \(c.label) = ? 元") { AmountInput(text: $rate, placeholder: "0.048") }
                if let r = Rate.parse(rate) {
                    FormHint(
                        (c.whole ? "10,000 \(c.label) ≈ \(MoneyMath.yuan(MoneyMath.round(1_000_000 * r)))" : "100 \(c.label) ≈ \(MoneyMath.yuan(MoneyMath.round(10000 * r)))")
                            + (trip == nil ? "" : "，改了会重算所有外币账目"))
                }
            }

            if let trip {
                Toggle(isOn: $archived) { Text("已结束").font(.ui(17)) }.rowCard(minHeight: 52)
                DeleteButton(
                    title: "删除事项", question: expenses.isEmpty ? "删除「\(trip.name)」？" : "删除「\(trip.name)」和它的 \(expenses.count) 笔支出？"
                ) {
                    store.deleteTrip(trip.id)
                    dismiss()
                    deleted()
                }
            }
        }
        .onAppear { if trip == nil { naming = true } }
    }

    private func save() {
        // A name typed and not confirmed yet is still meant.
        addMember()
        guard let budgetCents, let rateValue else { return }
        var t = trip ?? Trip()
        t.name = name.trimmingCharacters(in: .whitespaces)
        t.start = start
        t.end = end
        t.budget = budgetCents
        t.cur = cur
        t.rate = rateValue
        t.members = members
        t.archived = archived
        store.saveTrip(t, new: trip == nil)
    }
}

/// The trip's currency or CNY, for a trip that has a foreign one.
private struct CurSwitch: View {
    let trip: Trip
    @Binding var cur: String

    var body: some View {
        if !trip.cur.isEmpty {
            WarmSegments(selection: $cur, items: [(trip.cur, Currency.of(trip.cur).label, nil), ("", "人民币", nil)])
        }
    }
}

// MARK: - Plan form

struct PlanForm: View {
    @Environment(Store.self) private var store
    @Environment(\.dismiss) private var dismiss
    let trip: Trip
    /// The line being edited; nil for a new one.
    let plan: TripPlan?
    /// 记实际: record spending against this line.
    var record: (TripPlan) -> Void = { _ in }

    @State private var title: String
    @State private var cur: String
    @State private var amount: String
    @State private var category: String
    @FocusState private var naming: Bool

    init(trip: Trip, plan: TripPlan?, record: @escaping (TripPlan) -> Void = { _ in }) {
        self.trip = trip
        self.plan = plan
        self.record = record
        _title = State(initialValue: plan?.title ?? "")
        _cur = State(initialValue: plan?.cur ?? "")
        _amount = State(initialValue: plan.map { MoneyMath.text($0.amount) } ?? "")
        _category = State(initialValue: plan?.category ?? "transport")
    }

    private var cents: Int? { MoneyMath.parse(amount).flatMap { $0 > 0 ? $0 : nil } }

    var body: some View {
        FormSheet(title: plan == nil ? "添加计划" : "编辑计划", canSave: cents != nil, save: save) {
            TextField("项目，比如 往返机票", text: $title)
                .font(.ui(20, .semibold))
                .focused($naming)
                .rowCard(minHeight: 52)
            CurSwitch(trip: trip, cur: $cur)
            AmountField(text: $amount, code: cur, cny: cents.map { MoneyMath.toCny($0, cur, trip.rate) })
            FormRow("分类") { CategoryMenu(selection: $category) }
            if let plan {
                Button {
                    dismiss()
                    record(plan)
                } label: {
                    Label("记实际", systemImage: "plus").font(.ui(17, .medium)).frame(maxWidth: .infinity).rowCard(minHeight: 52)
                }
                .buttonStyle(.plain)
                DeleteButton(title: "删除计划", question: "删除这项计划？") {
                    store.deletePlan(plan.id)
                    dismiss()
                }
            }
        }
        .onAppear { if plan == nil { naming = true } }
    }

    private func save() {
        guard let cents else { return }
        var p = plan ?? TripPlan(tripID: trip.id)
        p.title = title
        p.cur = cur
        p.amount = cents
        p.category = category
        store.savePlan(p, new: plan == nil)
    }
}
