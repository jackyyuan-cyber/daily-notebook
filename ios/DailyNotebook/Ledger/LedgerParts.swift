// What the 订阅 and 事项预算 pages share: brand tiles, the form sheet and its
// fields, chips, a meter and the figures of a hero.
import SwiftUI

struct SubsRoute: Hashable {}
struct SubRoute: Hashable { let id: String }
struct TripsRoute: Hashable {}
struct TripRoute: Hashable { let id: String }

extension Categories {
    /// "餐饮 · 午餐", or just "餐饮" for a group.
    static func fullLabel(_ key: String) -> String {
        let c = find(key)
        return c.isGroup ? c.label : "\(group(of: key).label) · \(c.label)"
    }
}

extension Color {
    init(hex: UInt32) { self.init(uiColor: UIColor(hex: hex)) }
}

// MARK: - Tiles

/// A known app's tile: its logo or mark on its colour, else its colour with
/// a glyph.
struct BrandTile: View {
    let brand: Brand
    var size: CGFloat = 36

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: size * 0.3, style: .continuous)
        ZStack {
            Color(hex: brand.bg)
            if let logo = brand.logo, let full = brand.full {
                ZStack {
                    if full == .circle {
                        Circle().fill(Color(hex: brand.back)).padding(size * 0.15)
                    } else {
                        RoundedRectangle(cornerRadius: size / 6).fill(Color(hex: brand.back)).padding(size / 12)
                    }
                    Image("Brands/\(logo)").resizable().foregroundStyle(Color(hex: brand.bg))
                }
                .scaleEffect(full.scale)
            } else if let logo = brand.logo {
                Image("Brands/\(logo)").resizable().padding(size * 0.2).foregroundStyle(Color(hex: brand.fg))
            } else if let art = brand.art {
                Image("Brands/\(art)").resizable().scaledToFit().padding(size * 0.2)
            } else if let symbol = brand.symbol {
                Image(systemName: symbol).font(.system(size: size * 0.44, weight: .semibold)).foregroundStyle(Color(hex: brand.fg))
            }
        }
        .clipShape(shape)
        // A white tile needs an edge on a white row.
        .overlay { shape.strokeBorder(Color.hairline, lineWidth: 0.5) }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }
}

/// A subscription's tile: its app's, when the name is one we know, else its
/// category's.
struct SubIcon: View {
    let name: String
    let category: String

    var body: some View {
        if let brand = Brand.of(name) {
            BrandTile(brand: brand)
        } else {
            IconTile(symbol: Categories.find(category).symbol)
        }
    }
}

// MARK: - Hero

/// A small figure on the gradient: what it is, over its value.
struct Figure: View {
    let label: String
    let value: String
    var note: String?

    init(_ label: String, _ value: String, note: String? = nil) {
        self.label = label
        self.value = value
        self.note = note
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(label).font(.ui(12)).opacity(0.76)
            Text(value).font(.rounded(17, .bold)).monospacedDigit().lineLimit(1).minimumScaleFactor(0.7)
            if let note { Text(note).font(.ui(12)).monospacedDigit().opacity(0.76).lineLimit(1) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// How much of a budget is used, with an optional tick where the plan ends.
struct Meter: View {
    let value: Int
    let total: Int
    var tick: Int?
    var track = Color.white.opacity(0.24)
    var fill = Color.white
    var over = Color.white

    var body: some View {
        GeometryReader { geo in
            let part = total > 0 ? min(1, CGFloat(value) / CGFloat(total)) : 0
            ZStack(alignment: .leading) {
                Capsule().fill(track)
                Capsule().fill(value > total ? over : fill).frame(width: max(part > 0 ? 6 : 0, geo.size.width * part))
                if let tick, total > 0, tick > 0, tick < total {
                    Rectangle().fill(fill.opacity(0.9)).frame(width: 2, height: 10).offset(x: geo.size.width * CGFloat(tick) / CGFloat(total) - 1)
                }
            }
            .frame(maxHeight: .infinity)
        }
        .frame(height: 6)
        .accessibilityHidden(true)
    }
}

// MARK: - Forms

/// A sheet with a form in it: cancel at the left, save at the right.
struct FormSheet<Content: View>: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.hue) private var hue
    let title: String
    let canSave: Bool
    let save: () -> Void
    @ViewBuilder var content: Content

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 10) { content }
                    .foregroundStyle(Color.label1)
                    .padding(.horizontal, 16)
                    .padding(.top, 8)
                    .padding(.bottom, 32)
            }
            .scrollDismissesKeyboard(.interactively)
            .navigationTitle(title)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消", systemImage: "xmark") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("完成", systemImage: "checkmark") {
                        save()
                        dismiss()
                    }
                    .disabled(!canSave)
                }
            }
        }
        .tint(hue.ink)
        .presentationDetents([.large])
        .presentationBackground(Color.sheetFill)
    }
}

/// A field of a form: its name at the left, the control at the right.
struct FormRow<Control: View>: View {
    let label: String
    @ViewBuilder var control: Control

    init(_ label: String, @ViewBuilder control: () -> Control) {
        self.label = label
        self.control = control()
    }

    var body: some View {
        HStack(spacing: 12) {
            Text(label).font(.ui(17)).fixedSize()
            Spacer(minLength: 8)
            control
        }
        .rowCard(minHeight: 52)
    }
}

/// A line under a field that says what it will do.
struct FormHint: View {
    let text: String
    var warn = false
    init(_ text: String, warn: Bool = false) {
        self.text = text
        self.warn = warn
    }
    var body: some View {
        Text(text).font(.ui(13)).foregroundStyle(warn ? Color.warmRed : Color.label2).monospacedDigit().padding(.horizontal, 14)
    }
}

/// A big amount to type, with its currency in front.
struct AmountField: View {
    @Binding var text: String
    var code = ""
    /// What it comes to in CNY, for a foreign amount.
    var cny: Int?

    var body: some View {
        let c = Currency.of(code)
        HStack(alignment: .firstTextBaseline, spacing: 6) {
            Text(c.symbol.trimmingCharacters(in: .whitespaces)).font(.rounded(22, .semibold)).foregroundStyle(Color.label2)
            TextField(c.whole ? "0" : "0.00", text: $text)
                .font(.rounded(34))
                .monospacedDigit()
                .keyboardType(.decimalPad)
            if !code.isEmpty, let cny {
                Text("≈ " + MoneyMath.yuan(cny)).font(.rounded(15, .medium)).monospacedDigit().foregroundStyle(Color.label2).fixedSize()
            }
        }
        .rowCard(minHeight: 64)
    }
}

/// A smaller amount at the right of a row.
struct AmountInput: View {
    @Binding var text: String
    var placeholder = "0.00"
    var width: CGFloat = 120

    var body: some View {
        TextField(placeholder, text: $text)
            .font(.rounded(17, .semibold))
            .monospacedDigit()
            .keyboardType(.decimalPad)
            .multilineTextAlignment(.trailing)
            .frame(width: width)
    }
}

/// Picks an expense category: a group, or one of its subcategories.
struct CategoryMenu: View {
    @Binding var selection: String

    var body: some View {
        Menu {
            ForEach(Categories.expense) { g in
                if g.subs.isEmpty {
                    Button(g.category.label, systemImage: g.category.symbol) { selection = g.category.key }
                } else {
                    Menu {
                        Picker(g.category.label, selection: $selection) {
                            Text(g.category.label).tag(g.category.key)
                            ForEach(g.subs) { Text($0.label).tag($0.key) }
                        }
                    } label: {
                        Label(g.category.label, systemImage: g.category.symbol)
                    }
                }
            }
        } label: {
            MenuValue(Categories.fullLabel(selection))
        }
    }
}

/// CNY or one of the foreign currencies.
struct CurrencyMenu: View {
    @Binding var selection: String
    /// What choosing no foreign currency is called.
    var none = "人民币"

    var body: some View {
        Menu {
            Picker("币种", selection: $selection) {
                Text(none).tag("")
                ForEach(Currency.all) { Text("\($0.label) \($0.code)").tag($0.code) }
            }
        } label: {
            MenuValue(selection.isEmpty ? none : Currency.of(selection).label)
        }
    }
}

/// What a menu currently holds, with the chevron that says it opens.
struct MenuValue: View {
    @Environment(\.hue) private var hue
    let text: String
    init(_ text: String) { self.text = text }
    var body: some View {
        HStack(spacing: 5) {
            Text(text).font(.ui(17)).lineLimit(1)
            Image(systemName: "chevron.up.chevron.down").font(.ui(12, .semibold))
        }
        .foregroundStyle(hue.ink)
    }
}

/// A day that may be unset.
struct OptionalDay: View {
    @Environment(\.hue) private var hue
    @Binding var day: String?
    /// The day it starts from when first set.
    var initial: String
    var from: String?

    var body: some View {
        if let value = day {
            HStack(spacing: 6) {
                DatePicker(
                    "", selection: Binding(get: { Day.date(value) }, set: { day = Day.iso($0) }), in: (from.map(Day.date) ?? .distantPast)...,
                    displayedComponents: .date
                )
                .labelsHidden()
                Button("清除", systemImage: "xmark.circle.fill") { day = nil }.labelStyle(.iconOnly).foregroundStyle(Color.label3)
            }
        } else {
            Button("未设") { day = max(initial, from ?? initial) }.font(.ui(17)).foregroundStyle(hue.ink)
        }
    }
}

/// A chip that is either picked or not.
struct Chip<Label: View>: View {
    @Environment(\.hue) private var hue
    let on: Bool
    let action: () -> Void
    @ViewBuilder var label: Label

    var body: some View {
        Button(action: action) {
            label
                .font(.ui(15))
                .foregroundStyle(on ? Color.onInk : Color.label1)
                .padding(.horizontal, 12)
                .frame(height: 34)
                .background(on ? hue.ink : Color.rowFill, in: Capsule())
                .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(on ? .isSelected : [])
    }
}

extension Chip where Label == Text {
    init(_ title: String, on: Bool, action: @escaping () -> Void) {
        self.init(on: on, action: action) { Text(title) }
    }
}

/// The destructive button at the foot of a form, asking first.
struct DeleteButton: View {
    let title: String
    let question: String
    let action: () -> Void
    @State private var asking = false

    var body: some View {
        Button(title, role: .destructive) { asking = true }
            .font(.ui(17))
            .foregroundStyle(Color.warmRed)
            .frame(maxWidth: .infinity)
            .padding(.top, 10)
            .confirmationDialog(question, isPresented: $asking, titleVisibility: .visible) {
                Button("删除", role: .destructive, action: action)
            }
    }
}
