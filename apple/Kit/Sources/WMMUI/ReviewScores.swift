import SwiftUI
import WMMModel

// Review scores beside TMDB's, as the server words them, drawn the same way
// on both apps: labels in words, numbers in the text colour, no logos and no
// red or green.

extension Text {
    /// A review score, "RT 92%": its label in the text's own colour and its
    /// number semibold in the main text colour, read as the server words it
    /// ("Rotten Tomatoes, 92 percent").
    public init(review: ReviewScore) {
        let number = Text(verbatim: review.display).fontWeight(.semibold).foregroundStyle(Palette.text)
        self = Text("\(Text(verbatim: review.label)) \(number)").accessibilityLabel(review.spoken)
    }
}

/// A title's review scores on a line of their own under its facts
/// (``ScoresLine``): each score whole with the dot after it, and the line
/// wrapping between scores, so it ends on a dot and never starts with one.
/// It is text: nothing in it takes focus on Apple TV. VoiceOver reads it as
/// one line of the scores' spoken forms. The caller sets the font and the
/// labels' colour; `dot` colours the dots (the labels' colour when nil).
public struct ScoresLineView: View {
    private let line: ScoresLine
    private let spacing: CGFloat
    private let lineSpacing: CGFloat
    private let dot: Color?

    /// `spacing` is the gap between a score and its dot and before the next score.
    public init(_ line: ScoresLine, spacing: CGFloat = 5, lineSpacing: CGFloat = 3, dot: Color? = nil) {
        self.line = line
        self.spacing = spacing
        self.lineSpacing = lineSpacing
        self.dot = dot
    }

    public var body: some View {
        FlowLayout(spacing: spacing, lineSpacing: lineSpacing) {
            ForEach(Array(line.pieces.enumerated()), id: \.offset) { _, piece in
                HStack(alignment: .firstTextBaseline, spacing: spacing) {
                    Text(review: piece.score)
                    if piece.dot {
                        if let dot { Text(verbatim: "·").foregroundStyle(dot) } else { Text(verbatim: "·") }
                    }
                }
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(line.spoken)
    }
}
