import SwiftUI
import WMMFeatures
import WMMModel
import WMMUI

/// Settings › You › AI: whose key is in use, the person's own key (add,
/// check, replace, remove), their switches with what each sends, and who
/// can see the key. Shown while AI is on for the server; off for the
/// person, it says why and who can change that. A key is typed once, in
/// Add your key, and sent to the server: never kept on the device, never
/// logged, never shown again.
struct AISettingsPage: View {
    @Environment(AppServices.self) private var services
    @Environment(AIStore.self) private var ai

    var body: some View {
        AISettingsContent(model: MyAIModel(repository: services.ai, store: ai), serverName: services.servers.current?.server.name)
    }
}

private struct AISettingsContent: View {
    @State private var model: MyAIModel
    let serverName: String?
    @State private var removing = false
    @Environment(AIStore.self) private var ai
    @Environment(AppFlow.self) private var flow
    @Environment(AppServices.self) private var services

    init(model: MyAIModel, serverName: String?) {
        _model = State(initialValue: model)
        self.serverName = serverName
    }

    var body: some View {
        // Read here, not in the binding's getter, so the sheet follows the model.
        let changingModel = model.modelChoices != nil
        SettingsScroll(lede: model.lede(serverName: serverName)) {
            if let banner = model.failingBanner {
                SettingsBanner(kind: .problem, title: banner.title, message: banner.body,
                               action: (AISettingsWords.checkAgain, { Task { await model.recheck() } }))
                    .disabled(model.working)
                    .accessibilityIdentifier("ai-failing")
            }
            if let message = model.message {
                SectionNote(.failed(message)).padding(.horizontal, 4).accessibilityIdentifier("ai-message")
            }
            if let kept = model.keptOut {
                keptOut(kept)
            } else if model.my == nil {
                loadingOrFailed
            } else {
                SettingsColumns {
                    keySection
                    if model.my?.ownKey != nil { whoSees }
                } right: {
                    if model.showsSwitches { switches }
                }
            }
        }
        .navigationTitle(AISettingsWords.title)
        // Read again when another device changes a key or a switch (ai.changed).
        .task(id: ai.status) { await model.load() }
        .sheet(isPresented: Binding(get: { flow.addingKey != nil }, set: { if !$0 { closeAddKey(nil) } })) {
            if let task = flow.addingKey {
                AddKeySheet(task: task, close: closeAddKey)
            }
        }
        .sheet(isPresented: Binding(get: { changingModel }, set: { if !$0 { model.closeModels() } })) {
            ChangeModelSheet(model: model)
        }
    }

    private func closeAddKey(_ saved: MyAI?) {
        flow.addingKey?.discard()
        flow.addingKey = nil
        if let saved { model.took(saved) }
    }

    private func startAddKey(replacing: Bool) {
        flow.addingKey = AddKeyModel(repository: services.ai, store: ai, replacing: replacing, serverName: serverName,
                                     admin: model.my?.status.admin)
    }

    // MARK: States

    @ViewBuilder private var loadingOrFailed: some View {
        if let error = model.loadError {
            NoticeBox(systemImage: Symbol.warning.name, title: AISettingsWords.loadFailed, message: error,
                      action: (SettingsWords.tryAgain, { Task { await model.load() } }))
                .accessibilityIdentifier("ai-load-failed")
        } else {
            ProgressView().tint(Palette.muted).frame(maxWidth: .infinity, minHeight: 120)
        }
    }

    private func keptOut(_ notice: SettingsNotice) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            RowIcon(systemImage: "sparkles", style: .neutral, size: 44)
            Text(notice.title)
                .font(.title3.weight(.bold))
                .foregroundStyle(Palette.text)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityAddTraits(.isHeader)
            Text(notice.body)
                .font(.subheadline)
                .foregroundStyle(Palette.textSecondary)
                .fixedSize(horizontal: false, vertical: true)
        }
        .padding(18)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Palette.surfaceRaised, in: RoundedRectangle(cornerRadius: 14))
        .overlay(RoundedRectangle(cornerRadius: 14).strokeBorder(Palette.separator))
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("ai-kept-out")
    }

    // MARK: Your key

    @ViewBuilder private var keySection: some View {
        switch model.state {
        case .own, .failing:
            SettingsSection(title: AISettingsWords.yourKey, anchor: .aiKey) {
                AdaptiveRow {
                    RowTitle(title: model.keyTitle ?? "", line: model.keyLine.map { model.state == .failing ? .failed($0) : .plain($0) })
                } trailing: {
                    EmptyView()
                }
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("ai-key")
                Button { startAddKey(replacing: true) } label: { LinkRowLabel(title: AISettingsWords.replaceKey) }
                    .buttonStyle(SettingsRowStyle())
                    .disabled(model.working)
                    .accessibilityIdentifier("ai-replace-key")
                if model.offersChangeModel {
                    Button { Task { await model.openModels() } } label: { LinkRowLabel(title: AISettingsWords.changeModel) }
                        .buttonStyle(SettingsRowStyle())
                        .disabled(model.working)
                        .accessibilityIdentifier("ai-change-model")
                        .settingAnchor(.aiModel)
                }
                removeButton
            }
        case .server:
            SettingsSection(title: AISettingsWords.yourKey, anchor: .aiKey) {
                AdaptiveRow {
                    RowTitle(title: AISettingsWords.serverKeyTitle(admin: model.my?.status.admin),
                             line: model.my?.status.share.map { .plain(AISettingsWords.shareLine($0)) })
                } trailing: {
                    EmptyView()
                }
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("ai-server-key")
                if model.offersAddKey {
                    Button { startAddKey(replacing: false) } label: { LinkRowLabel(title: AISettingsWords.addYourOwnKey) }
                        .buttonStyle(SettingsRowStyle())
                        .accessibilityIdentifier("ai-add-key")
                }
            } note: {
                if model.offersAddKey { SectionNote(AISettingsWords.ownKeyInstead(admin: model.my?.status.admin)) }
            }
        case .none:
            SettingsSection(title: AISettingsWords.yourKey, anchor: .aiKey) {
                if model.offersAddKey {
                    Button { startAddKey(replacing: false) } label: { LinkRowLabel(title: AISettingsWords.addYourKey, icon: ("key", .gold)) }
                        .buttonStyle(SettingsRowStyle())
                        .accessibilityIdentifier("ai-add-key")
                }
            } note: {
                SectionNote(AISettingsWords.billedNote)
            }
        case .off, .noaccess:
            EmptyView()
        }
    }

    @ViewBuilder private var removeButton: some View {
        if let words = model.removeWords(serverName: serverName) {
            Button { removing = true } label: {
                ZStack(alignment: .trailing) {
                    DangerRowLabel(title: AISettingsWords.removeKey)
                    if model.working { ProgressView().tint(Palette.muted).padding(.trailing, 14) }
                }
            }
            .buttonStyle(SettingsRowStyle())
            .disabled(model.working)
            .accessibilityIdentifier("ai-remove-key")
            // A dialog from the button that asked: a popover on iPhone and iPad alike.
            .confirmationDialog(words.title, isPresented: $removing, titleVisibility: .visible) { [model] in
                Button(words.confirm, role: .destructive) { Task { await model.remove() } }
                Button(words.keep, role: .cancel) {}
            } message: {
                Text(words.message)
            }
        }
    }

    private var whoSees: some View {
        SettingsSection(title: AISettingsWords.whoCanSee) {
            Text(AISettingsWords.whoSees(admin: model.my?.status.admin))
                .font(.subheadline)
                .foregroundStyle(Palette.textSecondary)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.horizontal, 14)
                .padding(.vertical, 12)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        .accessibilityIdentifier("ai-who-sees")
    }

    // MARK: What you can use

    private var switches: some View {
        SettingsSection(title: AISettingsWords.whatYouCanUse) {
            ForEach(model.switches) { s in
                if let feature = AIFeature(rawValue: s.feature) {
                    let save = model.saves[feature]
                    SwitchRow(title: AIWords.name(feature), line: save.rowLine(rest: AIWords.sendsLine(s.sends, notSent: s.notSent)),
                              isOn: model.isOn(s), disabled: save.isSaving) { on in
                        Task { await model.set(feature, on: on) }
                    }
                    .accessibilityIdentifier("ai-switch-\(feature.rawValue)")
                    .settingAnchor(.aiFeature(feature))
                }
            }
        }
    }
}

// MARK: - Add your key

/// Add your key, or Replace key: whose service and the key, checked with
/// the provider; then the model; then what changed. Nothing is saved until
/// the second step's button, and closing with a key typed asks first. The
/// key lives only in the task's model and goes when the sheet closes.
private struct AddKeySheet: View {
    @Bindable var task: AddKeyModel
    let close: (MyAI?) -> Void
    @State private var discarding = false
    @FocusState private var keyFocused: Bool

    private var busy: Bool { task.checking || task.saving }

    var body: some View {
        NavigationStack {
            TaskStepSwitcher(index: task.step.rawValue) {
                switch task.step {
                case .key: keyStep
                case .model: modelStep
                case .saved: savedStep
                }
            }
        }
        .taskSheet()
        .asksBeforeDismissing(when: task.hasUnsaved || busy) { if !busy { discarding = true } }
        .discardDialog(task.discardQuestion, isPresented: $discarding) { close(nil) }
    }

    private var problem: TaskProblem? { task.problem.map { TaskProblem(title: $0.title, message: $0.body) } }

    // MARK: Key

    private var keyStep: some View {
        TaskFrame(title: task.title, steps: task.flowStep, heading: AISettingsWords.whoseService,
                  cancel: { close(nil) }, problem: problem, busy: task.checking) {
            RoundedGroup {
                ForEach(AIProvider.allCases) { provider in
                    choiceRow(title: AISettingsWords.providerTitle(provider), line: AISettingsWords.providerModels(provider),
                              selected: task.provider == provider) { task.provider = provider }
                        .accessibilityIdentifier("ai-provider-\(provider.rawValue)")
                }
            }
            .disabled(task.checking)
            VStack(alignment: .leading, spacing: 6) {
                Text(AISettingsWords.keyField(task.provider))
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Palette.muted)
                    .padding(.horizontal, 4)
                    .accessibilityHidden(true)
                // A secure field: nothing typed is shown, kept or offered to the keyboard's suggestions.
                SecureField(AISettingsWords.keyField(task.provider), text: $task.key)
                    .textContentType(.password)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .submitLabel(.go)
                    .focused($keyFocused)
                    .onSubmit(check)
                    .font(.body)
                    .foregroundStyle(Palette.text)
                    .padding(.horizontal, 14)
                    .frame(minHeight: 50)
                    .background(Palette.surface, in: RoundedRectangle(cornerRadius: 12))
                    .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(task.problem != nil ? Palette.warning : keyFocused ? Palette.gold : Palette.outlineStrong,
                                                                             lineWidth: task.problem != nil || keyFocused ? 2 : 1))
                    .disabled(task.checking)
                    .accessibilityLabel(AISettingsWords.keyField(task.provider))
                    .accessibilityIdentifier("ai-key-field")
                Text(AISettingsWords.keyFieldHelp)
                    .font(.footnote)
                    .foregroundStyle(Palette.faint)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.horizontal, 4)
            }
            SectionNote(AISettingsWords.billedNote).padding(.horizontal, 4)
        } actions: {
            Text(AISettingsWords.nothingSavedYet)
                .font(.footnote)
                .foregroundStyle(Palette.muted)
                .frame(maxWidth: .infinity, alignment: .leading)
            Button(action: check) { BusyLabel(title: task.checking ? AISettingsWords.checking : AISettingsWords.checkThisKey, busy: task.checking) }
                .buttonStyle(PrimaryButtonStyle())
                .keyboardShortcut(.defaultAction)
                .disabled(!task.canCheck)
                .accessibilityIdentifier("ai-check-key")
        }
        .onAppear { keyFocused = true }
    }

    private func check() {
        keyFocused = false
        Task { await task.checkKey() }
    }

    // MARK: Model

    private var modelStep: some View {
        let heading = AISettingsWords.modelHeading(task.providerName)
        return TaskFrame(title: task.title, steps: task.flowStep, heading: heading.title, lede: heading.body,
                         back: TaskBack(title: AISettingsWords.addKeySteps[0], action: task.back), cancel: { close(nil) },
                         problem: problem, busy: task.saving) {
            RoundedGroup {
                ForEach(task.models) { choice in
                    choiceRow(title: choice.name, line: modelLine(choice), badge: choice.suggested ? AISettingsWords.suggested : nil,
                              selected: task.model == choice.id) { task.model = choice.id }
                        .accessibilityIdentifier("ai-model-\(choice.id)")
                }
            }
            .disabled(task.saving)
            if task.choiceReadsNoPictures {
                SectionNote(AISettingsWords.picturesNote).padding(.horizontal, 4)
            }
        } actions: {
            Button { Task { await task.save() } } label: { BusyLabel(title: task.saving ? AISettingsWords.saving : AISettingsWords.saveKey, busy: task.saving) }
                .buttonStyle(PrimaryButtonStyle())
                .keyboardShortcut(.defaultAction)
                .disabled(!task.canSave)
                .accessibilityIdentifier("ai-save-key")
        }
    }

    // MARK: Saved

    private var savedStep: some View {
        let words = AISettingsWords.savedWords(task.providerName, serverName: nil)
        return TaskFrame(title: task.title, steps: task.flowStep) {
            VStack(alignment: .leading, spacing: 10) {
                TaskDoneMark()
                Text(words.title)
                    .font(.title2.weight(.bold))
                    .foregroundStyle(Palette.text)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityAddTraits(.isHeader)
                    .accessibilityIdentifier("ai-key-saved")
                Text(words.body)
                    .font(.subheadline)
                    .foregroundStyle(Palette.muted)
                    .fixedSize(horizontal: false, vertical: true)
            }
        } actions: {
            Button(SettingsWords.done) { close(task.saved) }
                .buttonStyle(PrimaryButtonStyle())
                .keyboardShortcut(.defaultAction)
                .accessibilityIdentifier("ai-key-done")
        }
    }

}

/// A model's line under its name: the provider's note, and "Reads no pictures."
private func modelLine(_ choice: AIModelChoice) -> String? {
    let line = [choice.note, choice.pictures ? nil : AISettingsWords.readsNoPictures].compactMap(\.self).joined(separator: " ")
    return line.isEmpty ? nil : line
}

/// A choice with a round mark, its line under it, and a badge.
@MainActor
private func choiceRow(title: String, line: String?, badge: String? = nil, selected: Bool, choose: @escaping () -> Void) -> some View {
    Button(action: choose) {
        HStack(alignment: .top, spacing: 12) {
            Image(systemName: selected ? "largecircle.fill.circle" : "circle")
                .font(.title3)
                .foregroundStyle(selected ? Palette.gold : Palette.faint)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 8) {
                    Text(title).font(.body.weight(.medium)).foregroundStyle(Palette.text)
                    if let badge { Badge(badge, style: .gold) }
                }
                if let line {
                    Text(line).font(.footnote).foregroundStyle(Palette.muted).fixedSize(horizontal: false, vertical: true)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .multilineTextAlignment(.leading)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
        .frame(maxWidth: .infinity, minHeight: 48, alignment: .leading)
        .contentShape(Rectangle())
        .background(selected ? Palette.gold.opacity(0.08) : .clear)
    }
    .buttonStyle(SettingsRowStyle())
    .accessibilityElement(children: .combine)
    .accessibilityAddTraits(selected ? [.isSelected, .isButton] : .isButton)
}

/// Change model: the models the saved key can use, the one in use chosen.
/// Use this model saves the choice; the key stays as it is.
private struct ChangeModelSheet: View {
    @Bindable var model: MyAIModel

    var body: some View {
        NavigationStack {
            TaskFrame(title: AISettingsWords.changeModel, lede: model.my?.ownKey.map(AISettingsWords.changeModelLede),
                      cancel: { model.closeModels() },
                      problem: model.modelError.map { TaskProblem(title: $0.title, message: $0.body) }, busy: model.modelSaving) {
                switch model.modelChoices {
                case .loaded(let models):
                    RoundedGroup {
                        ForEach(models) { choice in
                            choiceRow(title: choice.name, line: modelLine(choice), badge: choice.suggested ? AISettingsWords.suggested : nil,
                                      selected: model.chosenModel == choice.id) { model.chosenModel = choice.id }
                                .accessibilityIdentifier("ai-model-\(choice.id)")
                        }
                    }
                    .disabled(model.modelSaving)
                    if model.chosenReadsNoPictures {
                        SectionNote(AISettingsWords.picturesNote).padding(.horizontal, 4)
                    }
                case .failed(let message):
                    NoticeBox(systemImage: Symbol.warning.name, title: AISettingsWords.changeModel, message: message,
                              action: (SettingsWords.tryAgain, { Task { await model.loadModels() } }))
                        .accessibilityIdentifier("ai-models-failed")
                case .loading, nil:
                    ProgressView().tint(Palette.muted).frame(maxWidth: .infinity, minHeight: 120)
                }
            } actions: {
                Button { Task { await model.saveModel() } } label: {
                    BusyLabel(title: model.modelSaving ? AISettingsWords.saving : AISettingsWords.useThisModel, busy: model.modelSaving)
                }
                .buttonStyle(PrimaryButtonStyle())
                .keyboardShortcut(.defaultAction)
                .disabled(!model.canSaveModel)
                .accessibilityIdentifier("ai-use-model")
            }
        }
        .taskSheet()
        .interactiveDismissDisabled(model.modelSaving)
    }
}
