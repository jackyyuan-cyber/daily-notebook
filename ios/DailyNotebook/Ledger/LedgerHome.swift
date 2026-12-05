// 记账: what the month has cost so far and how it added up day by day, with
// the records below. The title switches months; "＋" records one.
import Charts
import SwiftUI

struct LedgerHome: View {
    @Environment(Store.self) private var store
    @State private var month = Day.month(Day.today())
    @State private var data = LedgerMonthData()
    @State private var months: [String] = []
    @State private var adding = false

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
                        Image(systemName: "chevron.down").font(.system(size: 14, weight: .bold)).opacity(0.6)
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
            }
            .sheet(isPresented: $adding) {
                AddTransactionSheet { month = Day.month($0) }.environment(\.hue, .ledger)
            }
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
        VStack(alignment: .leading, spacing: 4) {
            Text("支出").font(.system(size: 13)).opacity(0.76)
            Money(cents: data.expense, size: 56, symbol: true, small: 0.52)
                .minimumScaleFactor(0.6)
            Text("收入 \(Money.plain(data.income)) · 结余 \(Money.plain(data.income - data.expense))")
                .font(.system(size: 13))
                .monospacedDigit()
                .opacity(0.76)
            SpendChart(daily: data.daily, through: month == Day.month(store.today) ? Day.dayNumber(store.today) : data.daily.count)
                .frame(height: 104)
                .padding(.top, 10)
        }
        .padding(.horizontal, 24)
        .padding(.top, 2)
        .padding(.bottom, 10)
    }

    private func row(_ tx: Tx) -> some View {
        let category = Categories.find(tx.category)
        let group = Categories.group(of: tx.category)
        return HStack(spacing: 12) {
            IconTile(symbol: category.symbol)
            VStack(alignment: .leading, spacing: 1) {
                Text(tx.note.isEmpty ? category.label : tx.note).font(.system(size: 17)).foregroundStyle(Color.label1).lineLimit(1)
                Text(category.isGroup ? group.label : "\(group.label) · \(category.label)").font(.system(size: 13)).foregroundStyle(Color.label2)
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

/// Spending added up over the days of a month, up to `through`.
struct SpendChart: View {
    let daily: [Int]
    let through: Int

    private struct Point: Identifiable {
        let day: Int
        let total: Double
        var id: Int { day }
    }

    private var points: [Point] {
        var sum = 0
        return daily.prefix(max(through, 0)).enumerated().map { i, cents in
            sum += cents
            return Point(day: i + 1, total: Double(sum) / 100)
        }
    }

    var body: some View {
        let points = points
        Chart(points) { p in
            AreaMark(x: .value("日", p.day), y: .value("累计", p.total))
                .foregroundStyle(LinearGradient(colors: [.white.opacity(0.34), .white.opacity(0)], startPoint: .top, endPoint: .bottom))
                .interpolationMethod(.monotone)
            LineMark(x: .value("日", p.day), y: .value("累计", p.total))
                .foregroundStyle(.white)
                .lineStyle(StrokeStyle(lineWidth: 2, lineCap: .round))
                .interpolationMethod(.monotone)
            if p.day == points.last?.day {
                PointMark(x: .value("日", p.day), y: .value("累计", p.total))
                    .foregroundStyle(.white)
                    .symbolSize(70)
            }
        }
        .chartXScale(domain: 1...max(daily.count, 2))
        .chartYAxis(.hidden)
        .chartXAxis {
            AxisMarks(values: [1, 10, 20, max(daily.count, 2)]) { value in
                let day = value.as(Int.self) ?? 0
                AxisValueLabel(anchor: day == 1 ? .topLeading : day >= daily.count ? .topTrailing : .top) {
                    if let day = value.as(Int.self) {
                        Text(day == 1 ? "1日" : "\(day)").font(.rounded(11, .medium)).foregroundStyle(.white.opacity(0.7))
                    }
                }
            }
        }
        .accessibilityLabel("本月累计支出")
    }
}
