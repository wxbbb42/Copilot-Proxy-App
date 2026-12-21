import Cocoa

extension AppDelegate {
    func add(_ view: NSView, key: String, group: String, y: CGFloat, height: CGFloat = 34,
             x: CGFloat = 32, width: CGFloat = 336) {
        view.frame = NSRect(x: x, y: y, width: width, height: height)
        dashboardView?.addSubview(view)
        controls[key] = view
        groups[group, default: []].append(view)
    }

    func label(_ text: String, key: String, group: String, y: CGFloat, height: CGFloat = 34,
               x: CGFloat = 32, width: CGFloat = 336, size: CGFloat = 14) {
        let field = NativeLabel(wrappingLabelWithString: text)
        field.font = .systemFont(ofSize: size)
        add(field, key: key, group: group, y: y, height: height, x: x, width: width)
    }

    func button(_ title: String, key: String, group: String, y: CGFloat,
                action: Selector, x: CGFloat = 32, width: CGFloat = 336, height: CGFloat = 34) {
        let button = NativeButton(frame: .zero)
        button.title = title
        button.target = self
        button.action = action
        button.setButtonType(.momentaryPushIn)
        button.setAccessibilityRole(.button)
        button.owner = self
        button.key = key
        button.setAccessibilityLabel(title)
        button.toolTip = title
        if ["connect", "login", "disconnect"].contains(key) {
            let actionTitle = key == "disconnect" ? "Disconnect" :
                key == "login" ? "Connect with access token" : "Connect with GitHub"
            button.toolTip = actionTitle
            button.setAccessibilityHelp(actionTitle)
        }
        button.isBordered = false
        button.focusRingType = .none
        button.font = .systemFont(ofSize: 14)
        if key.hasSuffix("Launch") || ["connect","login","disconnect"].contains(key) {
            button.wantsLayer = true
            button.layer?.shadowColor = key.hasSuffix("Launch") ? NativeColors.launcherGlow.cgColor : NativeColors.current.accent.cgColor
            button.layer?.shadowOffset = .zero
            button.layer?.shadowRadius = 10
            button.layer?.shadowOpacity = 0
        }
        add(button, key: key, group: group, y: y, height: height, x: x, width: width)
        if key.hasSuffix("Launch") || ["connect","login","disconnect"].contains(key) {button.layer?.shadowPath=CGPath(roundedRect:button.bounds,cornerWidth:key.hasSuffix("Launch") || key=="disconnect" ? 8:10,cornerHeight:key.hasSuffix("Launch") || key=="disconnect" ? 8:10,transform:nil)}
    }

    func checkbox(_ title: String, key: String, group: String, y: CGFloat, height: CGFloat, action: Selector) {
        let button = NativeButton(frame: .zero)
        button.cell = NativeCheckboxCell(textCell: title)
        button.title = title
        button.target = self
        button.action = action
        button.setButtonType(.switch)
        button.setAccessibilityRole(.checkBox)
        button.owner = self
        button.key = key
        button.setAccessibilityLabel(title)
        button.focusRingType = .none
        button.font = .systemFont(ofSize: 14)
        add(button, key: key, group: group, y: y, height: height)
    }

    @discardableResult func createWindow() -> Bool {
        if let url=Bundle.main.url(forResource:"native-messages",withExtension:"json"),
           let data=try? Data(contentsOf:url),let messages=try? JSONSerialization.jsonObject(with:data) as? [String:String] {launchMessages=messages}
        for name in ["github","refresh-models","theme-sun","theme-moon","bifrost","bifrost-template","portal-dark","portal-light","bifrost-mask"] + Provider.all.map(\.id) {
            guard let url = Bundle.main.url(forResource: name, withExtension: "png"),
                  let image = NSImage(contentsOf: url) else {
                showError("The app is missing its \(name) artwork.")
                return false
            }
            artwork[name] = image
        }
        window = NSWindow(contentRect: NSRect(x:0,y:0,width:400,height:WINDOW_HEIGHT),
                          styleMask: [.titled, .closable, .miniaturizable, .fullSizeContentView],
                          backing: .buffered, defer: false)
        window.title = "Bifröst"
        window.titleVisibility = .hidden
        window.titlebarAppearsTransparent = true
        window.isMovableByWindowBackground = true
        window.delegate = self
        window.isReleasedWhenClosed = false
        let root=NSView(frame:NSRect(x:0,y:0,width:400,height:WINDOW_HEIGHT))
        window.contentView=root
        materialView=NSVisualEffectView(frame:root.bounds)
        materialView.autoresizingMask=[.width,.height]
        materialView.material = .underWindowBackground
        materialView.blendingMode = .behindWindow
        materialView.state = .active
        root.addSubview(materialView)
        shellBackgroundView=ShellBackgroundView(frame:root.bounds)
        shellBackgroundView.owner=self
        shellBackgroundView.autoresizingMask=[.width,.height]
        root.addSubview(shellBackgroundView)
        dashboardView=FlippedView(frame:NSRect(x:0,y:0,width:400,height:DASHBOARD_HEIGHT))
        dashboardView.owner=self
        root.addSubview(dashboardView)
        for kind in ["connected","device"] {
            let decoration=DecorationView();decoration.owner=self;decoration.kind=kind
            add(decoration,key:kind+"Decoration",group:kind,y:0,height:456,x:0,width:400)
        }
        window.center()
        let title = NativeLabel(labelWithString: "Bifröst")
        title.font = .systemFont(ofSize: 19, weight: .semibold)
        add(title,key:"title",group:"all",y:22.5,height:24,x:61,width:75.546875)
        button("More actions",key:"more",group:"all",y:19,action:#selector(moreActions(_:)),x:222,width:32,height:32)
        button("Usage insights",key:"insights",group:"connected",y:19,action:#selector(insightsView),x:260,width:32,height:32)
        button("Today",key:"period",group:"insights",y:62,action:#selector(todayView),x:222,width:69,height:32)
        button("7 days",key:"week",group:"insights",y:62,action:#selector(weekView),x:294,width:74,height:32)
        button("Details",key:"details",group:"insights",y:393,action:#selector(showBreakdown),x:32,width:162,height:36)
        button("Back",key:"insightsDone",group:"insights",y:393,action:#selector(done),x:206,width:162,height:36)
        button("Refresh models",key:"modelRefresh",group:"connected",y:19,action:#selector(refreshModels),x:298,width:32,height:32)
        button("Toggle light/dark mode",key:"theme",group:"all",y:19,action:#selector(toggleTheme),x:336,width:32,height:32)
        label("Starting Bifröst…",key:"startingTitle",group:"starting",y:215,height:20,size:14)
        (controls["startingTitle"] as? NativeLabel)?.alignment = .center
        label("Restoring your saved connection.",key:"startingDetail",group:"starting",y:243,height:18,size:12)
        (controls["startingDetail"] as? NativeLabel)?.alignment = .center
        button("Connect with GitHub",key:"connect",group:"sign-in",y:266,action:#selector(connect),x:93.828125,width:212.34375,height:42)
        let hint = "Have an access token?"
        let link = "Paste it instead"
        let hintFont = NSFont.systemFont(ofSize: 12)
        let hintWidth=(hint as NSString).size(withAttributes:[.font:hintFont]).width
        let linkWidth=(link as NSString).size(withAttributes:[.font:hintFont]).width
        let space=(" " as NSString).size(withAttributes:[.font:hintFont]).width
        let hintX=(400-hintWidth-space-linkWidth)/2
        label(hint,key:"tokenTeaser",group:"idle",y:328,height:15,x:hintX,width:hintWidth+1,size:12)
        button(link,key:"tokenView",group:"idle",y:328,action:#selector(tokenView),x:hintX+hintWidth+space,width:linkWidth+1,height:15)
        let token = NSSecureTextField()
        token.placeholderString = "Paste your access token"
        token.setAccessibilityLabel("Access token")
        token.isBordered = false
        token.drawsBackground = false
        token.focusRingType = .none
        token.font = NSFont(name:"Menlo-Regular",size:13) ?? .monospacedSystemFont(ofSize:13,weight:.regular)
        token.delegate = self
        add(token,key:"token",group:"token",y:300,height:19,x:72,width:256)
        button("Connect",key:"login",group:"token",y:339,action:#selector(login),x:60,width:280,height:41)
        label("Enter this code at GitHub",key:"deviceLabel",group:"device",y:174,height:15,x:53,width:294,size:12)
        (controls["deviceLabel"] as? NativeLabel)?.alignment = .center
        button("https://github.com/login/device",key:"browser",group:"device",y:200,action:#selector(openGitHub),x:53,width:294,height:16)
        let code = GradientField(labelWithString: "")
        code.font = NSFont(name:"Menlo-Bold",size:32) ?? .monospacedSystemFont(ofSize:32,weight:.heavy)
        code.centered = true
        add(code,key:"code",group:"device",y:229,height:38,x:53,width:294)
        button("Copy",key:"copy",group:"device",y:277,action:#selector(copyCode),x:165.4375,width:69.109375,height:23)
        button("Cancel",key:"cancelDevice",group:"device",y:393,action:#selector(done),x:144,width:112,height:32)
        for key in ["insightsDone","cancelDevice"] { (controls[key] as? NSButton)?.keyEquivalent = "\u{1b}" }
        button("Cancel pending quit",key:"cancelWait",group:"all",y:428,action:#selector(cancelWait),x:32,width:336,height:25)
        label("",key:"account",group:"connected",y:70,height:18,x:56,width:194,size:13)
        button("Disconnect",key:"disconnect",group:"connected",y:64,action:#selector(disconnect),x:282,width:86,height:30)
        label("AI credits used",key:"usageLabel",group:"connected",y:112,height:18,x:270,width:98,size:12)
        (controls["usageLabel"] as? NativeLabel)?.alignment = .right
        label("",key:"usageValue",group:"connected",y:99,height:36,x:32,width:236,size:26)
        (controls["usageValue"] as? NativeLabel)?.alignment = .right
        for (index, provider) in Provider.all.enumerated() {
            let y = CGFloat(165 + index * 52)
            checkbox(provider.name, key: provider.id, group: "connected", y: y, height: 52,
                     action: provider.actions.toggle)
            button("Open \(provider.name)", key: provider.id + "Launch", group: "connected",
                   y: y + 10, action: provider.actions.open, x: 32, width: 32, height: 32)
        }
        label("Settings", key: "settingsTitle", group: "settings", y: 60, height: 32, width: 260, size: 21)
        (controls["settingsTitle"] as? NativeLabel)?.font = .systemFont(ofSize: 21, weight: .semibold)
        checkbox("Start at login", key: "startup", group: "settings", y: 100, height: 88, action: #selector(saveStartup))
        label("Start Bifröst when you sign in to your computer.", key: "startupHelp", group: "settings", y: 138, height: 34, x: 32, width: 268, size: 12)
        checkbox("Close to system tray", key: "tray", group: "settings", y: 200, height: 88, action: #selector(saveTray))
        label("Keep bridges running when the window is closed.", key: "trayHelp", group: "settings", y: 238, height: 34, x: 32, width: 268, size: 12)
        label("", key: "notice", group: "all", y: 300, height: 42, size: 12)
        button("Done", key: "done", group: "settings", y: 326, action:#selector(done),width:336,height:38)
        (controls["done"] as? NSButton)?.keyEquivalent = "\u{1b}"
        button("Quit Bifröst", key: "quit", group: "settings", y: 372, action: #selector(NSApplication.terminate(_:)), x: 144, width: 112, height: 24)
        (controls["quit"] as? NSButton)?.target = NSApp
        dashboardView.addSubview(dither)
        dither.frameTick = { [weak self] in
            guard let self else{return}
            if self.dither.portal {
                self.dashboardView?.setNeedsDisplay(NSRect(x: 0, y: 0, width: 400, height: 276))
            } else if self.currentView == "connected" {
                self.dashboardView?.setNeedsDisplay(Prism.mark)
            }
            if self.dither.portal { return }
            for name in Provider.all.map(\.id) + ["deviceDecoration"] {self.controls[name]?.needsDisplay=true}
        }
        NSWorkspace.shared.notificationCenter.addObserver(self, selector: #selector(syncAnimation), name: NSWorkspace.accessibilityDisplayOptionsDidChangeNotification, object: nil)
        syncMaterial();render()
        window.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
        window.makeFirstResponder(controls["connect"])
        dither.sync()
        return true
    }

    func setLabel(_ key: String, _ value: String) {
        guard let label = controls[key] as? NativeLabel else { return }
        if label.stringValue != value {
            label.stringValue = value
            label.toolTip = value
            NSAccessibility.post(element: label, notification: .valueChanged)
        }
    }

    var usageValues: (CGFloat, CGFloat)? {
        guard let usage = status["usage"] as? [String: Any], usage["unlimited"] as? Bool != true,
              let used = usage["creditsUsed"] as? NSNumber, let total = usage["entitlement"] as? NSNumber,
              CFGetTypeID(used) != CFBooleanGetTypeID(), CFGetTypeID(total) != CFBooleanGetTypeID(),
              used.doubleValue.isFinite, total.doubleValue.isFinite, used.doubleValue >= 0, total.doubleValue > 0 else { return nil }
        return (CGFloat(used.doubleValue), CGFloat(total.doubleValue))
    }

    func textHeight(_ text:String,width:CGFloat,line:CGFloat)->CGFloat {
        let paragraph=NSMutableParagraphStyle();paragraph.minimumLineHeight=line;paragraph.maximumLineHeight=line;paragraph.lineBreakMode = .byWordWrapping
        let height=(text as NSString).boundingRect(with:NSSize(width:width,height:1000),options:[.usesLineFragmentOrigin,.usesFontLeading],attributes:[.font:NSFont.systemFont(ofSize:12),.paragraphStyle:paragraph]).height
        return max(line,ceil(height/line)*line)
    }
    var tokenErrorHeight:CGFloat {currentView=="token" && tokenInvalid && !notice.isEmpty ? 20+textHeight(notice,width:236,line:18):0}
    var tokenShift:CGFloat {tokenErrorHeight>0 ? (tokenErrorHeight+10)/2:0}

    func controlTextDidChange(_ notification: Notification) {
        guard notification.object as? NSSecureTextField === controls["token"], !busy else { return }
        notice = ""
        tokenInvalid = false
        render()
    }

    func controlTextDidBeginEditing(_ notification: Notification) { dashboardView?.needsDisplay=true }
    func controlTextDidEndEditing(_ notification: Notification) { dashboardView?.needsDisplay=true }

    func render() {
        let changedView=renderedView != currentView
        renderedView=currentView
        let appearance = status["appearance"] as? String ?? "system"
        NSApp.appearance = appearance == "dark" ? NSAppearance(named: .darkAqua) : appearance == "light" ? NSAppearance(named: .aqua) : nil
        syncMaterial()
        let colors = NativeColors.current
        controls["connect"]?.frame.origin.y = currentView == "token" ? 234-tokenShift:266
        controls["token"]?.frame.origin.y=300-tokenShift
        controls["login"]?.frame.origin.y=339-tokenShift
        dither.frame = .zero
        if let button=controls["copy"] as? NSButton {
            button.title=copied ? "Copied!":"Copy"
            let width:CGFloat=copied ? ("Copied!" as NSString).size(withAttributes:[.font:NSFont.systemFont(ofSize:11)]).width+42:69.109375
            button.frame=NSRect(x:(400-width)/2,y:277,width:width,height:23)
        }
        let noticeFrame: NSRect
        switch currentView {
        case "starting": noticeFrame=NSRect(x:32,y:278,width:336,height:60)
        case "bridge-error": noticeFrame=NSRect(x:32,y:160,width:336,height:90)
        case "connected", "insights": noticeFrame = lastRefreshFailure != nil && !waitingToQuit ? NSRect(x:32,y:431,width:336,height:22) : .zero
        case "settings": noticeFrame=NSRect(x:32,y:292,width:336,height:26)
        case "token": noticeFrame=tokenErrorHeight>0 ? NSRect(x:92,y:390-tokenShift,width:236,height:tokenErrorHeight-20):NSRect(x:60,y:390,width:280,height:54)
        case "device": noticeFrame=NSRect(x:54,y:352,width:314,height:16)
        default: noticeFrame=NSRect(x:32,y:360,width:336,height:70)
        }
        controls["notice"]?.frame = noticeFrame
        (controls["notice"] as? NativeLabel)?.fixedLineHeight=currentView=="token" ? 18:nil
        for (group, views) in groups {
            let visible = group == "all" || group == currentView ||
                (group == "sign-in" && ["idle", "token"].contains(currentView))
            for view in views {
                view.isHidden = !visible
                if let button=view as? NSButton,view !== controls["quit"],view !== controls["done"] {button.isEnabled = !busy && startupState == .ready && !terminating}
                if let button = view as? NativeButton, button.wantsLayer {button.layer?.shadowColor = button.launcherArtworkName == nil ? colors.accent.cgColor : NativeColors.launcherGlow.cgColor}
                if let field = view as? NativeLabel {field.textColor = view === controls["title"] ? colors.text : colors.muted}
                view.needsDisplay = true
            }
        }
        controls["cancelWait"]?.isHidden = !waitingToQuit
        controls["more"]?.frame.origin.x = currentView=="connected" ? 222 : 298
        controls["more"]?.isHidden = !["connected","idle","token","insights","settings"].contains(currentView)
        let pending = inFlight["total"] ?? 0
        (controls["cancelWait"] as? NSButton)?.title = "Waiting for \(pending) · Cancel quit"
        for key in ["week","period"] {
            let selected = weekly == (key=="week")
            let period = controls[key] as? NSButton
            let name = key=="week" ? "Last 7 days":"Today"
            period?.setAccessibilityLabel(name + (selected ? ", selected":""))
            period?.setAccessibilityValue(selected)
            period?.needsDisplay=true
        }
        let summary = report["Summary"] as? String ?? ""
        let accessibleReport = ([storageWarning] + (activity["details"] as? [String] ?? []) + [summary]).filter { !$0.isEmpty }.joined(separator: "\n")
        (controls["details"] as? NSButton)?.setAccessibilityHelp(accessibleReport)
        (controls["details"] as? NSButton)?.setAccessibilityValue(accessibleReport)
        (controls["details"] as? NSButton)?.toolTip="View live requests and usage details"
        (controls["modelRefresh"] as? NSButton)?.setAccessibilityHelp("Model checks can use Copilot credits.")
        (controls["insights"] as? NSButton)?.toolTip = (["Usage insights"] + (activity["details"] as? [String] ?? [])).joined(separator:"\n")
        if let refresh = controls["modelRefresh"] as? NativeButton {
            let label = checkingModels ? "Checking models…" : "Refresh models"
            refresh.isEnabled = !busy && !checkingModels && !terminating
            refresh.toolTip = checkingModels ? label : "Refresh models · Codex checks may use credits"
            refresh.setAccessibilityLabel(label)
            refresh.needsDisplay = true
        }
        let token = controls["token"] as? NSSecureTextField
        token?.isEnabled = !busy
        token?.textColor = colors.text
        token?.placeholderAttributedString=NSAttributedString(string:"Paste your access token",attributes:[.font:token?.font ?? .monospacedSystemFont(ofSize:13,weight:.regular),.foregroundColor:colors.muted.withAlphaComponent(0.6)])
        (controls["login"] as? NSButton)?.isEnabled = !busy && !(token?.stringValue.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ?? true)
        (controls["login"] as? NSButton)?.title = busy && currentView=="token" ? "Verifying…" : "Connect"
        controls["login"]?.alphaValue=(controls["login"] as? NSButton)?.isEnabled == true ? 1:0.45
        for provider in Provider.all {
            let key = provider.id, field = provider.enabled
            (controls[key] as? NativeButton)?.confirmState(status[field] as? Bool == true,animated:!changedView)
            let details = (activity["details"] as? [String] ?? []).filter { $0.hasPrefix(provider.name+" ") }
            controls[key]?.toolTip = details.isEmpty ? provider.name : details.joined(separator:"\n")
            updateProviderAccessibility(key,announce:!changedView && currentView=="connected")
        }
        for provider in Provider.all {
            let name = provider.id, supported = provider.support
            let button = controls[name + "Launch"] as? NativeButton
            button?.isEnabled = !busy && status["connected"] as? Bool == true && status[supported] as? Bool == true &&
                status[name + "Enabled"] as? Bool == true
            button?.alphaValue=busy && activePath=="/api/\(name)/open" ? 0.65:1
            if button?.isEnabled != true {button?.setHover(false);button?.failed=false}
        }
        for (key, field) in [("startup", "startAtLogin"), ("tray", "closeToTray")] {
            (controls[key] as? NSButton)?.state = settings[field] as? Bool == true ? .on : .off
        }
        setLabel("account", "@\(status["username"] as? String ?? "")")
        (controls["account"] as? NativeLabel)?.textColor = colors.text
        (controls["settingsTitle"] as? NativeLabel)?.textColor = colors.text
        for key in ["usageLabel", "usageValue"] { controls[key]?.isHidden = currentView != "connected" || usageValues == nil }
        if let (used, total) = usageValues {
            let formatter = NumberFormatter()
            formatter.numberStyle = .decimal
            formatter.locale = Locale(identifier: "en_US")
            formatter.maximumFractionDigits = 3
            let usedText = formatter.string(from: NSNumber(value: Double(used))) ?? "\(used)"
            let totalText = formatter.string(from: NSNumber(value: Double(total))) ?? "\(total)"
            setLabel("usageValue", "\(usedText) / \(totalText)")
            let suffix = " / " + totalText
            let secondary = NSFont.monospacedDigitSystemFont(ofSize:13, weight:.regular)
            let width = (suffix as NSString).size(withAttributes:[.font: secondary]).width
            let size = min(27, max(13,(234-width)/max(1,CGFloat(usedText.count)*0.64)))
            let value = NSMutableAttributedString(string:usedText,attributes:[.font:NSFont.monospacedDigitSystemFont(ofSize:size,weight:.medium),.foregroundColor:colors.text,.kern:-0.5])
            value.append(NSAttributedString(string:suffix,attributes:[.font:secondary,.foregroundColor:colors.muted]))
            if value.size().width > 235 {value.addAttribute(.font,value: NSFont.systemFont(ofSize:12),range:NSRange(location:0,length:value.length))}
            (controls["usageValue"] as? NativeLabel)?.richText=value
        }
        var message = notice
        if message.isEmpty,startupState == .ready {message=status["error"] as? String ?? ""}
        if message.isEmpty, currentView == "settings" { message = settings["error"] as? String ?? "" }
        if message.isEmpty, currentView == "settings" { message = "Changes are saved automatically." }
        if message.isEmpty, currentView == "device" { message = "Waiting for authorization..." }
        if lastRefreshFailure != nil && ["connected","insights"].contains(currentView) {message="Status unavailable · retrying automatically"}
        setLabel("notice", message)
        if !message.isEmpty, !["Working...", "Settings saved.", "Code copied."].contains(message),
           message != launchMessages["antigravity_restart_required"],
           !message.hasPrefix("Opening "), !message.hasSuffix(" opened."), !message.hasSuffix(" is already running."),
           currentView != "device", currentView != "starting", !terminating, message != "Changes are saved automatically." {
            (controls["notice"] as? NativeLabel)?.textColor = colors.danger
        }
        updateStatusMenu()
        window.defaultButtonCell = (controls[currentView == "token" ? "login" : "connect"] as? NSButton)?.cell as? NSButtonCell
        if !["idle", "token"].contains(currentView) { window.defaultButtonCell = nil }
        shellBackgroundView?.needsDisplay=true
        dashboardView?.needsDisplay=true
        dither.active = startupState == .ready && !terminating && lastRefreshFailure == nil && ((activity["count"] as? Int ?? 0) > 0 || providerLaunchStatus.values.contains(.opening))
        dither.spinner=currentView == "device"
        dither.portal = Prism.portal(currentView) && !terminating && !increaseContrastRequested
        dither.isHidden = !dither.portal && !["connected","device"].contains(currentView)
        dither.sync()
        if changedView && NSApp.currentEvent?.type != .keyDown && ["connected","device"].contains(currentView) && !dither.frozen && window.isVisible && !NSWorkspace.shared.accessibilityDisplayShouldReduceMotion {
            for view in groups[currentView] ?? [] {
                view.wantsLayer=true
                let alpha=CABasicAnimation(keyPath:"opacity");alpha.fromValue=0;alpha.toValue=1
                let slide=CABasicAnimation(keyPath:"transform.translation.y");slide.fromValue=8;slide.toValue=0
                let animation=CAAnimationGroup();animation.animations=[alpha,slide];animation.duration=0.18
                animation.timingFunction=CAMediaTimingFunction(controlPoints:0.25,0.1,0.25,1)
                view.layer?.add(animation,forKey:"page-fade-in")
            }
        }
    }
}
