import Cocoa

extension AppDelegate {
    @objc func showAbout() {
        NSApp.orderFrontStandardAboutPanel(options: aboutPanelOptions(bundleInfo: Bundle.main.infoDictionary ?? [:]))
    }

    func setUpMainMenu() {
        let main = NSMenu()
        let appItem = NSMenuItem()
        main.addItem(appItem)
        let appMenu = NSMenu()
        appMenu.addItem(withTitle: "About Bifröst", action: #selector(showAbout), keyEquivalent: "").target = self
        appMenu.addItem(NSMenuItem.separator())
        installActions(appMenu, shortcuts:true)
        appMenu.addItem(NSMenuItem.separator())
        appMenu.addItem(withTitle: "Hide Bifröst", action: #selector(NSApplication.hide(_:)), keyEquivalent: "h")
        appMenu.addItem(withTitle: "Show All", action: #selector(NSApplication.unhideAllApplications(_:)), keyEquivalent: "")
        appMenu.addItem(NSMenuItem.separator())
        appMenu.addItem(withTitle: "Quit Bifröst", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q")
        appItem.submenu = appMenu
        let edit = NSMenuItem()
        main.addItem(edit)
        let menu = NSMenu(title: "Edit")
        menu.addItem(withTitle: "Undo", action: Selector(("undo:")), keyEquivalent: "z")
        let redo = menu.addItem(withTitle: "Redo", action: Selector(("redo:")), keyEquivalent: "z")
        redo.keyEquivalentModifierMask = [.command, .shift]
        menu.addItem(NSMenuItem.separator())
        menu.addItem(withTitle: "Cut", action: #selector(NSText.cut(_:)), keyEquivalent: "x")
        menu.addItem(withTitle: "Copy", action: #selector(NSText.copy(_:)), keyEquivalent: "c")
        menu.addItem(withTitle: "Paste", action: #selector(NSText.paste(_:)), keyEquivalent: "v")
        menu.addItem(withTitle: "Select All", action: #selector(NSText.selectAll(_:)), keyEquivalent: "a")
        edit.submenu = menu
        NSApp.mainMenu = main
    }

    func setUpStatusItem() {
        statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
        statusItem?.button?.title = ""
        statusItem?.button?.image = statusBarBrandImage()
        statusItem?.button?.imagePosition = .imageOnly
        statusItem?.button?.toolTip = "Bifröst"
        statusItem?.button?.setAccessibilityLabel("Bifröst")
        let menu = NSMenu()
        menu.autoenablesItems = false
        menu.delegate = self
        let summary = menu.addItem(withTitle:"",action:nil,keyEquivalent:"")
        summary.tag = 501
        summary.isEnabled = false
        for provider in Provider.all {
            let field = provider.enabled, title = provider.name, artwork = provider.menu
            let action = provider.actions.toggle
            let item = NSMenuItem(title: title, action: action, keyEquivalent: "")
            item.target = self
            if let active = bundledMenuArtwork(artwork),
               let inactive = bundledMenuArtwork(artwork, opacity: 0.52) {
                statusBridgeArtwork[field] = (active, inactive)
                item.image = inactive
            }
            statusBridgeItems[field] = item
            menu.addItem(item)
        }
        let placeholder = NSMenuItem(title: "Checking bridges…", action: nil, keyEquivalent: "")
        placeholder.isEnabled = false
        statusPlaceholder = placeholder
        menu.addItem(placeholder)
        menu.addItem(NSMenuItem.separator())
        installActions(menu, shortcuts:false)
        menu.addItem(NSMenuItem.separator())
        let show = menu.addItem(withTitle: "Show Bifröst", action: #selector(showWindow), keyEquivalent: "")
        show.target = self
        menu.addItem(NSMenuItem.separator())
        menu.addItem(withTitle: "Quit Bifröst", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "")
        statusItem?.menu = menu
        updateStatusMenu()
    }

    func installActions(_ menu:NSMenu,shortcuts:Bool) {
        menu.autoenablesItems = false
        for (title,action,key) in [("Usage Insights…",#selector(insightsView),"i"),
                                    ("Refresh Models",#selector(refreshModels),"r"),
                                    ("Settings…",#selector(settingsView),","),
                                    ("Check for Updates…",#selector(checkForUpdates),"")] {
            menu.addItem(withTitle:title,action:action,keyEquivalent:shortcuts ? key:"").target=self
        }
    }

    func updateStatusMenu() {
        let connected = startupState == .ready && !backendExited && !terminating &&
            status["connected"] as? Bool == true
        let actionable = connected && !busy
        if let summary = statusItem?.menu?.item(withTag:501) {
            summary.isHidden = !connected
            let count = activity["count"] as? Int ?? 0
            let credits = usageValues.map { String(format:"  ·  %.0f%% credits used",100*$0.0/$0.1) } ?? ""
            summary.title = lastRefreshFailure != nil ? "Status unavailable" : (count == 0 ? "Idle" : "\(count) in progress") + credits
            statusItem?.button?.toolTip = connected ? "Bifröst · " + summary.title : "Bifröst"
        }
        for menu in [statusItem?.menu,NSApp.mainMenu?.items.first?.submenu] {
            for item in menu?.items ?? [] {
                switch item.action {
                case #selector(insightsView): item.isEnabled=actionable
                case #selector(refreshModels):
                    item.isEnabled=actionable && !checkingModels
                    item.title=checkingModels ? "Checking Models…" : "Refresh Models"
                case #selector(settingsView): item.isEnabled = startupState == .ready && !busy && currentView != "device"
                case #selector(checkForUpdates):
                    item.isEnabled = startupState == .ready && !checkingUpdates
                    item.title=checkingUpdates ? "Checking for Updates…" : "Check for Updates…"
                default: break
                }
            }
        }
        for (field, item) in statusBridgeItems {
            let enabled = connected && status[field] as? Bool == true
            item.isHidden = false
            item.isEnabled = actionable
            item.toolTip = !connected ? "Connect with GitHub first" : enabled ? "Active — click to pause" : "Paused — click to activate"
            let provider = Provider.all.first { $0.enabled == field }
            let live = provider.map { providerStatusText($0.id) } ?? ""
            let name = provider?.name ?? item.title
            if let provider,enabled {
                let pending = reopen[provider.id] == true ? " · Reopen if running" : ""
                item.toolTip = name + " · " + live + pending + " · Click to pause"
            }
            item.attributedTitle = NSAttributedString(string: enabled && live != "Active" ? name+"    "+live : name,
                attributes: [.foregroundColor: enabled ? NSColor.labelColor : NSColor.secondaryLabelColor])
            if let images = statusBridgeArtwork[field] {
                item.image = enabled ? images.active : images.inactive
            }
        }
        statusPlaceholder?.title = terminating ? "Stopping Bifröst…" :
            startupState == .waiting ? "Checking bridges…" :
            backendExited || startupState == .failed ? "Bridge unavailable" :
            connected ? "No active bridges" : "Not connected"
        statusPlaceholder?.isHidden = connected
    }
}
