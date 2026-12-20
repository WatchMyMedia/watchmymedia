import Foundation

/// Text a machine states about itself (a server's announced name and
/// model, this Mac's name), kept to what prints, as the server keeps it:
/// letters, marks, numbers, punctuation, symbols and the plain space, as
/// Go's `unicode.IsPrint` takes them. That leaves out control characters
/// and format characters, among them those that change the direction text
/// runs in (U+061C, U+200E and U+200F, U+202A to U+202E, U+2066 to
/// U+2069), which could make it read as something else.
enum StatedText {
    static func prints(_ scalar: Unicode.Scalar) -> Bool {
        if scalar == " " { return true }
        switch scalar.properties.generalCategory {
        case .uppercaseLetter, .lowercaseLetter, .titlecaseLetter, .modifierLetter, .otherLetter,
             .nonspacingMark, .spacingMark, .enclosingMark,
             .decimalNumber, .letterNumber, .otherNumber,
             .connectorPunctuation, .dashPunctuation, .openPunctuation, .closePunctuation,
             .initialPunctuation, .finalPunctuation, .otherPunctuation,
             .mathSymbol, .currencySymbol, .modifierSymbol, .otherSymbol:
            return true
        default:
            return false
        }
    }

    /// `text` with what doesn't print left out, other spaces (such as a
    /// no-break space) made plain ones, and trimmed.
    static func clean(_ text: String) -> String {
        var scalars = String.UnicodeScalarView()
        for scalar in text.unicodeScalars {
            if scalar.properties.generalCategory == .spaceSeparator {
                scalars.append(" ")
            } else if prints(scalar) {
                scalars.append(scalar)
            }
        }
        return String(scalars).trimmingCharacters(in: .whitespaces)
    }

    /// The longest start of `text` of at most `limit` Unicode scalars (as
    /// the server counts a Go string's runes) that ends between
    /// characters, so no letter loses its accent.
    static func prefix(_ text: String, scalars limit: Int) -> String {
        var count = 0
        var end = text.startIndex
        for character in text {
            count += character.unicodeScalars.count
            guard count <= limit else { break }
            end = text.index(after: end)
        }
        return String(text[..<end])
    }
}
