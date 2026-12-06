// Draws the iOS app icon: the Mac app's ring (resources/icon.png) on the
// 暖光 journal gradient, full bleed, in the three looks iOS asks for (light,
// dark, tinted). Run after changing it:
//
//   swift ios/tools/icon.swift
import AppKit
import CoreGraphics

let size = 1024
let here = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
let out = here.appendingPathComponent("../DailyNotebook/Assets.xcassets/AppIcon.appiconset").standardized

func color(_ hex: UInt32, _ alpha: CGFloat = 1) -> CGColor {
    CGColor(
        srgbRed: CGFloat((hex >> 16) & 0xff) / 255, green: CGFloat((hex >> 8) & 0xff) / 255, blue: CGFloat(hex & 0xff) / 255, alpha: alpha)
}

/// The ring: as wide as 3/5 of the icon, the stroke a fifth of that.
func ring(_ ctx: CGContext) {
    let outer: CGFloat = 600
    let stroke: CGFloat = 116
    let r = (outer - stroke) / 2
    ctx.setLineWidth(stroke)
    ctx.addEllipse(in: CGRect(x: 512 - r, y: 512 - r, width: 2 * r, height: 2 * r))
    ctx.strokePath()
}

func draw(_ name: String, opaque: Bool, _ body: (CGContext) -> Void) throws {
    let ctx = CGContext(
        data: nil, width: size, height: size, bitsPerComponent: 8, bytesPerRow: 0, space: CGColorSpace(name: CGColorSpace.sRGB)!,
        bitmapInfo: opaque ? CGImageAlphaInfo.noneSkipLast.rawValue : CGImageAlphaInfo.premultipliedLast.rawValue)!
    body(ctx)
    let rep = NSBitmapImageRep(cgImage: ctx.makeImage()!)
    try rep.representation(using: .png, properties: [:])!.write(to: out.appendingPathComponent(name))
}

/// A diagonal gradient from the top left down to the bottom right.
func gradient(_ ctx: CGContext, _ stops: [UInt32]) {
    let g = CGGradient(
        colorsSpace: CGColorSpace(name: CGColorSpace.sRGB), colors: stops.map { color($0) } as CFArray,
        locations: stops.indices.map { CGFloat($0) / CGFloat(stops.count - 1) })!
    // CoreGraphics counts y from the bottom.
    ctx.drawLinearGradient(g, start: CGPoint(x: 0, y: size), end: CGPoint(x: size, y: 0), options: [.drawsBeforeStartLocation, .drawsAfterEndLocation])
}

// Light: the journal's gradient, a white ring.
try draw("icon.png", opaque: true) { ctx in
    gradient(ctx, [0x6f3c2c, 0xb9674f, 0xe7a48b])
    ctx.setStrokeColor(color(0xffffff))
    ring(ctx)
}

// Dark: the journal's night gradient, the ring in its ink.
try draw("icon-dark.png", opaque: true) { ctx in
    gradient(ctx, [0x4c281d, 0x2b1b16, 0x141110])
    ctx.setStrokeColor(color(0xeba588))
    ring(ctx)
}

// Tinted: a grey ring on nothing; iOS lays the tint over it.
try draw("icon-tinted.png", opaque: false) { ctx in
    ctx.setStrokeColor(color(0xffffff))
    ring(ctx)
}

let contents = """
    {
      "images" : [
        { "filename" : "icon.png", "idiom" : "universal", "platform" : "ios", "size" : "1024x1024" },
        {
          "appearances" : [ { "appearance" : "luminosity", "value" : "dark" } ],
          "filename" : "icon-dark.png", "idiom" : "universal", "platform" : "ios", "size" : "1024x1024"
        },
        {
          "appearances" : [ { "appearance" : "luminosity", "value" : "tinted" } ],
          "filename" : "icon-tinted.png", "idiom" : "universal", "platform" : "ios", "size" : "1024x1024"
        }
      ],
      "info" : { "author" : "xcode", "version" : 1 }
    }

    """
try contents.write(to: out.appendingPathComponent("Contents.json"), atomically: true, encoding: .utf8)
print("wrote", out.path)
