import Cocoa

extension AppDelegate {
    func handleRefreshFailure(_ message:String) {
        guard !terminating,!backendExited else{return}
        if startupState == .waiting {
            lastStartupFailure=message
            // A spawned child has not necessarily bound its local HTTP port yet.
            // Keep the neutral first frame until a ready status or the deadline.
            render()
            return
        }
        if startupState == .ready {lastRefreshFailure=message;notice=message;render()}
    }

    func action(_ path: String, _ body: [String: Any] = [:]) {
        guard !busy, !terminating,startupState == .ready else { return }
        var payload=body
        if path=="/api/disconnect" {
            payload["interruptCount"] = inFlight["total"] ?? 0
        } else if let provider=Provider.all.first(where:{$0.toggle==path}),status[provider.enabled] as? Bool == true {
            payload["interruptCount"] = inFlight[provider.id] ?? 0
        }
        guard confirmAction(path) else { return }
        busy = true
        activePath=path
        if path == "/api/token-login" {tokenInvalid=false}
        let launchProvider = Provider.all.first { $0.open == path }?.id
        let launchKey=launchProvider.map{$0+"Launch"}
        if let launchKey {(controls[launchKey] as? NativeButton)?.failed=false}
        if let launchProvider {setProviderLaunchStatus(launchProvider,.opening)}
        stateRevision &+= 1
        noticeRevision = UUID()
        let revision = noticeRevision
        actionFocus = window.firstResponder
        if let field = controls.values.first(where: {
            ($0 as? NSTextField)?.currentEditor() === window.firstResponder
        }) { actionFocus = field }
        notice = launchProvider == nil ? "Working...":""
        render()
        request(path, body: payload) { [weak self] value, error in
            guard let self else { return }
            guard !self.terminating,!self.backendExited,self.startupState == .ready else{return}
            self.busy = false
            self.activePath=nil
            self.notice = launchProvider == nil ? error ?? "":""
            if let launchKey {(self.controls[launchKey] as? NativeButton)?.failed=error != nil}
            if let launchProvider,error != nil {self.setProviderLaunchStatus(launchProvider,.failed,clearAfter:6)}
            if let error {
                if path == "/api/poll" { self.endDevice("Could not verify the code. Connect again."); return }
                if path == "/api/token-login" {self.tokenInvalid=false;self.actionFocus=self.controls["login"]}
                if path == "/api/disconnect" || path.hasPrefix("/api/toggle-") {
                    let alert = NSAlert()
                    alert.messageText = path == "/api/disconnect" ? "Disconnect failed" : "Bridge change failed"
                    alert.informativeText = error
                    alert.addButton(withTitle:"OK")
                    if path == "/api/disconnect" {alert.addButton(withTitle:"Retry")}
                    self.showWindow()
                    alert.beginSheetModal(for:self.window){ reply in
                        if reply == .alertSecondButtonReturn {self.disconnect()}
                    }
                }
            }
            if let value, error == nil {
                switch path {
                case "/api/models/refresh":
                    self.pendingModelRefresh = value["id"] as? String
                    self.refresh()
                case "/api/start":
                    if let code = value["user_code"] as? String, let device = value["device_code"] as? String {
                        self.deviceCode = device
                        self.verificationURL = value["verification_uri"] as? String ?? ""
                        (self.controls["browser"] as? NSButton)?.title = self.verificationURL
                        self.setLabel("code", code)
                        self.currentView = "device"
                        self.pollInterval = max(1, value["interval"] as? Double ?? 5)
                        self.nextPoll = Date().addingTimeInterval(self.pollInterval)
                        self.expires = Date().addingTimeInterval(value["expires_in"] as? Double ?? 900)
                        self.openGitHub()
                        self.actionFocus = self.controls["copy"]
                    } else { self.notice = "GitHub did not return a device code." }
                case "/api/token-login", "/api/poll":
                    if value["ok"] as? Bool == true {
                        self.tokenInvalid=false
                        self.deviceCode = ""
                        (self.controls["token"] as? NSSecureTextField)?.stringValue = ""
                        self.currentView = "connected"
                        self.actionFocus = self.controls["claude"]
                        self.refresh()
                    } else if value["pending"] as? Bool == true {
                        let reason = value["error"] as? String ?? ""
                        if reason == "slow_down" { self.pollInterval += 5 }
                        else if reason != "authorization_pending", !reason.isEmpty {
                            self.endDevice(reason == "access_denied" ? "Access denied. Connect again to retry." : "Code expired. Connect again to get a new code.")
                            return
                        }
                        self.nextPoll = Date().addingTimeInterval(self.pollInterval)
                    } else {
                        self.notice = ["invalid_token": "That token isn't valid. Check you copied the whole thing.",
                                       "no_copilot": "This token works, but the account has no Copilot access. A new token won't help — the subscription needs checking.",
                                       "network": "Couldn't reach GitHub. Check your connection and try again."][value["reason"] as? String ?? ""] ?? "GitHub couldn't verify this token right now. Try again in a moment."
                        if path=="/api/token-login" {
                            self.tokenInvalid = value["reason"] as? String == "invalid_token"
                            self.actionFocus=self.controls[self.tokenInvalid ? "token":"login"]
                        } else { self.endDevice(self.notice); return }
                    }
                case "/api/settings":
                    self.settings = value
                    self.closeToTray = value["closeToTray"] as? Bool ?? self.closeToTray
                    self.notice = "Settings saved."
                case _ where Provider.all.contains(where: { $0.toggle == path }):
                    for field in Provider.all.map(\.enabled) {
                        if let enabled = value[field] as? Bool { self.status[field] = enabled }
                    }
                case _ where launchProvider != nil:
                    if let launchProvider {self.setProviderLaunchStatus(launchProvider,nil)}
                case "/api/disconnect":
                    self.currentView = value["next"] as? String == "token" ? "token" : "idle"
                    self.actionFocus = self.controls["connect"]
                    if self.currentView == "token" { self.actionFocus = self.controls["token"] }
                    self.status["connected"] = false
                    self.refresh()
                case "/api/appearance": self.status["appearance"] = value["appearance"]
                default: self.refresh()
                }
                if value["restartRequired"] as? Bool == true {
                    if let launchProvider {self.setProviderLaunchStatus(launchProvider,.restartRequired,clearAfter:10)}
                    else {
                        self.notice = self.launchMessages["antigravity_restart_required"] ?? "Quit and reopen the Bifröst Antigravity profile to refresh its models. Your personal Antigravity window is separate."
                        DispatchQueue.main.asyncAfter(deadline:.now()+10) { [weak self] in
                            guard let self, self.noticeRevision==revision else{return}; self.notice="";self.render()
                        }
                    }
                }
            }
            self.render()
            if let focus = self.actionFocus as? NSView, !focus.isHidden {
                self.window.makeFirstResponder(focus)
            }
            if self.tokenInvalid { (self.controls["token"] as? NSSecureTextField)?.selectText(nil) }
            if let error {
                if path == "/api/models/refresh" { self.showModelReport(error) }
                self.refresh()
            }
        }
    }
}
