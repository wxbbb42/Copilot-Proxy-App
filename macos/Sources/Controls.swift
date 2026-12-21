import Cocoa

final class NativeCheckboxCell: NSButtonCell {
    override func hitTest(for event: NSEvent, in cellFrame: NSRect, of controlView: NSView) -> NSCell.HitResult {
        let point = controlView.convert(event.locationInWindow, from: nil)
        let hit: NSRect
        if let button=controlView as? NativeButton,["claude","codex","grok","antigravity","workbuddy"].contains(button.key) {hit=button.toggleRect} else {hit=cellFrame}
        return hit.contains(point) ? [.contentArea,.trackableArea]:[]
    }
}

final class NativeButton: NSButton {
    weak var owner: AppDelegate?
    var key = ""
    var hover = false
    var hoverArea: NSTrackingArea?
    var hoverAmount: CGFloat = 0
    var hoverFrom: CGFloat = 0
    var hoverStart: TimeInterval = 0
    var toggleAmount: CGFloat?
    var toggleFrom: CGFloat = 0
    var toggleTarget: CGFloat = 0
    var toggleStart: TimeInterval = 0
    var pulseStarted: TimeInterval = CACurrentMediaTime()
    var transitionTimer: Timer?
    var keyboardFocus = false
    var failed = false
    var animateEffects: Bool {owner?.dither.frozen != true && window?.isVisible == true && window?.isMiniaturized == false && !NSApp.isHidden && !NSWorkspace.shared.accessibilityDisplayShouldReduceMotion}
    var bridgeButton: Bool {["claude","codex","grok","antigravity","workbuddy"].contains(key)}
    var toggleRect:NSRect {NSRect(x:292,y:14,width:44,height:24)}
    var launcherArtworkName: String? {
        let suffix = "Launch"
        guard key.hasSuffix(suffix) else { return nil }
        let name = String(key.dropLast(suffix.count))
        return name.isEmpty ? nil : name
    }
    func transitionFrame() {
        let now=CACurrentMediaTime()
        let hoverProgress=min(1,(now-hoverStart)/0.15)
        hoverAmount=hoverFrom+(CGFloat(hover ? 1:0)-hoverFrom)*CGFloat(cssEase(hoverProgress,x1:0.25,y1:0.1,x2:0.25,y2:1))
        let toggleProgress=min(1,(now-toggleStart)/0.22)
        if toggleAmount != nil {toggleAmount=toggleFrom+(toggleTarget-toggleFrom)*CGFloat(cssEase(toggleProgress,x1:0.25,y1:0.1,x2:0.25,y2:1))}
        needsDisplay=true
        if (hoverProgress>=1 && toggleProgress>=1) || !animateEffects {
            hoverAmount=hover ? 1:0;toggleAmount=toggleAmount == nil ? nil:toggleTarget
            transitionTimer?.invalidate();transitionTimer=nil
        }
    }
    func startTransition() {
        if !animateEffects {transitionTimer?.invalidate();transitionTimer=nil;hoverAmount=hover ? 1:0;toggleAmount=toggleAmount == nil ? nil:toggleTarget;needsDisplay=true;return}
        if transitionTimer == nil {
            let timer=Timer(timeInterval:1/60,repeats:true){[weak self] _ in self?.transitionFrame()}
            transitionTimer=timer;RunLoop.main.add(timer,forMode:.common)
        }
    }
    func confirmState(_ on:Bool,animated:Bool) {
        let target:CGFloat=on ? 1:0
        state=on ? .on:.off
        if toggleAmount == nil || !animated || !animateEffects {
            if toggleTarget != target {pulseStarted=CACurrentMediaTime()}
            toggleTarget=target;toggleAmount=target;toggleFrom=target;needsDisplay=true;return
        }
        if target != toggleTarget {
            toggleFrom=toggleAmount ?? target;toggleTarget=target;toggleStart=CACurrentMediaTime()
            if on {pulseStarted=toggleStart};startTransition()
        }
    }
    func stopTransitions() {transitionTimer?.invalidate();transitionTimer=nil;hoverAmount=hover ? 1:0;toggleAmount=toggleAmount == nil ? nil:toggleTarget}
    override var isFlipped: Bool { true }
    override var acceptsFirstResponder: Bool { isEnabled }
    func prepareForPointerActivation() {
        if let controls=owner?.controls.values {
            for case let button as NativeButton in controls {button.keyboardFocus=false;button.needsDisplay=true}
        }
        keyboardFocus=false;needsDisplay=true
    }
    func prepareForKeyboardActivation() {keyboardFocus=true;needsDisplay=true}
    override func becomeFirstResponder() -> Bool { if NSApp.currentEvent?.type == .keyDown {prepareForKeyboardActivation()};needsDisplay = true;return super.becomeFirstResponder() }
    override func resignFirstResponder() -> Bool { needsDisplay = true; return super.resignFirstResponder() }
    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        if let hoverArea { removeTrackingArea(hoverArea) }
        let area = NSTrackingArea(rect: .zero, options: [.mouseEnteredAndExited, .activeInKeyWindow, .inVisibleRect], owner: self, userInfo: nil)
        addTrackingArea(area)
        hoverArea = area
    }
    func setHover(_ value: Bool) {
        if value == hover {return}
        hoverFrom=hoverAmount;hoverStart=CACurrentMediaTime()
        hover = value; needsDisplay = true
        startTransition()
        if key.hasSuffix("Launch") || ["connect","login","disconnect"].contains(key) {
            let opacity:Float=key.hasSuffix("Launch") ? 0.16:0.1
            let animation = CABasicAnimation(keyPath: "shadowOpacity")
            animation.fromValue = layer?.presentation()?.shadowOpacity ?? layer?.shadowOpacity ?? 0
            animation.toValue = value && isEnabled ? opacity:0
            animation.duration = animateEffects ? 0.15:0
            animation.timingFunction=CAMediaTimingFunction(controlPoints:0.25,0.1,0.25,1)
            layer?.add(animation, forKey: "hover")
            layer?.shadowOpacity = value && isEnabled ? opacity:0
        }
    }
    override func mouseEntered(with event: NSEvent) { setHover(true) }
    override func mouseExited(with event: NSEvent) { setHover(false) }
    override func resetCursorRects() {
        super.resetCursorRects()
        if key == "quit" || key.hasSuffix("Launch") { addCursorRect(bounds, cursor: isEnabled ? .pointingHand : .arrow) }
        if bridgeButton && isEnabled {addCursorRect(toggleRect,cursor:.pointingHand)}
    }
    override func mouseDown(with event:NSEvent) {
        prepareForPointerActivation()
        if bridgeButton && !toggleRect.contains(convert(event.locationInWindow,from:nil)) {return}
        let presses=["connect","login","disconnect"].contains(key) && isEnabled
        if presses {pressFeedback(true)}
        super.mouseDown(with:event)
        if presses {pressFeedback(false)}
    }
    override func keyDown(with event:NSEvent) {prepareForKeyboardActivation();super.keyDown(with:event)}
    private func liveWidth(value:String) -> CGFloat {
        let caption = (value as NSString).size(withAttributes:[.font:NSFont.monospacedDigitSystemFont(ofSize:11.5,weight:.medium)]).width
        return min(176,max(64,205-ceil(caption)))
    }
    func pressFeedback(_ pressed:Bool) {
        wantsLayer=true
        let scale:CGFloat=pressed ? 0.97:1
        let animation=CABasicAnimation(keyPath:"transform.scale")
        animation.fromValue=layer?.presentation()?.value(forKeyPath:"transform.scale") ?? 1
        animation.toValue=scale;animation.duration=animateEffects ? (pressed ? 0.11 : 0.15):0
        animation.timingFunction=CAMediaTimingFunction(controlPoints:0.25,0.1,0.25,1)
        layer?.add(animation,forKey:"button-press");layer?.transform=CATransform3DMakeScale(scale,scale,1)
    }
    override func draw(_ dirtyRect: NSRect) {
        let c = NativeColors.current
        let fg = c.text
        let font = NSFont.systemFont(ofSize: 14, weight: .semibold)
        switch key {
        case "claude", "codex", "grok", "antigravity", "workbuddy":
            let model = (owner?.activity["models"] as? [String:String])?[key] ?? ""
            let on = state == .on
            let activeModel = on && !model.isEmpty
            let additions = owner?.modelRefresh["added"] as? [String:Int]
            let count = additions?[key] ?? 0
            let hint = owner?.reopen[key] == true ? "Reopen" : count > 0 ? "+\(count) new" : ""
            nativeText(title,in:NSRect(x:44,y:activeModel ? 7:17,width:123,height:20),
                       font:.systemFont(ofSize:14,weight:.medium),color:on ? c.text:c.muted)
            if activeModel {
                nativeText(model,in:NSRect(x:44,y:28,width:liveWidth(value: owner?.providerStatusText(key) ?? ""),height:16),font:.systemFont(ofSize:11),color:c.muted)
            }
            let launch = owner?.providerLaunchStatus[key]
            let value = owner?.providerStatusText(key) ?? "Paused"
            let problem = ["Failed","Rate limited","Stalled","stalled","Incomplete","unavailable"].contains { value.contains($0) }
            let running = (owner?.activity["running"] as? [String:Int])?[key] ?? 0
            let live = !problem && (launch == .opening || (on && running > 0))
            let alert = problem || launch == .failed || launch == .restartRequired
            let caption = on && !hint.isEmpty && !live && !alert ? hint : value
            let ink = alert ? c.danger : (live || caption != value) ? c.accent : c.muted
            let captionFont = NSFont.monospacedDigitSystemFont(ofSize:11.5,weight:live ? .medium:.regular)
            let extent = min(146,ceil((caption as NSString).size(withAttributes:[.font:captionFont]).width))
            let y: CGFloat = 19
            nativeText(caption,in:NSRect(x:278-extent,y:y,width:extent+1,height:17),font:captionFont,color:ink,alignment:.right)
            if live {
                let t = owner?.dither.phase ?? 0
                let moving = owner?.dither.active == true && owner?.increaseContrastRequested != true
                    && !NSWorkspace.shared.accessibilityDisplayShouldReduceMotion
                c.accent.setFill()
                for i in 0..<4 {
                    let h = moving ? 3+8*abs(sin(5*t+Double(i)*0.85)) : [4,9,12,6][i]
                    NSBezierPath(roundedRect:NSRect(x:260-extent+CGFloat(i)*3.5,y:y+7-h/2,width:2,height:h),xRadius:1,yRadius:1).fill()
                }
            }
            let progress=toggleAmount ?? (on ? 1:0)
            let track=c.track.blended(withFraction:progress,of:c.on)!
            let rail=toggleRect.insetBy(dx:4,dy:2)
            rounded(rail,radius:10,fill:track,border:owner?.increaseContrastRequested == true ? c.text:track)
            (NativeColors.dark ? NativeColors.rgb(0xc1c5cb):.white).blended(withFraction:progress,of:c.onInk)!.setFill()
            NSBezierPath(ovalIn:NSRect(x:299+16*progress,y:19,width:14,height:14)).fill()
        case _ where launcherArtworkName != nil:
            if let name = launcherArtworkName {
                let outlined = name=="workbuddy" || owner?.increaseContrastRequested == true
                rounded(bounds,radius:8,fill:c.hover.withAlphaComponent(hoverAmount),border:failed ? c.danger : (outlined ? c.tileBorder:NSColor.clear).blended(withFraction:isEnabled ? hoverAmount:0,of:c.hoverBorder)!)
                let size: CGFloat = name == "workbuddy" ? 30 : name == "codex" ? 27 : 23
                owner?.drawArtwork(name, in: NSRect(x: (32-size)/2, y: (32-size)/2, width: size, height: size),
                                   tint: name == "claude" ? NativeColors.rgb(0xd97757) : name == "grok" ? c.text : nil)
            }
        case "startup", "tray":
            (owner?.panelBorder(c) ?? c.border).setFill(); NSRect(x:0,y:87,width:336,height:1).fill()
            nativeText(title, in: NSRect(x: 0, y: 14, width: 256, height: 24), font: font, color: fg)
            rounded(NSRect(x: 314, y: 16, width: 20, height: 20), radius: 4,
                    fill: state == .on ? c.on : c.button, border: state == .on ? c.on : c.muted)
            if state == .on {
                let tick = NSBezierPath()
                tick.move(to: NSPoint(x: 318, y: 26))
                tick.line(to: NSPoint(x: 322, y: 30))
                tick.line(to: NSPoint(x: 330, y: 21))
                tick.lineWidth = 2
                c.onInk.setStroke()
                tick.stroke()
            }
        case "tokenView", "browser", "project", "quit":
            nativeText(title,in:NSRect(x:0,y:0,width:bounds.width,height:bounds.height),
                       font:.systemFont(ofSize:key == "project" ? 10:key == "browser" ? 13:12),
                       color:key == "project" ? c.muted.withAlphaComponent(0.65):key == "quit" ? c.danger:c.accent,
                       alignment: key == "project" ? .right : .center)
        default:
            let connection = key == "disconnect"
            let primary = key == "period" && owner?.weekly == false || key == "week" && owner?.weekly == true
            let statusColor = c.muted.blended(withFraction:hoverAmount,of:c.danger)!
            let solid = ["connect","login","done"].contains(key)
            let textColor = solid ? c.background : connection ? statusColor : fg
            let progress=isEnabled ? (isHighlighted ? 1:hoverAmount):0
            let fill=primary ? c.on:connection ? c.danger.withAlphaComponent(disconnectFillAlpha(progress)):c.button.blended(withFraction:progress,of:c.hover)!
            let baseBorder=key == "theme" || key == "copy" ? c.codeBorder:c.buttonBorder
            let border=key=="copy" && owner?.copied == true ? c.dot:primary ? c.on:connection ? c.danger.withAlphaComponent(disconnectBorderAlpha(progress)):baseBorder.blended(withFraction:progress,of:c.hoverBorder)!
            let radius:CGFloat=key == "theme" || key == "disconnect" ? 8:key == "copy" ? 6:10
            if ["period","week"].contains(key) {
                let selected = NativeColors.dark ? NativeColors.rgb(0x34373e) : NativeColors.rgb(0xe3e6eb)
                rounded(bounds,radius:8,fill:primary ? selected : c.hover.withAlphaComponent(progress),border:owner?.increaseContrastRequested == true ? c.text:.clear)
            } else if solid {
                let ink = c.text.blended(withFraction:progress*0.12,of:c.background)!
                rounded(bounds,radius:9,fill:ink,border:ink)
            } else if ["theme","modelRefresh","insights","more"].contains(key) && owner?.increaseContrastRequested != true {
                rounded(bounds, radius: 16, fill: c.hover.withAlphaComponent(progress), border: .clear)
            } else {
                rounded(bounds,radius:radius,fill:fill,border:border)
            }
            if key == "more" {
                c.muted.setFill()
                for x in [8,14,20] { NSBezierPath(ovalIn:NSRect(x:x,y:14,width:3,height:3)).fill() }
            } else if key == "insights" {
                let ink = (owner?.activity["count"] as? Int ?? 0) > 0 ? c.accent : c.muted
                for (i,h) in [7,15,11].enumerated() {
                    ink.setFill()
                    NSBezierPath(roundedRect:NSRect(x:9+i*6,y:23-h,width:3,height:h),xRadius:1.5,yRadius:1.5).fill()
                }
            } else if key == "modelRefresh" {
                if owner?.checkingModels == true {
                    nativeText("•••", in: NSRect(x:0,y:7,width:32,height:18), font: font, color: c.accent, alignment: .center)
                } else {
                    owner?.drawArtwork("refresh-models", in: NSRect(x: 7, y: 7, width: 18, height: 18), tint: c.muted)
                }
            } else if key == "theme" {
                owner?.drawArtwork(NativeColors.dark ? "theme-moon":"theme-sun",in:NSRect(x:8,y:8,width:16,height:16),tint:c.muted)
            } else if key == "settings" {
                let dark = NSApp.effectiveAppearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
                let symbol = key == "settings" ? "gearshape" : (dark ? "moon.fill" : "sun.max")
                let image = NSImage(systemSymbolName: symbol, accessibilityDescription: nil)
                image?.isTemplate = true
                let view = NSImageView(frame: NSRect(x: 8, y: 8, width: 16, height: 16))
                view.image = image
                view.contentTintColor = c.muted
                view.cell?.draw(withFrame: view.frame, in: self)
            } else if key == "connect" {
                owner?.drawArtwork("github", in: NSRect(x: 23, y: 12, width: 18, height: 18), tint: textColor)
                nativeText(title,in:NSRect(x:49,y:12,width:bounds.width-72,height:18),font:font,color:textColor)
            } else if key == "copy" {
                if owner?.copied == true {
                    let tick=NSBezierPath();tick.move(to:NSPoint(x:14.7,y:11));tick.line(to:NSPoint(x:17.7,y:14));tick.line(to:NSPoint(x:23.7,y:7.5));tick.lineWidth=1.2;tick.lineCapStyle = .round;tick.lineJoinStyle = .round;c.dot.setStroke();tick.stroke()
                } else {
                    let a=NSBezierPath(roundedRect:NSRect(x:13,y:7,width:7,height:9),xRadius:1,yRadius:1),b=NSBezierPath(roundedRect:NSRect(x:16,y:4,width:7,height:9),xRadius:1,yRadius:1)
                    c.muted.setStroke();a.lineWidth=1.2;a.stroke();fill.setFill();b.fill();b.lineWidth=1.2;b.stroke()
                }
                nativeText(title,in:NSRect(x:29,y:5,width:bounds.width-41,height:13),font:.systemFont(ofSize:11),color:owner?.copied == true ? c.dot:c.muted)
            } else {
                nativeText(title,in:NSRect(x:2,y:bounds.height/2-(key == "disconnect" ? 7.5:8.5),width:bounds.width-4,height:22),
                           font:key == "disconnect" ? .systemFont(ofSize:12,weight:.regular) : ["period","week"].contains(key) ? .systemFont(ofSize:12,weight:.medium) : font,
                           color: ["period","week"].contains(key) && !primary ? c.muted : textColor, alignment: .center)
            }
        }
        if window?.firstResponder === self && keyboardFocus {
            let ring = NSBezierPath(roundedRect:bridgeButton ? toggleRect.insetBy(dx:-3,dy:-3):bounds.insetBy(dx:2,dy:2),xRadius:bridgeButton ? 15:8,yRadius:bridgeButton ? 15:8)
            ring.lineWidth = 2
            c.accent.setStroke()
            ring.stroke()
        }
    }
    deinit {transitionTimer?.invalidate()}
}
