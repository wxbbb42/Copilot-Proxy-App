import Cocoa

// Compiled alongside production AppDelegate in a disposable bundle by visual-check.cjs.
// No startServer or real request is ever invoked by this harness.
final class VisualNative: AppDelegate {
    var fixtures: [(String,String)] = []
    var index = 0
    let output = URL(fileURLWithPath:CommandLine.arguments[1])
    let captureMotion = CommandLine.arguments.contains("--motion")
    var fixedPhase: Double {
        captureMotion ? Double(index % 72) / 20 : (Double(CommandLine.arguments[2]) ?? 1.25)
    }
    let fontVariants: [(String,NSFont)] = [
        ("system-mono-heavy",.monospacedSystemFont(ofSize:32,weight:.heavy)),
        ("system-mono-bold",.monospacedSystemFont(ofSize:32,weight:.bold)),
        ("system-mono-semibold",.monospacedSystemFont(ofSize:32,weight:.semibold)),
        ("menlo-bold",NSFont(name:"Menlo-Bold",size:32)!),
        ("courier-bold",NSFont(name:"Courier-Bold",size:32)!),
        ("andale-mono",NSFont(name:"AndaleMono",size:32) ?? .monospacedSystemFont(ofSize:32,weight:.bold))
    ]
    var testingFonts:Bool {CommandLine.arguments.contains("--fonts")}
    override func request(_ path: String, body: [String:Any]? = nil, completion: @escaping ([String:Any]?,String?)->Void) {completion(nil,"No network in visual checks")}
    override func refresh() {}
    override func startServer() {fatalError("No bridge in visual checks")}
    override func applicationDidFinishLaunching(_ notification: Notification) {
        NSApp.setActivationPolicy(.accessory)
        forcedReduceTransparency=true
        guard createWindow() else {exit(1)}
        startupState = .ready
        dither.frozen=true
        window.title="Bifröst Native Visual Test — isolated"
        if captureMotion {
            fixtures = ["idle","connected","activity"].flatMap { Array(repeating: ("dark", $0), count: 72) }
        } else if testingFonts {fixtures=fontVariants.map{_ in ("dark","device")}}
        else {for theme in ["light","dark"] {for view in ["connected","idle","token","device","no-usage","hover","workbuddy-hover","token-error","connected-launch-error","all-paused","settings","models-new","models-checking","insights","activity","concurrent","unsaved","expired","waiting-quit"] {fixtures.append((theme,view))}}}
        nextFixture()
    }
    func nextFixture() {
        guard index<fixtures.count else {NSApp.terminate(nil);return}
        let (theme,view)=fixtures[index]
        currentView=["no-usage","hover","workbuddy-hover","connected-launch-error","all-paused","models-new","models-checking","activity"].contains(view) ? "connected":view=="token-error" ? "token":view
        status=["connected":true,"username":"example","version":"2.4.3","releaseDate":"2026-11-28","appearance":theme,
                "claudeEnabled":view != "all-paused","codexEnabled":view != "all-paused","grokEnabled":false,"antigravityEnabled":false,"workbuddyEnabled":view=="workbuddy-hover","desktopLaunchSupported":true,
                "claudeDesktopLaunchSupported":true,"grokDesktopLaunchSupported":true,"antigravityDesktopLaunchSupported":true,"workbuddyDesktopLaunchSupported":true]
        if view=="activity" || view=="insights" {
            status["activity"]=["count":2,"running":["codex":1,"claude":1],"models":["codex":"gpt-5.4","claude":"claude-sonnet-4.6"],"labels":["claude":"Streaming · 5s","codex":"Thinking · 18s"],"Today":["Requests":124,"Reports":86,"Success":"97%","Failed":2,"Cancelled":1,"First":"1.28s","Clients":["codex":82,"claude":25,"grok":4,"antigravity":9,"workbuddy":4],"Tokens":"142.4k in · 8.7k out · 94.1k cached"]]
        }
        if status["activity"] == nil {status["activity"]=["count":0,"labels":["codex":"Idle","claude":"Idle","workbuddy":"Idle"]]}
        waitingToQuit = view=="waiting-quit"
        if view=="unsaved" {
            currentView="insights"
            status["activity"]=["unsaved":true,"Today":["Requests":0,"Success":"—","Reports":0,"First":"—"]]
        }
        if view=="concurrent" || waitingToQuit {
            currentView="connected"
            status["activity"]=["count":3,"running":["claude":1,"codex":2],"labels":["claude":"Stalled · 48s","codex":"2 live · Rate limited"]]
            status["inFlight"]=["total":3]
        }
        if view=="models-new" {status["modelRefresh"]=["running":false,"added":["codex":1,"claude":2]]}
        if view=="models-checking" {status["modelRefresh"]=["running":true]}
        if view != "no-usage" {status["usage"]=["creditsUsed":1200.5,"entitlement":1000000,"unlimited":false]}
        settings = ["startAtLogin":false, "closeToTray":true]
        notice=""; tokenInvalid=false; busy=false
        (controls["token"] as? NSTextField)?.stringValue=view=="token-error" ? "example":""
        if view=="token-error" {tokenInvalid=true;notice="That token isn't valid. Check you copied the whole thing."}
        providerLaunchStatus.removeAll()
        if view=="connected-launch-error" {providerLaunchStatus["claude"] = .failed}
        setLabel("code","ABCD-1234")
        if testingFonts {(controls["code"] as? NativeLabel)?.font=fontVariants[index].1}
        verificationURL="https://github.com/login/device"
        (controls["browser"] as? NSButton)?.title=verificationURL
        if view=="expired" {
            currentView="device";deviceCode="expired";nextPoll = .distantPast;expires = .distantPast;pollDevice()
        }
        render()
        (controls["claudeLaunch"] as? NativeButton)?.failed=view=="connected-launch-error"
        window.makeFirstResponder(nil)
        for key in ["claudeLaunch","codexLaunch","grokLaunch","antigravityLaunch","workbuddyLaunch"] {
            (controls[key] as? NativeButton)?.setHover((view=="hover" && key=="claudeLaunch") || (view=="workbuddy-hover" && key=="workbuddyLaunch"))
        }
        dither.phase=fixedPhase;dither.timer?.invalidate();dither.timer=nil;dither.needsDisplay=true
        DispatchQueue.main.asyncAfter(deadline:.now() + (captureMotion && index % 72 != 0 ? 0.001 : 0.3)){
            self.dither.timer?.invalidate();self.dither.timer=nil;self.dither.phase=self.fixedPhase
            let content=self.window.contentView!
            content.needsDisplay=true;content.displayIfNeeded()
            // The WebKit reference excludes the unified native titlebar.
            let dashboard = content.convert(self.dashboardView.bounds, from: self.dashboardView)
            guard let bitmap=content.bitmapImageRepForCachingDisplay(in:dashboard) else{exit(1)}
            content.cacheDisplay(in:dashboard,to:bitmap)
            guard let srgb=bitmap.converting(to:.sRGB,renderingIntent:.default),let png=srgb.representation(using:.png,properties:[:]) else{exit(1)}
            let filename = self.captureMotion ? String(format:"%@-%03d",view,self.index % 72) :
                self.testingFonts ? "native-device-dark-"+self.fontVariants[self.index].0:"native-\(view)-\(theme)"
            try! png.write(to:self.output.appendingPathComponent(filename+".png"))
            let elements=self.controls.map{key,value -> [String:Any] in ["key":key,"x":value.frame.minX,"y":value.frame.minY,"width":value.frame.width,"height":value.frame.height,"hidden":value.isHidden]}
            let json=try! JSONSerialization.data(withJSONObject:["theme":theme,"view":view,"phase":self.fixedPhase,"elements":elements,"materialActive":self.materialIsActive,"providerPanel":["x":32,"y":165,"width":336,"height":260],"ditherVisible":false],options:[.prettyPrinted,.sortedKeys])
            try! json.write(to:self.output.appendingPathComponent(filename+".json"))
            print(filename);self.index+=1;self.nextFixture()
        }
    }
}
let app=NSApplication.shared
let subject=VisualNative()
app.delegate=subject
DispatchQueue.main.asyncAfter(deadline:.now()+90){fputs("Native visual timed out\n",stderr);exit(1)}
app.run()
