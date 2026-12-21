import Cocoa

extension AppDelegate {
    var inFlight: [String:Int] { status["inFlight"] as? [String:Int] ?? [:] }
    var reopen: [String:Bool] { modelRefresh["reopen"] as? [String:Bool] ?? [:] }
    var storageWarning: String {
        guard activity["unsaved"] as? Bool == true else { return "" }
        return activity["storage"] as? String ?? "Session only · history unavailable"
    }

    func enterPage(_ page: String) {
        guard currentView != page else { return }
        if let i = history.firstIndex(where: { $0.0 == page }) {
            history.removeSubrange(i...)
        } else {
            let key = controls.first { $0.value === window.firstResponder }?.key
            history.append((currentView,key ?? (currentView=="token" ? "token":nil)))
        }
        currentView = page
        notice = ""
        showWindow()
        render()
        window.makeFirstResponder(controls[page == "insights" ? "period" : "startup"])
    }
    @objc func done() {
        guard !busy else { return }
        let connected = status["connected"] as? Bool == true
        var target = connected ? "connected" : "idle"
        var key: String?
        if ["insights","settings"].contains(currentView),let previous = history.popLast() {
            if connected && ["connected","insights","settings"].contains(previous.0) ||
                !connected && ["idle","token","settings"].contains(previous.0) {
                target = previous.0
                key = previous.1
            }
        }
        if currentView == "device" { clearDevice() }
        currentView = target
        notice = ""
        render()
        let fallback = ["connected":"insights","token":"token","settings":"startup","insights":"period"][target] ?? "connect"
        window.makeFirstResponder(controls[key ?? fallback])
    }
    func clearDevice() {
        deviceCode = ""
        verificationURL = ""
        setLabel("code","")
        nextPoll = .distantFuture
        copiedReset?.invalidate()
        copied = false
    }
    func endDevice(_ reason: String) {
        clearDevice()
        currentView = "idle"
        notice = reason
        actionFocus = controls["connect"]
        render()
        window.makeFirstResponder(controls["connect"])
    }
    @objc func moreActions(_ sender:NSButton) {
        let menu = NSMenu()
        installActions(menu,shortcuts:false)
        let connected = status["connected"] as? Bool == true
        menu.items.first(where:{$0.action == #selector(refreshModels)})?.isEnabled = connected && !checkingModels
        menu.items.first(where:{$0.action == #selector(insightsView)})?.isEnabled = connected
        menu.items.first(where:{$0.action == #selector(checkForUpdates)})?.isEnabled = !checkingUpdates
        menu.popUp(positioning:nil,at:NSPoint(x:0,y:sender.bounds.height),in:sender)
    }
    func confirmAction(_ path:String) -> Bool {
        let provider = Provider.all.first { $0.toggle == path }
        let count = inFlight[provider?.id ?? "total"] ?? 0
        let refresh = path == "/api/models/refresh" && status["codexEnabled"] as? Bool == true && !creditNoticeSeen
        let interrupt = count > 0 && (path == "/api/disconnect" || provider.map { status[$0.enabled] as? Bool == true } == true)
        guard refresh || interrupt else { return true }
        let alert = NSAlert()
        if refresh {
            alert.messageText = "Refresh models?"
            alert.informativeText = "Checking new, changed or previously unavailable Codex models may use Copilot credits."
            alert.addButton(withTitle:"Refresh")
        } else {
            alert.messageText = "Interrupt \(count) ongoing request(s)?"
            alert.informativeText = "Responses in progress may be lost."
            alert.addButton(withTitle:provider == nil ? "Disconnect" : "Pause")
        }
        if interrupt {alert.buttons.first?.keyEquivalent = ""}
        alert.addButton(withTitle:"Cancel").keyEquivalent = "\u{1b}"
        guard alert.runModal() == .alertFirstButtonReturn else {render();return false}
        if path == "/api/models/refresh" {creditNoticeSeen=true}
        return true
    }
    func requestSafeQuit() {
        guard !quitChecking else { return }
        waitingToQuit = false
        quitChecking = true
        request("/api/quit/check",body:[:]) { [weak self] data,_ in
            guard let self else {return}
            self.quitChecking = false
            if let count = data?["pending"] as? Int, count == 0 {
                self.finishQuit()
                return
            }
            let alert = NSAlert()
            if let count = data?["pending"] as? Int {
                alert.messageText = "\(count) request(s) still running"
                alert.informativeText = "Waiting lets them finish and temporarily pauses new requests."
                alert.addButton(withTitle:"Quit When Finished")
            } else {
                alert.messageText = "Could not check active requests"
                alert.addButton(withTitle:"Keep Running")
            }
            alert.addButton(withTitle:"Quit Now")
            alert.addButton(withTitle:"Cancel").keyEquivalent = "\u{1b}"
            self.quitChecking = true
            let choice=alert.runModal()
            self.quitChecking=false
            if choice == .alertSecondButtonReturn {self.finishQuit();return}
            if choice == .alertFirstButtonReturn && data?["pending"] != nil {
                self.request("/api/quit/wait",body:[:]) { result,_ in
                    if let count = result?["pending"] as? Int {
                        if count==0 {self.finishQuit();return}
                        self.waitingToQuit=true
                        self.showWindow()
                        self.render()
                    } else {self.cancelWait()}
                }
            } else {self.cancelWait()}
        }
    }
    func finishQuit() {
        waitingToQuit=false
        quitApproved=true
        NSApp.terminate(nil)
    }
    @objc func cancelWait() {
        waitingToQuit=false
        request("/api/quit/cancel",body:[:]) { [weak self] result,_ in
            guard let self else{return}
            self.waitingToQuit = result == nil
            self.render()
        }
    }
}
