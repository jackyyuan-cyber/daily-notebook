// The parts every screen is built from: the gradient page with a frosted
// panel in its lower half that pulls up over the top, rows that are each their
// own card, icon tiles and rounded numerals.
import SwiftUI

/// A page: `hero` sits on the gradient in white, `content` scrolls inside the
/// panel below it. Pulling the panel up covers the hero, and `summary` takes
/// its place: one line that says the same in short.
struct WarmScreen<Hero: View, Summary: View, Content: View>: View {
    @Environment(\.hue) private var hue
    private let compact: Bool
    /// Nothing above the panel to pull it over.
    private let fixed: Bool
    private let hero: Hero
    private let summary: Summary
    private let content: Content

    init(compact: Bool = false, @ViewBuilder hero: () -> Hero, @ViewBuilder summary: () -> Summary, @ViewBuilder content: () -> Content) {
        self.init(compact: compact, fixed: false, hero: hero(), summary: summary(), content: content())
    }

    private init(compact: Bool, fixed: Bool, hero: Hero, summary: Summary, content: Content) {
        self.compact = compact
        self.fixed = fixed
        self.hero = hero
        self.summary = summary
        self.content = content
    }

    var body: some View {
        Group {
            if fixed {
                Panel { content }
            } else {
                RisingPanel(hero: onGradient(hero), summary: onGradient(summaryLine)) { content }
            }
        }
        .background { hue.gradient(compact: compact).ignoresSafeArea() }
        .toolbarColorScheme(.dark, for: .navigationBar)
        .toolbarBackground(.hidden, for: .navigationBar)
        .navigationBarTitleDisplayMode(.inline)
    }

    private var summaryLine: some View {
        summary
            .font(.system(size: 15))
            .lineLimit(1)
            .padding(.horizontal, 24)
            .padding(.top, 2)
            .padding(.bottom, 4)
            .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func onGradient(_ view: some View) -> some View {
        view.foregroundStyle(.white).environment(\.colorScheme, .dark)
    }
}

extension WarmScreen where Summary == EmptyView {
    /// A hero that simply gives way when the panel comes up.
    init(compact: Bool = false, @ViewBuilder hero: () -> Hero, @ViewBuilder content: () -> Content) {
        self.init(compact: compact, fixed: false, hero: hero(), summary: EmptyView(), content: content())
    }
}

extension WarmScreen where Hero == EmptyView, Summary == EmptyView {
    /// A pushed page: only a band of gradient above the panel.
    init(@ViewBuilder content: () -> Content) {
        self.init(compact: true, fixed: true, hero: EmptyView(), summary: EmptyView(), content: content())
    }
}

private let panelShape = UnevenRoundedRectangle(topLeadingRadius: 40, topTrailingRadius: 40, style: .continuous)

/// The panel of a page with nothing above it: it fills the page and its
/// content scrolls inside.
struct Panel<Content: View>: View {
    @ViewBuilder var content: Content

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 8) { content }
                .padding(.horizontal, 14)
                .padding(.top, 26)
                .padding(.bottom, 24)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        .scrollDismissesKeyboard(.interactively)
        .mask { panelShape.ignoresSafeArea(edges: .bottom) }
        .background { PanelBackground().ignoresSafeArea(edges: .bottom) }
        .padding(.horizontal, 10)
        .padding(.top, 8)
    }
}

/// The frosted sheet itself.
private struct PanelBackground: View {
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let dark = scheme == .dark
        ZStack {
            panelShape.fill(.ultraThinMaterial)
            panelShape.fill(
                LinearGradient(
                    colors: [.white.opacity(dark ? 0.09 : 0.5), .white.opacity(dark ? 0.04 : 0.86)],
                    startPoint: .top, endPoint: UnitPoint(x: 0.5, y: 0.3)))
            panelShape.stroke(
                LinearGradient(
                    colors: [.white.opacity(dark ? 0.14 : 0.85), .clear],
                    startPoint: .top, endPoint: UnitPoint(x: 0.5, y: 0.12)),
                lineWidth: 1)
        }
        .shadow(color: .black.opacity(0.08), radius: 17, y: -12)
    }
}

/// A hero with the panel under it, all one scrolling page: scrolling up brings
/// the panel over the hero until it rests under the summary, and only then do
/// the rows move inside it. Letting go in between settles at either end.
private struct RisingPanel<Hero: View, Summary: View, Content: View>: View {
    let hero: Hero
    let summary: Summary
    @ViewBuilder var content: Content
    /// Heights of what is above the panel when it is down, and when it is up.
    @State private var tall: CGFloat = 0
    @State private var short: CGFloat = 0
    @State private var raised = false
    @State private var position = ScrollPosition(edge: .top)

    /// The gap between the panel and what is above it.
    private let gap: CGFloat = 8
    /// The empty top of the panel, where the grabber is.
    private let lip: CGFloat = 26

    var body: some View {
        // How far the panel moves between its two resting places.
        let travel = max(0, tall - short)
        // Where the panel stops, measured from the top of the scroll view.
        let stop = short + gap
        GeometryReader { page in
            ScrollView {
                VStack(spacing: 0) {
                    ZStack(alignment: .top) {
                        // The hero stays where it is and the panel closes over
                        // it; the summary fades in as the hero fades out, so a
                        // line they share seems to stay.
                        hero
                            .visualEffect { view, geo in
                                let up = max(0, -geo.frame(in: .scrollView).minY)
                                return view.offset(y: up).opacity(travel > 0 ? 1 - min(1, up / (travel * 0.6)) : 1)
                            }
                            .clipped()
                            .allowsHitTesting(!raised)
                            .accessibilityHidden(raised)
                        VStack(spacing: 0) { summary }
                            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { short = $0 }
                            .visualEffect { view, geo in
                                let up = max(0, -geo.frame(in: .scrollView).minY)
                                return view.offset(y: up).opacity(travel > 0 ? min(1, up / (travel * 0.6)) : 1)
                            }
                            .allowsHitTesting(false)
                            .accessibilityHidden(!raised && travel > 0)
                    }
                    .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { tall = $0 }

                    VStack(alignment: .leading, spacing: 8) { content }
                        .padding(.horizontal, 14)
                        .padding(.top, lip)
                        .padding(.bottom, 24)
                        .frame(maxWidth: .infinity, minHeight: max(0, page.size.height - stop), alignment: .topLeading)
                        // The sheet and the edge that clips the rows stop at
                        // `stop` while the rows scroll on.
                        .mask(alignment: .top) {
                            panelShape.frame(height: page.size.height + 240).visualEffect { view, geo in
                                view.offset(y: max(0, stop - geo.frame(in: .scrollView).minY))
                            }
                        }
                        .background(alignment: .top) {
                            PanelBackground().frame(height: page.size.height + 240).visualEffect { view, geo in
                                view.offset(y: max(0, stop - geo.frame(in: .scrollView).minY))
                            }
                        }
                        .overlay(alignment: .top) {
                            if travel > 0 {
                                // The grabber says the panel can be pulled, and a tap on it does the same.
                                Capsule().fill(Color.label3).frame(width: 36, height: 5).padding(.top, 6)
                                    .visualEffect { view, geo in
                                        view.offset(y: max(0, stop - geo.frame(in: .scrollView).minY))
                                    }
                                    .accessibilityHidden(true)
                            }
                        }
                        .overlay(alignment: .top) {
                            if travel > 0, !raised {
                                Button("收起顶部") { move(to: travel) }
                                    .buttonStyle(GrabberArea(height: lip))
                            }
                        }
                        .padding(.horizontal, 10)
                        .padding(.top, gap)
                }
            }
            .scrollPosition($position)
            .scrollTargetBehavior(PanelSnap(travel: travel))
            .scrollIndicators(.hidden)
            .scrollDismissesKeyboard(.interactively)
            .onScrollGeometryChange(for: Bool.self) { travel > 0 && $0.contentOffset.y + $0.contentInsets.top > travel / 2 } action: { _, up in
                raised = up
            }
            // Kept a hair off the navigation bar: a scroll view that reaches
            // it runs on underneath, and the bar restyles its buttons for it.
            .padding(.top, 1)
            // While the panel is up, rows pass unseen under what is above it:
            // a tap there brings the hero back instead of reaching them.
            .overlay(alignment: .top) {
                if raised {
                    Button("展开顶部") { move(to: 0) }
                        .buttonStyle(GrabberArea(height: stop + lip))
                }
            }
        }
    }

    private func move(to y: CGFloat) {
        withAnimation(.snappy) { position.scrollTo(y: y) }
    }
}

/// An unseen button across the top of the panel.
private struct GrabberArea: ButtonStyle {
    let height: CGFloat

    func makeBody(configuration: Configuration) -> some View {
        Color.clear.frame(maxWidth: .infinity).frame(height: height).contentShape(Rectangle())
    }
}

/// Settles a scroll that would end with the panel part of the way up.
private nonisolated struct PanelSnap: ScrollTargetBehavior {
    let travel: CGFloat

    func updateTarget(_ target: inout ScrollTarget, context: TargetContext) {
        let y = target.rect.minY
        guard travel > 0, y > 0, y < travel else { return }
        let up = context.velocity.dy == 0 ? y > travel / 2 : context.velocity.dy > 0
        target.rect.origin.y = up ? travel : 0
    }
}

/// A group heading inside the panel, with an optional count at the right.
struct PanelLabel: View {
    let title: String
    var trailing: String?

    init(_ title: String, trailing: String? = nil) {
        self.title = title
        self.trailing = trailing
    }

    var body: some View {
        HStack(alignment: .firstTextBaseline) {
            Text(title).font(.system(size: 15, weight: .semibold)).foregroundStyle(Color.label1)
            Spacer()
            if let trailing {
                Text(trailing).font(.system(size: 13)).foregroundStyle(Color.label2).monospacedDigit()
            }
        }
        .padding(.horizontal, 6)
        .padding(.top, 6)
    }
}

/// One line saying a list is empty.
struct EmptyHint: View {
    let text: String
    init(_ text: String) { self.text = text }
    var body: some View {
        Text(text)
            .font(.system(size: 15))
            .foregroundStyle(Color.label2)
            .frame(maxWidth: .infinity)
            .padding(.vertical, 28)
    }
}

extension View {
    /// Makes a row its own rounded card.
    func rowCard(minHeight: CGFloat = 56) -> some View {
        padding(.horizontal, 14)
            .padding(.vertical, 8)
            .frame(maxWidth: .infinity, minHeight: minHeight, alignment: .leading)
            .background(Color.rowFill, in: RoundedRectangle(cornerRadius: 20, style: .continuous))
            .contentShape(RoundedRectangle(cornerRadius: 20, style: .continuous))
    }

    /// The page title: rounded, white, at the leading edge of the bar.
    func warmTitle<Title: View>(@ViewBuilder _ title: () -> Title) -> some View {
        toolbar {
            ToolbarItem(placement: .topBarLeading) {
                title()
                    .font(.rounded(30))
                    .foregroundStyle(.white)
                    .fixedSize()
            }
            .sharedBackgroundVisibility(.hidden)
        }
    }

    func warmTitle(_ title: String) -> some View {
        warmTitle { Text(title) }
    }
}

/// An SF Symbol on a soft tile in the module's colour.
struct IconTile: View {
    @Environment(\.hue) private var hue
    let symbol: String
    var body: some View {
        Image(systemName: symbol)
            .font(.system(size: 16, weight: .medium))
            .foregroundStyle(hue.ink)
            .frame(width: 36, height: 36)
            .background(hue.soft, in: RoundedRectangle(cornerRadius: 11, style: .continuous))
    }
}

/// The round checkbox of todos and task lists.
struct CheckCircle: View {
    @Environment(\.hue) private var hue
    let on: Bool
    var size: CGFloat = 24
    var body: some View {
        ZStack {
            if on {
                Circle().fill(hue.ink)
                Image(systemName: "checkmark").font(.system(size: size * 0.5, weight: .bold)).foregroundStyle(Color.onInk)
            } else {
                Circle().strokeBorder(Color.label3, lineWidth: 1.75)
            }
        }
        .frame(width: size, height: size)
    }
}

/// An amount in rounded numerals; the currency sign and the cents are smaller.
struct Money: View {
    let cents: Int
    var size: CGFloat = 17
    var weight: Font.Weight = .heavy
    /// "¥" before the number.
    var symbol = false
    /// A leading minus for negative amounts ("−28.00").
    var signed = false
    /// How much smaller the sign and cents are.
    var small: CGFloat = 0.72

    var body: some View {
        let parts = Self.parts(cents)
        let minor = Font.rounded(size * small, .semibold)
        let lead = (signed && cents < 0 ? "−" : "")
        Text("\(Text(lead))\(Text(symbol ? "¥" : "").font(minor))\(Text(parts.whole))\(Text(parts.cents).font(minor))")
            .font(.rounded(size, weight))
            .monospacedDigit()
            .lineLimit(1)
            .fixedSize()
    }

    static func parts(_ cents: Int) -> (whole: String, cents: String) {
        let abs = Swift.abs(cents)
        let whole = (abs / 100).formatted(.number.grouping(.automatic).locale(Locale(identifier: "en_US")))
        return (whole, String(format: ".%02d", abs % 100))
    }

    /// "1,234.50", for running text.
    static func plain(_ cents: Int) -> String {
        let p = parts(cents)
        return (cents < 0 ? "−" : "") + p.whole + p.cents
    }
}

/// A translucent card on the gradient: past days of the journal, pinned notes.
struct GlassCard<Content: View>: View {
    @Environment(\.hue) private var hue
    @ViewBuilder var content: Content
    var body: some View {
        content
            .padding(.horizontal, 14)
            .padding(.vertical, 12)
            .background {
                let shape = RoundedRectangle(cornerRadius: 22, style: .continuous)
                shape.fill(hue.stop(0).opacity(0.34))
                shape.strokeBorder(
                    LinearGradient(colors: [.white.opacity(0.28), .white.opacity(0.08)], startPoint: .top, endPoint: UnitPoint(x: 0.5, y: 0.3)),
                    lineWidth: 1)
            }
            .contentShape(RoundedRectangle(cornerRadius: 22, style: .continuous))
    }
}

/// A capsule segmented control with optional counts.
struct WarmSegments<Value: Hashable>: View {
    @Binding var selection: Value
    let items: [(value: Value, title: String, count: Int?)]

    var body: some View {
        HStack(spacing: 0) {
            ForEach(items, id: \.value) { item in
                let on = item.value == selection
                Button {
                    withAnimation(.snappy(duration: 0.2)) { selection = item.value }
                } label: {
                    HStack(spacing: 5) {
                        Text(item.title).font(.system(size: 15, weight: .medium)).foregroundStyle(Color.label1)
                        if let n = item.count, n > 0 {
                            Text("\(n)").font(.rounded(13, .semibold)).foregroundStyle(Color.label2)
                        }
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background {
                        if on { Capsule().fill(Color.rowFill).shadow(color: .black.opacity(0.1), radius: 2, y: 1) }
                    }
                    .contentShape(Capsule())
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(on ? .isSelected : [])
            }
        }
        .padding(2)
        .frame(height: 36)
        .background(Color.quietFill, in: Capsule())
    }
}

/// Lays chips out in rows, wrapping at the available width. Layout may run
/// off the main thread, so this is not tied to the main actor.
nonisolated struct FlowLayout: Layout {
    var spacing: CGFloat = 8

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        arrange(proposal.width ?? .infinity, subviews).size
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for (view, at) in zip(subviews, arrange(bounds.width, subviews).points) {
            view.place(at: CGPoint(x: bounds.minX + at.x, y: bounds.minY + at.y), proposal: .unspecified)
        }
    }

    private func arrange(_ width: CGFloat, _ subviews: Subviews) -> (points: [CGPoint], size: CGSize) {
        var points: [CGPoint] = []
        var (x, y, rowHeight, widest): (CGFloat, CGFloat, CGFloat, CGFloat) = (0, 0, 0, 0)
        for view in subviews {
            let s = view.sizeThatFits(.unspecified)
            if x > 0, x + s.width > width {
                x = 0
                y += rowHeight + spacing
                rowHeight = 0
            }
            points.append(CGPoint(x: x, y: y))
            x += s.width + spacing
            rowHeight = max(rowHeight, s.height)
            widest = max(widest, x - spacing)
        }
        return (points, CGSize(width: widest, height: y + rowHeight))
    }
}
