// Package settings persists values changed from the UI. A stored value wins
// over config.yaml and the environment, which only seed first-run defaults.
package settings

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"watchmymedia/server/internal/db"
)

const (
	KeyTMDBAPIKey = "tmdb.api_key" //nolint:gosec // G101: a setting's name, not its value
	KeyHWAccel    = "transcode.hwaccel"
	KeyHWDevice   = "transcode.device"
	KeyBackupKeep = "backup.keep"
	// KeyScanInterval is the minutes between scheduled scans.
	KeyScanInterval = "scan.interval_minutes"
	// KeyMediaTokenKey signs media tokens, so they survive restarts.
	KeyMediaTokenKey = "auth.media_token_key" //nolint:gosec // G101: a setting's name, not its value
	// KeyWebPushKey is the private half of the server's VAPID key pair,
	// which signs its Web Push requests; made on first use. Browsers
	// subscribe with its public half, so a new key needs every browser to
	// subscribe again.
	KeyWebPushKey = "push.vapid_key" //nolint:gosec // G101: a setting's name, not its value
	// KeyRestoreKeys turns restore keys off ("0"): the Android app's key
	// that signs it in again on a new phone. They are on by default.
	KeyRestoreKeys = "auth.restore_keys"
	// Activity: plays shorter than this many seconds are not kept; resumed
	// plays are grouped ("1"/"0"); days of history to keep (0 = forever);
	// whether trimming also drops the daily totals; whether everyone may
	// see what is playing now.
	KeyActivityMinPlay   = "activity.min_play_seconds"
	KeyActivityGroup     = "activity.group"
	KeyActivityRetention = "activity.retention_days"
	KeyActivityTrimStats = "activity.trim_stats"
	KeyActivityHousehold = "activity.household"
	KeyRemoteAdmin       = "network.remote_admin"
	KeyUpload            = "network.upload"
	// KeyRecaptchaChecks is this month's count of the server's checks with
	// Google reCAPTCHA, "2026-11 1240", against Google's free limit.
	// Sign-in protection's keys are named by ChallengeKeys.
	KeyRecaptchaChecks = "auth.recaptcha.checks"
	// Online subtitles: the OpenSubtitles account downloads count against,
	// the languages searched (comma separated), and who may download
	// ("everyone" or "admins").
	KeyOpenSubtitlesUsername = "subtitles.opensubtitles.username"
	KeyOpenSubtitlesPassword = "subtitles.opensubtitles.password" //nolint:gosec // G101: a setting's name, not its value
	KeySubtitleLanguages     = "subtitles.languages"
	KeySubtitleDownloads     = "subtitles.downloads"
	// KeySubtitleFixTiming ("1") puts right the timing of subtitles from
	// outside the video. It is off unless it is set, until it has been
	// measured on more films.
	KeySubtitleFixTiming = "subtitles.fix_timing"
	// KeyTrickplayEnabled turns seek thumbnails off ("0"); they are on
	// unless it is set.
	KeyTrickplayEnabled = "trickplay.enabled"
	// KeyTrailersYouTube turns movies' TMDB trailers, which play from
	// YouTube, off ("0"); they are on unless it is set.
	KeyTrailersYouTube = "trailers.youtube"
	// KeySortSkipArticles keeps "The", "A" and "An" when titles are sorted
	// by name ("0"), so The Matrix is listed under T; they are left out
	// unless it is set.
	KeySortSkipArticles = "sort.skip_articles"
	// KeyRatingsEnabled ("1") fetches review scores from MDBList with the
	// MDBList key and shows them; they are off unless it is set.
	KeyRatingsEnabled = "ratings.enabled"
	// KeyRatingsSources are the review score sources shown, in order,
	// comma separated; unset is ratings.DefaultSources.
	KeyRatingsSources = "ratings.sources"
	// KeyRatingsLeads is what every title's lead review score was last
	// made with: "off", or the sources in order. Start rewrites the leads
	// only when the switch and the sources differ from it.
	KeyRatingsLeads = "ratings.leads"
	// KeyListsMDBListKey is the admin's MDBList API key, for lists from
	// MDBList and review scores.
	KeyListsMDBListKey = "lists.mdblist.api_key" //nolint:gosec // G101: a setting's name, not its value
	// KeyPlacesEnabled ("1") looks up roughly where the addresses in
	// Activity are, in databases the server fetches (internal/geoip); off
	// unless it is set.
	KeyPlacesEnabled = "places.enabled"
	// KeyPlacesMaxMindAccount and KeyPlacesMaxMindKey are the admin's
	// MaxMind account and license key; the databases are MaxMind's while
	// they are set, and DB-IP's otherwise.
	KeyPlacesMaxMindAccount = "places.maxmind.account_id"
	KeyPlacesMaxMindKey     = "places.maxmind.license_key" //nolint:gosec // G101: a setting's name, not its value
	// KeyPlacesDatabases is the databases in place, when a newer one was
	// last asked for and why that failed (JSON).
	KeyPlacesDatabases = "places.databases"
	// KeyLibrariesSeeded ("1") is set once the server has had a library,
	// after which the configured library folders are never added again.
	KeyLibrariesSeeded = "libraries.seeded"
	// KeyWorkersPlacement is which machine takes a play that converts its
	// video while the server has workers: workers_first (unset),
	// server_first or workers_only.
	KeyWorkersPlacement = "workers.placement"
	// KeyWorkersServerKey is the private half of the server's own key pair,
	// which proves the server to its workers when they join (the Ed25519
	// seed, as workers.ParseOwnKey reads it); made the first time a machine
	// says hello or asks to join. It stays in backups with the approvals,
	// which hold the machines' public keys: a server restored on a new
	// machine is still the one its workers know.
	KeyWorkersServerKey = "workers.server_key" //nolint:gosec // G101: a setting's name, not its value
	// KeyWorkersHolds is the machines an admin turned away, as JSON, read
	// once as the server starts: a hold lasts a day, through a restart.
	KeyWorkersHolds = "workers.holds"
	// KeyDetailedLog is detailed logging while it is on: what it covers
	// and when it ends (internal/serverlog; JSON).
	KeyDetailedLog = "log.detailed"
)

// ChallengeKeys names the settings that hold a sign-in check's keys:
// auth.turnstile.site_key and .secret_key for Cloudflare Turnstile,
// auth.recaptcha.site_key and .secret_key for Google reCAPTCHA. The check
// is on while both of its keys are set, and at most one check's are.
func ChallengeKeys(check string) (site, secret string) {
	return "auth." + check + ".site_key", "auth." + check + ".secret_key"
}

type Store struct{ q *db.Queries }

func New(q *db.Queries) *Store { return &Store{q: q} }

// Get returns the stored value, or def when none is stored.
func (s *Store) Get(ctx context.Context, key, def string) (string, error) {
	v, err := s.q.GetSetting(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return def, nil
	}
	if err != nil {
		return def, err
	}
	return v, nil
}

// UploadPreference is one atomic stored override for the remote upload
// policy. A missing value uses config.yaml/environment defaults.
type UploadPreference struct {
	Bps     int64 `json:"bps"`
	Enforce bool  `json:"enforce"`
}

func (p UploadPreference) Validate() error {
	if p.Bps < 0 || p.Bps > 1_000_000_000_000 {
		return fmt.Errorf("remote upload bps must be between 0 and 1000000000000")
	}
	return nil
}

func (s *Store) Upload(ctx context.Context, def UploadPreference) (UploadPreference, error) {
	if err := def.Validate(); err != nil {
		return def, err
	}
	raw, err := s.Get(ctx, KeyUpload, "")
	if err != nil || raw == "" {
		return def, err
	}
	var p UploadPreference
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return def, fmt.Errorf("stored upload setting: %w", err)
	}
	if err := p.Validate(); err != nil {
		return def, err
	}
	return p, nil
}

func (s *Store) SetUpload(ctx context.Context, p UploadPreference) error {
	if err := p.Validate(); err != nil {
		return err
	}
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return s.Set(ctx, KeyUpload, string(b))
}

func (s *Store) Set(ctx context.Context, key, value string) error {
	if value == "" {
		return s.q.DeleteSetting(ctx, key)
	}
	return s.q.SetSetting(ctx, db.SetSettingParams{Key: key, Value: value})
}

// SetMany stores several values in one transaction, so readers see all of
// them or none. An empty value removes its key, as in Set.
func (s *Store) SetMany(ctx context.Context, values map[string]string) error {
	return s.q.Transaction(ctx, func(q *db.Queries) error {
		for key, value := range values {
			var err error
			if value == "" {
				err = q.DeleteSetting(ctx, key)
			} else {
				err = q.SetSetting(ctx, db.SetSettingParams{Key: key, Value: value})
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// IsSet reports whether a value is stored (as opposed to defaulted).
func (s *Store) IsSet(ctx context.Context, key string) bool {
	_, err := s.q.GetSetting(ctx, key)
	return err == nil
}
