// The 暖光 palette (design/i-ios-warm.html): one warm family per module. Each
// has four gradient stops from the top of the screen down, an ink for accents
// on the panel, and a soft fill for icon tiles.
import SwiftUI
import UIKit

enum Hue: Hashable {
    case journal, notes, todo, ledger, misc

    private struct Shades {
        let stops: [UInt32]
        let ink: UInt32
        let soft: UIColor
    }

    private var light: Shades {
        switch self {
        case .journal: Shades(stops: [0x6f3c2c, 0xb9674f, 0xe7a48b, 0xfbeae1], ink: 0x8a4632, soft: UIColor(hex: 0xf8dccf))
        case .notes: Shades(stops: [0x4d453e, 0x867a6f, 0xc9bfb4, 0xf4f0eb], ink: 0x5c5148, soft: UIColor(hex: 0xebe4dc))
        case .todo: Shades(stops: [0x68491a, 0xb3883a, 0xe3c588, 0xfaf2e0], ink: 0x7a5a22, soft: UIColor(hex: 0xf3e6c6))
        case .ledger: Shades(stops: [0x5c2b37, 0xa55968, 0xdea4ad, 0xf9eaec], ink: 0x7a3a48, soft: UIColor(hex: 0xf5dadf))
        case .misc: Shades(stops: [0x3b3735, 0x6d6661, 0xbcb5ae, 0xf3f0ec], ink: 0x4b4541, soft: UIColor(hex: 0xe9e4de))
        }
    }

    private var dark: Shades {
        switch self {
        case .journal: Shades(stops: [0x4c281d, 0x6f3c2c, 0x2b1b16, 0x141110], ink: 0xeba588, soft: UIColor(hex: 0xeba588, alpha: 0.16))
        case .notes: Shades(stops: [0x36302b, 0x584f47, 0x25211e, 0x121110], ink: 0xd3c8bc, soft: UIColor(hex: 0xd3c8bc, alpha: 0.14))
        case .todo: Shades(stops: [0x463111, 0x6f531f, 0x2a2114, 0x13110d], ink: 0xe6c682, soft: UIColor(hex: 0xe6c682, alpha: 0.15))
        case .ledger: Shades(stops: [0x3f1d26, 0x6a3441, 0x2a181c, 0x141011], ink: 0xe9a7b3, soft: UIColor(hex: 0xe9a7b3, alpha: 0.15))
        case .misc: Shades(stops: [0x2c2927, 0x4a4541, 0x211f1e, 0x111010], ink: 0xcfc8c1, soft: UIColor(hex: 0xcfc8c1, alpha: 0.14))
        }
    }

    /// Gradient stop `i` (0 top … 3 bottom).
    func stop(_ i: Int) -> Color {
        let (l, d) = (light.stops[i], dark.stops[i])
        return Color(light: UIColor(hex: l), dark: UIColor(hex: d))
    }

    var ink: Color { Color(uiColor: uiInk) }
    /// The ink for UIKit views (the note editor's text).
    var uiInk: UIColor { .dynamic(light: UIColor(hex: light.ink), dark: UIColor(hex: dark.ink)) }
    var soft: Color { Color(light: light.soft, dark: dark.soft) }

    /// Home pages give the gradient the upper half; pushed pages keep a band.
    func gradient(compact: Bool) -> LinearGradient {
        let at: [CGFloat] = compact ? [0, 0.12, 0.22, 0.34] : [0, 0.38, 0.56, 0.72]
        return LinearGradient(
            stops: (0..<4).map { .init(color: stop($0), location: at[$0]) },
            startPoint: .top, endPoint: .bottom)
    }
}

extension EnvironmentValues {
    /// The module a view belongs to; set once per tab.
    @Entry var hue: Hue = .journal
}

extension UIColor {
    convenience init(hex: UInt32, alpha: CGFloat = 1) {
        self.init(
            red: CGFloat((hex >> 16) & 0xff) / 255, green: CGFloat((hex >> 8) & 0xff) / 255,
            blue: CGFloat(hex & 0xff) / 255, alpha: alpha)
    }

    /// One colour per appearance. Colours are resolved while rendering, which
    /// is not always on the main thread: the provider must not be tied to the
    /// main actor.
    nonisolated static func dynamic(light: UIColor, dark: UIColor) -> UIColor {
        UIColor { @Sendable traits in traits.userInterfaceStyle == .dark ? dark : light }
    }

    // The panel's text and fills, for UIKit views.
    static let label1 = dynamic(light: UIColor(hex: 0x1f1c1a), dark: UIColor(hex: 0xf1ece6))
    static let label2 = dynamic(light: UIColor(hex: 0x2d2622, alpha: 0.62), dark: UIColor(hex: 0xf1ece6, alpha: 0.62))
    static let label3 = dynamic(light: UIColor(hex: 0x2d2622, alpha: 0.32), dark: UIColor(hex: 0xf1ece6, alpha: 0.3))
    static let quietFill = dynamic(light: UIColor(hex: 0x3c2d28, alpha: 0.07), dark: UIColor(white: 1, alpha: 0.08))
}

extension Color {
    nonisolated init(light: UIColor, dark: UIColor) {
        self.init(uiColor: .dynamic(light: light, dark: dark))
    }

    // Text and fills on the panel.
    static let label1 = Color(uiColor: .label1)
    static let label2 = Color(uiColor: .label2)
    static let label3 = Color(uiColor: .label3)
    static let hairline = Color(light: UIColor(hex: 0x2d2622, alpha: 0.1), dark: UIColor(hex: 0xf1ece6, alpha: 0.1))
    /// A row's own card.
    static let rowFill = Color(light: UIColor(white: 1, alpha: 0.9), dark: UIColor(white: 1, alpha: 0.09))
    /// Quiet controls: segmented track, chips.
    static let quietFill = Color(uiColor: .quietFill)
    /// Text on an ink-filled control.
    static let onInk = Color(light: .white, dark: UIColor(hex: 0x17140f))
    static let warmRed = Color(light: UIColor(hex: 0xd2452f), dark: UIColor(hex: 0xf07a66))
    static let sheetFill = Color(light: UIColor(hex: 0xf6f2ee), dark: UIColor(hex: 0x1f1d1c))
}

extension Font {
    /// The system face at about `size` points at the default text size,
    /// following the reader's text size setting: each size stands for the
    /// text style that has it (17 body, 15 subheadline, 13 footnote...).
    static func ui(_ size: CGFloat, _ weight: Font.Weight = .regular, design: Font.Design = .default) -> Font {
        // Display figures and page titles are big already and stay as drawn.
        if size >= 30 { return .system(size: size, weight: weight, design: design) }
        return .system(textStyle(size), design: design, weight: weight)
    }

    /// SF Pro Rounded, for titles and numerals.
    static func rounded(_ size: CGFloat, _ weight: Font.Weight = .heavy) -> Font {
        ui(size, weight, design: .rounded)
    }

    /// The text style whose default size is nearest `size`.
    static func textStyle(_ size: CGFloat) -> Font.TextStyle {
        switch size {
        case ..<11.5: .caption2
        case ..<12.5: .caption
        case ..<14.5: .footnote
        case ..<15.5: .subheadline
        case ..<16.5: .callout
        case ..<18.5: .body
        case ..<21: .title3
        case ..<25: .title2
        case ..<31: .title
        default: .largeTitle
        }
    }
}
