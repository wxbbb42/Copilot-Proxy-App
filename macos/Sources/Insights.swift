import Cocoa

extension AppDelegate {
    var activity: [String:Any] { status["activity"] as? [String:Any] ?? [:] }
    var report: [String:Any] { activity[weekly ? "Week":"Today"] as? [String:Any] ?? [:] }

    @objc func insightsView() {
        guard status["connected"] as? Bool == true, !busy else { return }
        enterPage("insights")
    }

    @objc func switchPeriod() { weekly.toggle(); render() }
    @objc func todayView() { weekly=false; render() }
    @objc func weekView() { weekly=true; render() }

    @objc func showBreakdown() {
        let alert = NSAlert()
        alert.messageText = weekly ? "Last 7 days" : "Today"
        let live = activity["details"] as? [String] ?? []
        let summary = report["Summary"] as? String ?? "No recorded requests yet."
        let messages = [storageWarning] + live + [summary]
        alert.informativeText = messages.filter { !$0.isEmpty }.joined(separator:"\n")
        alert.beginSheetModal(for: window)
    }

    @objc func checkForUpdates() {
        guard !checkingUpdates, !terminating, startupState == .ready else { return }
        checkingUpdates = true
        updateStatusMenu()
        request("/api/updates/check",body:[:]) { [weak self] value,error in
            guard let self, !self.terminating else { return }
            self.checkingUpdates = false
            self.updateStatusMenu()
            self.showWindow()
            let available = value?["available"] as? Bool == true
            let alert = NSAlert()
            alert.messageText = error != nil ? "Update check failed" : available ? "A new version is available" : "No newer stable release"
            alert.informativeText = error ?? (value?["message"] as? String ?? "")
            if available { alert.addButton(withTitle:"View release") }
            alert.addButton(withTitle: available ? "Later" : "OK")
            alert.beginSheetModal(for:self.window) { reply in
                if available && reply == .alertFirstButtonReturn {
                    NSWorkspace.shared.open(URL(string:"https://github.com/wxbbb42/Copilot-Proxy-App/releases/latest")!)
                }
            }
        }
    }

    private func ownerRule(_ colors: NativeColors, at y: CGFloat) {
        panelBorder(colors).setFill()
        NSRect(x:32,y:y,width:336,height:1).fill()
    }

    func drawInsights() {
        let c = NativeColors.current
        let data = report
        let requests = data["Requests"] as? Int ?? 0
        let reports = data["Reports"] as? Int ?? 0
        let success = data["Success"] as? String ?? "—"
        func text(_ s:String, _ x:CGFloat,_ y:CGFloat,_ w:CGFloat,_ size:CGFloat,_ color:NSColor,_ bold:Bool=false,_ align:NSTextAlignment = .left) {
            nativeText(s,in:NSRect(x:x,y:y,width:w,height:size+6),font:.systemFont(ofSize:size,weight:bold ? .semibold:.regular),color:color,alignment:align)
        }
        text("Usage insights",32,67,184,19,c.text,true)
        let metrics = [("Requests",String(requests)),("Success",success),("First byte",data["First"] as? String ?? "—")]
        for (i,m) in metrics.enumerated() {
            let x = CGFloat(32+118*i)
            text(m.0,x,111,100,12,c.muted)
            text(m.1,x,130,106,m.1.count > 6 ? 18:24,c.text,true)
        }
        ownerRule(c, at:175)
        text("Requests by client",32,187,310,12,c.text,true)
        let counts=data["Clients"] as? [String:Int] ?? [:]
        for (i,provider) in Provider.all.enumerated() {
            let y=CGFloat(210+24*i)
            let n=counts[provider.id] ?? 0
            text(provider.name,32,y,92,12,c.muted)
            let track=NSRect(x:130,y:y+7,width:186,height:4)
            rounded(track,radius:2,fill:c.track,border:.clear)
            if n>0 {
                var fill=track
                fill.size.width=max(4,186*CGFloat(n)/CGFloat(max(1,requests)))
                rounded(fill,radius:2,fill:c.on,border:.clear)
            }
            text(String(n),317,y,51,12,c.text,true,.right)
        }
        ownerRule(c, at:329)
        text("Tokens",32,339,98,12,c.text,true)
        text("\(reports) of \(requests) requests reported",128,340,240,11,c.muted,false,.right)
        text(data["Tokens"] as? String ?? "No token data reported",32,357,336,12,c.muted)
        if !storageWarning.isEmpty {text(storageWarning,32,373,336,11,c.danger)}
    }
}
