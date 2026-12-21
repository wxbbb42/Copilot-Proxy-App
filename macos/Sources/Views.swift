import Cocoa

class NativeLabel: NSView {
    var stringValue: String {didSet {needsDisplay=true;setAccessibilityValue(stringValue)}}
    var font: NSFont? = .systemFont(ofSize:14) {didSet {needsDisplay=true}}
    var textColor: NSColor? {didSet {needsDisplay=true}}
    var alignment: NSTextAlignment = .left {didSet {needsDisplay=true}}
    var richText: NSAttributedString? {didSet {needsDisplay=true}}
    var fixedLineHeight: CGFloat? {didSet {needsDisplay=true}}
    init(wrappingLabelWithString text:String) {
        stringValue=text
        super.init(frame:.zero)
        setAccessibilityElement(true)
        setAccessibilityRole(.staticText)
        setAccessibilityValue(text)
    }
    convenience init(labelWithString text:String) {self.init(wrappingLabelWithString:text)}
    required init?(coder:NSCoder) {fatalError("Native labels are created programmatically")}
    override var isFlipped: Bool {true}
    override var acceptsFirstResponder: Bool {false}
    override func draw(_ dirtyRect:NSRect) {
        if let richText {richText.draw(in:bounds);return}
        nativeText(stringValue,in:bounds,font:font ?? .systemFont(ofSize:14),color:textColor ?? NativeColors.current.muted,alignment:alignment,wrap:true,lineHeight:fixedLineHeight)
    }
}

final class GradientField: NativeLabel {
    override var isFlipped: Bool { true }
    var centered = false
    override func draw(_ dirtyRect: NSRect) {
        gradientText(stringValue, in: bounds, font: font ?? .systemFont(ofSize: 20, weight: .bold),
                     centered: centered, spacing: centered ? 5.76 : 0)
    }
}

final class DecorationView: NSView {
    weak var owner: AppDelegate?
    var kind="connected"
    override var isFlipped: Bool {true}
    override func hitTest(_ point:NSPoint)->NSView? {nil}
    override func draw(_ dirtyRect:NSRect) {
        guard let owner else{return}
        let c=NativeColors.current
        if kind=="connected" {
            owner.drawArtwork("github",in:NSRect(x:32,y:70,width:16,height:16),tint:c.text)
            if let (used,total) = owner.usageValues {
                // A calibrated scale keeps small nonzero usage visible.
                let fraction = min(1,max(0,used / total))
                for i in 0..<56 {
                    let height: CGFloat = i % 5 == 0 ? 11 : 8
                    let bar = NSRect(x:32+CGFloat(i)*6,y:150-height,width:3,height:height)
                    (CGFloat(i) < fraction * 56 ? c.accent : c.track).setFill()
                    NSBezierPath(roundedRect:bar,xRadius:1,yRadius:1).fill()
                }
            } else {
                nativeText("Credit usage unavailable",in:NSRect(x:32,y:111,width:336,height:20),font:.systemFont(ofSize:13),color:c.muted)
            }
            owner.panelBorder(c).setFill()
            for y in [217,269,321,373] {
                NSRect(x:76,y:y,width:292,height:1).fill()
            }
            if owner.increaseContrastRequested {
                rounded(NSRect(x:32,y:165,width:336,height:260),radius:8,fill:.clear,border:c.text)
            }
        } else {
            rounded(NSRect(x:32,y:150,width:336,height:168),radius:12,fill:c.input,border:.clear)
            withShadow(.clear,blur:0) {
                let circle=NSBezierPath(ovalIn:NSRect(x:33,y:356,width:12,height:12));circle.lineWidth=2;c.spinnerBorder.setStroke();circle.stroke()
                let start:CGFloat = -135+CGFloat(owner.dither.phase/0.7*360)
                let arc=NSBezierPath();arc.appendArc(withCenter:NSPoint(x:39,y:362),radius:6,startAngle:start,endAngle:start+90);arc.lineWidth=2;c.accent.setStroke();arc.stroke()
            }
        }
    }
}

final class ShellBackgroundView: NSView {
    weak var owner: AppDelegate?
    override var isFlipped: Bool { true }
    override func hitTest(_ point: NSPoint) -> NSView? { nil }
    override func draw(_ dirtyRect: NSRect) {
        let shellOpacity: CGFloat = owner?.materialIsActive == true ? (NativeColors.dark ? 0.98 : 0.97) : 1
        NativeColors.current.background.withAlphaComponent(shellOpacity).setFill()
        bounds.fill()
    }
}

final class FlippedView: NSView {
    weak var owner: AppDelegate?
    override var isFlipped: Bool { true }
    override func draw(_ dirtyRect: NSRect) {
        let c = NativeColors.current
        guard let owner else { return }
        Prism.draw(owner)
        switch owner.currentView {
        case "insights": owner.drawInsights()
        case "connected", "device": break
        case "token":
            let focus = (owner.controls["token"] as? NSTextField)?.currentEditor() != nil
            rounded(NSRect(x:60,y:290-owner.tokenShift,width:280,height:39),radius:10,fill:c.input,border:owner.tokenInvalid ? c.danger.withAlphaComponent(0.3) : focus ? c.hoverBorder:c.codeBorder)
            if owner.tokenErrorHeight>0 {
                let y=390-owner.tokenShift
                rounded(NSRect(x:60,y:y,width:280,height:owner.tokenErrorHeight),radius:9,fill:c.danger.withAlphaComponent(NativeColors.dark ? 0.08:0.06),border:c.danger.withAlphaComponent(0.3))
                let circle=NSBezierPath(ovalIn:NSRect(x:72.6,y:y+11.6,width:11.8,height:11.8));circle.lineWidth=1.2;c.danger.setStroke();circle.stroke()
                let line=NSBezierPath();line.move(to:NSPoint(x:78.5,y:y+14.7));line.line(to:NSPoint(x:78.5,y:y+18));line.lineWidth=1.2;line.lineCapStyle = .round;line.stroke()
                c.danger.setFill();NSBezierPath(ovalIn:NSRect(x:77.7,y:y+19.5,width:1.6,height:1.6)).fill()
            }
        case "settings": break
        default: break
        }
    }
}

// One visible-window ticker drives bridge pulses and the device spinner.
final class DitherView: NSView {
    var active = false
    var phase: Double = 0
    var timer: Timer?
    var frozen = false
    var spinner = false
    var portal = false
    var frameTick: (()->Void)?
    override var isFlipped: Bool { true }
    func sync() {
        let animate = (active || spinner || portal) && !frozen && !isHidden && window?.isVisible == true && window?.isMiniaturized == false &&
            window?.occlusionState.contains(.visible) == true && !NSApp.isHidden &&
            !NSWorkspace.shared.accessibilityDisplayShouldReduceMotion
        if animate && timer == nil {
            timer = Timer.scheduledTimer(withTimeInterval: 0.05, repeats: true) { [weak self] _ in
                guard let self else { return }; self.phase += 0.05; self.needsDisplay = true;self.frameTick?()
            }
        } else if !animate { timer?.invalidate(); timer = nil }
        needsDisplay = true
    }
    // This zero-sized view is now only the shared animation ticker for the
    // live signal and device spinner. It deliberately paints no pixels.
    override func draw(_ dirtyRect: NSRect) {}
    deinit { timer?.invalidate() }
}
