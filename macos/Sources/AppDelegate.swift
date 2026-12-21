import Cocoa

enum BridgeStartupState: Equatable {case waiting, ready, failed}
enum ProviderLaunchStatus: Equatable {case opening, failed, restartRequired}

class AppDelegate: NSObject, NSApplicationDelegate, NSWindowDelegate, NSTextFieldDelegate, NSMenuDelegate {
    var window: NSWindow!
    var dashboardView: FlippedView!
    var materialView: NSVisualEffectView!
    var shellBackgroundView: ShellBackgroundView!
    var materialIsActive = false
    var forcedReduceTransparency: Bool?
    var forcedIncreaseContrast: Bool?
    var serverProcess: Process?
    var serverInput: Pipe?
    var statusItem: NSStatusItem?
    var statusBridgeItems: [String: NSMenuItem] = [:]
    var statusBridgeArtwork: [String: (active: NSImage, inactive: NSImage)] = [:]
    var statusPlaceholder: NSMenuItem?
    var closeToTray = true
    var desktopTimer: Timer?
    var dither = DitherView(frame:.zero)
    var controls: [String: NSView] = [:]
    var groups: [String: [NSView]] = [:]
    var currentView = "starting"
    var startupState: BridgeStartupState = .waiting
    var startupTimer: Timer?
    var startupDeadlineTimer: Timer?
    var startupTimeout: TimeInterval = 20
    var lastStartupFailure: String?
    var lastRefreshFailure: String?
    var backendExited = false
    var status: [String: Any] = [:]
    var settings: [String: Any] = ["startAtLogin": false, "closeToTray": true]
    var controlToken = UUID().uuidString + UUID().uuidString
    var deviceCode = ""
    var verificationURL = ""
    var pollInterval: TimeInterval = 5
    var nextPoll = Date.distantFuture
    var expires = Date.distantFuture
    var history: [(String,String?)] = []
    var waitingToQuit=false, quitChecking=false, quitApproved=false, creditNoticeSeen=false
    var weekly = false
    var checkingUpdates = false
    var busy = false
    var pendingModelRefresh: String?
    var modelRefresh: [String: Any] { status["modelRefresh"] as? [String: Any] ?? [:] }
    var checkingModels: Bool { pendingModelRefresh != nil || modelRefresh["running"] as? Bool == true }
    @objc func refreshModels() {
        guard !checkingModels, status["connected"] as? Bool == true else { return }
        showWindow()
        action("/api/models/refresh")
    }
    func showModelReport(_ message: String) {
        let alert = NSAlert()
        alert.messageText = "Model refresh"
        alert.informativeText = message
        alert.beginSheetModal(for: window)
    }
    func receiveModelReport(_ connected: Bool) {
        guard let id = pendingModelRefresh else { return }
        guard connected, modelRefresh["id"] as? String == id else {
            pendingModelRefresh = nil
            return
        }
        if modelRefresh["running"] as? Bool == false,
           let summary = modelRefresh["summary"] as? String {
            pendingModelRefresh = nil
            showModelReport(summary)
        }
    }
    var activePath: String?
    var tokenInvalid = false
    var refreshing = false
    var renderedView = ""
    var stateRevision: UInt64 = 0
    var terminating = false
    var startupHandled = false
    var notice = ""
    var noticeRevision = UUID()
    var copied = false
    var copiedReset: Timer?
    var artwork: [String: NSImage] = [:]
    var launchMessages: [String: String] = [:]
    var providerLaunchStatus: [String: ProviderLaunchStatus] = [:]
    var providerLaunchRevision: [String: UUID] = [:]
    var providerAccessibilityState: [String: String] = [:]
    weak var actionFocus: NSResponder?
    lazy var localSession: URLSession = {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.connectionProxyDictionary = ["HTTPEnable": 0, "HTTPSEnable": 0, "SOCKSEnable": 0]
        configuration.timeoutIntervalForRequest = 3600
        return URLSession(configuration: configuration)
    }()

    func drawArtwork(_ key: String, in rect: NSRect, tint: NSColor? = nil) {
        guard let image = artwork[key] else { return }
        if let tint {
            let colored = NSImage(size: rect.size, flipped: true) { box in
                image.draw(in: box, from: .zero, operation: .sourceOver, fraction: 1, respectFlipped: true, hints: nil)
                tint.setFill()
                box.fill(using: .sourceIn)
                return true
            }
            colored.draw(in: rect, from: .zero, operation: .sourceOver, fraction: 1, respectFlipped: true, hints: nil)
        } else {
            image.draw(in: rect, from: .zero, operation: .sourceOver, fraction: 1, respectFlipped: true, hints: nil)
        }
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        if let id = Bundle.main.bundleIdentifier,
           let existing = NSRunningApplication.runningApplications(withBundleIdentifier: id)
            .first(where: { $0.processIdentifier != ProcessInfo.processInfo.processIdentifier }) {
            existing.activate(options: [.activateAllWindows, .activateIgnoringOtherApps])
            NSApp.terminate(nil)
            return
        }
        NSApp.setActivationPolicy(.regular)
        setUpMainMenu()
        setUpStatusItem()
        guard createWindow() else { NSApp.terminate(nil); return }
        beginStartup()
        startServer()
        desktopTimer = Timer.scheduledTimer(withTimeInterval: 2, repeats: true) { [weak self] _ in
            self?.refresh()
            self?.pollDevice()
        }
        refresh()
    }

    func beginStartup() {
        stopStartupTimers()
        startupState = .waiting
        backendExited = false
        currentView = "starting"
        notice = ""
        lastStartupFailure = nil
        render()
        startupTimer = Timer.scheduledTimer(withTimeInterval:0.2,repeats:true) { [weak self] _ in
            guard let self,self.startupState == .waiting,!self.terminating else{return}
            self.refresh()
        }
        startupDeadlineTimer = Timer.scheduledTimer(withTimeInterval:startupTimeout,repeats:false) { [weak self] _ in
            guard let self,self.startupState == .waiting,!self.terminating else{return}
            if let failure=self.lastStartupFailure {NSLog("Bifröst startup timed out: %@",failure)}
            self.failStartup("Bifröst could not finish starting in time. Quit and reopen Bifröst.")
        }
    }

    func stopStartupTimers() {
        startupTimer?.invalidate();startupTimer=nil
        startupDeadlineTimer?.invalidate();startupDeadlineTimer=nil
    }

    func failStartup(_ message:String) {
        guard !terminating else{return}
        stopStartupTimers()
        startupState = .failed
        currentView = "bridge-error"
        notice=message
        busy=false;activePath=nil
        render()
    }

    func aboutPanelOptions(bundleInfo: [String: Any]) -> [NSApplication.AboutPanelOptionKey: Any] {
        let core = status["version"] as? String
        guard let version = bundleInfo["BifrostVersion"] as? String
                ?? bundleInfo["CFBundleShortVersionString"] as? String ?? core else { return [:] }
        // AppKit otherwise appends CFBundleVersion in parentheses. Both
        // numeric bundle keys describe the same release; BifrostVersion also
        // identifies prereleases such as 3.0.0-beta.3.
        var options: [NSApplication.AboutPanelOptionKey: Any] = [.applicationVersion: version, .version: ""]
        var details = ["Original work by xjin6"]
        if let date = bundleInfo["BifrostBuildDate"] as? String, !date.isEmpty { details.append(date) }
        if let core = core, !core.isEmpty, core != version {
            details.append("Core " + core)
        }
        var credits = details.joined(separator: " · ")
        if let summary = status["imageSummary"] as? String, !summary.isEmpty {
            credits += "\n\n" + summary
        }
        options[.credits] = NSAttributedString(string: credits)
        return options
    }

    var reduceTransparencyRequested: Bool {
        forcedReduceTransparency ?? NSWorkspace.shared.accessibilityDisplayShouldReduceTransparency
    }
    var increaseContrastRequested: Bool {
        forcedIncreaseContrast ?? NSWorkspace.shared.accessibilityDisplayShouldIncreaseContrast
    }
    func panelFill(_ colors: NativeColors) -> NSColor {
        let rgb:UInt32=NativeColors.dark ? 0x191b20:0xffffff
        return NativeColors.rgba(rgb,materialIsActive ? (NativeColors.dark ? 0.90:0.88):1)
    }
    func panelBorder(_ colors: NativeColors) -> NSColor {
        if increaseContrastRequested {return colors.text}
        return NativeColors.rgb(NativeColors.dark ? 0x2b2e35:0xe1e4e8)
    }
    func rowDivider(_ colors: NativeColors) -> NSColor {
        if increaseContrastRequested {return colors.text}
        return NativeColors.rgba(NativeColors.dark ? 0x43464e:0x606775,NativeColors.dark ? 0.22:0.055)
    }
    func tileFill(_ colors: NativeColors) -> NSColor {
        let rgb:UInt32=NativeColors.dark ? 0x1c1e23:0xeff1f4
        return NativeColors.rgba(rgb,materialIsActive ? 0.94:1)
    }
    func syncMaterial() {
        guard window != nil else{return}
        let enabled = !reduceTransparencyRequested && !increaseContrastRequested
        materialIsActive=enabled
        materialView?.isHidden = !enabled
        materialView?.state = enabled ? .active:.inactive
        window.isOpaque = !enabled
        window.backgroundColor = enabled ? .clear:NativeColors.current.background
        shellBackgroundView?.needsDisplay=true
        dashboardView?.needsDisplay=true
        controls["connectedDecoration"]?.needsDisplay=true
        controls["deviceDecoration"]?.needsDisplay=true
        dither.needsDisplay=true
    }
    func setProviderLaunchStatus(_ key:String,_ value:ProviderLaunchStatus?,clearAfter delay:TimeInterval?=nil) {
        let revision=UUID();providerLaunchRevision[key]=revision
        if let value {providerLaunchStatus[key]=value}else{providerLaunchStatus.removeValue(forKey:key)}
        if value == nil {(controls[key+"Launch"] as? NativeButton)?.failed=false}
        controls[key]?.needsDisplay=true;controls[key+"Launch"]?.needsDisplay=true
        updateProviderAccessibility(key,announce:true)
        guard let delay else{return}
        DispatchQueue.main.asyncAfter(deadline:.now()+delay) {[weak self] in
            guard let self,self.providerLaunchRevision[key]==revision else{return}
            self.providerLaunchStatus.removeValue(forKey:key)
            (self.controls[key+"Launch"] as? NativeButton)?.failed=false
            self.controls[key]?.needsDisplay=true;self.controls[key+"Launch"]?.needsDisplay=true
            self.updateProviderAccessibility(key,announce:true)
        }
    }
    func providerName(_ key:String)->String {
        Provider.all.first { $0.id == key }?.name ?? key
    }
    func providerStatusText(_ key:String)->String {
        switch providerLaunchStatus[key] {
        case .opening: return "Opening…"
        case .failed: return "Open failed"
        case .restartRequired: return "Restart required"
        case nil:
            if lastRefreshFailure != nil { return "Status unavailable" }
            guard status[key+"Enabled"] as? Bool == true else {return "Paused"}
            return (activity["labels"] as? [String:String])?[key] ?? "Active"
        }
    }
    func postProviderAnnouncement(_ message:String,element:NSView) {
        NSAccessibility.post(element:element,notification:.announcementRequested,userInfo:[
            .announcement:message,
            .priority:NSAccessibilityPriorityLevel.high.rawValue
        ])
    }
    func updateProviderAccessibility(_ key:String,announce:Bool) {
        guard let row=controls[key] as? NativeButton,let launcher=controls[key+"Launch"] as? NativeButton else{return}
        let name=providerName(key),value=providerStatusText(key),previous=providerAccessibilityState[key]
        providerAccessibilityState[key]=value
        row.setAccessibilityLabel(name)
        row.setAccessibilityValue(value)
        row.setAccessibilityHelp("Toggle \(name). Current status: \(value).")
        row.setAccessibilityRoleDescription("\(name) platform switch")
        launcher.setAccessibilityLabel("Open \(name)")
        launcher.setAccessibilityValue(value)
        launcher.setAccessibilityHelp("Open \(name). Current status: \(value).")
        launcher.setAccessibilityRoleDescription("\(name) launcher")
        guard previous?.components(separatedBy:" · ").first != value.components(separatedBy:" · ").first else{return}
        NSAccessibility.post(element:row,notification:.valueChanged)
        NSAccessibility.post(element:launcher,notification:.valueChanged)
        if announce {postProviderAnnouncement("\(name): \(value)",element:row)}
    }

    func menuNeedsUpdate(_ menu: NSMenu) {
        if menu === statusItem?.menu { updateStatusMenu() }
    }

    func startServer() {
        guard let resources = Bundle.main.resourceURL else { showError("The app bundle has no resources."); return }
        guard let binary = Bundle.main.object(forInfoDictionaryKey: "BifrostCore") as? String,
              binary == "bifrost-arm64" else { failStartup("Missing Bifröst core metadata."); return }
        let process = Process()
        process.executableURL = resources.appendingPathComponent("bin/\(binary)")
        process.arguments = ["--no-open"]
        var environment = ProcessInfo.processInfo.environment
        environment["BIFROST_APP_PATH"] = Bundle.main.bundleURL.path
        environment["BIFROST_CONTROL_TOKEN"] = controlToken
        process.environment = environment
        let input = Pipe()
        process.standardInput = input
        serverInput = input
        process.terminationHandler = { [weak self] process in
            DispatchQueue.main.async {
                self?.serverDidTerminate(process)
            }
        }
        do { try process.run(); serverProcess = process }
        catch {failStartup("Bifröst could not start its local bridge: \(error.localizedDescription)")}
    }

    func serverDidTerminate(_ process:Process) {
        let reason=process.terminationReason == .uncaughtSignal ? "signal":"exit status"
        // NSLog persists the launcher-side outcome in the macOS log, including
        // signals that may not have reached the child's own cleanup logger.
        NSLog("Bifröst bridge ended: %@ %d; requestedQuit=%@",reason,process.terminationStatus,terminating ? "true":"false")
        if terminating {
            completeRequestedTermination()
            return
        }
        backendExited=true
        stateRevision &+= 1
        refreshing=false
        failStartup("The native bridge stopped unexpectedly (\(reason) \(process.terminationStatus)). Quit and reopen Bifröst.")
        showWindow()
    }

    func completeRequestedTermination() {NSApp.reply(toApplicationShouldTerminate:true)}

    func request(_ path: String, body: [String: Any]? = nil,
                 completion: @escaping ([String: Any]?, String?) -> Void) {
        guard serverProcess?.isRunning == true else { completion(nil, "The native bridge is not running."); return }
        guard let url = URL(string: "http://127.0.0.1:\(UI_PORT)\(path)") else { completion(nil, "Invalid local URL."); return }
        var request = URLRequest(url: url)
        if path.hasPrefix("/api/quit/") {request.timeoutInterval = 4}
        if body == nil {request.timeoutInterval = startupState == .waiting ? 1:10}
        request.setValue("Bearer \(controlToken)", forHTTPHeaderField: "Authorization")
        if let body {
            request.httpMethod = "POST"
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
            do { request.httpBody = try JSONSerialization.data(withJSONObject: body) }
            catch { completion(nil, error.localizedDescription); return }
        }
        localSession.dataTask(with: request) { data, response, error in
            var result: [String: Any]?
            var message = error?.localizedDescription
            if message == nil,
               (response as? HTTPURLResponse)?.value(forHTTPHeaderField: "X-Bifrost-Native") != "1" {
                message = "The native bridge is unavailable. Another app may be using its ports."
            }
            if let data, message == nil {
                do {
                    result = try JSONSerialization.jsonObject(with: data) as? [String: Any]
                    if result == nil { message = "The native bridge returned an invalid response." }
                } catch { message = error.localizedDescription }
                if let response = response as? HTTPURLResponse, response.statusCode != 200 {
                    let code = result?["error"] as? String ?? "Native bridge error \(response.statusCode)."
                    if let name = Provider.all.first(where: { $0.open == path })?.name {message=(self.launchMessages[code] ?? self.launchMessages["launch_failed"] ?? "Could not open {app}.").replacingOccurrences(of:"{app}",with:name)} else {message=code}
                }
            }
            let finalResult = message == nil ? result : nil
            let finalMessage = message
            DispatchQueue.main.async { completion(finalResult, finalMessage) }
        }.resume()
    }

    func refresh() {
        guard !refreshing, !terminating, !busy, !backendExited else { return }
        refreshing = true
        let revision = stateRevision
        let waitingAtPollStart = waitingToQuit
        request("/api/status") { [weak self] value, error in
            guard let self else { return }
            guard revision == self.stateRevision,!self.terminating,!self.backendExited else { self.refreshing = false; return }
            if let value {
                if value["ready"] as? Bool == false {
                    self.refreshing=false
                    self.render()
                    return
                }
                guard let connected=value["connected"] as? Bool else {
                    self.refreshing=false
                    self.handleRefreshFailure("The native bridge returned an incomplete startup status.")
                    return
                }
                let firstReady=self.startupState != .ready
                self.startupState = .ready
                self.stopStartupTimers()
                self.status = value
                if waitingAtPollStart && self.waitingToQuit && self.inFlight["total"] == 0 { self.finishQuit(); return }
                if !connected { self.history.removeAll { $0.0=="connected" || $0.0=="insights" };self.creditNoticeSeen=false }
                self.receiveModelReport(connected)
                if firstReady || self.notice == self.lastRefreshFailure {self.notice=""}
                self.lastStartupFailure=nil;self.lastRefreshFailure=nil
                if firstReady {self.currentView=connected ? "connected":"idle"}
                else if !["settings","insights"].contains(self.currentView),connected {self.currentView="connected"}
                else if ["connected","insights"].contains(self.currentView),!connected {self.currentView="idle"}
                self.render()
            } else {
                self.refreshing=false
                self.handleRefreshFailure(error ?? "The native bridge did not return a status.")
                return
            }
            self.request("/api/settings") { [weak self] value, error in
                guard let self else { return }
                self.refreshing = false
                guard revision == self.stateRevision,!self.terminating,!self.backendExited else { return }
                if let value {
                    self.settings = value
                    self.closeToTray = value["closeToTray"] as? Bool ?? true
                    if !self.startupHandled {
                        self.startupHandled = true
                        if ProcessInfo.processInfo.arguments.contains("--startup"), self.closeToTray {
                            self.window.orderOut(nil)
                            self.dither.sync()
                        }
                    }
                }
                self.render()
            }
        }
    }

    func pollDevice() {
        guard !deviceCode.isEmpty, !busy, Date() >= nextPoll else { return }
        if Date() >= expires { endDevice("Code expired. Connect again to get a new code."); return }
        action("/api/poll", ["device_code": deviceCode])
    }

    @objc func connect() { action("/api/start") }
    @objc func tokenView() { currentView = "token"; notice = ""; render(); window.makeFirstResponder(controls["token"]) }
    @objc func login() {
        let token = (controls["token"] as? NSSecureTextField)?.stringValue.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if !token.isEmpty { action("/api/token-login", ["token": token]) }
    }
    @objc func toggleCodex() { action(Provider.named("codex").toggle) }
    @objc func toggleClaude() { action(Provider.named("claude").toggle) }
    @objc func toggleGrok() { action(Provider.named("grok").toggle) }
    @objc func toggleAntigravity() { action(Provider.named("antigravity").toggle) }
    @objc func toggleWorkBuddy() { action(Provider.named("workbuddy").toggle) }
    @objc func openClaude() { action(Provider.named("claude").open) }
    @objc func openCodex() { action(Provider.named("codex").open) }
    @objc func openGrok() { action(Provider.named("grok").open) }
    @objc func openAntigravity() { action(Provider.named("antigravity").open) }
    @objc func openWorkBuddy() { action(Provider.named("workbuddy").open) }
    @objc func disconnect() { action("/api/disconnect") }
    @objc func settingsView() { guard startupState == .ready, !busy, currentView != "device" else { return }; enterPage("settings") }
    @objc func saveStartup() { action("/api/settings", ["startAtLogin": (controls["startup"] as? NSButton)?.state == .on]) }
    @objc func saveTray() { action("/api/settings", ["closeToTray": (controls["tray"] as? NSButton)?.state == .on]) }

    @objc func copyCode() {
        NSPasteboard.general.clearContents()
        if !NSPasteboard.general.setString((controls["code"] as? NativeLabel)?.stringValue ?? "", forType: .string) { notice = "Could not write clipboard." }
        else {showCopiedState()}
        render()
    }
    func showCopiedState() {
        copiedReset?.invalidate();copied=true;render()
        copiedReset=Timer.scheduledTimer(withTimeInterval:2,repeats:false){[weak self] _ in
            guard let self else{return};self.copied=false;self.copiedReset=nil;self.render()
        }
    }
    @objc func openGitHub() {
        guard let url = URL(string: verificationURL), url.scheme == "https" else { notice = "Invalid GitHub verification URL."; render(); return }
        if !NSWorkspace.shared.open(url) { notice = "Could not open GitHub."; render() }
    }
    @objc func openProject() {
        if !NSWorkspace.shared.open(URL(string: "https://github.com/wxbbb42/Copilot-Proxy-App")!) {
            notice = "Could not open the project page."
            render()
        }
    }
    @objc func toggleTheme() {
        let dark = NSApp.effectiveAppearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
        let systemDark=UserDefaults.standard.string(forKey:"AppleInterfaceStyle")=="Dark"
        action("/api/appearance",["appearance":nextThemeMode(currentDark:dark,systemDark:systemDark)])
    }
    @objc func showWindow() {
        NSApp.setActivationPolicy(.regular)
        if window.isMiniaturized { window.deminiaturize(nil) }
        window.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
        dither.sync()
    }
    func windowShouldClose(_ sender: NSWindow) -> Bool {
        if !closeToTray { return true }
        sender.orderOut(nil)
        syncAnimation()
        return false
    }
    @objc func syncAnimation() {
        syncMaterial()
        dither.sync()
        if !window.isVisible || window.isMiniaturized || !window.occlusionState.contains(.visible) || NSApp.isHidden || NSWorkspace.shared.accessibilityDisplayShouldReduceMotion {
            for view in controls.values {
                (view as? NativeButton)?.stopTransitions()
                (view as? NativeButton)?.setHover(false)
                view.layer?.removeAnimation(forKey:"page-fade-in")
                view.layer?.removeAnimation(forKey:"button-press")
                view.layer?.removeAnimation(forKey:"hover")
                if view is NativeButton {view.layer?.transform=CATransform3DIdentity}
            }
        }
    }
    func windowDidChangeOcclusionState(_ notification: Notification) { syncAnimation() }
    func windowDidMiniaturize(_ notification: Notification) { syncAnimation() }
    func windowDidDeminiaturize(_ notification: Notification) { syncAnimation() }
    func applicationDidHide(_ notification: Notification) { syncAnimation() }
    func applicationDidUnhide(_ notification: Notification) { syncAnimation() }
    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool { showWindow(); return true }
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { !closeToTray }
    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        if terminating { return .terminateLater }
        if !quitApproved, serverProcess?.isRunning == true, startupState == .ready, status["inFlight"] != nil {
            DispatchQueue.main.async { [weak self] in self?.requestSafeQuit() }
            return .terminateCancel
        }
        terminating = true
        stopStartupTimers()
        desktopTimer?.invalidate()
        dither.timer?.invalidate(); dither.timer = nil
        guard serverProcess?.isRunning == true else {return .terminateNow}
        notice = "Restoring client configurations..."
        render()
        // EOF requests graceful cleanup from our own native child; never force-kill it.
        serverInput?.fileHandleForWriting.closeFile()
        return .terminateLater
    }
    func applicationWillTerminate(_ notification: Notification) {
        terminating=true
        stopStartupTimers()
        desktopTimer?.invalidate()
        copiedReset?.invalidate();copiedReset=nil
        dither.timer?.invalidate(); dither.timer = nil
        NSWorkspace.shared.notificationCenter.removeObserver(self)
        serverInput?.fileHandleForWriting.closeFile()
        localSession.invalidateAndCancel()
        if let item = statusItem { NSStatusBar.system.removeStatusItem(item) }
    }
    func showError(_ message: String) {
        let alert = NSAlert()
        alert.messageText = "Bifröst"
        alert.informativeText = message
        alert.alertStyle = .warning
        alert.runModal()
    }
}
