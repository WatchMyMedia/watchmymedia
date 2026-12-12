import Foundation
import Testing
@testable import WMMFeatures
import WMMModel

/// Settings › AI's words, as the boards draw them.
@Suite struct AISettingsWordsTests {
    private let now = ISO8601DateFormatter().date(from: "2026-12-12T10:00:00Z")!

    private var key: AIOwnKey {
        AIOwnKey(provider: "anthropic", providerName: "Anthropic", model: "claude-opus-5-5", modelName: "Claude Opus 5.5", last4: "7Q2f",
                 addedAt: now.addingTimeInterval(-9 * 86_400), lastUsedAt: now.addingTimeInterval(-3_600))
    }

    @Test func theKeyIsNamedAndNeverShown() {
        #expect(AISettingsWords.keyTitle(key) == "Anthropic · Claude Opus 5.5")
        #expect(AISettingsWords.keyLine(key, now: now) == "Ends in ••••7Q2f · last used today")
        var unused = key
        unused.lastUsedAt = nil
        #expect(AISettingsWords.keyLine(unused, now: now) == "Ends in ••••7Q2f · not used yet")
        let inUse = AIKeyInUse(whose: .own, provider: "anthropic", providerName: "Anthropic", model: "m", modelName: "Claude Opus 5.5", pictures: true)
        #expect(AISettingsWords.tvKeyLine(inUse, last4: "7Q2f") == "Anthropic · Claude Opus 5.5 · ends in 7Q2f")
        #expect(AISettingsWords.tvKeyValue(.own) == "Working" && AISettingsWords.tvKeyValue(.failing) == "Refused")
    }

    @Test func theLedeNamesTheServerAndWhoseKey() {
        let my = MyAI(status: AIStatus(state: .own, features: [], admin: "Robin"), ownKeysAllowed: true, serverKey: true, switches: [], ownKey: key)
        #expect(AISettingsWords.lede(my, serverName: "Harbour House", now: now)
            == "The AI features use your own Anthropic key on Harbour House, on every device you sign in on.")
        let tv = AIStatus(state: .own, features: [], key: AIKeyInUse(whose: .own, provider: "anthropic", providerName: "Anthropic", model: "m", modelName: "M", pictures: true))
        #expect(AISettingsWords.tvLede(tv, serverName: "Harbour House") == "On for you, using your own Anthropic key. The same on every device you sign in on.")
        #expect(AISettingsWords.whoSees(admin: "Robin") == "Nobody, once it is saved: not Robin, and not you. Robin sees only that you use your own key.")
    }

    @Test func theRowSaysWhoseKeyIsInUse() {
        #expect(AISettingsWords.rowValue(.own) == "Your key")
        #expect(AISettingsWords.tvRowValue(.own) == "On · your own key")
        #expect(AISettingsWords.tvRowValue(.failing) == "Your key isn’t working")
    }

    @Test func removingSaysWhatGoesAndWhatStays() {
        let words = AISettingsWords.removeDialog(key, serverKey: true, admin: "Robin", serverName: "Harbour House")
        #expect(words.title == "Remove your Anthropic key?")
        #expect(words.lines[0].hasPrefix("The key ending in ••••7Q2f is deleted from Harbour House at once"))
        #expect(words.lines[1].contains("server’s key"))
        #expect(words.confirm == "Remove key" && words.keep == "Keep key")
    }

    @Test func eachKeyProblemSaysNothingWasSaved() {
        for problem in ["refused", "no-credit", "unreachable", "something-new"] {
            let notice = AISettingsWords.keyProblem(AIKeyCheck(ok: false, problem: problem, provider: "anthropic", providerName: "Anthropic"), serverName: "Harbour House", admin: "Robin")
            #expect(notice.body.hasPrefix("Nothing was saved."), "\(problem)")
        }
        #expect(AISettingsWords.keyProblem(AIKeyCheck(ok: false, problem: "refused", provider: "anthropic", providerName: "Anthropic"), serverName: nil, admin: nil)
            == SettingsNotice(title: "Anthropic refused this key", body: "Nothing was saved. Paste it again, or make a new one in Anthropic’s console."))
    }
}
