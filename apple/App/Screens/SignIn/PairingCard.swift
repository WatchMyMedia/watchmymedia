import SwiftUI
import WMMFeatures
import WMMModel
import WMMUI

/// Sign-in by pairing on the server's own page, for a server whose sign-in
/// protection refuses app passwords or after "Sign in with a passkey" (a
/// passkey works only in a browser): the code, the server's sign-in page in
/// an in-app Safari, and the wait for approval. The phone signs itself in
/// once the code is approved there, and the page closes. After a passkey,
/// "Use a password instead" goes back to the form. The page is the model's
/// (``SignInModel/serverPage``), shown by whoever keeps the model: the root
/// for sign-in, whose screens a resized iPad window swaps, and Add a
/// server's step for its own.
struct PairingCard: View {
    let model: SignInModel
    @Environment(AppServices.self) private var services

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            VStack(alignment: .leading, spacing: 4) {
                Text(PasskeyWords.serverPageTitle)
                    .font(.title3.weight(.bold))
                    .foregroundStyle(Palette.text)
                    .accessibilityAddTraits(.isHeader)
                Text(model.serverPageLine(family: services.client.family))
                    .font(.subheadline)
                    .foregroundStyle(Palette.muted)
                    .fixedSize(horizontal: false, vertical: true)
            }

            switch model.pairing {
            case .waiting(let code):
                CodeBoxes(code: code.code)
                Button(PasskeyWords.openServerPage) { model.openServerPage() }
                    .buttonStyle(PrimaryButtonStyle())
                TimelineView(.periodic(from: .now, by: 10)) { context in
                    HStack(spacing: 8) {
                        Circle().fill(Palette.gold).frame(width: 8, height: 8).accessibilityHidden(true)
                        Text(pairingWaitingLine(expiresAt: code.expiresAt, now: context.date))
                    }
                    .font(.footnote)
                    .foregroundStyle(Palette.muted)
                    .frame(maxWidth: .infinity)
                }
                VStack(spacing: 0) {
                    Button(pairingNewCode) { model.newCode() }
                        .buttonStyle(GoldTextButtonStyle())
                        .frame(maxWidth: .infinity)
                    passwordInstead
                }
            case .approved:
                Label(pairingCodeAccepted, systemImage: "checkmark.circle.fill")
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(Palette.gold)
                    .frame(maxWidth: .infinity, minHeight: 52)
            case .expired, .failed:
                CodeBoxes(code: "", dim: true)
                if let problem = model.pairingProblem { ErrorLine(message: problem) }
                Button(pairingNewCode) { model.newCode() }
                    .buttonStyle(PrimaryButtonStyle())
                passwordInstead
            case .starting, nil:
                CodeBoxes(code: "", dim: true)
                HStack(spacing: 8) {
                    ProgressView().tint(Palette.muted)
                    Text(pairingGettingCode)
                }
                .font(.footnote)
                .foregroundStyle(Palette.muted)
                .frame(maxWidth: .infinity, minHeight: 50)
                passwordInstead
            }
        }
        .padding(16)
        .background(Palette.surfaceRaised, in: RoundedRectangle(cornerRadius: 12))
        .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(Palette.separator))
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Sign in by pairing")
    }

    /// Back to the password form, after "Sign in with a passkey".
    @ViewBuilder private var passwordInstead: some View {
        if model.offersPasswordInstead {
            Button(PasskeyWords.usePassword) { model.usePassword() }
                .buttonStyle(GoldTextButtonStyle())
                .frame(maxWidth: .infinity)
                .accessibilityIdentifier("signIn-usePassword")
        }
    }
}
