import SwiftUI
import UIKit

/// tvOS's keyboard screen, opened by a button rather than by selecting a
/// text field: a field nobody sees and focus never reaches, made first
/// responder. The keyboard's own button hands over what was typed or
/// dictated; Menu closes the screen and nothing is done with it.
struct TVKeyboardScreen: UIViewRepresentable {
    /// What is being typed: words, or a server's address, which gets the
    /// keyboard's address keys, no capitals and no corrections.
    enum Kind { case words, address }

    let prompt: String
    var kind = Kind.words
    /// What the keyboard opens with, to be put right rather than typed again.
    var text = ""
    @Binding var open: Bool
    /// Menu closed the screen with this typed.
    var left: ((String) -> Void)?
    let done: (String) -> Void

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeUIView(context: Context) -> Field {
        let field = Field()
        field.placeholder = prompt
        field.alpha = 0
        field.delegate = context.coordinator
        field.addTarget(context.coordinator, action: #selector(Coordinator.changed), for: .editingChanged)
        switch kind {
        case .words:
            field.returnKeyType = .done
        case .address:
            field.returnKeyType = .go
            field.keyboardType = .URL
            field.textContentType = .URL
            field.autocapitalizationType = .none
            field.autocorrectionType = .no
        }
        return field
    }

    func updateUIView(_ field: Field, context: Context) {
        let open = $open, text = text
        context.coordinator.closed = { open.wrappedValue = false }
        context.coordinator.left = left
        context.coordinator.done = done
        let coordinator = context.coordinator
        guard open.wrappedValue, !field.isFirstResponder else { return }
        // After this update: taking the keyboard can change state SwiftUI is drawing from.
        Task { @MainActor in
            field.text = text
            coordinator.typed = text
            if !field.becomeFirstResponder() { open.wrappedValue = false }
        }
    }

    final class Field: UITextField {
        override var canBecomeFocused: Bool { false }
    }

    final class Coordinator: NSObject, UITextFieldDelegate {
        var closed: () -> Void = {}
        var left: ((String) -> Void)?
        var done: (String) -> Void = { _ in }
        /// What is on the keyboard screen. Menu gives the field back the text it opened with.
        var typed = ""
        private var submitted = false

        @objc func changed(_ field: UITextField) { typed = field.text ?? "" }

        func textFieldShouldReturn(_ field: UITextField) -> Bool {
            submitted = true
            field.resignFirstResponder()
            return true
        }

        func textFieldDidEndEditing(_ field: UITextField, reason: UITextField.DidEndEditingReason) {
            let asked = submitted, text = asked ? field.text ?? "" : typed
            submitted = false
            field.text = ""
            closed()
            if asked { done(text) } else { left?(text) }
        }
    }
}
