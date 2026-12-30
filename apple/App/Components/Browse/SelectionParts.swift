import SwiftUI
import UIKit
import WMMFeatures
import WMMModel
import WMMUI

/// A title's circle while selecting: empty, or gold with a check once ticked.
/// On a poster it sits in the top corner over the artwork; in a list (`row`)
/// it leads the row.
struct PickCircle: View {
    let on: Bool
    var row = false

    var body: some View {
        ZStack {
            Circle()
                .fill(on ? Palette.gold : (row ? .clear : Palette.ground.opacity(0.5)))
            Circle()
                .strokeBorder(on ? Palette.gold : (row ? Palette.faint : .white.opacity(0.92)), lineWidth: 2)
            if on {
                Image(symbol: .chosen)
                    .font(.system(size: 12, weight: .heavy))
                    .foregroundStyle(Palette.ground)
            }
        }
        .frame(width: 24, height: 24)
        .shadow(color: row ? .clear : .black.opacity(0.45), radius: 2, y: 1)
        .accessibilityHidden(true)
    }
}

/// What a page that can select offers to its title's menu and its own ⋯.
extension TitleSelection {
    /// The words for VoiceOver on a card while selecting.
    func accessibilityValue(_ key: String) -> String { isPicked(key) ? "Selected" : "Not selected" }
}

/// iPhone: the actions in the tabs' place, in words, with More for the rest.
struct SelectionBottomBar: View {
    let selection: TitleSelection
    /// Episodes have no Add to watchlist.
    var watchlist = true
    /// The page holds movies or episodes: Download is offered where downloads are.
    var downloads = true
    let delete: () -> Void

    var body: some View {
        let offers = selection.offers
        HStack(alignment: .top, spacing: 0) {
            action(selection.markLabel, symbol: selection.marksWatched ? .watched : .markUnwatched, id: "select-mark") { Task { await selection.mark() } }
                .disabled(!selection.canAct)
            if watchlist {
                action("Watchlist", symbol: .watchlist, id: "select-watchlist", label: "Add to watchlist…") { Task { await selection.addToWatchlist() } }
                    .disabled(!selection.canAct || !offers.watchlist)
            }
            if downloads {
                action("Download", symbol: .download, id: "select-download") { Task { await selection.download() } }
                    .disabled(!selection.canAct || !offers.download)
            }
            Menu {
                SelectionMoreItems(selection: selection, delete: delete)
            } label: {
                barLabel("More", symbol: .more)
            }
            .menuOrder(.fixed)
            .disabled(!selection.canAct || !(offers.removeFromContinue || offers.delete))
            .accessibilityIdentifier("select-more")
        }
        .padding(.horizontal, 8)
        .padding(.top, 7)
        .frame(maxWidth: .infinity)
        .background(.bar)
        .overlay(alignment: .top) { Rectangle().fill(Palette.separator).frame(height: 1) }
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Selected titles")
    }

    private func action(_ title: String, symbol: Symbol, id: String, label: String? = nil, _ run: @escaping () -> Void) -> some View {
        Button(action: run) { barLabel(title, symbol: symbol) }
            .accessibilityLabel(label ?? title)
            .accessibilityIdentifier(id)
    }

    private func barLabel(_ title: String, symbol: Symbol) -> some View { BarLabel(title: title, symbol: symbol) }
}

/// An action's picture over its word, dimmed while it can't act.
private struct BarLabel: View {
    let title: String
    let symbol: Symbol
    @Environment(\.isEnabled) private var enabled

    var body: some View {
        VStack(spacing: 4) {
            // Hidden: a filled check would make its button read as Selected.
            Image(symbol: symbol).font(.system(size: 20, weight: .regular)).frame(height: 24).accessibilityHidden(true)
            Text(title).font(.system(size: 11, weight: .semibold)).lineLimit(1).minimumScaleFactor(0.8)
        }
        .foregroundStyle(enabled ? Palette.text : Palette.faint.opacity(0.7))
        .frame(maxWidth: .infinity, minHeight: 49)
        .contentShape(Rectangle())
    }
}

/// More's items: Remove from Continue watching, then Delete… for admins, last.
struct SelectionMoreItems: View {
    let selection: TitleSelection
    let delete: () -> Void

    var body: some View {
        let offers = selection.offers
        if offers.removeFromContinue {
            Button { Task { await selection.removeFromContinue() } } label: {
                Label("Remove from Continue watching", symbol: .hide)
            }
            .accessibilityIdentifier("select-remove-continue")
        }
        if offers.delete {
            Divider()
            Button(role: .destructive, action: delete) { Label("Delete…", symbol: .delete) }
                .accessibilityIdentifier("select-delete")
        }
    }
}

/// iPad: the actions in the top bar, in words, side by side.
///
/// Each action is a toolbar item of its own. When the bar runs short (an
/// iPad held upright, a narrower window) the system moves items into its ⋯
/// menu one at a time, each as a row with its button's name and action. One
/// item holding them all became a single row there, named for the first
/// action and opening More's items.
struct SelectionPadActions: ToolbarContent {
    let selection: TitleSelection
    var downloads = true
    let delete: () -> Void

    var body: some ToolbarContent {
        ToolbarItem(placement: .topBarTrailing) { PadAction(selection: selection, action: .mark) }
        ToolbarItem(placement: .topBarTrailing) { PadAction(selection: selection, action: .watchlist) }
        if downloads {
            ToolbarItem(placement: .topBarTrailing) { PadAction(selection: selection, action: .download) }
        }
        ToolbarItem(placement: .topBarTrailing) { PadMore(selection: selection, delete: delete) }
        // The actions share one glass, and what follows (Cancel, search) another.
        if #available(iOS 26.0, *) {
            ToolbarSpacer(.fixed, placement: .topBarTrailing)
        }
    }
}

/// One of the iPad bar's actions, in words.
private struct PadAction: View {
    enum Action { case mark, watchlist, download }
    let selection: TitleSelection
    let action: Action

    var body: some View {
        let offers = selection.offers
        switch action {
        case .mark:
            pill(selection.markLabel, id: "select-mark") { Task { await selection.mark() } }
                .disabled(!selection.canAct)
        case .watchlist:
            pill("Add to watchlist…", id: "select-watchlist", divided: true) { Task { await selection.addToWatchlist() } }
                .disabled(!selection.canAct || !offers.watchlist)
        case .download:
            pill("Download", id: "select-download", divided: true) { Task { await selection.download() } }
                .disabled(!selection.canAct || !offers.download)
        }
    }

    private func pill(_ title: String, id: String, divided: Bool = false, _ run: @escaping () -> Void) -> some View {
        Button(action: run) { PillLabel(title: title, divided: divided) }
            .buttonStyle(.plain)
            .accessibilityIdentifier(id)
    }
}

/// The iPad bar's More: Remove from Continue watching and Delete….
private struct PadMore: View {
    let selection: TitleSelection
    let delete: () -> Void

    var body: some View {
        let offers = selection.offers
        Menu {
            SelectionMoreItems(selection: selection, delete: delete)
        } label: {
            PillLabel(title: "More", opens: true, divided: true)
        }
        .disabled(!selection.canAct || !(offers.removeFromContinue || offers.delete))
        .accessibilityIdentifier("select-more")
    }
}

private struct PillLabel: View {
    let title: String
    var opens = false
    /// A line before it, from the action beside it.
    var divided = false
    @Environment(\.isEnabled) private var enabled

    var body: some View {
        HStack(spacing: 4) {
            Text(title)
            if opens { Image(symbol: .opensList).font(.system(size: 11, weight: .bold)) }
        }
            .font(.system(size: 15, weight: .semibold))
            .lineLimit(1)
            .fixedSize()
            .foregroundStyle(enabled ? Palette.text : Palette.faint.opacity(0.7))
            .padding(.horizontal, 14)
            .frame(minHeight: 36)
            .overlay(alignment: .leading) {
                if divided {
                    Rectangle().fill(Palette.outline).frame(width: 1, height: 20).accessibilityHidden(true)
                }
            }
            .contentShape(Rectangle())
    }
}

/// What a selecting page shows over itself: the Undo after an action, its
/// messages, the watchlist to choose, and the delete and download sheets.
struct SelectionOverlays: ViewModifier {
    @Bindable var selection: TitleSelection

    func body(content: Content) -> some View {
        content
            .overlay {
                UndoBanner(shown: selection.undo.map { UndoBanner.Shown(id: $0.id, text: $0.text, systemImage: $0.systemImage) },
                           identifier: "select") { await selection.undoLast() }
            }
            .messageToast($selection.message)
            .confirmationDialog("Add to watchlist", isPresented: Binding(get: { selection.choosingWatchlist != nil }, set: { if !$0 { selection.choosingWatchlist = nil } }),
                                titleVisibility: .visible, presenting: selection.choosingWatchlist) { lists in
                ForEach(lists) { list in
                    Button(list.name) { Task { await selection.addToWatchlist(list.id) } }
                }
                Button("Cancel", role: .cancel) {}
            }
            .sheet(item: $selection.deleting) { model in BulkDeleteSheet(model: model) }
            .sheet(item: $selection.downloading) { download in
                SeasonDownloadSheet(model: download) {
                    if let message = download.message { selection.message = message }
                    selection.downloading = nil
                }
            }
    }
}

extension View {
    func selectionOverlays(_ selection: TitleSelection) -> some View { modifier(SelectionOverlays(selection: selection)) }
}

/// The one sheet for deleting several: what goes scrolls when it is long,
/// and the password, Delete and Cancel stay in view under it.
struct BulkDeleteSheet: View {
    @Bindable var model: BulkDeleteModel
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(spacing: 0) {
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    VStack(spacing: 4) {
                        Text(model.title)
                            .font(.system(size: 20, weight: .bold))
                            .foregroundStyle(Palette.text)
                            .multilineTextAlignment(.center)
                            .accessibilityAddTraits(.isHeader)
                        if let files = model.filesLine {
                            Text(files).font(.system(size: 13)).foregroundStyle(Self.quiet).monospacedDigit()
                        }
                        if let left = model.leftOutLine {
                            Text(left).font(.system(size: 13)).foregroundStyle(Self.quiet)
                        }
                    }
                    .frame(maxWidth: .infinity)
                    switch model.state {
                    case .loading:
                        ProgressView().tint(Palette.muted).frame(maxWidth: .infinity).padding(.vertical, 24)
                    case .failed(let message):
                        ErrorState(message: message, retry: { await model.load() })
                    case .loaded:
                        if model.nothingGoes { nothing } else { details }
                    }
                }
                .padding(.horizontal, 16)
                .padding(.top, 18)
                .padding(.bottom, 16)
            }
            .scrollBounceBehavior(.basedOnSize)
            footer
        }
        .background(Palette.sheet)
        // The password step needs the room: the sheet opens to its full height.
        .presentationDetents(model.asksPassword ? [.large] : [.medium, .large])
        .presentationDragIndicator(.visible)
        .preferredColorScheme(.dark)
        .task { await model.load() }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("bulk-delete-sheet")
    }

    private static let quiet = Color(hex: 0xB8B8B8)
    private static let body = Color(hex: 0xE5E5E5)
    private static let forGood = Color(hex: 0xFDBA74)

    /// None of what is ticked can go: why, and nothing to choose.
    private var nothing: some View {
        VStack(alignment: .leading, spacing: 10) {
            ForEach(model.nothingLines, id: \.self) { line in
                Text(line).font(.system(size: 15)).foregroundStyle(Self.body).fixedSize(horizontal: false, vertical: true)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("bulk-delete-nothing")
    }

    @ViewBuilder private var details: some View {
        let apps = model.apps
        if apps.count == 1, let app = apps.first {
            appText(app)
        } else if apps.count > 1 {
            group {
                ForEach(Array(apps.enumerated()), id: \.element.id) { index, app in
                    if index > 0 { Divider().overlay(Color(hex: 0x35353A)) }
                    VStack(alignment: .leading, spacing: 4) {
                        let parts = app.heading.components(separatedBy: " · ")
                        HStack(alignment: .firstTextBaseline, spacing: 8) {
                            Text(parts.first ?? app.heading).font(.system(size: 15, weight: .semibold)).foregroundStyle(Palette.text)
                            Text(parts.dropFirst().joined(separator: " · ")).font(.system(size: 13)).foregroundStyle(Self.quiet).monospacedDigit()
                        }
                        appText(app)
                    }
                    .padding(.horizontal, 14)
                    .padding(.vertical, 11)
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
            }
        }
        VStack(alignment: .leading, spacing: 6) {
            Text(BulkWords.historyStays)
            if let seerr = model.seerrLine { Text(seerr) }
        }
        .font(.system(size: 13))
        .foregroundStyle(Self.quiet)
        ForEach(model.warnings, id: \.self) { warning($0) }
        if let kept = model.keptLine {
            warning(kept)
            disclosure(model.keptDisclosure, items: model.keptTitles, open: $model.showsKept)
        }
        if !model.leftOutLines.isEmpty {
            ForEach(model.leftOutLines, id: \.self) { warning($0) }
            disclosure(model.leftOutDisclosure, items: model.leftOutTitles, open: $model.showsLeftOut)
        }
        if model.asksKeep {
            VStack(alignment: .leading, spacing: 0) {
                Text("In \(appNames.joined(separator: " and "))")
                    .font(.system(size: 12, weight: .semibold))
                    .tracking(0.7)
                    .textCase(.uppercase)
                    .foregroundStyle(Self.quiet)
                    .padding(.horizontal, 2)
                    .padding(.bottom, 6)
                    .accessibilityAddTraits(.isHeader)
                group {
                    option(removeWords, chosen: !model.keep) { model.keep = false }
                    Divider().overlay(Color(hex: 0x35353A))
                    option(keepWords, chosen: model.keep) { model.keep = true }
                }
                group {
                    Toggle("Don’t add them again from import lists", isOn: Binding(get: { model.exclude && !model.keep }, set: { model.exclude = $0 }))
                        .font(.system(size: 16))
                        .tint(Palette.gold)
                        .padding(.horizontal, 14)
                        .frame(minHeight: 48)
                        .disabled(model.keep)
                        .opacity(model.keep ? 0.45 : 1)
                        .accessibilityIdentifier("bulk-delete-exclude")
                }
                .padding(.top, 10)
            }
        }
        disclosure(model.disclosure, items: model.listed, open: $model.showsTitles)
        if model.runningElsewhere {
            warning("Another delete is running. This one can start when it ends.")
        }
    }

    private var appNames: [String] { BulkWords.appKinds(model.state.value.map(BulkWords.answering) ?? []) }
    private var removeWords: String { "Remove from \(appNames.joined(separator: " and "))" }
    private var keepWords: String { "Keep in \(appNames.joined(separator: " and ")), unmonitored" }

    /// What the app does and where the files go; an app with no bin says
    /// they go for good, in the warning color.
    @ViewBuilder private func appText(_ app: BulkDeleteModel.AppBlock) -> some View {
        if app.forGood {
            Text(app.bin).font(.system(size: 15)).foregroundStyle(Self.forGood)
        } else {
            Text("\(app.does) \(app.bin)").font(.system(size: 15)).foregroundStyle(Self.body)
        }
    }

    /// A rounded group, as the system draws one.
    private func group<Content: View>(@ViewBuilder _ content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 0, content: content)
            .background(Color(hex: 0x232326), in: RoundedRectangle(cornerRadius: 12))
            .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(Palette.outlineStrong))
    }

    /// One of a radio group's rows: the chosen one has the check.
    private func option(_ title: String, chosen: Bool, _ choose: @escaping () -> Void) -> some View {
        Button(action: choose) {
            HStack(spacing: 12) {
                Text(title).font(.system(size: 16)).foregroundStyle(Palette.text).frame(maxWidth: .infinity, alignment: .leading)
                if chosen { Image(symbol: .chosen).font(.system(size: 16, weight: .bold)).foregroundStyle(Palette.gold) }
            }
            .padding(.horizontal, 14)
            .frame(minHeight: 48)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(chosen ? [.isSelected] : [])
    }

    /// A group that opens to list names: "The 9 movies".
    private func disclosure(_ title: String, items: [String], open: Binding<Bool>) -> some View {
        group {
            Button { withAnimation(.easeOut(duration: 0.2)) { open.wrappedValue.toggle() } } label: {
                HStack {
                    Text(title).font(.system(size: 16)).foregroundStyle(Palette.text)
                    Spacer()
                    Image(symbol: .opensPage)
                        .font(.system(size: 13, weight: .semibold))
                        .foregroundStyle(Palette.muted)
                        .rotationEffect(.degrees(open.wrappedValue ? 90 : 0))
                }
                .padding(.horizontal, 14)
                .frame(minHeight: 48)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityValue(open.wrappedValue ? "Expanded" : "Collapsed")
            if open.wrappedValue {
                VStack(alignment: .leading, spacing: 2) {
                    ForEach(items, id: \.self) { Text($0) }
                }
                .font(.system(size: 14))
                .foregroundStyle(Palette.textSecondary)
                .padding(.horizontal, 14)
                .padding(.bottom, 12)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
    }

    private func warning(_ text: String) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            Image(symbol: .warning)
            Text(text).frame(maxWidth: .infinity, alignment: .leading)
        }
        .font(.system(size: 14))
        .foregroundStyle(Self.forGood)
        .padding(.horizontal, 12)
        .padding(.vertical, 11)
        .background(Color(hex: 0x2B1A14), in: RoundedRectangle(cornerRadius: 10))
        .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(Color(hex: 0x7C2D12)))
    }

    private var footer: some View {
        VStack(spacing: 10) {
            if model.nothingGoes {
                if let message = model.message {
                    Text(message).font(.system(size: 14)).foregroundStyle(Palette.warning).frame(maxWidth: .infinity, alignment: .leading)
                }
                // Nothing to ask: OK closes it.
                Button("OK") { dismiss() }
                    .font(.system(size: 17, weight: .semibold))
                    .frame(maxWidth: .infinity, minHeight: 44)
                    .accessibilityIdentifier("bulk-delete-ok")
            } else {
                asking
            }
        }
        .padding(.horizontal, 20)
        .padding(.top, 12)
        .padding(.bottom, 8)
        .background(Palette.sheet)
        .overlay(alignment: .top) { Rectangle().fill(Palette.separator).frame(height: 1) }
    }

    /// The password away from home, then Delete and Cancel.
    @ViewBuilder private var asking: some View {
        if model.asksPassword {
            VStack(alignment: .leading, spacing: 8) {
                Text(BulkWords.away).font(.system(size: 13)).foregroundStyle(Palette.textSecondary)
                    .fixedSize(horizontal: false, vertical: true)
                VStack(alignment: .leading, spacing: 6) {
                    Text(model.passwordLabel).font(.system(size: 13, weight: .semibold)).foregroundStyle(Palette.text)
                    SecureField("", text: $model.password)
                        .textContentType(.password)
                        .submitLabel(.done)
                        .font(.system(size: 17))
                        .padding(.horizontal, 12)
                        .frame(minHeight: 44)
                        .background(Palette.sheet, in: RoundedRectangle(cornerRadius: 10))
                        .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(Color(hex: 0x6E6E73)))
                        .accessibilityLabel(model.passwordLabel)
                        .accessibilityIdentifier("bulk-delete-password")
                }
            }
        }
        if let message = model.message {
            Text(message).font(.system(size: 14)).foregroundStyle(Palette.warning).frame(maxWidth: .infinity, alignment: .leading)
        }
        Button(role: .destructive) { Task { await model.confirm() } } label: {
            Text(model.deleting ? "Deleting…" : model.button)
        }
        .buttonStyle(DeleteButtonStyle())
        .disabled(!model.canDelete)
        .accessibilityIdentifier("bulk-delete-confirm")
        Button("Cancel") { dismiss() }
            .font(.system(size: 17, weight: .semibold))
            .frame(maxWidth: .infinity, minHeight: 44)
            .accessibilityIdentifier("bulk-delete-cancel")
    }
}

/// Delete, in the destructive color; faded while it waits for the password.
private struct DeleteButtonStyle: ButtonStyle {
    @Environment(\.isEnabled) private var enabled

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.system(size: 17, weight: .semibold))
            .foregroundStyle(enabled ? Palette.text : Palette.text.opacity(0.5))
            .frame(maxWidth: .infinity, minHeight: 50)
            .background(Palette.burgundyEdge.opacity(enabled ? (configuration.isPressed ? 0.8 : 1) : 0.35), in: Capsule())
            .contentShape(Capsule())
    }
}

/// The delete of several running on the server, above the tabs: "Deleting
/// 6 of 9…" with Stop, then "Deleted 9 movies, 61.2 GB." to dismiss.
struct DeleteRunLine: View {
    @Environment(BulkDeleteRuns.self) private var runs

    var body: some View {
        if let line = runs.line, let run = runs.shown {
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 10) {
                    if run.isOver {
                        // Titles no app manages were named before Delete: only
                        // a failure or a stop warns.
                        let troubled = BulkWords.troubled(run)
                        Image(symbol: troubled ? .warning : .watched)
                            .foregroundStyle(run.items.contains { $0.state == .failed } ? Palette.warning : Palette.gold)
                            .accessibilityHidden(true)
                    }
                    Text(line)
                        .font(.system(size: 15, weight: .semibold))
                        .monospacedDigit()
                        .foregroundStyle(Palette.text)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .accessibilityAddTraits(.updatesFrequently)
                    if run.isOver {
                        Button { runs.dismiss() } label: { Image(symbol: .close).frame(width: 44, height: 44) }
                            .foregroundStyle(Palette.muted)
                            .accessibilityLabel("Dismiss")
                            .accessibilityIdentifier("delete-run-dismiss")
                    } else if run.state == .running {
                        Button("Stop") { Task { await runs.stop() } }
                            .font(.system(size: 15, weight: .semibold))
                            .foregroundStyle(Palette.gold)
                            .frame(minWidth: 64, minHeight: 44)
                            .disabled(runs.stopping)
                            .accessibilityIdentifier("delete-run-stop")
                    }
                }
                ForEach(runs.leftLines, id: \.self) { Text($0).font(.system(size: 13)).foregroundStyle(Palette.muted) }
            }
            .padding(.leading, 16)
            .padding(.trailing, 6)
            .padding(.vertical, 4)
            .frame(maxWidth: .infinity, minHeight: 54)
            .background(Color(hex: 0x1C1C1F).opacity(0.96))
            .overlay(alignment: .top) {
                if let progress = runs.progress {
                    GeometryReader { geo in
                        ZStack(alignment: .leading) {
                            Rectangle().fill(Palette.outlineStrong)
                            Rectangle().fill(Palette.gold).frame(width: geo.size.width * progress)
                        }
                    }
                    .frame(height: 3)
                    .accessibilityHidden(true)
                } else {
                    Rectangle().fill(Palette.separator).frame(height: 1)
                }
            }
            .accessibilityElement(children: .contain)
            .accessibilityValue(BulkWords.runProgress(run))
            .accessibilityIdentifier("delete-run-line")
            .task(id: line) { AccessibilityNotification.Announcement(line).post() }
        }
    }
}

/// Which keys were held as a click or touch began on a view: Shift- and
/// Command-click on iPad with a keyboard, which SwiftUI's gestures can't tell
/// on iOS. It never takes the click: the poster's own button still gets it
/// and reads these.
@MainActor
final class HeldKeys {
    var shift = false
    var command = false
}

struct HeldKeysReader: UIGestureRecognizerRepresentable {
    let keys: HeldKeys

    func makeCoordinator(converter: CoordinateSpaceConverter) -> Coordinator { Coordinator(keys: keys) }

    func makeUIGestureRecognizer(context: Context) -> UITapGestureRecognizer {
        let recognizer = UITapGestureRecognizer()
        recognizer.delegate = context.coordinator
        recognizer.cancelsTouchesInView = false
        return recognizer
    }

    func handleUIGestureRecognizerAction(_ recognizer: UITapGestureRecognizer, context: Context) {}

    final class Coordinator: NSObject, UIGestureRecognizerDelegate {
        let keys: HeldKeys
        init(keys: HeldKeys) { self.keys = keys }

        func gestureRecognizer(_ gestureRecognizer: UIGestureRecognizer, shouldReceive event: UIEvent) -> Bool {
            keys.shift = event.modifierFlags.contains(.shift)
            keys.command = event.modifierFlags.contains(.command)
            return false
        }
    }
}
