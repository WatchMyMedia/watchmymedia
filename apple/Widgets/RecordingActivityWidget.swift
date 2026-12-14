import ActivityKit
import SwiftUI
import WidgetKit
import WMMWidgets

/// A recording's Live Activity, on the Lock Screen and in the Dynamic Island.
/// It draws ``RecordingActivityContent`` and decides nothing: the countdown
/// and the bar move by themselves between the programme's start and end, and
/// at the end (the stale date) the system draws it again as "should have
/// finished" until the app ends it with how it went. A tap opens Recordings.
struct RecordingActivityWidget: Widget {
    var body: some WidgetConfiguration {
        ActivityConfiguration(for: RecordingActivity.self) { context in
            RecordingLockScreen(activity: context.attributes, content: Self.content(context))
                .activityBackgroundTint(RecordingPalette.card)
                .activitySystemActionForegroundColor(WidgetPalette.text)
                .widgetURL(context.attributes.tapLink)
        } dynamicIsland: { context in
            let activity = context.attributes, content = Self.content(context)
            let tint = RecordingPalette.tint(content.look)
            return DynamicIsland {
                DynamicIslandExpandedRegion(.leading) {
                    Label { Text(content.islandHead) } icon: { RecordingSymbol(look: content.look) }
                        .font(.system(size: 13, weight: .semibold))
                        .foregroundStyle(tint)
                        .lineLimit(1)
                }
                DynamicIslandExpandedRegion(.trailing) {
                    Text(activity.channel)
                        .font(.system(size: 13))
                        .foregroundStyle(RecordingPalette.muted)
                        .lineLimit(1)
                }
                DynamicIslandExpandedRegion(.bottom) {
                    VStack(alignment: .leading, spacing: 14) {
                        TitleAndTimeLeft(activity: activity, content: content, line: content.islandLine)
                        if content.countsDown { RecordingBar(activity: activity) }
                    }
                    .padding(.top, 10)
                    .accessibilityElement(children: .ignore)
                    .accessibilityLabel(content.label)
                }
            } compactLeading: {
                RecordingSymbol(look: content.look)
                    .foregroundStyle(tint)
                    .accessibilityLabel(content.label)
            } compactTrailing: {
                Group {
                    if content.countsDown {
                        // Wide enough for the countdown's longest form: 1:29:59 or 59:59.
                        TimeLeft(activity: activity)
                            .frame(width: activity.endsAt.timeIntervalSince(activity.startsAt) >= 3600 ? 66 : 46, alignment: .trailing)
                    } else {
                        Text(RecordingActivityWords.ended)
                    }
                }
                .font(.system(size: 15, weight: .semibold).monospacedDigit())
                .foregroundStyle(tint)
            } minimal: {
                MinimalRing(activity: activity, content: content)
                    .accessibilityLabel(content.label)
            }
            .widgetURL(activity.tapLink)
            .keylineTint(tint)
        }
    }

    static func content(_ context: ActivityViewContext<RecordingActivity>) -> RecordingActivityContent {
        RecordingActivityContent(context.attributes, context.state, isStale: context.isStale)
    }
}

/// The Lock Screen's card: the reel, the heading and the channel; the title
/// and its line beside the time left; the bar between the programme's times.
private struct RecordingLockScreen: View {
    let activity: RecordingActivity
    let content: RecordingActivityContent

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 8) {
                LogoTile(size: 20)
                // The heading says what happened, so the channel gives way
                // to it: "Should have finished at 12:30 PM" beside
                // "12.2 Orchard Arts" was cut short (iOS 27.2 simulator).
                Label { Text(content.head) } icon: { RecordingSymbol(look: content.look) }
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(RecordingPalette.tint(content.look))
                    .lineLimit(1)
                    .layoutPriority(1)
                Spacer(minLength: 8)
                Text(activity.channel)
                    .font(.system(size: 13))
                    .foregroundStyle(RecordingPalette.muted)
                    .lineLimit(1)
            }
            TitleAndTimeLeft(activity: activity, content: content, line: content.line)
                .padding(.top, 12)
            if content.countsDown {
                RecordingBar(activity: activity)
                    .padding(.top, 12)
                HStack {
                    Text(activity.startTime)
                    Spacer()
                    Text(activity.endTime)
                }
                .font(.system(size: 11.5))
                .foregroundStyle(RecordingPalette.muted)
                .padding(.top, 5)
            }
        }
        .foregroundStyle(WidgetPalette.text)
        .padding(EdgeInsets(top: 14, leading: 16, bottom: 16, trailing: 16))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(content.label)
    }
}

/// The title and its line, with the time left beside them while recording.
private struct TitleAndTimeLeft: View {
    let activity: RecordingActivity
    let content: RecordingActivityContent
    let line: String

    var body: some View {
        HStack(alignment: .bottom, spacing: 12) {
            VStack(alignment: .leading, spacing: 3) {
                Text(activity.title)
                    .font(.system(size: 18, weight: .semibold))
                    .foregroundStyle(WidgetPalette.text)
                    .lineLimit(1)
                Text(line)
                    .font(.system(size: 14))
                    .foregroundStyle(WidgetPalette.secondary)
                    .lineLimit(2)
            }
            Spacer(minLength: 0)
            if content.countsDown {
                VStack(alignment: .trailing, spacing: 3) {
                    TimeLeft(activity: activity)
                        .font(.system(size: 28, weight: .semibold).monospacedDigit())
                        .foregroundStyle(WidgetPalette.text)
                        .frame(width: 112, alignment: .trailing)
                    Text(RecordingActivityWords.left)
                        .font(.system(size: 12))
                        .foregroundStyle(WidgetPalette.secondary)
                }
            }
        }
    }
}

/// The time left to the programme's end, counting down by itself.
private struct TimeLeft: View {
    let activity: RecordingActivity

    var body: some View {
        Text(timerInterval: activity.startsAt...activity.endsAt, countsDown: true)
            .multilineTextAlignment(.trailing)
    }
}

/// The programme so far, filling by itself.
private struct RecordingBar: View {
    let activity: RecordingActivity

    var body: some View {
        ProgressView(timerInterval: activity.startsAt...activity.endsAt, countsDown: false) {
            EmptyView()
        } currentValueLabel: {
            EmptyView()
        }
        .progressViewStyle(.linear)
        .tint(RecordingPalette.recording)
        .accessibilityHidden(true)
    }
}

/// The minimal island beside another app's activity: the programme so far as
/// a ring round the symbol, or a full grey ring once past the end.
private struct MinimalRing: View {
    let activity: RecordingActivity
    let content: RecordingActivityContent

    var body: some View {
        let tint = RecordingPalette.tint(content.look)
        if content.countsDown {
            ProgressView(timerInterval: activity.startsAt...activity.endsAt, countsDown: false) {
                EmptyView()
            } currentValueLabel: {
                RecordingSymbol(look: content.look).font(.system(size: 11))
            }
            .progressViewStyle(.circular)
            .tint(tint)
            .foregroundStyle(tint)
        } else {
            ProgressView(value: 1) {
                EmptyView()
            } currentValueLabel: {
                RecordingSymbol(look: content.look).font(.system(size: 11))
            }
            .progressViewStyle(.circular)
            .tint(tint)
            .foregroundStyle(tint)
        }
    }
}

/// The heading's symbol: recording, a clock past the end, a warning, a tick.
private struct RecordingSymbol: View {
    let look: RecordingActivityContent.Look

    var body: some View {
        Image(systemName: {
            switch look {
            case .recording: "record.circle"
            case .stale: "clock"
            case .failed: "exclamationmark.triangle"
            case .recorded: "checkmark.circle"
            }
        }())
        .accessibilityHidden(true)
    }
}

/// The activity's colours: red while recording, grey past the end, orange
/// for didn't record, green for recorded; the card a little lighter than
/// the app's ground.
private enum RecordingPalette {
    static let recording = Color(red: 0xFC / 255, green: 0xA5 / 255, blue: 0xA5 / 255)
    static let stale = Color(red: 0xA1 / 255, green: 0xA1 / 255, blue: 0xAA / 255)
    static let recorded = Color(red: 0x86 / 255, green: 0xEF / 255, blue: 0xAC / 255)
    static let muted = stale
    static let card = Color(red: 0x16 / 255, green: 0x16 / 255, blue: 0x1A / 255).opacity(0.82)

    static func tint(_ look: RecordingActivityContent.Look) -> Color {
        switch look {
        case .recording: recording
        case .stale: stale
        case .failed: WidgetPalette.warning
        case .recorded: recorded
        }
    }
}
