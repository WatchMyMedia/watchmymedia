import ActivityKit
import SwiftUI
import WidgetKit

@main
struct SpikeWidgets: WidgetBundle {
    var body: some Widget {
        RecordingActivity()
        DownloadActivity()
    }
}

// MARK: - Recording

struct RecordingActivity: Widget {
    var body: some WidgetConfiguration {
        ActivityConfiguration(for: RecordingAttributes.self) { context in
            RecordingLockScreen(context: context)
                .padding(16)
                .activityBackgroundTint(Color.black.opacity(0.6))
                .activitySystemActionForegroundColor(.white)
        } dynamicIsland: { context in
            DynamicIsland {
                DynamicIslandExpandedRegion(.leading) {
                    Label("REC", systemImage: "record.circle")
                        .foregroundStyle(context.isStale ? .secondary : Color.red)
                        .font(.caption.bold())
                }
                DynamicIslandExpandedRegion(.trailing) {
                    RecordingTimeLeft(context: context).font(.title3.monospacedDigit())
                }
                DynamicIslandExpandedRegion(.bottom) {
                    VStack(alignment: .leading, spacing: 6) {
                        Text(context.attributes.title).font(.headline).lineLimit(1)
                        Text(context.attributes.channel).font(.caption).foregroundStyle(.secondary)
                        RecordingBar(context: context)
                    }
                }
            } compactLeading: {
                Image(systemName: "record.circle").foregroundStyle(context.isStale ? .secondary : Color.red)
            } compactTrailing: {
                RecordingTimeLeft(context: context)
                    .font(.caption2.monospacedDigit())
                    .frame(maxWidth: 52)
            } minimal: {
                if context.isStale || context.state.phase != "recording" {
                    Image(systemName: "checkmark.circle")
                } else {
                    ProgressView(timerInterval: context.attributes.startsAt...context.state.endsAt, countsDown: false) {
                        EmptyView()
                    } currentValueLabel: {
                        Image(systemName: "record.circle").foregroundStyle(.red)
                    }
                    .progressViewStyle(.circular)
                    .tint(.red)
                }
            }
        }
    }
}

struct RecordingLockScreen: View {
    let context: ActivityViewContext<RecordingAttributes>
    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Label(headline, systemImage: context.isStale ? "clock.badge.questionmark" : "record.circle")
                    .font(.caption.bold())
                    .foregroundStyle(context.isStale ? Color.secondary : Color.red)
                Spacer()
                RecordingTimeLeft(context: context).font(.title3.monospacedDigit().bold())
            }
            Text(context.attributes.title).font(.headline).lineLimit(1)
            Text("\(context.attributes.channel) · \(context.attributes.startsAt.formatted(date: .omitted, time: .shortened))–\(context.state.endsAt.formatted(date: .omitted, time: .shortened))")
                .font(.caption).foregroundStyle(.secondary)
            RecordingBar(context: context)
        }
    }

    var headline: String {
        switch context.state.phase {
        case "finished": "RECORDED"
        case "failed": "RECORDING FAILED"
        default: context.isStale ? "SHOULD HAVE FINISHED" : "RECORDING"
        }
    }
}

/// Time left, counting down by itself; once past the end (or stale) it says so in words.
struct RecordingTimeLeft: View {
    let context: ActivityViewContext<RecordingAttributes>
    var body: some View {
        if context.state.phase != "recording" || context.isStale {
            Text("Ended")
        } else {
            Text(timerInterval: Date.now...context.state.endsAt, countsDown: true)
                .multilineTextAlignment(.trailing)
        }
    }
}

struct RecordingBar: View {
    let context: ActivityViewContext<RecordingAttributes>
    var body: some View {
        if context.state.phase != "recording" || context.isStale {
            ProgressView(value: 1).tint(.secondary)
        } else {
            ProgressView(timerInterval: context.attributes.startsAt...context.state.endsAt, countsDown: false) {
                EmptyView()
            } currentValueLabel: {
                EmptyView()
            }
            .tint(.red)
        }
    }
}

// MARK: - Download

struct DownloadActivity: Widget {
    var body: some WidgetConfiguration {
        ActivityConfiguration(for: DownloadAttributes.self) { context in
            VStack(alignment: .leading, spacing: 8) {
                HStack {
                    Label(context.state.done ? "DOWNLOADED" : "DOWNLOADING", systemImage: "arrow.down.circle")
                        .font(.caption.bold())
                    Spacer()
                    Text(context.state.fraction, format: .percent.precision(.fractionLength(0)))
                        .font(.title3.monospacedDigit().bold())
                }
                Text(context.attributes.title).font(.headline)
                ProgressView(value: context.state.fraction)
                Text("Updated \(context.state.updatedAt.formatted(date: .omitted, time: .standard))\(context.isStale ? " · stale" : "")")
                    .font(.caption2).foregroundStyle(.secondary)
            }
            .padding(16)
            .activityBackgroundTint(Color.black.opacity(0.6))
        } dynamicIsland: { context in
            DynamicIsland {
                DynamicIslandExpandedRegion(.bottom) {
                    VStack(alignment: .leading) {
                        Text(context.attributes.title).font(.headline)
                        ProgressView(value: context.state.fraction)
                    }
                }
            } compactLeading: {
                Image(systemName: "arrow.down.circle")
            } compactTrailing: {
                Text(context.state.fraction, format: .percent.precision(.fractionLength(0))).font(.caption2.monospacedDigit())
            } minimal: {
                ProgressView(value: context.state.fraction).progressViewStyle(.circular)
            }
        }
    }
}
