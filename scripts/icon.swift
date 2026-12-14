import CoreGraphics
import Foundation
import ImageIO
import UniformTypeIdentifiers

let space = CGColorSpace(name: CGColorSpace.sRGB)!

func color(_ hex: UInt32) -> CGColor {
    CGColor(srgbRed: CGFloat((hex >> 16) & 0xff) / 255, green: CGFloat((hex >> 8) & 0xff) / 255, blue: CGFloat(hex & 0xff) / 255, alpha: 1)
}

func drawIcon(_ ctx: CGContext, mask: CGImage) {
    let tile = CGPath(roundedRect: CGRect(x: 100, y: 100, width: 824, height: 824), cornerWidth: 186, cornerHeight: 186, transform: nil)
    ctx.saveGState()
    ctx.setShadow(offset: CGSize(width: 0, height: -8), blur: 20, color: CGColor(gray: 0, alpha: 0.18))
    ctx.addPath(tile)
    ctx.setFillColor(color(0xF4F5F8))
    ctx.fillPath()
    ctx.restoreGState()

    ctx.saveGState()
    ctx.addPath(tile)
    ctx.clip()
    let paper = CGGradient(colorsSpace: space, colors: [color(0xFFFFFF), color(0xEDEFF3)] as CFArray, locations: nil)!
    ctx.drawLinearGradient(paper, start: CGPoint(x: 512, y: 924), end: CGPoint(x: 512, y: 100), options: [])
    ctx.restoreGState()

    let scale = 640 / CGFloat(max(mask.width, mask.height))
    let width = CGFloat(mask.width) * scale, height = CGFloat(mask.height) * scale
    let frame = CGRect(x: 512 - width / 2, y: 508 - height / 2, width: width, height: height)
    ctx.saveGState()
    ctx.interpolationQuality = .high
    ctx.clip(to: frame, mask: mask)
    ctx.setFillColor(color(0x111111))
    ctx.fill(frame)
    ctx.restoreGState()
}

func drawTray(_ ctx: CGContext, mask: CGImage, pixels: Int) {
    let side = CGFloat(pixels) * 0.9
    let scale = side / CGFloat(max(mask.width, mask.height))
    let width = CGFloat(mask.width) * scale, height = CGFloat(mask.height) * scale
    let frame = CGRect(x: (CGFloat(pixels) - width) / 2, y: (CGFloat(pixels) - height) / 2, width: width, height: height)
    ctx.interpolationQuality = .high
    ctx.clip(to: frame, mask: mask)
    ctx.setFillColor(CGColor(gray: 0, alpha: 1))
    ctx.fill(frame)
}

func write(_ ctx: CGContext, to url: URL) throws {
    guard let image = ctx.makeImage(), let dest = CGImageDestinationCreateWithURL(url as CFURL, UTType.png.identifier as CFString, 1, nil) else {
        throw NSError(domain: "icon", code: 2)
    }
    CGImageDestinationAddImage(dest, image, nil)
    guard CGImageDestinationFinalize(dest) else { throw NSError(domain: "icon", code: 3) }
}

func canvas(_ pixels: Int) throws -> CGContext {
    guard let ctx = CGContext(data: nil, width: pixels, height: pixels, bitsPerComponent: 8, bytesPerRow: 0, space: space, bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else {
        throw NSError(domain: "icon", code: 1)
    }
    return ctx
}

func render(_ pixels: Int, mask: CGImage, to url: URL) throws {
    let ctx = try canvas(pixels)
    ctx.interpolationQuality = .high
    ctx.scaleBy(x: CGFloat(pixels) / 1024, y: CGFloat(pixels) / 1024)
    drawIcon(ctx, mask: mask)
    try write(ctx, to: url)
}

let arguments = CommandLine.arguments
guard arguments.count == 4,
      let source = CGImageSourceCreateWithURL(URL(fileURLWithPath: arguments[1]) as CFURL, nil),
      let mask = CGImageSourceCreateImageAtIndex(source, 0, nil) else {
    FileHandle.standardError.write("usage: icon.swift <mask.png> <out.iconset> <tray.png>\n".data(using: .utf8)!)
    exit(2)
}
let out = URL(fileURLWithPath: arguments[2], isDirectory: true)
try FileManager.default.createDirectory(at: out, withIntermediateDirectories: true)
for points in [16, 32, 128, 256, 512] {
    try render(points, mask: mask, to: out.appendingPathComponent("icon_\(points)x\(points).png"))
    try render(points * 2, mask: mask, to: out.appendingPathComponent("icon_\(points)x\(points)@2x.png"))
}
let tray = try canvas(64)
drawTray(tray, mask: mask, pixels: 64)
try write(tray, to: URL(fileURLWithPath: arguments[3]))
