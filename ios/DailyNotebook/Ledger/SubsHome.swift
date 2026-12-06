// 订阅: memberships, software and cloud plans charged on a schedule. Each
// charge is recorded on its day as an ordinary expense (Store.chargeDue), so
// the month counts it without anyone entering it.
import SwiftUI

/// Charges coming up this soon get the accent colour.
private let soonDays = 3

// MARK: - List

struct SubsHome: View {
    @Environment(Store.self) private var store
    @State private var subs: [Subscription] = []
    @State private var charged = (sum: 0, count: 0)
    @State private var adding = false

    private var live: [(sub: Subscription, next: String)] {
        subs.compactMap { s in s.next(today: store.today).map { (s, $0) } }
            .sorted { $0.next != $1.next ? $0.next < $1.next : $0.sub.name.localizedCompare($1.sub.name) == .orderedAscending }
    }

    private var stopped: [Subscription] {
        subs.filter { $0.end != nil }.sorted { ($0.end ?? "") > ($1.end ?? "") }
    }

    var body: some View {
        let live = live
        let monthly = live.reduce(0) { $0 + $1.sub.monthly }
        WarmScreen {
            hero(live, monthly)
        } summary: {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Text("折合每月").opacity(0.76)
                Money(cents: monthly, symbol: true)
                Spacer(minLength: 8)
                Text("\(live.count) 个在用").opacity(0.76)
            }
        } content: {
            if subs.isEmpty { EmptyHint("没有订阅") }
            ForEach(live, id: \.sub.id) { item in
                NavigationLink(value: SubRoute(id: item.sub.id)) { row(item.sub, next: item.next) }.buttonStyle(.plain)
            }
            if !stopped.isEmpty {
                PanelLabel("已停用")
                ForEach(stopped) { s in
                    NavigationLink(value: SubRoute(id: s.id)) { row(s, next: nil) }.buttonStyle(.plain)
                }
            }
        }
        .navigationTitle("订阅")
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Button("新订阅", systemImage: "plus") { adding = true }.tint(.white)
            }
        }
        .task(id: store.revision) {
            subs = store.subscriptions()
            let month = store.ledger(month: Day.month(store.today)).txs.filter { $0.subscription != nil }
            charged = (month.reduce(0) { $0 + $1.amount }, month.count)
        }
        .sheet(isPresented: $adding) { SubForm(sub: nil) }
    }

    private func hero(_ live: [(sub: Subscription, next: String)], _ monthly: Int) -> some View {
        let today = store.today
        let horizon = Day.add(today, days: 30)
        // Every charge of the next 30 days, not only each one's next.
        let coming = live.reduce(0) { sum, item in
            sum + item.sub.cycle.charges(from: item.sub.start, between: item.next, and: horizon).count * item.sub.charge
        }
        return VStack(alignment: .leading, spacing: 4) {
            Text("折合每月").font(.ui(13)).opacity(0.76)
            Money(cents: monthly, size: 56, symbol: true, small: 0.52).minimumScaleFactor(0.6)
            HStack(alignment: .top, spacing: 12) {
                Figure("折合每年", MoneyMath.yuan(live.reduce(0) { $0 + $1.sub.cycle.yearly($1.sub.charge) }))
                Figure("本月已扣", MoneyMath.yuan(charged.sum), note: charged.count > 0 ? "\(charged.count) 笔" : nil)
                Figure("未来 30 天", MoneyMath.yuan(coming))
            }
            .padding(.top, 14)
        }
        .padding(.horizontal, 24)
        .padding(.top, 2)
        .padding(.bottom, 16)
    }

    private func row(_ s: Subscription, next: String?) -> some View {
        let soon = next.map { $0 <= Day.add(store.today, days: soonDays) } ?? false
        return HStack(spacing: 12) {
            SubIcon(name: s.name, category: s.category)
            VStack(alignment: .leading, spacing: 1) {
                Text(s.name.isEmpty ? "未命名订阅" : s.name).font(.ui(17)).foregroundStyle(Color.label1).lineLimit(1)
                Text(s.perCycle).font(.ui(13)).monospacedDigit().foregroundStyle(Color.label2)
            }
            Spacer(minLength: 8)
            VStack(alignment: .trailing, spacing: 1) {
                Text(next.map { Charges.distance(from: store.today, to: $0) } ?? "已停用")
                    .font(.ui(15, .medium))
                    .foregroundStyle(soon ? Hue.ledger.ink : Color.label1)
                Text(Day.monthDay(next ?? s.end ?? "")).font(.ui(13)).foregroundStyle(Color.label2)
            }
            .monospacedDigit()
        }
        .rowCard()
        .opacity(next == nil ? 0.6 : 1)
    }
}

// MARK: - One subscription

struct SubPage: View {
    @Environment(Store.self) private var store
    @Environment(\.dismiss) private var dismiss
    let id: String
    @State private var sub: Subscription?
    @State private var charges: [Charge] = []
    @State private var loaded = false
    @State private var editing = false
    @State private var confirmingStop = false

    var body: some View {
        Group {
            if let sub {
                page(sub)
            } else {
                WarmScreen { if loaded { EmptyHint("这个订阅已删除") } }
            }
        }
        .task(id: store.revision) {
            charges = store.charges(of: id)
            sub = store.subscriptions().first { $0.id == id }
            loaded = true
        }
    }

    private func page(_ sub: Subscription) -> some View {
        let today = store.today
        let next = sub.next(today: today)
        return WarmScreen {
            VStack(alignment: .leading, spacing: 4) {
                Text("每次扣款").font(.ui(13)).opacity(0.76)
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text("\(Text(MoneyMath.format(sub.amount, sub.cur)).font(.rounded(44)))\(Text(" / " + sub.cycle.short).font(.ui(20, .semibold)))")
                        .monospacedDigit().lineLimit(1).minimumScaleFactor(0.5)
                    if !sub.cur.isEmpty { Text("≈ " + MoneyMath.yuan(sub.charge)).font(.rounded(17, .semibold)).monospacedDigit().opacity(0.76) }
                }
                Text(caption(sub)).font(.ui(13)).monospacedDigit().opacity(0.76).lineLimit(1)
                HStack(alignment: .top, spacing: 12) {
                    if let next {
                        Figure("下次扣款", Day.monthDay(next), note: Charges.distance(from: today, to: next))
                    } else {
                        Figure("停用于", Day.monthDay(sub.end ?? ""), note: Day.friendly(sub.end ?? ""))
                    }
                    Figure(
                        "已订阅", sub.start > today ? "未开始" : sub.start == today ? "今天开始" : Charges.since(sub.start, today: sub.end ?? today),
                        note: "\(sub.start.prefix(4))年\(Day.monthDay(sub.start))起")
                    Figure("累计已付", MoneyMath.yuan(sub.paid), note: "\(sub.count) 笔")
                }
                .padding(.top, 14)
                HStack(spacing: 8) {
                    action("编辑", "pencil") { editing = true }
                    if sub.end == nil {
                        action("停用", "pause") { confirmingStop = true }
                            .confirmationDialog("停用「\(sub.name)」？", isPresented: $confirmingStop, titleVisibility: .visible) {
                                Button("停用") { store.setSubscriptionStopped(sub, true) }
                            } message: {
                                Text("今天起不再记账")
                            }
                    } else {
                        action("恢复", "play") { store.setSubscriptionStopped(sub, false) }
                    }
                }
                .padding(.top, 14)
            }
            .padding(.horizontal, 24)
            .padding(.top, 2)
            .padding(.bottom, 16)
        } summary: {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Text(sub.perCycle).font(.rounded(17, .bold)).monospacedDigit()
                Spacer(minLength: 8)
                Text(next.map { "下次 \(Day.monthDay($0))" } ?? "已停用").opacity(0.76)
            }
        } content: {
            if !sub.note.isEmpty {
                Text(sub.note).font(.ui(15)).foregroundStyle(Color.label2).padding(.horizontal, 6)
            }
            // Charges before tracking began were never recorded: say so,
            // unless they were filled in since.
            let first = charges.last?.date
            PanelLabel("扣款记录", trailing: sub.trackFrom > sub.start && (first == nil || first! >= sub.trackFrom) ? "\(Day.monthDay(sub.trackFrom))之前未记录" : nil)
            if charges.isEmpty { EmptyHint("没有扣款") }
            ForEach(charges) { c in
                HStack(spacing: 12) {
                    VStack(alignment: .leading, spacing: 1) {
                        Text(Day.friendly(c.date)).font(.ui(17)).foregroundStyle(Color.label1)
                        Text(Day.weekday(c.date)).font(.ui(13)).foregroundStyle(Color.label2)
                    }
                    Spacer(minLength: 8)
                    VStack(alignment: .trailing, spacing: 1) {
                        Money(cents: -c.amount, signed: true).foregroundStyle(Color.label1)
                        if !c.cur.isEmpty, let original = c.original {
                            Text(MoneyMath.format(original, c.cur)).font(.ui(13)).monospacedDigit().foregroundStyle(Color.label2)
                        }
                    }
                }
                .rowCard()
                .contextMenu {
                    Button("删除", systemImage: "trash", role: .destructive) { store.deleteTransaction(c.id) }
                }
            }
        }
        .navigationTitle(sub.name.isEmpty ? "未命名订阅" : sub.name)
        .sheet(isPresented: $editing) { SubForm(sub: sub) { dismiss() } }
    }

    /// A button on the gradient.
    private func action(_ title: String, _ symbol: String, _ run: @escaping () -> Void) -> some View {
        Button(action: run) {
            Label(title, systemImage: symbol)
                .font(.ui(15, .medium))
                .padding(.horizontal, 14)
                .frame(height: 36)
                .background(.white.opacity(0.18), in: Capsule())
                .contentShape(Capsule())
        }
        .buttonStyle(.plain)
    }

    /// "每年 · 运动 · 健身 · 折合每月 ¥248.33": the monthly figure only where the charge is not monthly.
    private func caption(_ sub: Subscription) -> String {
        var parts = [sub.cycle.label, Categories.fullLabel(sub.category)]
        if sub.cycle != Cycle(unit: .month, every: 1) { parts.append("折合每月 \(MoneyMath.yuan(sub.monthly))") }
        return parts.joined(separator: " · ")
    }
}

/// An exchange rate as text, without a float's noise.
enum Rate {
    static func text(_ rate: Double) -> String {
        rate.formatted(.number.precision(.significantDigits(1...8)).grouping(.never).locale(Locale(identifier: "en_US")))
    }

    /// What was typed, when it is a usable rate.
    /// "7.2" or "7,2"; a rate past a million is a typo.
    static func parse(_ text: String) -> Double? {
        var trimmed = text.trimmingCharacters(in: .whitespaces).replacing("，", with: ",")
        if !trimmed.contains(".") { trimmed = trimmed.replacing(",", with: ".") }
        guard let value = Double(trimmed), value.isFinite, value > 0, value < 1_000_000 else { return nil }
        return value
    }
}

// MARK: - Form

struct SubForm: View {
    @Environment(Store.self) private var store
    @Environment(\.dismiss) private var dismiss
    @Environment(\.hue) private var hue
    /// The one being edited; nil for a new one.
    let sub: Subscription?
    /// Called after it is deleted.
    var deleted: () -> Void = {}

    @State private var name: String
    @State private var amount: String
    @State private var cur: String
    @State private var rate: String
    @State private var cycle: Cycle
    @State private var category: String
    @State private var start: String
    @State private var end: String
    @State private var note: String
    @State private var backfill = false
    /// The shelf of apps shown under the name; nil for the common ones.
    @State private var shelf: Brand.Kind?
    /// Currency, category and note: a known app fills them in, so they wait under 更多.
    @State private var more: Bool
    @FocusState private var focus: Field?

    private enum Field {
        case name, amount
    }

    init(sub: Subscription?, deleted: @escaping () -> Void = {}) {
        self.sub = sub
        self.deleted = deleted
        _more = State(initialValue: sub != nil)
        _name = State(initialValue: sub?.name ?? "")
        _amount = State(initialValue: sub.map { MoneyMath.text($0.amount) } ?? "")
        _cur = State(initialValue: sub?.cur ?? "")
        _rate = State(initialValue: sub.flatMap { $0.cur.isEmpty ? nil : Rate.text($0.rate) } ?? "")
        _cycle = State(initialValue: sub?.cycle ?? Cycle(unit: .month, every: 1))
        _category = State(initialValue: sub?.category ?? "software")
        _start = State(initialValue: sub?.start ?? Day.today())
        _end = State(initialValue: sub?.end ?? "")
        _note = State(initialValue: sub?.note ?? "")
    }

    private var cents: Int? { MoneyMath.parse(amount).flatMap { $0 > 0 ? $0 : nil } }
    private var rateValue: Double? { cur.isEmpty ? 1 : Rate.parse(rate) }
    /// One charge in CNY, once the amount (and rate) make sense.
    private var charge: Int? {
        guard let cents, let rateValue else { return nil }
        return MoneyMath.toCny(cents, cur, rateValue)
    }
    private var valid: Bool { !name.trimmingCharacters(in: .whitespaces).isEmpty && charge != nil }

    /// Charges before today that a new one could record right away.
    private var past: [String] {
        sub == nil && start < store.today ? cycle.charges(from: start, between: start, and: Day.add(store.today, days: -1)) : []
    }

    var body: some View {
        let today = store.today
        let next = cycle.next(from: start, onOrAfter: today)
        FormSheet(title: sub == nil ? "新订阅" : "编辑订阅", canSave: valid, save: save) {
            TextField("名称，比如 iCloud+ 200GB", text: $name)
                .font(.ui(20, .semibold))
                .focused($focus, equals: .name)
                .submitLabel(.next)
                .onSubmit { focus = .amount }
                .rowCard(minHeight: 52)
            if sub == nil { brandPicks }

            AmountField(text: $amount, code: cur, cny: charge).focused($focus, equals: .amount)
            if !cur.isEmpty {
                FormRow("1 \(Currency.of(cur).label) = ? 元") { AmountInput(text: $rate, placeholder: cur == "USD" ? "7.2" : "汇率") }
                if sub != nil { FormHint("改了只影响以后的扣款") }
            }

            FlowLayout {
                ForEach(Cycle.presets, id: \.label) { preset in
                    Chip(preset.label, on: preset.cycle == cycle) { cycle = preset.cycle }
                }
                if !Cycle.presets.contains(where: { $0.cycle == cycle }) { Chip(cycle.label, on: true) {} }
            }
            .padding(.top, 4)
            if let charge, cycle != Cycle(unit: .month, every: 1) || !cur.isEmpty {
                FormHint("折合每月 \(MoneyMath.yuan(cycle.monthly(charge))) · 每年 \(MoneyMath.yuan(cycle.yearly(charge)))")
            }

            FormRow("首次扣款日") {
                DatePicker("", selection: Binding(get: { Day.date(start) }, set: { start = Day.iso($0) }), displayedComponents: .date).labelsHidden()
            }
            if sub?.end == nil {
                FormHint("下次扣款 \(Day.monthDay(next))（\(Charges.distance(from: today, to: next))）")
            } else {
                FormRow("停用于") {
                    DatePicker(
                        "", selection: Binding(get: { Day.date(end) }, set: { end = Day.iso($0) }), in: Day.date(start)..., displayedComponents: .date
                    )
                    .labelsHidden()
                }
                FormHint("这天及之后不再记账")
            }

            if let charge, let first = past.first {
                Toggle(isOn: $backfill) {
                    Text("补记之前的 \(past.count) 笔扣款").font(.ui(17))
                }
                .rowCard(minHeight: 52)
                FormHint(
                    backfill
                        ? "共 \(MoneyMath.yuan(past.count * charge))，\(Day.monthDay(first))\(past.count > 1 ? " 起" : "")"
                        : "不补记的话，从\(Day.monthDay(next))那次开始记")
            }
            if let sub, sub.count > 0, sub.cycle != cycle || sub.start != start {
                FormHint("已记的 \(sub.count) 笔不变，从今天起按新日程记账")
            }

            if more {
                FormRow("币种") { CurrencyMenu(selection: $cur) }
                FormRow("分类") { CategoryMenu(selection: $category) }
                TextField("备注，比如 家庭共享", text: $note).font(.ui(17)).rowCard(minHeight: 52)
            } else {
                Button {
                    withAnimation(.snappy(duration: 0.2)) { more = true }
                } label: {
                    HStack(spacing: 12) {
                        Text("更多").font(.ui(17))
                        Spacer(minLength: 8)
                        Text("\(Currency.of(cur).label) · \(Categories.fullLabel(category))").font(.ui(15)).foregroundStyle(Color.label2).lineLimit(1)
                        Image(systemName: "chevron.down").font(.ui(12, .semibold)).foregroundStyle(Color.label3)
                    }
                    .rowCard(minHeight: 52)
                }
                .buttonStyle(.plain)
            }

            if let sub {
                DeleteButton(title: "删除订阅", question: sub.count > 0 ? "删除「\(sub.name)」和它的 \(sub.count) 笔扣款？" : "删除「\(sub.name)」？") {
                    store.deleteSubscription(sub.id)
                    dismiss()
                    deleted()
                }
            }
        }
        .onAppear { if sub == nil { focus = .name } }
        .onChange(of: cur) { old, now in
            // Start from the rate another subscription in this currency uses.
            guard !now.isEmpty, now != old else { return }
            rate = store.subscriptions().first { $0.cur == now && $0.id != sub?.id }.map { Rate.text($0.rate) } ?? ""
        }
    }

    /// Apps to pick under the name: the common ones first, the rest by kind;
    /// once something is typed, the apps it could be.
    @ViewBuilder private var brandPicks: some View {
        let typed = name.trimmingCharacters(in: .whitespaces)
        if !typed.isEmpty {
            let hits = Brand.suggest(typed)
            if !hits.isEmpty { FlowLayout { ForEach(hits) { brandChip($0) } } }
        } else {
            ScrollView(.horizontal) {
                HStack(spacing: 4) {
                    shelfTab("常用", nil)
                    ForEach(Brand.Kind.allCases) { shelfTab($0.label, $0) }
                }
                .padding(.horizontal, 16)
            }
            .scrollIndicators(.hidden)
            // To the edges of the sheet, past the form's own margin.
            .padding(.horizontal, -16)
            FlowLayout { ForEach(shelf.map { kind in Brand.all.filter { $0.kind == kind } } ?? Brand.picks) { brandChip($0) } }
        }
    }

    private func shelfTab(_ title: String, _ kind: Brand.Kind?) -> some View {
        let on = shelf == kind
        return Button {
            shelf = kind
        } label: {
            Text(title)
                .font(.ui(15, .medium))
                .foregroundStyle(on ? hue.ink : Color.label2)
                .padding(.horizontal, 10)
                .frame(height: 32)
                .background(on ? hue.soft : Color.clear, in: Capsule())
                .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(on ? .isSelected : [])
    }

    private func brandChip(_ b: Brand) -> some View {
        Chip(on: false) {
            name = b.name
            category = b.category
            cur = b.cur
            // What is left to say is what it costs.
            focus = .amount
        } label: {
            HStack(spacing: 6) {
                BrandTile(brand: b, size: 20)
                Text(b.name)
            }
        }
    }

    private func save() {
        guard let cents, let rateValue else { return }
        var s = sub ?? Subscription(start: start)
        s.name = name.trimmingCharacters(in: .whitespaces)
        s.amount = cents
        s.cur = cur
        s.rate = rateValue
        s.category = category
        s.cycle = cycle
        s.start = start
        s.end = sub?.end == nil ? nil : end
        s.note = note.trimmingCharacters(in: .whitespaces)
        store.saveSubscription(s, new: sub == nil, backfill: backfill)
    }
}
