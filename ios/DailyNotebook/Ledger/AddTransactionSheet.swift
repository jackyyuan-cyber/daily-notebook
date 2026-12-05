// 记一笔: amount on its own number pad (with + and − for adding up a
// receipt), a category, then 完成. Date and note are optional.
import SwiftUI

struct AddTransactionSheet: View {
    @Environment(Store.self) private var store
    @Environment(\.dismiss) private var dismiss
    @Environment(\.hue) private var hue
    /// Called with the record's date once it is saved.
    var saved: (String) -> Void = { _ in }

    @State private var income = false
    /// What was typed: digits, one dot per number, "+" and "−" between numbers.
    @State private var entry = ""
    @State private var group = "food"
    @State private var sub: String?
    @State private var note = ""
    @State private var date = Date.now

    private var total: Int { Self.evaluate(entry) ?? 0 }
    private var isSum: Bool { entry.dropFirst().contains { $0 == "+" || $0 == "−" } }

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Button {
                    dismiss()
                } label: {
                    Image(systemName: "xmark").font(.system(size: 16, weight: .semibold)).frame(width: 44, height: 44).background(Color.quietFill, in: Circle())
                }
                .accessibilityLabel("取消")
                Spacer()
                WarmSegments(selection: $income, items: [(false, "支出", nil), (true, "收入", nil)]).frame(width: 168)
                Spacer()
                Color.clear.frame(width: 44, height: 44)
            }
            .padding(.top, 18)

            Money(cents: total, size: 56, symbol: true, small: 0.52)
                .foregroundStyle(total == 0 ? Color.label3 : Color.label1)
                .minimumScaleFactor(0.6)
                .padding(.top, 6)
            Text(isSum ? entry : " ").font(.rounded(15, .medium)).foregroundStyle(Color.label2).monospacedDigit()
            TextField("备注", text: $note)
                .font(.system(size: 15))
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
                                    Image(systemName: g.category.symbol).font(.system(size: 20)).frame(height: 24)
                                    Text(g.category.label).font(.system(size: 12))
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
                            .font(.system(size: 15))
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

            HStack {
                DatePicker("日期", selection: $date, in: ...Date.now, displayedComponents: .date).labelsHidden()
                Spacer()
            }
            .padding(.vertical, 8)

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
            group = now ? "work" : "food"
            sub = nil
        }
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
                Button {
                    let day = Day.iso(date)
                    store.saveTransaction(income: income, amount: total, category: sub ?? group, note: note, date: day)
                    saved(day)
                    dismiss()
                } label: {
                    Text("完成")
                        .font(.system(size: 17, weight: .semibold))
                        .foregroundStyle(Color.onInk)
                        .frame(maxWidth: .infinity)
                        .frame(height: 52)
                        .background(hue.ink, in: RoundedRectangle(cornerRadius: 18, style: .continuous))
                }
                .gridCellColumns(2)
                .disabled(total <= 0)
                .opacity(total <= 0 ? 0.4 : 1)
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
                if key == "⌫" { Image(systemName: "delete.left").font(.system(size: 20)) } else { Text(key).font(.rounded(24, .semibold)) }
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
