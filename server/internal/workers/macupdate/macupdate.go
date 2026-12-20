package macupdate

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"path"
	"regexp"
	"time"

	"watchmymedia/server/internal/workers/floor"
)

// Where releases come from. Nothing at run time changes these: no
// environment variable, flag or file. Tests give an Installer their own.
const (
	// FeedURL is the Mac update feed. It lists the newest ten releases of
	// each channel (stable and beta), as the Linux package repositories
	// keep ten, each with its download, length and signature: a version
	// older than those can't be fetched (DetailTooOld).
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
// such a program has no installer. exe is a macOS path, so it is read with
// path, whose separator is the Mac's on every system the rule is tested on,
// and not filepath, which splits on \ on Windows.
func BundleOf(exe string) string {
	helpers := path.Dir(exe)
	contents := path.Dir(helpers)
	app := path.Dir(contents)
	if !path.IsAbs(exe) || path.Base(helpers) != "Helpers" || path.Base(contents) != "Contents" || path.Ext(app) != ".app" {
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
	// CodeNotOut: the feed has no item of that version: not out for the
	// Mac yet, or taken down, or, with DetailTooOld, older than every
	// release of its channel the feed keeps.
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
	// CodeLimit: the worker was updated hourInstalls times in the last
	// hour or dayInstalls in the last day; the next install waits until
	// Progress.RetryAt. Nothing failed.
	CodeLimit = "limit"
	// CodeWrongVersion: the app the last install put in place starts a
	// program that says another version than it was installed as (a
	// release built wrong, or an app put back by hand); tried again after
	// the version's back-off.
	CodeWrongVersion = "wrong_version"
	// CodeFailed: anything else (mounting, copying, the swap).
	CodeFailed = "failed"
)

// Details, which refine an error code for the worker's status (its
// update's detail).
const (
	// DetailTooOld, with CodeNotOut: the version is older than every
	// release of its channel in the feed, which keeps the newest ten of
	// each; it will never be fetched, unlike one that isn't out yet.
	DetailTooOld = "too_old"
	// DetailLaunchConstraint, with CodeNotSigned: the app's service plist
	// (ServicePlist) is missing, or its SpawnConstraint isn't exactly
	// Trust.Constraint. launchd starts the service's helper as root only if
	// the helper's signature meets that constraint, so without it a helper
	// put in the installed app later would run as root unchecked.
	DetailLaunchConstraint = "launch_constraint"
	// DetailHelper, with CodeNotSigned: the Mac app refused the worker
	// program of the app installed, whose signature failed the app's check
	// before it ran it or once it had started, and had the old app put
	// back (Installer.PutBack).
	DetailHelper = "helper"
	// DetailPutBack, with CodeNotSigned: the app installed failed its
	// check at the first start, and the old one can't be put back yet
	// (HeldError): the program neither joins nor converts, and tries again
	// at its RetryAt.
	DetailPutBack = "put_back"
)

// States and Codes are every state and code, for tests and callers that
// check what they are told.
var (
	States = []string{StateDownloading, StateWaiting, StateInstalling, StateFailed}
	Codes  = []string{CodeNotOut, CodeDownload, CodeSignature, CodeNotSigned, CodeNotWritable, CodePlays, CodeSystem, CodeNoInstaller, CodeLimit, CodeFailed}
	// Details is every detail.
	Details = []string{DetailTooOld, DetailLaunchConstraint, DetailHelper, DetailPutBack}
)

// Progress is where an install is, as the worker's status shows it.
type Progress struct {
	Version string `json:"version"`
	State   string `json:"state,omitempty"`
	Error   string `json:"error,omitempty"`
	// Detail refines Error: one of Details.
	Detail  string     `json:"detail,omitempty"`
	RetryAt *time.Time `json:"retryAt,omitempty"`
}

// Error is a failed install: Code is one of the Code constants, and Detail
// one of the Detail ones or "".
type Error struct {
	Code   string
	Detail string
	Err    error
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

// DetailOf is err's detail, "" for one without.
func DetailOf(err error) string {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Detail
	}
	return ""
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
	// ErrNotYet: the version's last try failed too recently, or the limit
	// on installs was reached; the record says when it tries again.
	ErrNotYet = errors.New("not yet: the last try failed too recently, or the worker was updated too often")
	// ErrNotWanted: the worker stopped asking for the version while its
	// plays were waited for; nothing was swapped, and the worker goes on.
	ErrNotWanted = errors.New("the worker no longer asks for this version")
	// ErrBusy: another install runs from the same folder.
	ErrBusy = errors.New("another install is running")
	// ErrUnconfirmed: the app the last install put in place failed its
	// check at a start of the program (Installer.Confirm), which runs from
	// it: the program stops, for the app now in place to be started.
	ErrUnconfirmed = errors.New("the app the last update put in place failed its check at its first start")
	// ErrHeld: the app the last install put in place failed its check,
	// and the app it swapped out couldn't be put back (HeldError).
	ErrHeld = errors.New("the app the last update put in place failed its check, and the old one can't be put back yet")
	// ErrNoInstaller: this build has no installer.
	ErrNoInstaller = &Error{Code: CodeNoInstaller, Err: errors.New("this build has no installer: it was built without the feed's key or the signing team")}
)

// HeldError is ErrHeld for Version, the app in place, and From, the app
// kept: nothing may run from the app in place, and the put back is tried
// again at RetryAt. A program it is told to holds until then rather than
// stopping, which would only start the app that failed again.
type HeldError struct {
	Version, From string
	RetryAt       time.Time
	Err           error
}

func (e *HeldError) Error() string {
	return fmt.Sprintf("%s: %s failed its check, and %s can't be put back until %s: %v", ErrHeld, e.Version, e.From, e.RetryAt.UTC().Truncate(time.Second).Format(time.RFC3339), e.Err)
}

func (e *HeldError) Unwrap() []error { return []error{ErrHeld, e.Err} }

// Check refuses version unless it is a release's, at the workers' floor or
// later (internal/workers/floor), and not running's. Either may come as a
// release build is stamped (v3.3.0) or bare (3.3.0), from the worker's
// pipe, the app or this program; they are compared bare (floor.Bare), as
// the feed and the app's Info.plist give a version. Only one v goes.
func Check(version, running string) error {
	v := floor.Bare(version)
	switch {
	case len(version) > 64 || !floor.Release(v):
		return fmt.Errorf("%q: %w", version, ErrNotRelease)
	case !floor.Reached(v):
		return fmt.Errorf("%s is before %s: %w", v, floor.Version, ErrBelowFloor)
	case floor.Same(v, running):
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
	// Constraint is the SpawnConstraint the app's service plist must hold,
	// no more and no less: the team and the helper's signing identifier.
	Constraint map[string]string
	// Assess runs Gatekeeper's assessment too. Only tests leave it off: a
	// throwaway app signed ad hoc can't pass it.
	Assess bool
}

// HelperName is the helper's name in the app's Contents/Helpers: the
// program the service runs.
const HelperName = "watchmymedia"

// ServicePlist is where in an app of identifier id its service's launchd
// plist is.
func ServicePlist(id string) string {
	return path.Join("Contents", "Library", "LaunchDaemons", id+".worker.plist")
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
	// The helper is signed as the app's identifier and its own name, as
	// macos/build-app.sh signs it, and the service may run only that, of
	// this team.
	helper := id + "." + HelperName
	return Trust{
		Key:        ed25519.PublicKey(raw),
		Identifier: id,
		App:        `identifier "` + id + `" and ` + developerID,
		Helper:     `identifier "` + helper + `" and ` + developerID,
		Constraint: map[string]string{"team-identifier": team, "signing-identifier": helper},
		Assess:     true,
	}, nil
}
