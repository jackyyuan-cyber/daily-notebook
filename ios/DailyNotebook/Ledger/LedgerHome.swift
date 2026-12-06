// 记账: what the month has cost so far and how it added up day by day, in
// layers named for what it went to and with a short bar for each day's
// spending, with the records below. The title switches months; "＋"
// records one. 事项预算 and 订阅 open from the two capsules above the records,
// and the "＋" of each adds to it right here: a bill of the trip under way, a
// new subscription.
import Charts
import SwiftUI

struct LedgerHome: View {
    @Environment(Store.self) private var store
    @State private var month = Day.month(Day.today())
    @State private var data = LedgerMonthData()
    @State private var months: [String] = []
    @State private var adding = false
    @State private var bill: Bill?
    /// Trips under way: the "＋" of 事项预算 records a bill of one of them.
    @State private var running: [Trip] = []
    /// Subscriptions still being charged.
    @State private var subscribed = 0
    /// The day of the month a finger is on in the chart.
    @State private var picked: Int?
    @State private var quick: Quick?
    /// An ordinary record opened to change.
    @State private var editing: Tx?

    /// What the "＋" of a capsule opens, without going to its page first.
    private enum Quick: Identifiable {
        case bill(Trip, [TripPlan])
        case trip
        case subscription

        var id: String {
            switch self {
            case .bill(let trip, _): "bill-\(trip.id)"
            case .trip: "trip"
            case .subscription: "subscription"
            }
        }
    }

    /// A trip's bill opened from the month, with what its form needs.
    private struct Bill: Identifiable {
        let trip: Trip
        let plans: [TripPlan]
        let expense: TripExpense
        var id: String { expense.id }
    }

    private struct Reload: Hashable {
        let revision: Int
        let month: String
    }

    private func name(_ month: String) -> String {
        let number = "\(Int(month.suffix(2)) ?? 1)月"
        return month.prefix(4) == store.today.prefix(4) ? number : "\(month.prefix(4))年\(number)"
    }

    var body: some View {
        NavigationStack {
            WarmScreen {
                hero
            } summary: {
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Text("支出").opacity(0.76)
                    Money(cents: data.expense, symbol: true)
                    Spacer(minLength: 8)
                    Text("结余 \(Money.plain(data.income - data.expense))").monospacedDigit().opacity(0.76)
                }
            } content: {
                HStack(spacing: 8) {
                    entry("suitcase", "事项预算", tripsLine, TripsRoute()) { tripAdd }
                    entry("arrow.triangle.2.circlepath", "订阅", subsLine, SubsRoute()) {
                        Button {
                            quick = .subscription
                        } label: {
                            plus
                        }
                        .accessibilityLabel("新订阅")
                    }
                }
                .buttonStyle(.plain)
                if data.txs.isEmpty { EmptyHint("这个月还没有记录") }
                ForEach(days, id: \.date) { day in
                    PanelLabel("\(Day.monthDay(day.date)) \(Day.weekday(day.date))", trailing: day.spent > 0 ? "−" + Money.plain(day.spent) : nil)
                    ForEach(day.txs) { row($0) }
                }
            }
            .warmTitle {
                Menu {
                    Picker("月份", selection: $month) {
                        ForEach(months, id: \.self) { Text(name($0)).tag($0) }
                    }
                } label: {
                    HStack(spacing: 6) {
                        Text(name(month))
                        Image(systemName: "chevron.down").font(.ui(14, .bold)).opacity(0.6)
                    }
                }
            }
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button("记一笔", systemImage: "plus") { adding = true }.tint(.white)
                }
            }
            .task(id: Reload(revision: store.revision, month: month)) {
                data = store.ledger(month: month)
                months = store.ledgerMonths()
                running = store.trips().filter { !$0.archived }
                subscribed = store.subscriptions().count { $0.end == nil }
            }
            .sheet(isPresented: $adding) {
                AddTransactionSheet { month = Day.month($0) }.environment(\.hue, .ledger)
            }
            .sheet(item: $editing) { tx in
                AddTransactionSheet(record: tx) { month = Day.month($0) }.environment(\.hue, .ledger)
            }
            .sheet(item: $bill) { bill in
                AddTransactionSheet(trip: bill.trip, plans: bill.plans, expense: bill.expense) { month = Day.month($0) }.environment(\.hue, .ledger)
            }
            .sheet(item: $quick) { quick in
                Group {
                    switch quick {
                    case .bill(let trip, let plans): AddTransactionSheet(trip: trip, plans: plans) { month = Day.month($0) }
                    case .trip: TripForm(trip: nil)
                    case .subscription: SubForm(sub: nil)
                    }
                }
                .environment(\.hue, .ledger)
            }
            .navigationDestination(for: TripsRoute.self) { _ in TripsHome().environment(\.hue, .ledger) }
            .navigationDestination(for: TripRoute.self) { TripPage(id: $0.id).environment(\.hue, .ledger) }
            .navigationDestination(for: SubsRoute.self) { _ in SubsHome().environment(\.hue, .ledger) }
            .navigationDestination(for: SubRoute.self) { SubPage(id: $0.id).environment(\.hue, .ledger) }
        }
        .environment(\.hue, .ledger)
    }

    private var days: [(date: String, spent: Int, txs: [Tx])] {
        var out: [(date: String, spent: Int, txs: [Tx])] = []
        for tx in data.txs {
            if out.last?.date != tx.date { out.append((tx.date, 0, [])) }
            out[out.count - 1].txs.append(tx)
            if !tx.income { out[out.count - 1].spent += tx.amount }
        }
        return out
    }

    private var hero: some View {
        let parts = parts
        let through = min(month == Day.month(store.today) ? Day.dayNumber(store.today) : data.daily.count, data.daily.count)
        // While a day is picked in the chart, the figure is that day's: the
        // nearest of the days drawn, as the chart has it.
        let day = picked.flatMap { through > 0 ? min(max($0, 1), through) : nil }
        let date = day.map { String(format: "%@-%02d", month, $0) }
        return VStack(alignment: .leading, spacing: 4) {
            Text(date.map { "\(Day.monthDay($0)) \(Day.weekday($0))" } ?? "支出").font(.ui(13)).opacity(0.76)
            Money(cents: day.map { data.daily[$0 - 1] } ?? data.expense, size: 56, symbol: true, small: 0.52)
                .minimumScaleFactor(0.6)
            // Without income the balance is the figure above once more.
            if data.income > 0 {
                Text("收入 \(Money.plain(data.income)) · 结余 \(Money.plain(data.income - data.expense))")
                    .font(.ui(13))
                    .monospacedDigit()
                    .opacity(0.76)
            }
            SpendChart(parts: parts, days: data.daily.count, through: through, picked: $picked)
                .frame(height: 148)
                .padding(.top, 8)
        }
        .padding(.horizontal, 24)
        .padding(.top, 2)
        .padding(.bottom, 10)
    }

    /// The month's spending by where it went, largest first, each with how
    /// it fell day by day. A subscription's charges and a trip's bills are
    /// parts of their own, whatever category each has.
    private var parts: [SpendPart] {
        let none = Array(repeating: 0, count: data.daily.count)
        var daily: [String: [Int]] = [:]
        for tx in data.txs where !tx.income && tx.amount > 0 {
            let day = Day.dayNumber(tx.date) - 1
            guard none.indices.contains(day) else { continue }
            let key = tx.subscription != nil ? "=subs" : tx.trip != nil ? "=trips" : Categories.group(of: tx.category).key
            daily[key, default: none][day] += tx.amount
        }
        return daily.map { key, days in
            SpendPart(id: key, label: key == "=subs" ? "订阅" : key == "=trips" ? "事项" : Categories.find(key).label, daily: days)
        }
        .sorted { $0.amount != $1.amount ? $0.amount > $1.amount : $0.id < $1.id }
    }

    /// The second line of 订阅: what it charged in the month shown, since
    /// the chart seldom has room to say so, else how many are running.
    private var subsLine: String? {
        let charged = data.txs.reduce(0) { $0 + ($1.subscription != nil && !$1.income ? $1.amount : 0) }
        return charged > 0 ? "已扣 \(Money.plain(charged))" : subscribed > 0 ? "\(subscribed) 个在用" : nil
    }

    /// The trips under way, for the second line of 事项预算: the "＋" records
    /// a bill of one of them.
    private var tripsLine: String? {
        guard let first = running.first else { return nil }
        return running.count > 1 ? "\(running.count) 个进行中" : first.name.isEmpty ? "未命名事项" : first.name
    }

    /// A way into 事项预算 or 订阅: a quiet capsule, so that it does not read
    /// as one of the records below it. Its name opens the page; `add` at its
    /// end adds to it from here.
    private func entry(_ symbol: String, _ title: String, _ detail: String?, _ route: some Hashable, @ViewBuilder add: () -> some View) -> some View {
        HStack(spacing: 0) {
            NavigationLink(value: route) {
                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 6) {
                        Image(systemName: symbol).font(.ui(13, .medium)).foregroundStyle(Hue.ledger.ink)
                        Text(title).font(.ui(15, .medium)).foregroundStyle(Color.label1).fixedSize()
                        // The first thing to go on a narrow phone.
                        ViewThatFits(in: .horizontal) {
                            Image(systemName: "chevron.right").font(.ui(11, .semibold)).foregroundStyle(Color.label3)
                            Color.clear.frame(width: 0, height: 0)
                        }
                    }
                    if let detail {
                        Text(detail).font(.ui(13)).monospacedDigit().foregroundStyle(Color.label2).lineLimit(1)
                    }
                }
                .padding(.leading, 16)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
                .contentShape(Rectangle())
            }
            add()
        }
        .frame(height: 56)
        .background(Color.quietFill, in: Capsule())
    }

    /// The "＋" at the end of a capsule: a full-size touch target.
    private var plus: some View {
        Image(systemName: "plus")
            .font(.ui(19, .semibold))
            .foregroundStyle(Hue.ledger.ink)
            .frame(width: 44, height: 44)
            .background(Color.rowFill, in: Circle())
            .padding(6)
            .contentShape(Rectangle())
    }

    /// Records a bill of the trip under way; with several, of the one picked.
    /// With none, there is a trip to make first.
    @ViewBuilder private var tripAdd: some View {
        if running.count > 1 {
            Menu {
                ForEach(running) { trip in
                    Button(trip.name.isEmpty ? "未命名事项" : trip.name) { quick = .bill(trip, store.plans(trip.id)) }
                }
            } label: {
                plus
            }
            .accessibilityLabel("记一笔事项支出")
        } else {
            Button {
                quick = running.first.map { .bill($0, store.plans($0.id)) } ?? .trip
            } label: {
                plus
            }
            .accessibilityLabel(running.isEmpty ? "新事项" : "记一笔事项支出")
        }
    }

    /// A record. One that belongs to a trip or a subscription says so, and
    /// opens there.
    @ViewBuilder private func row(_ tx: Tx) -> some View {
        if let trip = tx.trip, tx.tripName != nil {
            Button {
                guard let expense = store.tripExpense(tx.id), let found = store.trip(trip) else { return }
                bill = Bill(trip: found, plans: store.plans(trip), expense: expense)
            } label: {
                card(tx)
            }
            .buttonStyle(.plain)
        } else if let sub = tx.subscription, tx.subscriptionName != nil {
            NavigationLink(value: SubRoute(id: sub)) { card(tx) }.buttonStyle(.plain)
        } else {
            Button {
                editing = tx
            } label: {
                card(tx)
            }
            .buttonStyle(.plain)
        }
    }

    private func card(_ tx: Tx) -> some View {
        let category = Categories.find(tx.category)
        // Under the title, only what it does not say already: the category
        // of a record with a note (or the group of one without), and the
        // trip or subscription it belongs to.
        let title = tx.note.isEmpty ? category.label : tx.note
        let group = Categories.group(of: tx.category).label
        let kind = title != category.label ? category.label : title != group ? group : nil
        let detail = [kind, tx.tripName ?? (tx.subscriptionName != nil ? "订阅" : nil)].compactMap { $0 }.joined(separator: " · ")
        return HStack(spacing: 12) {
            if tx.subscriptionName != nil { SubIcon(name: tx.note, category: tx.category) } else { IconTile(symbol: category.symbol) }
            VStack(alignment: .leading, spacing: 1) {
                Text(title).font(.ui(17)).foregroundStyle(Color.label1).lineLimit(1)
                if !detail.isEmpty { Text(detail).font(.ui(13)).foregroundStyle(Color.label2).lineLimit(1) }
            }
            Spacer(minLength: 8)
            Money(cents: tx.income ? tx.amount : -tx.amount, signed: true)
                .foregroundStyle(tx.income ? Hue.ledger.ink : Color.label1)
        }
        .rowCard()
        .contextMenu {
            Button("删除", systemImage: "trash", role: .destructive) { store.deleteTransaction(tx.id) }
        }
    }
}

/// A part of a month's spending: a category group, 订阅 or 事项, with what
/// went to it on each day of the month, in cents.
private struct SpendPart: Identifiable {
    /// Where everything too small to name goes; also the key of 其他 itself.
    static let other = "other"

    let id: String
    let label: String
    let daily: [Int]
    let amount: Int

    init(id: String, label: String, daily: [Int]) {
        self.id = id
        self.label = label
        self.daily = daily
        amount = daily.reduce(0, +)
    }

    /// Whole yuan, as written in the chart.
    static func yuan(_ cents: Int) -> String { Money.parts((cents + 50) / 100 * 100).whole }
}

/// Spending added up over the days of a month, up to `through`, from nothing
/// at the month's start: the line is the total, and under it a layer for each
/// part, the largest at the bottom. A layer is a veil from its own line down
/// to the floor, so they lie over each other and thin out towards it, and
/// each has its name and amount written in it; parts too thin for that go
/// together as 其他, so no layer is left unnamed if that can be helped. Along
/// the floor a day with spending has a short bar, taller for more. A finger
/// on the chart picks the day under it, and the names then carry that day's
/// amounts.
private struct SpendChart: View {
    /// Every part of the month, largest first.
    let parts: [SpendPart]
    /// Days in the month.
    let days: Int
    let through: Int
    @Binding var picked: Int?

    /// How high a layer reaches on a day; day 0 is the month's start.
    private struct Top: Identifiable {
        let part: String
        let day: Int
        let value: Double
        var id: String { "\(part)-\(day)" }
    }

    private struct Point: Identifiable {
        let day: Int
        let total: Double
        /// What went out on the day itself, in cents.
        let spent: Int
        var id: Int { day }
    }

    /// A layer's name, at the height where it is written.
    private struct Label: Identifiable {
        let part: SpendPart
        let value: Double
        var id: String { part.id }
    }

    private struct Layout {
        var shown: [SpendPart] = []
        var tops: [Top] = []
        var total: [Point] = []
        var labels: [Label] = []
        /// Names go after the end of the line while the month has days to
        /// come, else inside the layers, up against the end.
        var after = true
        var ceiling = 1.0
    }

    /// The room a name needs: about the height of its text. 其他 makes do
    /// with less, touching the lines around it, sooner than go unnamed.
    private static let labelHeight: CGFloat = 12
    private static let tightHeight: CGFloat = 8
    private static let inset: CGFloat = 12
    private static let veil = LinearGradient(colors: [.white.opacity(0.3), .white.opacity(0)], startPoint: .top, endPoint: .bottom)

    private static func width(of part: SpendPart) -> CGFloat {
        CGFloat(part.label.count) * 12 + 5 + SpendPart.yuan(part.amount).reduce(0) { $0 + ($1 == "," ? 3.6 : 7.8) }
    }

    /// The first `count` days in yuan, each leaning on the days beside it so
    /// that the line flows instead of stepping, and still adding up the same.
    private static func eased(_ daily: [Int], _ count: Int) -> [Double] {
        let raw = (0..<count).map { daily.indices.contains($0) ? Double(daily[$0]) / 100 : 0 }
        let soft = raw.indices.map { i in (raw[max(i - 1, 0)] + 2 * raw[i] + raw[min(i + 1, count - 1)]) / 4 }
        let sum = soft.reduce(0, +)
        return sum > 0 ? soft.map { $0 * raw.reduce(0, +) / sum } : raw
    }

    /// Stacks `shown` and names every layer that has room for its name.
    private func stack(_ shown: [SpendPart], in size: CGSize) -> Layout {
        var out = Layout(shown: shown)
        let count = max(0, min(through, days))
        let sum = Double(shown.reduce(0) { $0 + $1.amount }) / 100
        out.ceiling = max(1, sum * 1.08)
        guard count > 0, size.width > 0 else { return out }
        // The plot is the chart less its row of day numbers.
        let plot = max(1, size.height - 18)
        let step = size.width / CGFloat(max(days, 1))
        let end = CGFloat(count) * step
        let widest = shown.map(Self.width).max() ?? 0
        out.after = size.width - end >= widest + Self.inset + 4

        var top = Array(repeating: 0.0, count: count)
        for part in shown {
            let low = top
            var sum = 0.0
            out.tops.append(Top(part: part.id, day: 0, value: 0))
            for (day, spent) in Self.eased(part.daily, count).enumerated() {
                sum += spent
                top[day] = low[day] + sum
                out.tops.append(Top(part: part.id, day: day + 1, value: top[day]))
            }
            // Where the name goes the layer must be this tall all along it:
            // from its floor at the end up to its top where the name starts.
            let floor = low[count - 1]
            var roof = top[count - 1]
            if !out.after {
                let start = end - Self.inset - Self.width(of: part)
                guard start >= 0 else { continue }
                // In days from the month's start, where the top is nothing.
                let at = Double(start / step)
                let day = min(Int(at), count - 1)
                let from = day > 0 ? top[day - 1] : 0
                roof = from + (top[day] - from) * (at - Double(day))
            }
            let room = CGFloat((roof - floor) / out.ceiling) * plot
            if room >= (part.id == SpendPart.other ? Self.tightHeight : Self.labelHeight) {
                // Where it is tight the name sits a little low: its digits
                // are shorter than its characters, and those come first,
                // where the line above is at its lowest.
                let low = Double(min(2, max(0, 14 - room) / 2)) * out.ceiling / Double(plot)
                out.labels.append(Label(part: part, value: (roof + floor) / 2 - low))
            }
        }
        out.total = top.enumerated().map { day, total in
            Point(day: day + 1, total: total, spent: shown.reduce(0) { $0 + ($1.daily.indices.contains(day) ? $1.daily[day] : 0) })
        }
        return out
    }

    /// As many parts of their own as can all be named, the rest as 其他,
    /// which is drawn even where its own name does not fit.
    private func layout(in size: CGSize) -> Layout {
        let named = parts.filter { $0.id != SpendPart.other }
        var out = Layout()
        for keep in stride(from: named.count, through: min(1, named.count), by: -1) {
            let kept = Array(named.prefix(keep))
            let rest = parts.filter { part in !kept.contains { $0.id == part.id } }
            let none = Array(repeating: 0, count: days)
            let other = rest.reduce(none) { sum, part in zip(sum, part.daily + none).map { $0 + $1 } }
            out = stack(kept + (rest.isEmpty ? [] : [SpendPart(id: SpendPart.other, label: "其他", daily: other)]), in: size)
            if out.labels.filter({ $0.id != SpendPart.other }).count == kept.count { break }
        }
        return out
    }

    var body: some View {
        GeometryReader { geo in
            chart(layout(in: geo.size))
        }
    }

    private func chart(_ layout: Layout) -> some View {
        let total = layout.total
        // The day picked, among those drawn.
        let day = picked.flatMap { total.isEmpty ? nil : min(max($0, 1), total.count) }
        let line = layout.shown.last?.id
        // Where the line is marked: the day picked, else its end.
        let tip = total.isEmpty ? nil : total[(day ?? total.count) - 1]
        // A bar is full height from the third largest day up, or a month's
        // rent would leave every other day a stub.
        let spends = total.map(\.spent).filter { $0 > 0 }.sorted(by: >)
        let full = CGFloat(max(1, spends.count > 2 ? spends[2] : spends.first ?? 1))
        return Chart {
            ForEach(layout.tops) { t in
                AreaMark(x: .value("日", t.day), yStart: .value("底", 0.0), yEnd: .value("累计", t.value))
                    .foregroundStyle(by: .value("去向", t.part))
                    .interpolationMethod(.monotone)
            }
            ForEach(layout.tops) { t in
                LineMark(x: .value("日", t.day), y: .value("累计", t.value), series: .value("去向", t.part))
                    .foregroundStyle(.white.opacity(t.part == line ? 1 : 0.55))
                    .lineStyle(StrokeStyle(lineWidth: t.part == line ? 2.5 : 1, lineCap: .round))
                    .interpolationMethod(.monotone)
            }
            if let day {
                RuleMark(x: .value("日", day)).foregroundStyle(.white.opacity(0.5)).lineStyle(StrokeStyle(lineWidth: 1))
            }
            if let tip {
                PointMark(x: .value("日", tip.day), y: .value("累计", tip.total))
                    .symbol {
                        Circle().fill(.white).frame(width: 9, height: 9)
                            .background { Circle().fill(.white.opacity(0.25)).frame(width: 18, height: 18) }
                    }
            }
        }
        .chartXSelection(value: $picked)
        .chartForegroundStyleScale(domain: layout.shown.map(\.id), range: layout.shown.map { _ in Self.veil })
        .chartLegend(.hidden)
        .chartXScale(domain: 0...max(days, 1))
        .chartYScale(domain: 0...layout.ceiling)
        .chartYAxis(.hidden)
        .chartXAxis {
            AxisMarks(values: [1, 10, 20, max(days, 2)]) { value in
                let day = value.as(Int.self) ?? 0
                AxisValueLabel(anchor: day == 1 ? .topLeading : day >= days ? .topTrailing : .top) {
                    if let day = value.as(Int.self) {
                        Text(day == 1 ? "1日" : "\(day)").font(.rounded(11, .medium)).foregroundStyle(.white.opacity(0.7))
                    }
                }
            }
        }
        .chartOverlay { proxy in
            GeometryReader { geo in
                if let anchor = proxy.plotFrame {
                    let plot = geo[anchor]
                    ForEach(total.filter { $0.spent > 0 }) { p in
                        if let x = proxy.position(forX: p.day) {
                            let tall = 2 + 20 * min(1, CGFloat(p.spent) / full).squareRoot()
                            Capsule().fill(.white.opacity(day == nil ? 0.62 : p.day == day ? 1 : 0.3))
                                .frame(width: 4, height: tall)
                                .position(x: plot.minX + x, y: plot.maxY - tall / 2)
                        }
                    }
                    if let last = total.last, let x = proxy.position(forX: last.day) {
                        ForEach(layout.labels) { label in
                            if let y = proxy.position(forY: label.value) {
                                // The month's, or the picked day's.
                                let cents = day.map { label.part.daily.indices.contains($0 - 1) ? label.part.daily[$0 - 1] : 0 } ?? label.part.amount
                                HStack(spacing: 5) {
                                    Text(label.part.label).font(.ui(12))
                                    Text(cents > 0 ? SpendPart.yuan(cents) : "–").font(.rounded(13, .bold)).monospacedDigit()
                                }
                                .lineLimit(1)
                                .fixedSize()
                                .foregroundStyle(.white.opacity(cents > 0 ? 1 : 0.4))
                                .frame(width: 0, height: 0, alignment: layout.after ? .leading : .trailing)
                                .position(x: plot.minX + x + (layout.after ? Self.inset : -Self.inset), y: plot.minY + y)
                                .accessibilityElement(children: .combine)
                            }
                        }
                    }
                }
            }
            .allowsHitTesting(false)
        }
        .accessibilityLabel("本月累计支出")
    }
}
