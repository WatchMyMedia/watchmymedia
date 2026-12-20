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
}
