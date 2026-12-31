package api

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

// Problem types name a refusal in a reply's problem type, so a client can
// tell refusals apart without reading their words, which are for people and
// may change. The status and the words stay as they were; the type is
// added. The web app reads them: it opens the password dialog on
// confirm-password, and tells the password manager to forget a passkey
// only on passkey-unknown, never on another 401.
//
//nolint:gosec // G101: public problem-type URLs, not credentials.
const (
	problemBase = "https://watchmy.media/problems/"

	// confirmPasswordType: 403, enter your password (or confirm with a
	// passkey) before this step.
	confirmPasswordType = problemBase + "confirm-password"

	// passkeyUnknownType: 401, no passkey with that credential at this
	// site, the only refusal after which a browser may forget it.
	passkeyUnknownType = problemBase + "passkey-unknown"
	// passkeyRefusedType: 401, a passkey this server knows whose reply
	// didn't sign in or confirm: its signature, its account's handle,
	// another origin, its flags.
	passkeyRefusedType = problemBase + "passkey-refused"
	// passkeyCeremonyGoneType: 409, the options ran out, were answered
	// already or were for something else: start again.
	passkeyCeremonyGoneType = problemBase + "passkey-ceremony-gone"
	// passkeysOffType: 404, passkeys are turned off on this server.
	passkeysOffType = problemBase + "passkeys-off"
	// passkeyLimitType: 409, the account holds as many passkeys as it can.
	passkeyLimitType = problemBase + "passkey-limit"
	// passkeyTakenType: 409, the passkey is already on an account here.
	passkeyTakenType = problemBase + "passkey-taken"
	// passkeyNotVerifiedType: 422, the passkey didn't ask for a
	// fingerprint, face or PIN where the step needs one.
	passkeyNotVerifiedType = problemBase + "passkey-not-verified"
	// passkeyAddressType: 422, this address can't have passkeys: not
	// https by name, or http://localhost from another machine.
	passkeyAddressType = problemBase + "passkey-address"
	// passkeyBrowserOnlyType: 403, a device's token managing passkeys.
	passkeyBrowserOnlyType = problemBase + "passkey-browser-only"

	// limitsChangedType: 409, someone else saved a person's limits since
	// they were opened: open them again.
	limitsChangedType = problemBase + "limits-changed"

	// crossOriginRefusedType: 403, a write from another origin's page that
	// could act with the browser's own sign-in (sameOrigin). A TV app's
	// page that gets it on a password sign-in is talking to a server that
	// doesn't take one from it: it signs in with a code.
	crossOriginRefusedType = problemBase + "cross-origin-refused"

	// signInCheckFailedType: 403, the sign-in check's token didn't pass:
	// show the check again.
	signInCheckFailedType = problemBase + "sign-in-check-failed"
	// signInCheckUnavailableType: 503, the check's company couldn't be
	// asked, so sign-in is refused until it can.
	signInCheckUnavailableType = problemBase + "sign-in-check-unavailable"
	// signInCheckOverQuotaType: 503, Google's free checks for the month
	// are used up.
	signInCheckOverQuotaType = problemBase + "sign-in-check-over-quota"

	// pushEndpointType: 422, the browser's push service address can't be
	// used: not https, too long, or leading somewhere that isn't on the
	// internet (this machine, the home network).
	pushEndpointType = problemBase + "push-endpoint"
	// pushLimitType: 409, the person has notifications on in as many
	// browsers as they may; turn them off in one first.
	pushLimitType = problemBase + "push-limit"

	// restoreKeysOffType: 404, an admin has turned restore keys off: don't
	// offer them (getServer and getAuthStatus leave restoreKeys out).
	restoreKeysOffType = problemBase + "restore-keys-off"
	// restoreKeyDeviceOnlyType: 403, a browser's sign-in enrolling a
	// restore key: only the app's device sign-in does.
	restoreKeyDeviceOnlyType = problemBase + "restore-key-device-only"
	// restoreKeyCeremonyGoneType: 409, the options ran out or were used:
	// ask for new ones.
	restoreKeyCeremonyGoneType = problemBase + "restore-key-ceremony-gone"
	// restoreKeyTakenType: 409, another account here has the key.
	restoreKeyTakenType = problemBase + "restore-key-taken"
	// restoreKeyInvalidType: 422, the key or its reply at enrolment doesn't
	// check out.
	restoreKeyInvalidType = problemBase + "restore-key-invalid"
	// restoreKeyUnknownType: 401, no one here enrolled the key: sign in
	// another way and enrol it again.
	restoreKeyUnknownType = problemBase + "restore-key-unknown"
	// restoreKeyRefusedType: 401, a key known here whose reply didn't
	// check out.
	restoreKeyRefusedType = problemBase + "restore-key-refused"

	// aiUnavailableType: 403, the AI feature asked for isn't available to
	// this person (AI off, the feature off, no access, no key, a model
	// that can't do it): read getAI again and leave its entry point out.
	aiUnavailableType = problemBase + "ai-unavailable"

	// workerAddressType: 422, the address given for the server isn't one
	// transcoding workers can reach it at: not on the local network, or
	// not an address.
	workerAddressType = problemBase + "worker-address"
	// wrongCodeType: 422, the code typed to approve a machine asking to
	// join is not the one it shows.
	wrongCodeType = problemBase + "wrong-code"

	// approvalEndedType: 404 or 409, a sign-in for an approval
	// (forApproval) names a machine's request that isn't waiting: it was
	// approved, turned away, withdrawn or ran out, or never was. Nobody
	// was signed in. 401, on any route that needs a sign-in, for the
	// cookie of such a sign-in once it has ended, with how its request
	// ended (ApprovalEnded).
	approvalEndedType = problemBase + "approval-ended"
	// approvalNeedsAdminType: 403, a sign-in for an approval with an
	// account that isn't an admin's, which approves nothing. Nobody was
	// signed in.
	approvalNeedsAdminType = problemBase + "approval-needs-admin"

	// workerJoinedType: 409, the worker is connected, so it can't be
	// removed: it would join again. Stop it, or revoke its key.
	workerJoinedType = problemBase + "worker-joined"
	// workerKeyConfiguredType: 409, the configuration's workers key is
	// changed in the configuration, not revoked here.
	workerKeyConfiguredType = problemBase + "worker-key-configured"
	// placementConfiguredType: 409, the configuration sets which machine
	// takes a play (workers.placement).
	placementConfiguredType = problemBase + "placement-configured"

	// detailedLoggingOffType: 409, detailed logging has to be on for this:
	// making the log's key, marking a moment, adding an hour. It ends by
	// itself, so a page may still show it as on.
	detailedLoggingOffType = problemBase + "detailed-logging-off"

	// selectionTooLargeType: 422, a bulk call names more titles than a
	// selection holds (maxSelection).
	selectionTooLargeType = problemBase + "selection-too-large"
	// undoExpiredType: 410, a bulk change's Undo is too late: its minute
	// passed, the server restarted since, or it was used.
	undoExpiredType = problemBase + "undo-expired"
	// deleteRunningType: 409, a delete of several is already running on
	// the server: wait for it, or stop it.
	deleteRunningType = problemBase + "delete-running"
	// deleteUncheckedType: 428, a delete of several names no preview of its
	// selection to keep to (the server restarted since, or the check is used
	// or old): preview it again, and show what that says, before starting.
	deleteUncheckedType = problemBase + "delete-unchecked"
	// deleteNothingType: 422, the preview a delete of several keeps to let
	// nothing go: every title is one no app manages, or one left out.
	// Nothing starts, and the last run's record stays.
	deleteNothingType = problemBase + "delete-nothing"

	// fixTimingOffType: 409, the server isn't fixing subtitles' timing
	// (Settings.subtitles.fixTiming), so there is nothing to check or choose.
	fixTimingOffType = problemBase + "fix-timing-off"
)

// problem is a refusal with status, problem type typ and detail, as huma's
// errors are with the type added.
func problem(status int, typ, detail string) *huma.ErrorModel {
	return &huma.ErrorModel{Type: typ, Title: http.StatusText(status), Status: status, Detail: detail}
}
