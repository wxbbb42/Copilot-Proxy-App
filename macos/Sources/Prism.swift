import Cocoa

// The same trajectories are used to trace the static filaments in scripts/brand.py.
enum Prism {
    static func portal(_ view: String) -> Bool {
        ["idle", "token", "starting"].contains(view)
    }

    static let mark = NSRect(x: 28, y: 21, width: 26, height: 26)

    static func point(_ t: Double, lane: Double) -> CGPoint {
        CGPoint(x: 200 + lane * (6 + 252*t*t), y: 99 + 128*t)
    }

    static func draw(_ owner: AppDelegate) {
        let dark = NativeColors.dark
        let colors = NativeColors.current
        let offset: CGFloat = owner.currentView == "idle" ? 36 : 0
        let box = NSRect(x: 0, y: offset, width: 400, height: 240)
        let large = portal(owner.currentView)
        if large && !owner.increaseContrastRequested {
            owner.drawArtwork(dark ? "portal-dark" : "portal-light", in: box, tint: nil)
        }
        if owner.increaseContrastRequested {
            owner.drawArtwork("bifrost-template", in: mark, tint: colors.text)
            return
        }
        owner.drawArtwork("bifrost-template", in: mark, tint: colors.accent)
        guard !NSWorkspace.shared.accessibilityDisplayShouldReduceMotion, !owner.dither.isHidden else { return }
        if !large {
            if owner.currentView == "connected" && owner.dither.active {
                shimmer(owner)
            }
            return
        }
        guard owner.dither.portal else { return }
        let ink = dark ? NSColor.white : colors.accent
        let ctx = NSGraphicsContext.current!.cgContext
        ctx.saveGState()
        defer { ctx.restoreGState() }
        ctx.clip(to: box)
        ctx.translateBy(x: 0, y: offset)
        ctx.setLineCap(.round)
        ctx.setLineWidth(1.25)
        ctx.setShadow(offset: .zero, blur: 4, color: ink.cgColor)
        for (index, lane) in [-0.77, 0.32, -0.25, 0.84, 0.04].enumerated() {
            let cycle = (owner.dither.phase / 3.6 + Double(index) * 0.39).truncatingRemainder(dividingBy: 1)
            let head = 0.95 - cycle*1.45
            for j in 0..<20 {
                let t = head + Double(j)*0.007
                guard t > 0 && t < 0.95 else { continue }
                let pt = point(t,lane:lane)
                let fade = min(1, t*15, (0.95-t)*7, pt.y/10, (box.height-pt.y)/10)
                guard fade > 0 else { continue }
                ctx.setStrokeColor(ink.withAlphaComponent(fade * pow(1-Double(j)/20, 2)).cgColor)
                ctx.move(to: pt)
                ctx.addLine(to: point(t+0.007,lane:lane))
                ctx.strokePath()
            }
        }
    }

    // A narrow highlight passes through the mark once per cycle. Clip it to
    // the alpha mask so the wordmark and toolbar never change brightness.
    static func shimmer(_ owner: AppDelegate) {
        let t = owner.dither.phase.truncatingRemainder(dividingBy: 3.6)
        guard t < 1.2, let mask = owner.artwork["bifrost-template"] else { return }
        let center = mark.maxY + 6 - t * 34
        for j in -6...6 {
            let y = center + CGFloat(j)
            let stripe = mark.intersection(NSRect(x: mark.minX, y: y, width: mark.width, height: 1))
            if stripe.isEmpty { continue }
            NSGraphicsContext.saveGraphicsState()
            NSBezierPath(rect: stripe).addClip()
            mask.draw(in: mark, from: .zero, operation: .sourceOver,
                      fraction: 0.7 * exp(-Double(j*j) / 12), respectFlipped: true, hints: nil)
            NSGraphicsContext.restoreGraphicsState()
        }
    }
}
