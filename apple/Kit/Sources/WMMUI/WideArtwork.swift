import SwiftUI

/// A wide (16:9) card's picture: the title's backdrop, filling the card.
/// A title with no backdrop shows its poster instead, whole, at the card's
/// left (``PosterOnBlur``), never cropped to the card's shape; with neither,
/// the placeholder. `maxPixel` is the card's longer side in pixels, as for
/// ``Artwork``.
public struct WideArtwork: View {
    let backdrop: URL?
    let poster: URL?
    let seed: String
    let maxPixel: CGFloat

    public init(backdrop: URL?, poster: URL?, seed: String, maxPixel: CGFloat = 600) {
        self.backdrop = backdrop
        self.poster = poster
        self.seed = seed
        self.maxPixel = maxPixel
    }

    public var body: some View {
        if backdrop == nil, let poster {
            // The poster is as tall as the card: its longer side is the card's height.
            PosterOnBlur(url: poster, seed: seed, maxPixel: (maxPixel * 9 / 16).rounded())
        } else {
            Artwork(url: backdrop, seed: seed, maxPixel: maxPixel)
        }
    }
}

/// A poster in a wide space: the poster at the left, at full height, with a
/// shadow to its right, over a darkened, blurred copy of itself that fills
/// the rest. Both copies are the same picture, loaded once.
public struct PosterOnBlur: View {
    let url: URL?
    let seed: String
    /// The poster's longer side (its height) in pixels.
    let maxPixel: CGFloat

    public init(url: URL?, seed: String, maxPixel: CGFloat) {
        self.url = url
        self.seed = seed
        self.maxPixel = maxPixel
    }

    public var body: some View {
        GeometryReader { geometry in
            let height = geometry.size.height
            ZStack(alignment: .leading) {
                Artwork(url: url, seed: seed, maxPixel: maxPixel)
                    .frame(width: geometry.size.width, height: height)
                    .scaleEffect(1.15)
                    .blur(radius: height * 0.11, opaque: true)
                    .saturation(1.1)
                    .overlay(Color.black.opacity(0.5))
                Artwork(url: url, seed: seed, maxPixel: maxPixel)
                    .frame(width: (height * 2 / 3).rounded(), height: height)
                    .shadow(color: .black.opacity(0.55), radius: height * 0.07, x: height * 0.05)
            }
            .frame(width: geometry.size.width, height: height, alignment: .leading)
        }
        .clipped()
        .accessibilityHidden(true)
    }
}
