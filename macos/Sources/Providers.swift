import Cocoa

struct Provider: Decodable {
    let id, name, menu, support: String
    var enabled: String { id + "Enabled" }
    var open: String { "/api/" + id + "/open" }
    var toggle: String { "/api/toggle-" + id }

    var actions: (toggle: Selector, open: Selector) {
        switch id {
        case "claude": return (#selector(AppDelegate.toggleClaude), #selector(AppDelegate.openClaude))
        case "codex": return (#selector(AppDelegate.toggleCodex), #selector(AppDelegate.openCodex))
        case "grok": return (#selector(AppDelegate.toggleGrok), #selector(AppDelegate.openGrok))
        case "antigravity": return (#selector(AppDelegate.toggleAntigravity), #selector(AppDelegate.openAntigravity))
        case "workbuddy": return (#selector(AppDelegate.toggleWorkBuddy), #selector(AppDelegate.openWorkBuddy))
        default: preconditionFailure("Missing provider controls for \(id)")
        }
    }

    static let all: [Provider] = {
        guard let url = Bundle.main.url(forResource: "providers", withExtension: "json"),
              let data = try? Data(contentsOf: url),
              let entries = try? JSONDecoder().decode([Provider].self, from: data) else {
            fatalError("Missing or invalid bundled provider manifest")
        }
        return entries
    }()

    static func named(_ id: String) -> Provider {
        guard let entry = all.first(where: { $0.id == id }) else {
            preconditionFailure("Unknown provider \(id)")
        }
        return entry
    }
}
