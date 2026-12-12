import Foundation
import Observation
import WMMModel

// Settings › AI, the person's own page: whose key is in use, adding,
// checking, replacing and removing a key of their own, their switches and
// what each sends. A key is typed once and sent to the server: it is never
// stored on the device, never logged and never shown again. Apple TV shows
// the same page without a key's form: a key is added on the web or a phone.

// MARK: - Words

public enum AISettingsWords {
    public static let title = "AI"
    public static let yourKey = "Your key"
    public static let whatYouCanUse = "What you can use"
    public static let whoCanSee = "Who can see your key"
    public static let replaceKey = "Replace key"
    public static let changeModel = "Change model"
    public static let useThisModel = "Use this model"
    public static let removeKey = "Remove key…"
    public static let addYourKey = "Add your key"
    public static let addYourOwnKey = "Add your own key"
    public static let checkAgain = "Check again"
    /// Search settings' name for the key's place on the page.
    public static let yourAIKey = "Your AI key"

    /// The value beside the root's row and the iPad list's: "Your key", "The server’s key".
    public static func rowValue(_ state: AIState) -> String {
        switch state {
        case .own: "Your key"
        case .failing: "Your key isn’t working"
        case .server: "The server’s key"
        case .none: "Not set up"
        case .noaccess: "Off for you"
        case .off: "Off on this server"
        }
    }

    /// Apple TV's line under the group: "On · your own key".
    public static func tvRowValue(_ state: AIState) -> String {
        switch state {
        case .own: "On · your own key"
        case .failing: "Your key isn’t working"
        case .server: "On · the server’s key"
        case .none: "On · no key yet"
        case .noaccess: "Off for you"
        case .off: "Off on this server"
        }
    }

    public static let tvAbout = "Questions while you watch, recaps, search in plain words and Tonight. Yours, on every device."

    /// The line under the title.
    public static func lede(_ my: MyAI, serverName: String?, now: Date, calendar: Calendar = .current) -> String {
        let p = AIWords.providerName(my.ownKey?.provider, name: my.ownKey?.providerName)
        let server = serverName ?? "this server"
        switch my.state {
        case .own:
            return "The AI features use your own \(p) key on \(server), on every device you sign in on."
        case .failing:
            let when = my.ownKey?.refusedAt.map { AIWords.dayOrDate($0, now: now, calendar: calendar) } ?? "recently"
            return "The AI features use your own \(p) key on \(server). It stopped working \(when)."
        case .server:
            return "The AI features work for you on \(server)’s key. Add a key of your own and yours is used instead."
        case .none:
            return "AI features are on for \(server). \(adminName(my.status.admin)) hasn’t shared the server’s key with you, so they need a key of your own."
        case .off, .noaccess:
            return "Questions about what you are watching, recaps and search in plain words, answered by an AI service of your choosing."
        }
    }

    /// Apple TV's line under the title: "On for you, using your own Anthropic key. The same on every device you sign in on."
    public static func tvLede(_ status: AIStatus, serverName: String?) -> String {
        let p = AIWords.providerName(status.key?.provider, name: status.key?.providerName)
        switch status.state {
        case .own: return "On for you, using your own \(p) key. The same on every device you sign in on."
        case .failing: return "Your own \(p) key was refused, so the AI features are off for you until it works."
        case .server: return "On for you, using \(serverName ?? "this server")’s key. The same on every device you sign in on."
        case .none: return "AI features are on for \(serverName ?? "this server"). \(adminName(status.admin)) hasn’t shared the server’s key with you, so they need a key of your own."
        case .noaccess, .off: return keptOut(status.state, admin: status.admin).body
        }
    }

    static func adminName(_ admin: String?, lower: Bool = false) -> String {
        admin ?? (lower ? "this server’s admin" : "This server’s admin")
    }

    /// Off for the server, or for this person: why nothing is here, and who to ask.
    public static func keptOut(_ state: AIState, admin: String?) -> SettingsNotice {
        if state == .noaccess {
            return SettingsNotice(title: "\(admin ?? "An admin") has turned AI features off for your account",
                                  body: "Nothing you do here is sent to any AI service. Ask \(admin.map { "\($0), this server’s admin," } ?? "this server’s admin") if you would like them on.")
        }
        return SettingsNotice(title: "AI features are off on this server",
                              body: "Nothing is sent to any AI service from here. \(admin.map { "\($0), this server’s admin," } ?? "This server’s admin") can turn them on in Settings › Server › AI on the web.")
    }

    /// Failing: the banner over the page.
    public static func failingBanner(_ key: AIOwnKey?, now: Date, calendar: Calendar = .current) -> SettingsNotice {
        let p = AIWords.providerName(key?.provider, name: key?.providerName)
        let when = key?.refusedAt.map { " \(AIWords.partOfDay($0, now: now, calendar: calendar))" } ?? ""
        return SettingsNotice(title: "\(p) refused your key\(when)",
                              body: "The AI features are off for you until it works. The server’s key is not used in its place, and nothing else changed. A key is refused when it was deleted at \(p) or has run out of credit.")
    }

    /// "Anthropic · Claude Opus 5.5".
    public static func keyTitle(_ key: AIOwnKey) -> String {
        "\(AIWords.capital(AIWords.providerName(key.provider, name: key.providerName))) · \(key.modelName)"
    }

    /// "Ends in ••••7Q2f · last used today", "· not used yet", "· refused yesterday".
    public static func keyLine(_ key: AIOwnKey, now: Date, calendar: Calendar = .current) -> String {
        var parts = ["Ends in ••••\(key.last4)"]
        if key.refused, let at = key.refusedAt {
            parts.append("refused \(AIWords.dayOrDate(at, now: now, calendar: calendar))")
        } else if let at = key.lastUsedAt {
            parts.append("last used \(AIWords.dayOrDate(at, now: now, calendar: calendar))")
        } else {
            parts.append("not used yet")
        }
        return parts.joined(separator: " · ")
    }

    /// Apple TV's key row: "Anthropic · Claude Opus 5.5 · ends in 7Q2f".
    public static func tvKeyLine(_ key: AIKeyInUse, last4: String?) -> String {
        let p = AIWords.capital(AIWords.providerName(key.provider, name: key.providerName))
        return [p, key.modelName, last4.map { "ends in \($0)" }].compactMap { $0 }.joined(separator: " · ")
    }

    /// Apple TV's key row's value.
    public static func tvKeyValue(_ state: AIState) -> String { state == .failing ? "Refused" : "Working" }

    /// The server's key: "This server’s key · Robin pays for it".
    public static func serverKeyTitle(admin: String?) -> String {
        "This server’s key · \(admin.map { "\($0) pays for it" } ?? "this server’s admin pays for it")"
    }

    /// "Your share this month: 18% used. At 100% the features pause for you until 1 January."
    public static func shareLine(_ share: AIShare, calendar: Calendar = .current) -> String {
        "Your share this month: \(share.usedPercent)% used. At 100% the features pause for you until \(AIWords.day(share.until, calendar: calendar))."
    }

    public static func ownKeyInstead(admin: String?) -> String {
        "With your own key, your questions are paid for by you, have no share to run out, and \(adminName(admin, lower: true)) no longer sees how much you use."
    }

    /// Who can see the key, with the admin named.
    public static func whoSees(admin: String?) -> String {
        guard let admin else {
            return "Nobody, once it is saved: not this server’s admin, and not you. The admin sees only that you use your own key."
        }
        return "Nobody, once it is saved: not \(admin), and not you. \(admin) sees only that you use your own key."
    }

    /// Remove your key: what is deleted, what changes, what stays and what isn't touched.
    public static func removeDialog(_ key: AIOwnKey, serverKey: Bool, admin: String?, serverName: String?) -> ConfirmWords {
        let p = AIWords.providerName(key.provider, name: key.providerName)
        let changes = serverKey
            ? "Your questions go back to the server’s key, which \(adminName(admin, lower: true)) lets you use, within your share of it."
            : "The AI features are off for you until you add a key again."
        return ConfirmWords(
            title: "Remove your \(p) key?",
            lines: [
                "The key ending in ••••\(key.last4) is deleted from \(serverName ?? "this server") at once, on every device. It can’t be brought back here; you would paste it again.",
                changes,
                "Recaps already made, your Tonight picks and this month’s use totals stay. The key itself at \(p) isn’t touched: delete it there too if nothing else uses it.",
            ],
            confirm: "Remove key", keep: "Keep key"
        )
    }

    /// A switch saved: "Saved. Recap is on, on every device."
    public static func switchSaved(_ feature: AIFeature, on: Bool) -> String {
        "Saved. \(AIWords.name(feature)) is \(on ? "on" : "off"), on every device."
    }

    /// A switch that couldn't be saved, back as it was.
    public static func switchFailed(_ feature: AIFeature, on: Bool, error: any Error) -> String {
        saveFailed(error, still: "\(AIWords.name(feature)) is still \(on ? "on" : "off")", retry: .tryAgain)
    }

    /// Apple TV: where a key is added.
    public static let tvKeyNote = SettingsNotice(
        title: "Add, replace or remove a key on the web or your phone",
        body: "Open Settings › You › AI there. A key is long, and is never typed or shown on a TV."
    )

    // MARK: Add your key

    public static let addKeySteps = ["Key", "Model", "Saved"]
    public static let whoseService = "Whose AI service do you want to use?"
    public static func providerTitle(_ p: AIProvider) -> String {
        switch p {
        case .anthropic: "Anthropic"
        case .openai: "OpenAI"
        case .google: "Google"
        }
    }
    public static func providerModels(_ p: AIProvider) -> String {
        switch p {
        case .anthropic: "Claude models."
        case .openai: "GPT models."
        case .google: "Gemini models."
        }
    }
    /// "Your Anthropic key".
    public static func keyField(_ p: AIProvider) -> String { "Your \(providerTitle(p)) key" }
    public static let keyFieldHelp = "Paste it whole. No page shows it again once it is saved."
    public static let billedNote = "A key is billed by use and is separate from a chat subscription. Set a spending limit at the provider: it is the only hard stop."
    public static let nothingSavedYet = "Nothing is saved yet."
    public static let checkThisKey = "Check this key"
    public static let checking = "Checking…"

    public static func modelHeading(_ providerName: String) -> (title: String, body: String) {
        ("Your key works. Which model should answer?", "\(providerName) listed the models this key can use. Asking for that list cost nothing.")
    }
    public static let suggested = "Suggested"
    public static let readsNoPictures = "Reads no pictures."
    public static let loadFailed = "Couldn’t load your AI settings"
    public static let picturesNote = "A model that can’t read pictures answers questions while you watch from the subtitles alone, and says so."
    public static let saveKey = "Save key and use it"
    public static let saving = "Saving…"

    public static func savedWords(_ providerName: String, serverName: String?) -> (title: String, body: String) {
        ("Your \(providerName) key is in use",
         "AI features are on for you on every device signed in to \(serverName ?? "this server"). There is nothing to enter on a TV.")
    }

    /// What a check said of a key that wasn't taken. Nothing was saved, whatever it was.
    public static func keyProblem(_ check: AIKeyCheck, serverName: String?, admin: String?) -> SettingsNotice {
        let p = AIWords.providerName(check.provider, name: check.providerName)
        switch check.problem {
        case "refused":
            return SettingsNotice(title: "\(p) refused this key", body: "Nothing was saved. Paste it again, or make a new one in \(p)’s console.")
        case "no-credit":
            return SettingsNotice(title: "This key has no credit",
                                  body: "Nothing was saved. \(p) accepts the key but won’t answer until credit is added to its account. Add some there, then check again.")
        case "unreachable":
            return SettingsNotice(title: "Couldn’t reach \(p) from this server",
                                  body: "Nothing was saved. \(serverName ?? "The server") needs the internet for this. Try again in a minute, or ask \(adminName(admin, lower: true)) whether the server is offline.")
        default:
            return SettingsNotice(title: "Couldn’t check this key", body: check.detail.map { "Nothing was saved. \(AIWords.asSentence($0))" } ?? "Nothing was saved. Try again.")
        }
    }

    /// A check or a save that didn't reach the provider (the server refused or didn't answer).
    public static func callFailed(_ error: any Error, checking: Bool) -> SettingsNotice {
        SettingsNotice(title: checking ? "Couldn’t check this key" : "Couldn’t save the key", body: "Nothing was saved. \(AIWords.asSentence(error.displayMessage))")
    }

    /// Over Change model's choices: the key stays as it is.
    public static func changeModelLede(_ key: AIOwnKey) -> String {
        "\(AIWords.capital(AIWords.providerName(key.provider, name: key.providerName))) listed the models this key can use. Changing the model keeps the key."
    }

    /// Change model couldn't list the key's models.
    public static func modelsFailed(_ error: any Error) -> String {
        "Couldn’t list this key’s models. \(AIWords.asSentence(error.displayMessage))"
    }

    /// Change model didn't save: the model in use still answers.
    public static func modelFailed(_ error: any Error, still name: String?) -> SettingsNotice {
        SettingsNotice(title: "Couldn’t change the model", body: "\(name ?? "The model in use") still answers. \(AIWords.asSentence(error.displayMessage))")
    }

    /// Recheck or Remove failed.
    public static func actionFailed(_ error: any Error, removing: Bool) -> String {
        removing ? "Couldn’t remove the key, so it is still saved. \(AIWords.asSentence(error.displayMessage))"
            : "Couldn’t check the key again. \(AIWords.asSentence(error.displayMessage))"
    }
}

// MARK: - Settings › AI

/// The person's own AI page.
@MainActor @Observable
public final class MyAIModel {
    public private(set) var my: MyAI?
    /// Why the page couldn't load.
    public private(set) var loadError: String?
    public private(set) var loading = false
    /// Check again or Remove, while it waits.
    public private(set) var working = false
    /// Why Check again or Remove failed.
    public var message: String?
    /// Change model: the models the saved key can use, while its sheet is open.
    public private(set) var modelChoices: Loadable<[AIModelChoice]>?
    /// The model chosen in Change model's sheet: the one in use until another is.
    public var chosenModel: String?
    public private(set) var modelSaving = false
    /// Why Change model didn't save, in its sheet.
    public private(set) var modelError: SettingsNotice?
    /// Each switch's save.
    public let saves: SaveStates<AIFeature>

    @ObservationIgnored private let repository: any AIRepository
    @ObservationIgnored private let store: AIStore?
    @ObservationIgnored private let now: @MainActor () -> Date
    /// The value shown while a switch saves.
    private var pending: [AIFeature: Bool] = [:]

    public init(repository: any AIRepository, store: AIStore? = nil, now: @escaping @MainActor () -> Date = { Date() },
                saveSleep: @escaping @MainActor (Duration) async throws -> Void = { try await Task.sleep(for: $0) }) {
        self.repository = repository
        self.store = store
        self.now = now
        saves = SaveStates(sleep: saveSleep)
    }

    public var state: AIState { my?.state ?? store?.status.state ?? .off }

    /// The switches in the boards' order.
    public var switches: [AISwitch] { AIWords.switchOrder(my?.switches ?? []) }

    /// The switch's value as drawn: the one being saved, else the server's.
    public func isOn(_ s: AISwitch) -> Bool {
        AIFeature(rawValue: s.feature).flatMap { pending[$0] } ?? s.on
    }

    /// The switches show: a key is in use or was refused.
    public var showsSwitches: Bool { [.own, .failing, .server].contains(state) && !switches.isEmpty }

    /// The person may add a key of their own (none yet).
    public var offersAddKey: Bool { (state == .none || state == .server) && my?.ownKeysAllowed == true }

    public var keptOut: SettingsNotice? {
        state == .off || state == .noaccess ? AISettingsWords.keptOut(state, admin: my?.status.admin ?? store?.status.admin) : nil
    }

    public func lede(serverName: String?) -> String? { my.map { AISettingsWords.lede($0, serverName: serverName, now: now()) } }
    public var failingBanner: SettingsNotice? { state == .failing ? AISettingsWords.failingBanner(my?.ownKey, now: now()) : nil }
    public var keyTitle: String? { my?.ownKey.map(AISettingsWords.keyTitle) }
    public var keyLine: String? { my?.ownKey.map { AISettingsWords.keyLine($0, now: now()) } }

    public func load() async {
        loading = my == nil
        defer { loading = false }
        do {
            my = try await repository.mine()
            loadError = nil
        } catch {
            if await store?.checkUnavailable(error) == true { my = nil }
            if my == nil { loadError = error.displayMessage }
        }
    }

    /// Takes in what a key's save or removal answered.
    public func took(_ my: MyAI) {
        self.my = my
        loadError = nil
    }

    /// Turns a feature on or off for the person. Tonight goes through its
    /// own route, which places or takes away its row on Home as well.
    public func set(_ feature: AIFeature, on: Bool) async {
        guard let current = my?.switches.first(where: { $0.feature == feature.rawValue }), current.on != on || pending[feature] != nil else { return }
        let token = saves.begin(feature)
        pending[feature] = on
        do {
            if feature == .tonight {
                _ = try await repository.setTonight(on)
                my = try await repository.mine()
            } else {
                my = try await repository.setSwitches([feature.rawValue: on])
            }
            guard saves.isCurrent(feature, token) else { return }
            pending[feature] = nil
            saves.saved(feature, token, AISettingsWords.switchSaved(feature, on: on))
            await store?.refresh()
        } catch {
            guard saves.isCurrent(feature, token) else { return }
            pending[feature] = nil
            saves.failed(feature, token, AISettingsWords.switchFailed(feature, on: !on, error: error))
            await store?.checkUnavailable(error)
        }
    }

    // MARK: Change model

    /// Change model is offered beside Replace key, for a key of the person's own.
    public var offersChangeModel: Bool { (state == .own || state == .failing) && my?.ownKey != nil }

    /// Opens Change model on the model in use, and lists the key's models. Asking for them costs nothing.
    public func openModels() async {
        guard let key = my?.ownKey else { return }
        chosenModel = key.model
        modelError = nil
        await loadModels()
    }

    /// Lists the key's models again (Try again).
    public func loadModels() async {
        modelChoices = .loading
        do {
            let models = try await repository.keyModels()
            guard modelChoices != nil else { return }
            modelChoices = .loaded(models)
        } catch {
            guard modelChoices != nil else { return }
            modelChoices = .failed(AISettingsWords.modelsFailed(error))
            await store?.checkUnavailable(error)
        }
    }

    public func closeModels() {
        guard !modelSaving else { return }
        modelChoices = nil
        modelError = nil
    }

    public var canSaveModel: Bool { chosenModel != nil && modelChoices?.value != nil && !modelSaving }

    /// The chosen model's line when it reads no pictures, as Add your key says it.
    public var chosenReadsNoPictures: Bool {
        modelChoices?.value?.first { $0.id == chosenModel }?.pictures == false
    }

    /// Use this model: the key answers with the chosen model from now on and
    /// stays as it is. The model in use already closes the sheet with no call.
    public func saveModel() async {
        guard let chosen = chosenModel, !modelSaving else { return }
        guard chosen != my?.ownKey?.model else { return closeModels() }
        modelSaving = true
        modelError = nil
        do {
            my = try await repository.setModel(chosen)
            modelSaving = false
            closeModels()
            await store?.refresh()
        } catch {
            modelSaving = false
            modelError = AISettingsWords.modelFailed(error, still: my?.ownKey?.modelName)
            await store?.checkUnavailable(error)
        }
    }

    /// Failing: asks the provider about the key again.
    public func recheck() async {
        working = true
        defer { working = false }
        do {
            my = try await repository.recheckKey()
            message = nil
            await store?.refresh()
        } catch {
            message = AISettingsWords.actionFailed(error, removing: false)
        }
    }

    public func removeWords(serverName: String?) -> ConfirmWords? {
        guard let my, let key = my.ownKey else { return nil }
        return AISettingsWords.removeDialog(key, serverKey: my.serverKey, admin: my.status.admin, serverName: serverName)
    }

    /// Deletes the person's key from the server.
    public func remove() async {
        working = true
        defer { working = false }
        do {
            my = try await repository.removeKey()
            message = nil
            await store?.refresh()
        } catch {
            message = AISettingsWords.actionFailed(error, removing: true)
        }
    }
}

// MARK: - Add your key

/// Add your key (or Replace key): the key is checked with the provider
/// first, then a model is chosen and the two are saved together. The key is
/// held here only until it is saved or the task closes, and never written
/// anywhere on the device.
@MainActor @Observable
public final class AddKeyModel {
    public enum Step: Int, Sendable { case key = 1, model, saved }

    public private(set) var step: Step = .key
    public var provider: AIProvider = .anthropic {
        didSet { if provider != oldValue { problem = nil } }
    }
    /// The key as pasted. Cleared once saved and when the task closes.
    public var key = "" {
        didSet { if key != oldValue { problem = nil } }
    }
    public private(set) var checking = false
    public private(set) var saving = false
    /// Why the key wasn't taken, or why the check or save didn't happen.
    public private(set) var problem: SettingsNotice?
    /// What the provider said of the key: the models it can use.
    public private(set) var check: AIKeyCheck?
    /// The model chosen.
    public var model: String?
    /// What saving answered: the page takes it.
    public private(set) var saved: MyAI?
    /// Replacing a key already saved.
    public let replacing: Bool

    @ObservationIgnored private let repository: any AIRepository
    @ObservationIgnored private let store: AIStore?
    @ObservationIgnored private let serverName: String?
    @ObservationIgnored private let admin: String?

    public init(repository: any AIRepository, store: AIStore? = nil, replacing: Bool = false, serverName: String? = nil, admin: String? = nil) {
        self.repository = repository
        self.store = store
        self.replacing = replacing
        self.serverName = serverName
        self.admin = admin
    }

    public var title: String { replacing ? "Replace your key" : AISettingsWords.addYourKey }

    public var flowStep: FlowStep { FlowStep(number: step.rawValue, names: AISettingsWords.addKeySteps) }

    public var providerName: String { check?.providerName ?? AISettingsWords.providerTitle(provider) }

    /// Something was typed that closing would throw away.
    public var hasUnsaved: Bool { step != .saved && !key.isEmpty }

    /// Closing with a key typed asks first.
    public var discardQuestion: ConfirmWords { SettingsWords.discardTyped(stays: "Nothing was saved, and the key isn’t kept.") }

    public var canCheck: Bool { !key.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && !checking }
    public var canSave: Bool { model != nil && !saving }

    public var models: [AIModelChoice] { check?.models ?? [] }
    /// A model chosen that can't read pictures, so the note says what that means.
    public var choiceReadsNoPictures: Bool { models.first { $0.id == model }?.pictures == false }

    public func checkKey() async {
        guard canCheck else { return }
        checking = true
        defer { checking = false }
        problem = nil
        do {
            let answer = try await repository.checkKey(provider: provider, key: key.trimmingCharacters(in: .whitespacesAndNewlines))
            guard answer.ok else {
                problem = AISettingsWords.keyProblem(answer, serverName: serverName, admin: admin)
                return
            }
            check = answer
            model = (answer.models.first { $0.suggested } ?? answer.models.first)?.id
            step = .model
        } catch {
            await store?.checkUnavailable(error)
            problem = AISettingsWords.callFailed(error, checking: true)
        }
    }

    public func save() async {
        guard let model, canSave else { return }
        saving = true
        defer { saving = false }
        problem = nil
        do {
            saved = try await repository.saveKey(provider: provider, key: key.trimmingCharacters(in: .whitespacesAndNewlines), model: model)
            key = ""
            step = .saved
            await store?.refresh()
        } catch {
            await store?.checkUnavailable(error)
            problem = AISettingsWords.callFailed(error, checking: false)
        }
    }

    /// Back from choosing a model to the key.
    public func back() {
        guard step == .model else { return }
        step = .key
        check = nil
        model = nil
        problem = nil
    }

    /// The task closed: the key goes with it.
    public func discard() {
        key = ""
        check = nil
    }
}
