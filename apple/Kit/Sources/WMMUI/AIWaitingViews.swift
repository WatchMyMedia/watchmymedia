import SwiftUI

/// How a wait on an AI model is drawn on a phone or tablet, or on a TV: the
/// lines' height and the gaps between them.
public struct AIWaitingMetrics: Sendable {
    public var lineHeight: CGFloat
    public var lineGap: CGFloat
    /// Between one group of lines and the next.
    public var groupGap: CGFloat
    /// Between the spark and its words.
    public var sparkGap: CGFloat

    public init(lineHeight: CGFloat, lineGap: CGFloat, groupGap: CGFloat, sparkGap: CGFloat) {
        self.lineHeight = lineHeight
        self.lineGap = lineGap
        self.groupGap = groupGap
        self.sparkGap = sparkGap
    }

    public static let phone = AIWaitingMetrics(lineHeight: 12, lineGap: 9, groupGap: 14, sparkGap: 8)
    public static let tv = AIWaitingMetrics(lineHeight: 22, lineGap: 16, groupGap: 20, sparkGap: 12)
}

/// The light that passes along the waiting lines and the spark's pulse:
/// one pass every ``period`` seconds, each line a little after the one
/// above, all read from the clock so every piece of a wait keeps time.
enum AIWaitingMotion {
    static let period: Double = 1.6
    static let stagger: Double = 0.12
    static let base = Color(hex: 0x232327)
    static let light = Color(hex: 0x655535)

    /// How far into its pass `time` is, from 0 to 1.
    static func progress(_ time: TimeInterval, delay: Double = 0) -> Double {
        let t = (time - delay).truncatingRemainder(dividingBy: period)
        return (t < 0 ? t + period : t) / period
    }

    /// Where the light's middle is across a line, as a share of its width:
    /// in from just off the leading end, eased in and out, and on past
    /// the trailing end, so it rests out of sight before the next pass.
    static func lightCentre(_ progress: Double) -> Double {
        let eased = progress * progress * (3 - 2 * progress)
        return -0.22 + 2.64 * eased
    }

    /// The spark's breath, from 0 (faint and small) to 1 (full and large) and back each period.
    static func breath(_ progress: Double) -> Double {
        0.5 - 0.5 * cos(2 * .pi * progress)
    }
}

/// One group of lines where an answer will be, each `widths` a share of
/// the room it has, with a light passing along them while it is awaited.
/// Under Reduce Motion they stay still. Only a picture: the words beside
/// the spark (``AIWaitingStatus``) say what is happening.
public struct AIWaitingLines: View {
    let widths: [CGFloat]
    let metrics: AIWaitingMetrics
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    public init(_ widths: [CGFloat], metrics: AIWaitingMetrics) {
        self.widths = widths
        self.metrics = metrics
    }

    public var body: some View {
        Group {
            if reduceMotion {
                lines(at: nil)
            } else {
                TimelineView(.animation) { context in
                    lines(at: context.date.timeIntervalSinceReferenceDate)
                }
            }
        }
        .frame(height: CGFloat(widths.count) * metrics.lineHeight + CGFloat(max(widths.count - 1, 0)) * metrics.lineGap)
        .accessibilityHidden(true)
    }

    private func lines(at time: TimeInterval?) -> some View {
        GeometryReader { proxy in
            VStack(alignment: .leading, spacing: metrics.lineGap) {
                ForEach(Array(widths.enumerated()), id: \.offset) { index, width in
                    Capsule()
                        .fill(fill(at: time, index: index))
                        .frame(width: proxy.size.width * min(max(width, 0), 1), height: metrics.lineHeight)
                }
            }
        }
    }

    private func fill(at time: TimeInterval?, index: Int) -> AnyShapeStyle {
        guard let time else { return AnyShapeStyle(AIWaitingMotion.base) }
        let centre = AIWaitingMotion.lightCentre(AIWaitingMotion.progress(time, delay: Double(index) * AIWaitingMotion.stagger))
        return AnyShapeStyle(LinearGradient(
            colors: [AIWaitingMotion.base, AIWaitingMotion.light, AIWaitingMotion.base],
            startPoint: UnitPoint(x: centre - 0.44, y: 0.5),
            endPoint: UnitPoint(x: centre + 0.44, y: 0.5)
        ))
    }
}

/// What a wait is doing, with the spark beside it gently pulsing (still
/// under Reduce Motion). Its words come from the model that waits, and say
/// once the wait has run long that the model is still working.
public struct AIWaitingStatus: View {
    let text: String
    let font: Font
    let color: Color
    let metrics: AIWaitingMetrics
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    public init(_ text: String, font: Font, color: Color = Palette.textSecondary, metrics: AIWaitingMetrics) {
        self.text = text
        self.font = font
        self.color = color
        self.metrics = metrics
    }

    public var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: metrics.sparkGap) {
            spark
            Text(text)
                .foregroundStyle(color)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        .font(font)
        .accessibilityElement(children: .combine)
        .accessibilityLabel(text)
    }

    @ViewBuilder private var spark: some View {
        let symbol = Image(systemName: "sparkles").foregroundStyle(Palette.gold)
        if reduceMotion {
            symbol
        } else {
            TimelineView(.animation) { context in
                let breath = AIWaitingMotion.breath(AIWaitingMotion.progress(context.date.timeIntervalSinceReferenceDate))
                symbol
                    .opacity(0.45 + 0.55 * breath)
                    .scaleEffect(0.9 + 0.2 * breath)
            }
        }
    }
}

/// A whole wait: groups of lines where the answer will be, and under them
/// what is being done (``AIWaitingStatus``).
public struct AIWaitingView: View {
    let groups: [[CGFloat]]
    let text: String
    let font: Font
    let metrics: AIWaitingMetrics

    public init(groups: [[CGFloat]], text: String, font: Font, metrics: AIWaitingMetrics) {
        self.groups = groups
        self.text = text
        self.font = font
        self.metrics = metrics
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: metrics.groupGap) {
            ForEach(Array(groups.enumerated()), id: \.offset) { _, widths in
                AIWaitingLines(widths, metrics: metrics)
            }
            AIWaitingStatus(text, font: font, metrics: metrics)
                .padding(.top, metrics.groupGap / 2)
        }
    }

    /// The shapes of the waits: a few lines like the answer to come.
    public static let answer: [[CGFloat]] = [[0.96, 0.88, 0.6], [0.42, 0.94, 0.7]]
    public static let longAnswer: [[CGFloat]] = [[1, 0.94, 0.62], [0.44, 0.96, 0.72], [0.4, 0.9, 0.56]]
}
