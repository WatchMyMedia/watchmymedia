package macupdate

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"watchmymedia/server/internal/workers/floor"
)

// Where releases come from. Nothing at run time changes these: no
// environment variable, flag or file. Tests give an Installer their own.
const (
	// FeedURL is the Mac update feed, which lists every release with its
	// download, length and signature.
	FeedURL = "https://downloads.watchmy.media/mac/appcast.xml"
	// Host is the only host the installer fetches anything from.
	Host = "downloads.watchmy.media"
)

// What the release build compiles in (-ldflags -X, from the Makefile's
// macOS build): the feed's Ed25519 public key in standard base64, as
// Sparkle's SUPublicEDKey is, the team that signs the app, and the app's
// bundle identifier. Without all three there is no installer.
var (
	publicKey  string
	team       string
	identifier string
)

// Ceiling is the longest the installer waits for the worker's plays to
// finish or move off before it puts the install off. A run ends at its
// next pause, about every minute and a half of a play, and a draining
// worker's plays take their next runs elsewhere, so a drain takes minutes;
// half an hour covers a play that has nowhere else to go and a slow
// machine, and still tries again the same day.
const Ceiling = 30 * time.Minute

// Backoff after a failure: an hour, doubling with each failure in a row, to
// a day.
const (
	firstWait = time.Hour
	mostWait  = 24 * time.Hour
)

// AppName is what the staged copy is called, as the app is in its image.
const AppName = "WatchMyMedia.app"

// BundleOf is the app whose helper program exe is (<x>.app for
// <x>.app/Contents/Helpers/watchmymedia), "" when exe isn't in an app:
// such a program has no installer.
func BundleOf(exe string) string {
	helpers := filepath.Dir(exe)
	contents := filepath.Dir(helpers)
	app := filepath.Dir(contents)
	if !filepath.IsAbs(exe) || filepath.Base(helpers) != "Helpers" || filepath.Base(contents) != "Contents" || filepath.Ext(app) != ".app" {
		return ""
	}
	return app
}

// States of an install, for the worker's status (its update's state, as
// internal/workers' UpdateState names them).
const (
	StateDownloading = "downloading"
	// StateWaiting: the new version is checked and staged, and the worker
	// takes no new plays while its plays finish or move off.
	StateWaiting    = "waiting_for_plays"
	StateInstalling = "installing"
	// StateFailed: the last try failed (Progress.Error says why), and the
	// next is at Progress.RetryAt.
	StateFailed = "failed"
)

// Why an install failed, for the worker's status (its update's error): a
// short code the apps word.
const (
	// CodeNotOut: the feed has no item of that version (not out for the
	// Mac yet, or taken down).
	CodeNotOut = "not_out"
	// CodeDownload: the feed or the file couldn't be fetched, or the file
	// wasn't the length the feed gives.
	CodeDownload = "download"
	// CodeSignature: the file isn't the one the feed's key signed.
	CodeSignature = "signature"
	// CodeNotSigned: the app in the image isn't signed by the team, or
	// Gatekeeper refuses it, or it isn't the app or the version asked for.
	CodeNotSigned = "not_signed"
	// CodeNotWritable: the installer can't replace the installed app: its
	// folder isn't writable by it, or isn't on the same disk as the
	// installer's own folder. The app never asks for a password.
	CodeNotWritable = "not_writable"
	// CodePlays: the worker's plays didn't finish or move off within
	// Ceiling.
	CodePlays = "plays"
	// CodeSystem: the release needs a newer macOS than this Mac runs.
	CodeSystem = "system"
	// CodeNoInstaller: this build has no installer (no feed key or signing
	// team compiled in); it never tries.
	CodeNoInstaller = "no_installer"
	// CodeFailed: anything else (mounting, copying, the swap).
	CodeFailed = "failed"
)

// States and Codes are every state and code, for tests and callers that
// check what they are told.
var (
	States = []string{StateDownloading, StateWaiting, StateInstalling, StateFailed}
	Codes  = []string{CodeNotOut, CodeDownload, CodeSignature, CodeNotSigned, CodeNotWritable, CodePlays, CodeSystem, CodeNoInstaller, CodeFailed}
)

// Progress is where an install is, as the worker's status shows it.
type Progress struct {
	Version string     `json:"version"`
	State   string     `json:"state,omitempty"`
	Error   string     `json:"error,omitempty"`
	RetryAt *time.Time `json:"retryAt,omitempty"`
}

// Error is a failed install: Code is one of the Code constants.
type Error struct {
	Code string
	Err  error
}

func (e *Error) Error() string { return e.Code + ": " + e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

func fail(code string, format string, args ...any) *Error {
	return &Error{Code: code, Err: fmt.Errorf(format, args...)}
}

// CodeOf is err's code, CodeFailed for one without.
func CodeOf(err error) string {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Code
	}
	return CodeFailed
}

// Refusals before anything is tried; none is recorded as a failure.
var (
	// ErrNotRelease: the version isn't a release's.
	ErrNotRelease = errors.New("not a release's version")
	// ErrSame: the version is the one running.
	ErrSame = errors.New("already this version")
	// ErrBelowFloor: the version is before the workers' floor, the first
	// release whose workers join by approval: one before it has no worker
	// program to run.
	ErrBelowFloor = errors.New("before the first release whose workers join by approval")
	// ErrNotYet: a failure was too recent; the record says when it tries
	// again.
	ErrNotYet = errors.New("the last try failed too recently")
	// ErrBusy: another install runs from the same folder.
	ErrBusy = errors.New("another install is running")
	// ErrNoInstaller: this build has no installer.
	ErrNoInstaller = &Error{Code: CodeNoInstaller, Err: errors.New("this build has no installer: it was built without the feed's key or the signing team")}
)

// Bare is version without the "v" a release's tag, and so the version a
// release build stamps on its program, starts with (v3.3.0 is 3.3.0). A
// version comes in either way, from the worker's pipe, the app or this
// program, and is compared bare, as the feed and the app's Info.plist give
// it. Only one "v" goes: anything else is left for Check to refuse.
func Bare(version string) string {
	return strings.TrimPrefix(version, "v")
}

// SameVersion reports whether a and b are one version, in either form; ""
// is none, and the same as nothing.
func SameVersion(a, b string) bool {
	return a != "" && Bare(a) == Bare(b)
}

// Check refuses version unless it is a release's, at the workers' floor or
// later (internal/workers/floor), and not running's, each in either form.
func Check(version, running string) error {
	v := Bare(version)
	switch {
	case len(version) > 64 || !floor.Release(v):
		return fmt.Errorf("%q: %w", version, ErrNotRelease)
	case !floor.Reached(v):
		return fmt.Errorf("%s is before %s: %w", v, floor.Version, ErrBelowFloor)
	case SameVersion(v, running):
		return fmt.Errorf("%s: %w", v, ErrSame)
	}
	return nil
}

// Trust is what a build trusts a release by: the feed's public key and the
// code signing requirements the app and its helper must meet. Built returns
// the release build's; tests make their own.
type Trust struct {
	Key ed25519.PublicKey
	// Identifier is the app's bundle identifier; App and Helper the
	// requirements codesign checks the staged app and its helper (the
	// program the daemon runs as root) against.
	Identifier  string
	App, Helper string
	// Assess runs Gatekeeper's assessment too. Only tests leave it off: a
	// throwaway app signed ad hoc can't pass it.
	Assess bool
}

// Built is the trust this build was given, or ErrNoInstaller.
func Built() (Trust, error) {
	return trustFor(publicKey, team, identifier)
}

// teamID is an Apple team ID: ten letters and digits.
var teamID = regexp.MustCompile(`^[A-Z0-9]{10}$`)

// bundleID is a bundle identifier codesign can be asked about safely.
var bundleID = regexp.MustCompile(`^[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+$`)

func trustFor(key, team, id string) (Trust, error) {
	raw, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(raw) != ed25519.PublicKeySize || !teamID.MatchString(team) || !bundleID.MatchString(id) {
		return Trust{}, ErrNoInstaller
	}
	// A Developer ID Application certificate of this team, issued through
	// Apple's Developer ID authority, as the release build signs with.
	developerID := `anchor apple generic and certificate 1[field.1.2.840.113635.100.6.2.6] and certificate leaf[field.1.2.840.113635.100.6.1.13] and certificate leaf[subject.OU] = "` + team + `"`
	return Trust{
		Key:        ed25519.PublicKey(raw),
		Identifier: id,
		App:        `identifier "` + id + `" and ` + developerID,
		Helper:     developerID,
		Assess:     true,
	}, nil
}
