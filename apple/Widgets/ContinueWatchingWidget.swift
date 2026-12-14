import ImageIO
import SwiftUI
import UIKit
import WidgetKit
import WMMWidgets

/// Continue watching: small and medium on the Home Screen (and the small
/// one in StandBy), and the circle, rectangle and line on the Lock Screen.
/// What each shows and where a tap goes is the Kit's (``WidgetContent``);
/// these views only draw it.
struct ContinueWatchingWidget: Widget {
    var body: some WidgetConfiguration {
        StaticConfiguration(kind: WidgetRules.widgetKind, provider: ContinueWatchingProvider()) { entry in
            ContinueWatchingView(entry: entry)
        }
        .configurationDisplayName(WidgetWords.continueWatching)
        .description(WidgetWords.widgetDescription)
        .supportedFamilies([.systemSmall, .systemMedium, .accessoryCircular, .accessoryRectangular, .accessoryInline])
        // The views keep their own margins, as the boards draw them.
        .contentMarginsDisabled()
    }
}

struct ContinueWatchingEntry: TimelineEntry {
    let date: Date
    let content: WidgetContent
    /// Each title's picture, by its id, read from its file in the App Group.
    let pictures: [String: UIImage]

    /// What the snapshot holds now.
    static func current() -> ContinueWatchingEntry {
        let store = WidgetStore.appGroup()
        let snapshot = store?.current()
        var pictures: [String: UIImage] = [:]
        for item in snapshot?.items ?? [] {
            if let name = item.picture, let file = store?.pictureURL(name), let image = picture(file) {
                pictures[item.id] = image
            }
        }
        return ContinueWatchingEntry(date: Date(), content: WidgetContent(snapshot), pictures: pictures)
    }

    /// The picture made no bigger than a widget draws it: a widget's memory is small.
    private static func picture(_ file: URL) -> UIImage? {
        guard let source = CGImageSourceCreateWithURL(file as CFURL, nil) else { return nil }
        let options: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceThumbnailMaxPixelSize: 900,
        ]
        return CGImageSourceCreateThumbnailAtIndex(source, 0, options as CFDictionary).map { UIImage(cgImage: $0) }
    }
}

/// One entry, never refreshed on a schedule: the app tells the system when
/// the snapshot changes.
struct ContinueWatchingProvider: TimelineProvider {
    func placeholder(in context: Context) -> ContinueWatchingEntry {
        ContinueWatchingEntry(date: Date(), content: WidgetContent(nil), pictures: [:])
    }

    func getSnapshot(in context: Context, completion: @escaping (ContinueWatchingEntry) -> Void) {
        completion(.current())
    }

    func getTimeline(in context: Context, completion: @escaping (Timeline<ContinueWatchingEntry>) -> Void) {
        completion(Timeline(entries: [.current()], policy: .never))
    }
}

struct ContinueWatchingView: View {
    let entry: ContinueWatchingEntry
    @Environment(\.widgetFamily) private var family

    var body: some View {
        switch family {
        case .systemMedium: MediumWidget(content: entry.content, pictures: entry.pictures)
        case .accessoryCircular: CircleWidget(content: entry.content)
        case .accessoryRectangular: RectangleWidget(content: entry.content)
        case .accessoryInline: InlineWidget(content: entry.content)
        default: SmallWidget(content: entry.content, pictures: entry.pictures)
        }
    }
}

// MARK: - Home Screen and StandBy

/// The small widget: the first title on its picture, its line and its bar,
/// or what shows with nothing to continue. In StandBy the system takes the
/// container's background away, so the picture is drawn in the content
/// there, and the lines have room for the server's name.
private struct SmallWidget: View {
    let content: WidgetContent
    let pictures: [String: UIImage]
    @Environment(\.showsWidgetContainerBackground) private var hasBackground

    private var standBy: Bool { !hasBackground }

    var body: some View {
        Group {
            if let item = content.first {
                titled(item)
            } else {
                empty
            }
        }
        .widgetURL(content.widgetLink)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(content.widgetLabel)
        .containerBackground(for: .widget) {
            if let item = content.first {
                Picture(image: pictures[item.id], dimmed: content.dimmed(item))
            } else {
                WidgetPalette.ground
            }
        }
    }

    private func titled(_ item: WidgetItem) -> some View {
        ZStack(alignment: .bottomLeading) {
            if standBy {
                Picture(image: pictures[item.id], dimmed: content.dimmed(item)).clipShape(ContainerRelativeShape())
            }
            VStack(alignment: .leading, spacing: standBy ? 6 : 3) {
                Text(item.title)
                    .font(.system(size: standBy ? 26 : 15, weight: standBy ? .bold : .semibold))
                    .lineLimit(1)
                Text(standBy ? content.standByLine(item) : content.line(item))
                    .font(.system(size: standBy ? 17 : 11.5, weight: standBy ? .medium : .regular))
                    .foregroundStyle(content.dimmed(item) ? WidgetPalette.warning : WidgetPalette.secondary)
                    .lineLimit(1)
                Bar(progress: item.progress)
                    .padding(.top, standBy ? 8 : 6)
            }
            .foregroundStyle(WidgetPalette.text)
            .padding(standBy ? 22 : 14)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottomLeading)
        .overlay(alignment: .topLeading) {
            if !standBy {
                LogoTile(size: 22).padding(12)
            }
        }
    }

    private var empty: some View {
        VStack(alignment: .leading, spacing: standBy ? 8 : 4) {
            LogoTile(size: standBy ? 52 : 22)
            Spacer(minLength: 0)
            Text(content.emptyTitle)
                .font(.system(size: standBy ? 24 : 14, weight: standBy ? .bold : .semibold))
                .foregroundStyle(WidgetPalette.text)
            Text(standBy ? content.standByEmptyLine : content.emptyLine)
                .font(.system(size: standBy ? 16 : 12))
                .foregroundStyle(WidgetPalette.secondary)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .padding(standBy ? 22 : 14)
    }
}

/// The medium widget: Continue watching's first three, each its own tap,
/// or what shows with nothing to continue. While the server isn't answering
/// the heading says so, what isn't downloaded is dimmed and what is has the
/// download mark.
private struct MediumWidget: View {
    let content: WidgetContent
    let pictures: [String: UIImage]

    var body: some View {
        Group {
            if content.hasTitles {
                titled
            } else {
                empty
            }
        }
        .widgetURL(content.homeLink)
        .containerBackground(WidgetPalette.ground, for: .widget)
    }

    private var titled: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                LogoTile(size: 18)
                Text(WidgetWords.continueWatching)
                    .foregroundStyle(WidgetPalette.secondary)
                    .fixedSize()
                Spacer(minLength: 8)
                if content.state == .offline {
                    // The first wording that fits whole: a long server name
                    // falls back to "Server isn’t answering".
                    ViewThatFits(in: .horizontal) {
                        ForEach(content.notAnsweringHeadings, id: \.self) { Text($0) }
                    }
                    .fontWeight(.medium)
                    .foregroundStyle(WidgetPalette.warning)
                    .lineLimit(1)
                    .layoutPriority(1)
                }
            }
            .font(.system(size: 12, weight: .semibold))
            HStack(alignment: .top, spacing: 10) {
                ForEach(0..<WidgetRules.limit, id: \.self) { i in
                    if i < content.items.count {
                        card(content.items[i])
                    } else {
                        Color.clear.frame(maxWidth: .infinity)
                    }
                }
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 14)
        .padding(.top, 12)
    }

    private func card(_ item: WidgetItem) -> some View {
        Link(destination: content.link(item)) {
            VStack(alignment: .leading, spacing: 4) {
                Picture(image: pictures[item.id], dimmed: false)
                    .frame(height: 56)
                    .frame(maxWidth: .infinity)
                    .overlay(alignment: .bottom) {
                        if item.progress != nil {
                            Bar(progress: item.progress).padding(6)
                        }
                    }
                    .overlay(alignment: .topTrailing) {
                        if content.showsDownloadMark(item) {
                            Image(systemName: "arrow.down.to.line")
                                .font(.system(size: 10, weight: .bold))
                                .foregroundStyle(WidgetPalette.text)
                                .frame(width: 20, height: 20)
                                .background(.black.opacity(0.7), in: Circle())
                                .padding(5)
                        }
                    }
                    .clipShape(RoundedRectangle(cornerRadius: 9))
                Text(item.title)
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(WidgetPalette.text)
                Text(item.shortLine)
                    .font(.system(size: 11.5))
                    .foregroundStyle(WidgetPalette.secondary)
            }
            .lineLimit(1)
            .opacity(content.dimmed(item) ? 0.45 : 1)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(content.label(item))
    }

    private var empty: some View {
        HStack(spacing: 16) {
            LogoTile(size: 56)
            VStack(alignment: .leading, spacing: 4) {
                Text(content.emptyTitle)
                    .font(.system(size: 15, weight: .semibold))
                    .foregroundStyle(WidgetPalette.text)
                Text(content.emptyLong)
                    .font(.system(size: 13))
                    .foregroundStyle(WidgetPalette.secondary)
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 20)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(content.widgetLabel)
    }
}

// MARK: - Lock Screen

/// The circle: how much is left inside the bar of how much was watched, or the reel.
private struct CircleWidget: View {
    let content: WidgetContent

    var body: some View {
        ZStack {
            AccessoryWidgetBackground()
            if let item = content.first {
                Gauge(value: item.progress ?? 0) {
                    EmptyView()
                } currentValueLabel: {
                    VStack(spacing: 0) {
                        Text(item.circleTop).font(.system(size: 17, weight: .bold))
                        if !item.circleBottom.isEmpty {
                            Text(item.circleBottom).font(.system(size: 10, weight: .semibold))
                        }
                    }
                    .minimumScaleFactor(0.6)
                }
                .gaugeStyle(.accessoryCircularCapacity)
            } else {
                ReelMark()
                    .frame(width: 30, height: 30)
            }
        }
        .widgetURL(content.widgetLink)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(content.widgetLabel)
        .containerBackground(.clear, for: .widget)
    }
}

/// The rectangle: the title by the reel, its line and its bar.
private struct RectangleWidget: View {
    let content: WidgetContent

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: 5) {
                ReelMark()
                    .frame(width: 15, height: 15)
                Text(content.lockTitle)
                    .font(.system(size: 15, weight: .bold))
            }
            Text(content.lockLine)
                .font(.system(size: 13, weight: .medium))
                .foregroundStyle(.secondary)
            if let item = content.first {
                Bar(progress: item.progress, track: .white.opacity(0.3), fill: .white)
                    .padding(.top, 3)
            }
        }
        .lineLimit(1)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
        .widgetURL(content.widgetLink)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(content.widgetLabel)
        .containerBackground(.clear, for: .widget)
    }
}

/// The line above the clock: "Harbor Lights 29 min".
private struct InlineWidget: View {
    let content: WidgetContent

    var body: some View {
        Label {
            Text(content.inline)
        } icon: {
            Image(systemName: "play.rectangle")
        }
        .widgetURL(content.widgetLink)
        .accessibilityLabel(content.widgetLabel)
        .containerBackground(.clear, for: .widget)
    }
}

// MARK: - Pieces

/// A title's picture, filling its frame, darkened towards the foot for the
/// words over it; a soft dark ground when it has none. Dimmed while the
/// server isn't answering.
private struct Picture: View {
    let image: UIImage?
    let dimmed: Bool

    var body: some View {
        ZStack {
            if let image {
                Image(uiImage: image)
                    .resizable()
                    .aspectRatio(contentMode: .fill)
            } else {
                LinearGradient(colors: [WidgetPalette.raised, WidgetPalette.ground], startPoint: .top, endPoint: .bottom)
            }
            LinearGradient(stops: [.init(color: .clear, location: 0.3), .init(color: .black.opacity(0.85), location: 1)],
                           startPoint: .top, endPoint: .bottom)
            if dimmed {
                WidgetPalette.ground.opacity(0.55)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .clipped()
    }
}

/// How much was watched: gold on a faint track. None for the next episode.
private struct Bar: View {
    let progress: Double?
    var track: Color = .white.opacity(0.28)
    var fill: Color = WidgetPalette.gold

    var body: some View {
        if let progress {
            Capsule()
                .fill(track)
                .frame(height: 4)
                .overlay(alignment: .leading) {
                    GeometryReader { geo in
                        Capsule().fill(fill).frame(width: geo.size.width * min(max(progress, 0), 1))
                    }
                }
                .clipShape(Capsule())
        }
    }
}

/// The reel on its white tile, as on the app's icon.
private struct LogoTile: View {
    let size: CGFloat

    var body: some View {
        ReelMark()
            .padding(size * 0.12)
            .frame(width: size, height: size)
            .background(WidgetPalette.text, in: RoundedRectangle(cornerRadius: size * 0.26, style: .continuous))
            .accessibilityHidden(true)
    }
}

/// The reel at the sizes a widget draws it: the white wheel, its burgundy
/// rim and five holes. On the Lock Screen the system draws it in one colour.
struct ReelMark: View {
    var body: some View {
        Canvas { context, size in
            let s = min(size.width, size.height) / 512
            let dx = (size.width - 512 * s) / 2, dy = (size.height - 512 * s) / 2
            func circle(_ cx: CGFloat, _ cy: CGFloat, _ r: CGFloat) -> Path {
                Path(ellipseIn: CGRect(x: dx + (cx - r) * s, y: dy + (cy - r) * s, width: 2 * r * s, height: 2 * r * s))
            }
            context.fill(circle(256, 256, 244), with: .color(WidgetPalette.text))
            context.stroke(circle(256, 256, 233), with: .color(WidgetPalette.burgundy), lineWidth: 22 * s)
            for i in 0..<5 {
                let a = (-90 + 72 * CGFloat(i)) * .pi / 180
                context.fill(circle(256 + 136 * cos(a), 256 + 136 * sin(a), 64), with: .color(WidgetPalette.burgundy))
            }
        }
        .accessibilityHidden(true)
    }
}

/// The app's colours (the Kit's `Palette`, which the extension doesn't link).
enum WidgetPalette {
    static let ground = Color(red: 0x0F / 255, green: 0x0F / 255, blue: 0x10 / 255)
    static let raised = Color(red: 0x1A / 255, green: 0x1A / 255, blue: 0x1D / 255)
    static let text = Color(red: 0xF5 / 255, green: 0xF5 / 255, blue: 0xF5 / 255)
    static let secondary = Color(red: 0xC7 / 255, green: 0xC7 / 255, blue: 0xCC / 255)
    static let gold = Color(red: 0xFF / 255, green: 0xB6 / 255, blue: 0x12 / 255)
    static let warning = Color(red: 0xFB / 255, green: 0x92 / 255, blue: 0x3C / 255)
    static let burgundy = Color(red: 0x5A / 255, green: 0x14 / 255, blue: 0x14 / 255)
}
