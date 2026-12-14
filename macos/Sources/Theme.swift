import Cocoa

let UI_PORT = 18922
let DASHBOARD_HEIGHT: CGFloat = 456
let TITLEBAR_HEIGHT: CGFloat = 28
let WINDOW_HEIGHT: CGFloat = DASHBOARD_HEIGHT + TITLEBAR_HEIGHT

struct NativeColors {
    let background, text, muted, panel, border, button, hover, input: NSColor
    let accent, secondary, danger, track, on, tile, badge: NSColor
    let connected, disconnected: NSColor

    static var dark: Bool { NSApp.effectiveAppearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua }
    static func rgba(_ value: UInt32, _ alpha: CGFloat) -> NSColor { rgb(value).withAlphaComponent(alpha) }
    var onInk: NSColor { Self.dark ? Self.rgb(0x291907) : .white }
    var card: NSColor { Self.dark ? Self.rgba(0x100e0d,0.85) : Self.rgba(0xffffff,0.9) }
    var buttonBorder: NSColor { Self.dark ? Self.rgba(0x5b4a3b,0.8) : Self.rgba(0x906137,0.25) }
    var hoverBorder: NSColor { Self.dark ? Self.rgba(0xffd28b,0.3) : Self.rgba(0xa86220,0.5) }
    var codeBorder: NSColor { Self.dark ? Self.rgba(0x5b4a3b,0.6) : Self.rgba(0x906137,0.15) }
    var tileBorder: NSColor { Self.dark ? Self.rgba(0x675848,0.5) : Self.rgba(0x906137,0.15) }
    var badgeBorder: NSColor { Self.dark ? Self.rgba(0xffd28b,0.2) : Self.rgba(0xa86220,0.25) }
    var badgeText: NSColor { Self.dark ? Self.rgb(0xffd28b) : Self.rgb(0x814410) }
    var toggleBorder: NSColor { Self.dark ? Self.rgb(0x5b4a3b) : Self.rgb(0xa99b8c) }
    var dot: NSColor { Self.dark ? Self.rgb(0xffd28b) : Self.rgb(0xab621b) }
    var dotGray: NSColor { Self.dark ? Self.rgb(0x766b61) : Self.rgb(0xa99b8c) }
    var dotShadow: NSColor { Self.dark ? Self.rgba(0xffd28b,0.35) : Self.rgba(0xab621b,0.4) }
    var onShadow: NSColor { on.withAlphaComponent(Self.dark ? 0.25 : 0.3) }
    var spinnerBorder: NSColor {Self.dark ? Self.rgba(0x5b4a3b,0.8):Self.rgba(0x906137,0.2)}

    static func rgb(_ value: UInt32) -> NSColor {
        NSColor(srgbRed: CGFloat((value >> 16) & 255) / 255,
                green: CGFloat((value >> 8) & 255) / 255,
                blue: CGFloat(value & 255) / 255, alpha: 1)
    }

    static var current: NativeColors {
        let dark = Self.dark
        let c: [NSColor] = dark
            ? [rgb(0x100e0d),rgb(0xfff7eb),rgb(0xbfb3a5),rgba(0x312b26,0.85),rgba(0x5b4a3b,0.5),rgba(0x312b26,0.8),rgba(0x5b4a3b,0.8),rgba(0x191512,0.8),rgb(0xffd28b),rgb(0xe69b54),rgb(0xff9486),rgb(0x312b26),rgb(0xf5ba6d),rgba(0x3e352e,0.55),rgba(0xffd28b,0.1)]
            : [rgb(0xfaf6ef),rgb(0x2a1c14),rgb(0x706052),rgba(0xf6ecdc,0.6),rgba(0x906137,0.12),rgba(0xffffff,0.9),rgba(0xf6ecdc,0.9),rgba(0xf6ecdc,0.8),rgb(0x884914),rgb(0x9e5720),rgb(0xb13527),rgb(0xe2d9cc),rgb(0x995312),rgba(0xffffff,0.9),rgba(0xa86220,0.1)]
        let high = NSWorkspace.shared.accessibilityDisplayShouldIncreaseContrast
        return NativeColors(background: c[0], text: c[1], muted: high ? c[1] : c[2], panel: c[3],
                            border: high ? c[1] : c[4], button: c[5], hover: c[6], input: c[7],
                            accent: c[8], secondary: c[9], danger: c[10], track: c[11],
                            on: c[12], tile: c[13], badge: c[14],
                            connected: high ? c[1] : rgb(dark ? 0xffd28b : 0x884914),
                            disconnected: high ? c[1] : rgb(dark ? 0xa99b8c : 0x766659))
    }
}

func withShadow(_ color: NSColor, blur: CGFloat, y: CGFloat = 0, draw: ()->Void) {
    NSGraphicsContext.saveGraphicsState()
    let shadow=NSShadow();shadow.shadowColor=color;shadow.shadowBlurRadius=blur;shadow.shadowOffset=NSSize(width:0,height:-y);shadow.set()
    draw();NSGraphicsContext.restoreGraphicsState()
}

func cssEase(_ t: Double, x1: Double = 0.42, y1: Double = 0, x2: Double = 0.58, y2: Double = 1)->Double {
    let t=max(0,min(1,t));var lo=0.0,hi=1.0
    for _ in 0..<24 {let u=(lo+hi)/2;let x=3*(1-u)*(1-u)*u*x1+3*(1-u)*u*u*x2+u*u*u;if x<t {lo=u}else{hi=u}}
    let u=(lo+hi)/2;return 3*(1-u)*(1-u)*u*y1+3*(1-u)*u*u*y2+u*u*u
}
func cssPulse(_ time: Double)->CGFloat {
    let phase=time.truncatingRemainder(dividingBy:2)
    return CGFloat(phase<1 ? 1-0.5*cssEase(phase) : 0.5+0.5*cssEase(phase-1))
}
func disconnectFillAlpha(_ progress:CGFloat)->CGFloat {0.055*progress}
func disconnectBorderAlpha(_ progress:CGFloat)->CGFloat {0.24+0.36*progress}
func nextThemeMode(currentDark:Bool,systemDark:Bool)->String {
    let nextDark = !currentDark
    return nextDark==systemDark ? "system":nextDark ? "dark":"light"
}

func rounded(_ rect: NSRect, radius: CGFloat, fill: NSColor, border: NSColor) {
    let path = NSBezierPath(roundedRect: rect.insetBy(dx: 0.5, dy: 0.5), xRadius: radius, yRadius: radius)
    fill.setFill()
    path.fill()
    border.setStroke()
    path.lineWidth = 1
    path.stroke()
}

func nativeText(_ text: String, in rect: NSRect, font: NSFont, color: NSColor,
                alignment: NSTextAlignment = .left, wrap: Bool = false, lineHeight: CGFloat? = nil) {
    let paragraph = NSMutableParagraphStyle()
    paragraph.alignment = alignment
    paragraph.lineBreakMode = wrap ? .byWordWrapping:.byTruncatingTail
    if let lineHeight {paragraph.minimumLineHeight=lineHeight;paragraph.maximumLineHeight=lineHeight}
    var attributes:[NSAttributedString.Key:Any]=[.font:font,.foregroundColor:color,.paragraphStyle:paragraph]
    if let lineHeight {attributes[.baselineOffset]=(lineHeight-floor(font.ascender-font.descender))/2}
    (text as NSString).draw(in:rect,withAttributes:attributes)
}

func gradientText(_ text: String, in rect: NSRect, font: NSFont, centered: Bool = false, spacing: CGFloat = 0) {
    let colors = NativeColors.current
    let mask = NSImage(size: rect.size, flipped: true) { box in
        let paragraph = NSMutableParagraphStyle()
        paragraph.alignment = centered ? .center : .left
        var attributes: [NSAttributedString.Key:Any] = [.font:font,.foregroundColor:NSColor.white,.paragraphStyle:paragraph]
        if spacing != 0 {attributes[.kern]=spacing}
        (text as NSString).draw(in:box,withAttributes:attributes)
        return true
    }
    let image = NSImage(size: rect.size, flipped: true) { box in
        let ctx=NSGraphicsContext.current!.cgContext
        mask.draw(in:box,from:.zero,operation:.sourceOver,fraction:1)
        ctx.setBlendMode(.sourceIn)
        let gradient=CGGradient(colorsSpace:CGColorSpace(name:CGColorSpace.sRGB),colors:[colors.accent.cgColor,colors.secondary.cgColor] as CFArray,locations:[0,1])!
        let length=(box.width+box.height)/4
        ctx.drawLinearGradient(gradient,start:CGPoint(x:box.midX-length,y:box.midY-length),end:CGPoint(x:box.midX+length,y:box.midY+length),options:[.drawsBeforeStartLocation,.drawsAfterEndLocation])
        return true
    }
    image.draw(in: rect, from: .zero, operation: .sourceOver, fraction: 1, respectFlipped: false, hints: nil)
}

// Static labels own exactly one drawing path. A selectable NSTextField would
// install AppKit's field editor on top of this custom text, drawing it twice.
