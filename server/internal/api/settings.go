package api

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"golang.org/x/text/unicode/norm"

	"watchmymedia/server/internal/backup"
	"watchmymedia/server/internal/challenge"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/hwdevice"
	"watchmymedia/server/internal/library"
	"watchmymedia/server/internal/mdblist"
	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/opensubtitles"
	"watchmymedia/server/internal/parser"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/ratings"
	"watchmymedia/server/internal/settings"
	"watchmymedia/server/internal/subtitles"
	"watchmymedia/server/internal/tmdb"
	"watchmymedia/server/internal/trickplay"
	"watchmymedia/server/internal/turnstile"
	"watchmymedia/server/internal/upload"
)

// Settings is what the settings page shows and edits (admin only).
type Settings struct {
	TMDBConfigured bool   `json:"tmdbConfigured"`
	TMDBKeyHint    string `json:"tmdbKeyHint,omitempty" doc:"Last four characters of the stored key."`
	// TMDBKeyFromConfig tells the page what removing the saved key leaves.
	TMDBKeyFromConfig bool   `json:"tmdbKeyFromConfig" required:"false" doc:"config.yaml or the environment (tmdb.api_key, WATCHMYMEDIA_TMDB_API_KEY) has a TMDB key too. A saved key overrides it; after the saved key is removed, the server uses that one again from its next restart."`
	HWAccel           string `json:"hwaccel" enum:"auto,software,videotoolbox,nvenc,qsv,vaapi,amf,rkmpp"`
	// HWDevice is the requested adapter, nil for the backend default.
	HWDevice            *int                          `json:"hwDevice,omitempty" required:"false" doc:"Requested adapter: a CUDA index for NVENC, the render node number for QSV and VAAPI on Linux (N is /dev/dri/renderD128+N), a DirectX index for QSV/AMF on Windows; absent means backend default."`
	HardwareDiagnostics []playback.HardwareDiagnostic `json:"hardwareDiagnostics,omitempty" required:"false" doc:"Bounded results of transcoder probes, including failures. Admin-only; synthetic inputs, never library files."`
	HardwareAdapters    *hwdevice.Inventory           `json:"hardwareAdapters,omitempty" required:"false" doc:"Live Windows CUDA/DirectX adapter names and backend-specific ordinals. Admin-only; discovery does not prove encoding support. Absent on older servers or unsupported platforms."`
	// Capabilities is what ffmpeg can do with the current preference.
	Capabilities      *playback.Capabilities   `json:"capabilities,omitempty"`
	BackupKeep        int                      `json:"backupKeep" doc:"Nightly backups to keep; 0 disables them."`
	ScanIntervalMin   int                      `json:"scanIntervalMinutes" doc:"Minutes between scheduled scans of every library, which find what the filesystem watcher misses."`
	DataDir           string                   `json:"dataDir"`
	ConfigFile        string                   `json:"configFile,omitempty" required:"false" doc:"Where this server reads its config file, when that is not config.yaml in the data folder (WATCHMYMEDIA_CONFIG, as the Linux packages set it). A backup holds it as config.yaml, and after a restore it goes back there. Absent otherwise and on older servers."`
	Backups           []backup.Info            `json:"backups" nullable:"false"`
	Activity          ActivitySettings         `json:"activity"`
	ServerName        string                   `json:"serverName" doc:"What TV and phone apps call this server."`
	ServerNameDefault string                   `json:"serverNameDefault" doc:"The name used when none is set: the host name."`
	OutsideAddress    string                   `json:"outsideAddress,omitempty" required:"false" doc:"The address that reaches this server from anywhere, as an admin typed it and the server reads it: an origin such as https://tv.example.net. The links people are sent to sign in with use it. The server doesn't check that it works. Absent when none is kept, and on servers before API level 49."`
	Turnstile         TurnstileSettings        `json:"turnstile"`
	Challenge         *ChallengeSettings       `json:"challenge,omitempty" required:"false" doc:"Sign-in protection, whichever check it uses. Absent on older servers."`
	Cast              CastSettings             `json:"cast"`
	Subtitles         subtitles.SubtitleStatus `json:"subtitles"`
	Trickplay         *trickplay.Status        `json:"trickplay,omitempty" required:"false" doc:"Seek thumbnails: whether they are made, how far they have got and what they take on disk."`
	RemoteAdmin       *RemoteAdminSettings     `json:"remoteAdmin,omitempty" required:"false"`
	Upload            *upload.Snapshot         `json:"upload,omitempty" required:"false" doc:"Remote media ceiling and live delivery accounting. The configured, reserved and delivered rates have different meanings."`
	Storage           *PlaybackCacheLoad       `json:"storage,omitempty" required:"false" doc:"Owned temporary playback storage usage and configured limits. Library files and recordings are excluded."`
	TrailersYouTube   bool                     `json:"trailersYouTube" required:"false" doc:"Movie pages offer TMDB's trailers, which play from YouTube (on by default). Absent on older servers."`
	RestoreKeys       bool                     `json:"restoreKeys" required:"false" doc:"The Android app may enroll a restore key and sign in with it again on a new phone, without the password and without sign-in protection's check (on by default). Off, they are refused and apps don't offer them; the keys enrolled stay, and work again when it is turned back on. Absent on servers below API level 46."`
	SortSkipArticles  bool                     `json:"sortSkipArticles" required:"false" doc:"Titles sort by name without a leading The, A or An, so The Matrix is listed under M (on by default); off, they sort as written. Every library, for everyone. Absent on servers before API level 39."`
	// RatingsEnabled and RatingsSources are from API level 43.
	RatingsEnabled bool     `json:"ratingsEnabled" required:"false" doc:"Review scores are fetched from MDBList with the stored MDBList key and shown on movie and show pages (off until an admin turns it on). Fetching tells MDBList which titles the libraries hold. Absent on servers before API level 43."`
	RatingsSources []string `json:"ratingsSources" required:"false" nullable:"false" doc:"The review score sources shown, in order (getRatingSources lists them all); tomatoes, popcorn, imdb and metacritic by default. Absent on servers before API level 43."`
	// MDBList's key for lists: write-only, like the TMDB key.
	ListsMDBListConfigured bool   `json:"listsMdblistConfigured" required:"false" doc:"An MDBList key is stored, so lists can come from MDBList (API level 22)."`
	ListsMDBListKeyHint    string `json:"listsMdblistKeyHint,omitempty" required:"false" doc:"Last four characters of the stored MDBList key."`
	ListsMDBListKeyRefused bool   `json:"listsMdblistKeyRefused,omitempty" required:"false" doc:"MDBList turned down the stored key the last time a list was fetched with it, so lists from MDBList keep the titles they had until it accepts a key again. Forgotten when the server restarts, until the next fetch. Absent on older servers."`
	// Places is looking up where addresses are (places.go).
	Places *PlacesSettings `json:"places,omitempty" required:"false" doc:"Looking up roughly where an address in Activity is, on the server itself. Absent on older servers."`
	// What setup and Setup & features keep (setup_features.go).
	HouseholdLanguages *HouseholdLanguages `json:"householdLanguages,omitempty" required:"false" doc:"The household's languages: those of everyone who has saved none of their own. Absent on servers before API level 53."`
	SetupPutAway       []string            `json:"setupPutAway" required:"false" nullable:"false" doc:"The basics of setting the server up that an admin put away for now, by the web app's own ids, in the order they were put away; empty when none are. Absent on servers before API level 53."`
	Away               *AwaySettings       `json:"away,omitempty" required:"false" doc:"What setup was told about watching away from home, and whether anyone reached the server from outside. Absent on servers before API level 53."`
}

// SubtitlesUpdate changes online subtitles. Username and password go
// together: the account is checked with OpenSubtitles before it is saved,
// and an empty username signs out.
type SubtitlesUpdate struct {
	Username  *string  `json:"username,omitempty" maxLength:"100"`
	Password  string   `json:"password,omitempty" maxLength:"200"`
	Languages []string `json:"languages,omitempty" maxItems:"10" doc:"Languages to search, in order (ISO 639-1, pt-br style for regions)."`
	Downloads *string  `json:"downloads,omitempty" enum:"everyone,admins"`
	FixTiming *bool    `json:"fixTiming,omitempty" doc:"Fix subtitle timing. Turning it off serves every subtitle as it came; what was worked out is kept for when it is on again (API level 54)."`
}

// CastSettings is how casting is set up; it comes from config.yaml or the
// environment (cast.*), so the page only shows it.
type CastSettings struct {
	Enabled         bool     `json:"enabled" doc:"cast.enabled: the server issues cast tokens."`
	AppID           string   `json:"appId,omitempty" doc:"cast.app_id: the receiver the web UI launches; empty shows no Cast button in the browser."`
	URL             string   `json:"url,omitempty" doc:"cast.url: offered to TVs first."`
	ReceiverOrigins []string `json:"receiverOrigins" nullable:"false"`
	URLs            []string `json:"urls" nullable:"false" doc:"The addresses a cast from this browser would offer the TV, best first."`
}

type RemoteAdminSettings struct {
	Enabled    bool `json:"enabled"`
	FromConfig bool `json:"fromConfig"`
}

// TurnstileSettings is the Cloudflare Turnstile bot check on sign-in. It is
// empty but for fromConfig and disabled while another check is on.
type TurnstileSettings struct {
	Enabled       bool   `json:"enabled" doc:"Password sign-in and setup need Cloudflare Turnstile now."`
	SiteKey       string `json:"siteKey,omitempty"`
	SecretKeyHint string `json:"secretKeyHint,omitempty" doc:"Last four characters of the secret key."`
	FromConfig    bool   `json:"fromConfig" doc:"Sign-in protection's keys come from config.yaml or the environment (auth.turnstile or auth.recaptcha) and cannot be changed here."`
	Disabled      bool   `json:"disabled" doc:"auth.turnstile.disabled or auth.recaptcha.disabled (WATCHMYMEDIA_AUTH_TURNSTILE_DISABLED, WATCHMYMEDIA_AUTH_RECAPTCHA_DISABLED) turns sign-in protection off whatever keys are set."`
}

// TurnstileUpdate turns Turnstile on with a pair of keys, or sign-in
// protection off: ChallengeUpdate with provider turnstile.
type TurnstileUpdate struct {
	SiteKey   string `json:"siteKey" maxLength:"100" doc:"The widget's site key; empty turns sign-in protection off and forgets the keys."`
	SecretKey string `json:"secretKey,omitempty" maxLength:"100" doc:"The widget's secret key, checked with Cloudflare before it is saved. Omit to keep the saved one."`
}

// ChallengeSettings is sign-in protection: which check, if any, and its
// keys. One check is on at a time.
type ChallengeSettings struct {
	Provider      string `json:"provider,omitempty" required:"false" enum:"turnstile,recaptcha" doc:"The check whose keys are saved or set in config: Cloudflare Turnstile or Google reCAPTCHA. Absent while there are none."`
	Enabled       bool   `json:"enabled" doc:"Password sign-in and setup need the check now."`
	SiteKey       string `json:"siteKey,omitempty" required:"false"`
	SecretKeyHint string `json:"secretKeyHint,omitempty" required:"false" doc:"Last four characters of the secret key."`
	FromConfig    bool   `json:"fromConfig" doc:"The keys come from config.yaml or the environment (auth.turnstile or auth.recaptcha), so they can't be changed here, nor the check switched."`
	Disabled      bool   `json:"disabled" doc:"auth.turnstile.disabled or auth.recaptcha.disabled (or their WATCHMYMEDIA_AUTH_*_DISABLED variables) turns sign-in protection off, whichever check is on."`
	// Google's free limit: the checks this server sent, and whether Google
	// says the month's are used up.
	ChecksThisMonth int  `json:"checksThisMonth,omitempty" required:"false" doc:"Google reCAPTCHA: the checks this server sent Google this calendar month (UTC), about. Other sites in the same Google organization share Google's free limit."`
	FreeChecks      int  `json:"freeChecks,omitempty" required:"false" doc:"Google reCAPTCHA: the checks a month Google gives free. Absent for a check without a monthly limit."`
	OverQuota       bool `json:"overQuota,omitempty" required:"false" doc:"Google's last answer said this month's free checks are used up, so password sign-in is refused until a check passes (billing linked, the month turning, or the check switched)."`
}

// ChallengeUpdate turns sign-in protection on with a check and its keys,
// switches the check, or turns it off.
type ChallengeUpdate struct {
	Provider  string `json:"provider,omitempty" required:"false" enum:"turnstile,recaptcha" doc:"The check to use; needed with a site key. Saving one check's keys forgets the other's."`
	SiteKey   string `json:"siteKey" maxLength:"100" doc:"The check's site key; empty turns sign-in protection off and forgets the keys."`
	SecretKey string `json:"secretKey,omitempty" maxLength:"100" doc:"Its secret key (reCAPTCHA's legacy secret key), checked with the check's provider before anything is saved. Omit to keep the saved one of the check that's on."`
}

type SettingsOutput struct{ Body Settings }

type UploadUpdate struct {
	Bps                    *int64  `json:"bps,omitempty" minimum:"0" maximum:"1000000000000" doc:"Aggregate remote media upload ceiling in bits per second; 0 means unlimited. Omit to keep the current value."`
	Enforce                *bool   `json:"enforce,omitempty" doc:"Apply the ceiling to remote delivery and starts. Defaults to false until an operator enables it."`
	ExpectedPolicyRevision *uint64 `json:"expectedPolicyRevision,omitempty" required:"false" doc:"Reject a stale edit with 409; read the current revision from Settings.upload.policyRevision."`
}

type UpdateSettingsInput struct {
	Body struct {
		TMDBAPIKey *string `json:"tmdbApiKey,omitempty" doc:"New key; empty string clears it; omit to keep."`
		HWDevice   *int    `json:"hwDevice,omitempty" minimum:"-1" maximum:"2147483647" doc:"Adapter index for the explicit hardware backend; -1 resets to its default. Omit to keep, except a backend change clears the old index."`
		HWAccel    *string `json:"hwaccel,omitempty" enum:"auto,software,videotoolbox,nvenc,qsv,vaapi,amf,rkmpp"`
		BackupKeep *int    `json:"backupKeep,omitempty" minimum:"0" maximum:"365"`
		// ScanIntervalMin takes effect at once: the next scheduled scan is
		// that long from now.
		ScanIntervalMin *int `json:"scanIntervalMinutes,omitempty" minimum:"5" maximum:"1440"`
		// Activity replaces the whole Activity section when present.
		Activity    *ActivitySettings `json:"activity,omitempty"`
		ServerName  *string           `json:"serverName,omitempty" maxLength:"63" doc:"Empty string goes back to the host name."`
		RemoteAdmin *bool             `json:"remoteAdmin,omitempty"`
		Upload      *UploadUpdate     `json:"upload,omitempty" required:"false"`
		Turnstile   *TurnstileUpdate  `json:"turnstile,omitempty"`
		Challenge   *ChallengeUpdate  `json:"challenge,omitempty" required:"false" doc:"Sign-in protection, whichever check: send this or turnstile, not both."`
		Subtitles   *SubtitlesUpdate  `json:"subtitles,omitempty"`
		// TrickplayEnabled turns seek thumbnails on, which starts making
		// them now, or off, which stops and keeps those already made.
		TrickplayEnabled *bool `json:"trickplayEnabled,omitempty" doc:"Make seek thumbnails for every file (on by default)."`
		// TrailersYouTube turns YouTube trailers on or off.
		// Trailer files in the library are not affected.
		TrailersYouTube *bool `json:"trailersYouTube,omitempty" doc:"List movies' TMDB trailers, which play from YouTube, and let the web app show YouTube's player (on by default)."`
		// SortSkipArticles takes effect at once: every sort by name reads it.
		RestoreKeys      *bool `json:"restoreKeys,omitempty" required:"false" doc:"Let the Android app sign in again on a new phone with its restore key (on by default). API level 46."`
		SortSkipArticles *bool `json:"sortSkipArticles,omitempty" required:"false" doc:"Leave out a leading The, A or An when sorting titles by name (on by default); off sorts them as written. Saving a change sends library.changed with no library, so clients read everything again (API level 39)."`
		// OutsideAddress is read as the apps read a typed address.
		OutsideAddress *string `json:"outsideAddress,omitempty" required:"false" maxLength:"2048" doc:"The address that reaches this server from anywhere, for the links people are sent. Typed as in an app: a path, a query and a trailing dot are dropped; a name with dots and no https:// means https; an IP address, a .local name or a name without dots means http at port 27587; a typed port or scheme is kept. What names no server is refused with 422. Empty string forgets it. Changing it away from home asks for the password again (API level 49)."`
		// RatingsEnabled and RatingsSources are from API level 43.
		RatingsEnabled *bool    `json:"ratingsEnabled,omitempty" required:"false" doc:"Fetch review scores from MDBList and show them; needs a stored MDBList key to turn on (API level 43)."`
		RatingsSources []string `json:"ratingsSources,omitempty" required:"false" maxItems:"20" doc:"The sources to show, in order, from getRatingSources; omit to keep. At least one (API level 43)."`
		// ListsMDBListKey is checked against MDBList before it is stored.
		ListsMDBListKey *string `json:"listsMdblistKey,omitempty" required:"false" maxLength:"200" doc:"New MDBList API key, checked with MDBList before it is kept; empty string clears it; omit to keep (API level 22)."`
		// PlacesMaxMind goes before PlacesEnabled, so one request can enter
		// a key and turn the lookup on.
		PlacesMaxMind *PlacesMaxMindUpdate `json:"placesMaxMind,omitempty" required:"false" doc:"Fetch the databases of where addresses are from MaxMind with this sign-in, which is checked with MaxMind before it is kept. Both fields empty forgets it, deletes MaxMind's databases and goes back to DB-IP's."`
		PlacesEnabled *bool                `json:"placesEnabled,omitempty" required:"false" doc:"Look up where addresses are. On fetches the databases; off deletes them."`
		// From API level 53 (setup_features.go).
		HouseholdLanguages *HouseholdLanguagesUpdate `json:"householdLanguages,omitempty" required:"false" doc:"The household's languages: a list that is sent replaces the kept one, and an empty one clears it. People with no languages of their own play with them (API level 53)."`
		SetupPutAway       *PutAwayUpdate            `json:"setupPutAway,omitempty" required:"false" doc:"Basics to put away for now or take back, by the web app's ids; at most 32 are put away at once (API level 53)."`
		AwayAnswer         *string                   `json:"awayAnswer,omitempty" required:"false" enum:"home,away" doc:"What setup was told about watching away from home: home (only at home for now) or away (API level 53)."`
	}
}

type CheckTurnstileInput struct {
	Body struct {
		Token string `json:"token" minLength:"1" maxLength:"2048"`
	}
}

type CheckChallengeInput struct {
	Body struct {
		Token string `json:"token" minLength:"1" maxLength:"4096"`
	}
}

type TestTMDBInput struct {
	Body struct {
		APIKey string `json:"apiKey" minLength:"1"`
	}
}

type TestResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

type TestOutput struct{ Body TestResult }

type PathInput struct {
	Body struct {
		Path string `json:"path" minLength:"1"`
	}
}

type PathCheck struct {
	Path       string   `json:"path"`
	Exists     bool     `json:"exists"`
	Readable   bool     `json:"readable"`
	VideoFiles int      `json:"videoFiles" doc:"Video files found down to three levels (Show/Season 1/episode)."`
	Sample     []string `json:"sample" nullable:"false" doc:"A few entry names, to confirm it is the right folder."`
	Truncated  bool     `json:"truncated,omitempty" required:"false" doc:"The count stopped after the first thousand folders; the folder holds more."`
	// The Windows service's (internal/shares).
	Account     string      `json:"account,omitempty" required:"false" doc:"The Windows account the server runs as when it is a Windows service (NT SERVICE\\WatchMyMedia): a folder it can't read needs read access for that account. Absent otherwise."`
	MappedDrive bool        `json:"mappedDrive,omitempty" required:"false" doc:"The path is on a drive letter the server doesn't have, as one mapped in someone's own Windows account is to a service: type the \\\\computer\\share path it stands for."`
	Share       *ShareState `json:"share,omitempty" required:"false" doc:"A \\\\computer\\share path on a Windows service: the sign-in the server uses for that computer, and why it couldn't be read."`
}

type PathCheckOutput struct{ Body PathCheck }

type BrowseInput struct {
	Path string `query:"path" required:"false" doc:"Folder to list; empty for the filesystem roots."`
}

type BrowseEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type BrowseResult struct {
	Path    string        `json:"path"`
	Parent  string        `json:"parent,omitempty"`
	Entries []BrowseEntry `json:"entries" nullable:"false"`
}

type BrowseOutput struct{ Body BrowseResult }

type CreateLibraryInput struct {
	Body struct {
		Type string `json:"type" enum:"movie,tv"`
		Name string `json:"name" minLength:"1" maxLength:"64"`
		Path string `json:"path" minLength:"1"`
	}
}

type UpdateLibraryInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Name string `json:"name" minLength:"1" maxLength:"64"`
		Path string `json:"path" minLength:"1"`
	}
}

type LibraryOutput struct {
	Status int
	Body   Library
}

type BackupInfoOutput struct {
	Body backup.Info
}

func registerSettings(h huma.API, r *chi.Mux, deps Deps) {
	var hardwareMu sync.Mutex
	var remoteAdminMu sync.Mutex
	var uploadSettingsMu sync.Mutex
	// putAwayMu makes each change of the basics put away one step, from
	// reading the list to keeping the new one, so two admins' changes both
	// stand.
	var putAwayMu sync.Mutex
	// challengeMu makes each change of sign-in protection one step, from
	// reading the check that is on to saving the new one: two at once could
	// leave Settings holding one check's keys while the other is in force.
	var challengeMu sync.Mutex
	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "getSettings",
		Method:      http.MethodGet,
		Path:        Prefix + "/settings",
		Summary:     "Server settings (admin)",
		Tags:        []string{"settings"},
	}), func(ctx context.Context, _ *struct{}) (*SettingsOutput, error) {
		return &SettingsOutput{Body: currentSettings(ctx, deps)}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "updateSettings",
		Method:      http.MethodPut,
		Path:        Prefix + "/settings",
		Summary:     "Change server settings (admin)",
		Description: "Stored values take effect immediately. Remote admin and sign-in protection configured in config.yaml or the environment cannot be changed here.",
		Tags:        []string{"settings"},
	}), func(ctx context.Context, in *UpdateSettingsInput) (*SettingsOutput, error) {
		// A change config.yaml decides is refused before the password is
		// asked for, since entering it would not help.
		if in.Body.RemoteAdmin != nil {
			if deps.RemoteAdminConfig != nil {
				return nil, huma.Error409Conflict("remote admin is set by network.remote_admin in config.yaml or the environment; change it there")
			}
			if *in.Body.RemoteAdmin && !netguard.Trusted(ctx) {
				return nil, huma.Error403Forbidden("turn remote admin on from your home network or tailnet")
			}
		}
		// Sources the server doesn't know are refused before anything in
		// the request is saved.
		if in.Body.RatingsSources != nil {
			if err := ratings.Validate(in.Body.RatingsSources); err != nil {
				return nil, huma.Error422UnprocessableEntity(err.Error())
			}
		}
		outside, newOutside, err := outsideAddressUpdate(ctx, deps, in.Body.OutsideAddress)
		if err != nil {
			return nil, err
		}
		householdAudio, householdSubtitles, err := householdLanguagesUpdate(in.Body.HouseholdLanguages)
		if err != nil {
			return nil, err
		}
		if err := checkPutAway(in.Body.SetupPutAway); err != nil {
			return nil, err
		}
		protection, err := challengeUpdate(deps, in.Body.Challenge, in.Body.Turnstile)
		if err != nil {
			return nil, err
		}
		// Turning remote admin off away from home locks this browser out of
		// admin settings until it is back home, so it asks for the password.
		// So does another outside address: people type their passwords at
		// the links made with it.
		if protection != nil || newOutside || in.Body.Upload != nil || (in.Body.RemoteAdmin != nil && !*in.Body.RemoteAdmin) {
			if err := requireConfirmed(ctx, deps, "updateSettings", nil); err != nil {
				return nil, err
			}
		}
		hardwareChanged := in.Body.HWAccel != nil || in.Body.HWDevice != nil
		hardwareLocked := false
		if hardwareChanged {
			hardwareMu.Lock()
			hardwareLocked = true
		}
		defer func() {
			if hardwareLocked {
				hardwareMu.Unlock()
			}
		}()
		var hw string
		var device *int
		if hardwareChanged {
			if in.Body.HWAccel != nil && in.Body.HWDevice != nil {
				hw, device = *in.Body.HWAccel, in.Body.HWDevice
			} else {
				var err error
				hw, device, err = deps.Settings.HardwarePreference(ctx, deps.DefaultHWAccel, deps.DefaultHWDevice)
				if err != nil {
					return nil, err
				}
				if in.Body.HWAccel != nil && *in.Body.HWAccel != hw {
					device = nil
				}
				if in.Body.HWAccel != nil {
					hw = *in.Body.HWAccel
				}
				if in.Body.HWDevice != nil {
					device = in.Body.HWDevice
				}
			}
			if err := hwdevice.Validate(hw, device); err != nil {
				return nil, huma.Error422UnprocessableEntity(err.Error())
			}
		}
		if in.Body.TMDBAPIKey != nil {
			key := strings.TrimSpace(*in.Body.TMDBAPIKey)
			if key != "" {
				if err := deps.TMDB.Verify(ctx, key); errors.Is(err, tmdb.ErrUnauthorized) {
					return nil, huma.Error422UnprocessableEntity("TMDB rejected the key: " + err.Error())
				} else if err != nil {
					// Not the key's fault: nothing is saved, and trying again may work.
					return nil, otherService("TMDB", huma.Error503ServiceUnavailable("couldn't reach TMDB to check the key; try again: "+err.Error()))
				}
			}
			if err := deps.Settings.Set(ctx, settings.KeyTMDBAPIKey, key); err != nil {
				return nil, err
			}
			deps.TMDB.SetAPIKey(key)
			if key != "" && deps.Matcher != nil {
				deps.Matcher.RequestAll(true)
			}
		}
		if hardwareChanged {
			if err := deps.Settings.SetHardwarePreference(ctx, deps.Conn, hw, device); err != nil {
				return nil, err
			}
			if deps.Playback != nil {
				deps.Playback.SetHardwarePreferenceInBackground(hw, hwdevice.Index(device))
			}
		}
		if hardwareLocked {
			hardwareMu.Unlock()
			hardwareLocked = false
		}
		if in.Body.BackupKeep != nil {
			if err := deps.Settings.Set(ctx, settings.KeyBackupKeep, strconv.Itoa(*in.Body.BackupKeep)); err != nil {
				return nil, err
			}
		}
		if in.Body.ScanIntervalMin != nil {
			if err := deps.Settings.Set(ctx, settings.KeyScanInterval, strconv.Itoa(*in.Body.ScanIntervalMin)); err != nil {
				return nil, err
			}
			if deps.Scanner != nil {
				deps.Scanner.SetInterval(time.Duration(*in.Body.ScanIntervalMin) * time.Minute)
			}
		}
		if in.Body.Activity != nil {
			if err := saveActivitySettings(ctx, deps, *in.Body.Activity); err != nil {
				return nil, err
			}
		}
		if in.Body.Upload != nil {
			if deps.Upload == nil {
				return nil, huma.Error503ServiceUnavailable("upload policy is unavailable")
			}
			uploadSettingsMu.Lock()
			snapshot := deps.Upload.Snapshot()
			if in.Body.Upload.ExpectedPolicyRevision != nil && *in.Body.Upload.ExpectedPolicyRevision != snapshot.PolicyRevision {
				uploadSettingsMu.Unlock()
				return nil, huma.Error409Conflict("upload settings changed in another browser; reload before saving")
			}
			p := settings.UploadPreference{Bps: snapshot.ConfiguredBps, Enforce: snapshot.Enforcing}
			if in.Body.Upload.Bps != nil {
				p.Bps = *in.Body.Upload.Bps
			}
			if in.Body.Upload.Enforce != nil {
				p.Enforce = *in.Body.Upload.Enforce
			}
			err := p.Validate()
			if err == nil {
				err = deps.Settings.SetUpload(ctx, p)
			}
			if err == nil {
				deps.Upload.Update(p.Bps, p.Enforce)
			}
			uploadSettingsMu.Unlock()
			if err != nil {
				return nil, err
			}
		}
		if in.Body.ServerName != nil {
			if err := deps.Settings.Set(ctx, settings.KeyServerName, strings.TrimSpace(*in.Body.ServerName)); err != nil {
				return nil, err
			}
			if deps.Discovery != nil {
				deps.Discovery.Rename(deps.Settings.ServerName(ctx))
			}
		}
		if newOutside {
			if err := saveOutsideAddress(ctx, deps, outside); err != nil {
				return nil, err
			}
		}
		if protection != nil {
			challengeMu.Lock()
			err := saveChallenge(ctx, deps, *protection)
			challengeMu.Unlock()
			if err != nil {
				return nil, err
			}
		}
		if in.Body.Subtitles != nil {
			if err := saveSubtitles(ctx, deps, *in.Body.Subtitles); err != nil {
				return nil, err
			}
		}
		if in.Body.TrickplayEnabled != nil {
			if err := saveTrickplayEnabled(ctx, deps, *in.Body.TrickplayEnabled); err != nil {
				return nil, err
			}
		}
		if in.Body.TrailersYouTube != nil {
			if err := saveTrailersYouTube(ctx, deps, *in.Body.TrailersYouTube); err != nil {
				return nil, err
			}
		}
		if in.Body.RestoreKeys != nil {
			if err := saveRestoreKeys(ctx, deps, *in.Body.RestoreKeys); err != nil {
				return nil, err
			}
		}
		if in.Body.SortSkipArticles != nil {
			if err := saveSortSkipsArticles(ctx, deps, *in.Body.SortSkipArticles); err != nil {
				return nil, err
			}
		}
		if in.Body.ListsMDBListKey != nil {
			if err := saveMDBListKey(ctx, deps, *in.Body.ListsMDBListKey); err != nil {
				return nil, err
			}
		}
		// After the key, so one request can add a key and turn scores on.
		if in.Body.RatingsSources != nil {
			if err := saveRatingsSources(ctx, deps, in.Body.RatingsSources); err != nil {
				return nil, err
			}
		}
		if in.Body.RatingsEnabled != nil {
			if err := saveRatingsEnabled(ctx, deps, *in.Body.RatingsEnabled); err != nil {
				return nil, err
			}
		}
		if in.Body.PlacesMaxMind != nil {
			if err := savePlacesMaxMind(ctx, deps, *in.Body.PlacesMaxMind); err != nil {
				return nil, err
			}
		}
		if in.Body.PlacesEnabled != nil {
			if err := placesError(deps.Places.SetEnabled(ctx, *in.Body.PlacesEnabled)); err != nil {
				return nil, err
			}
		}
		if householdAudio != nil || householdSubtitles != nil {
			if err := saveHouseholdLanguages(ctx, deps, householdAudio, householdSubtitles); err != nil {
				return nil, err
			}
		}
		if in.Body.SetupPutAway != nil {
			putAwayMu.Lock()
			err := savePutAway(ctx, deps, *in.Body.SetupPutAway)
			putAwayMu.Unlock()
			if err != nil {
				return nil, err
			}
		}
		if in.Body.AwayAnswer != nil {
			if err := deps.Settings.Set(ctx, settings.KeyAwayAnswer, *in.Body.AwayAnswer); err != nil {
				return nil, err
			}
		}
		if in.Body.RemoteAdmin != nil {
			remoteAdminMu.Lock()
			defer remoteAdminMu.Unlock()
			enabled := *in.Body.RemoteAdmin
			v := "0"
			if enabled {
				v = "1"
			}
			if err := deps.Settings.Set(ctx, settings.KeyRemoteAdmin, v); err != nil {
				return nil, err
			}
			changed := enabled != deps.Net.RemoteAdmin()
			deps.Net.SetRemoteAdmin(enabled)
			if changed {
				logRemoteAdminSwitch(ctx, deps, enabled)
				if deps.ServerLog != nil {
					deps.ServerLog.CheckReaders()
				}
			}
		}
		return &SettingsOutput{Body: currentSettings(ctx, deps)}, nil
	})

	registerOutsideAddressCheck(h, deps)

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "checkChallenge",
		Method:      http.MethodPost,
		Path:        Prefix + "/settings/challenge/check",
		Summary:     "Check a sign-in check's token with the saved keys (admin)",
		Description: "For trying the widget from Settings: verifies a token as sign-in would, with whichever check is on, without signing in.",
		Tags:        []string{"settings"},
	}), func(ctx context.Context, in *CheckChallengeInput) (*TestOutput, error) {
		return checkSignInToken(ctx, deps, in.Body.Token), nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "checkTurnstile",
		Method:      http.MethodPost,
		Path:        Prefix + "/settings/turnstile/check",
		Summary:     "Check a sign-in check's token with the saved keys (admin)",
		Description: "checkChallenge, for clients that know only Turnstile; it checks with whichever check is on.",
		Tags:        []string{"settings"},
	}), func(ctx context.Context, in *CheckTurnstileInput) (*TestOutput, error) {
		return checkSignInToken(ctx, deps, in.Body.Token), nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "testTMDBKey",
		Method:      http.MethodPost,
		Path:        Prefix + "/settings/tmdb/test",
		Summary:     "Check a TMDB API key without saving it (admin)",
		Tags:        []string{"settings"},
	}), func(ctx context.Context, in *TestTMDBInput) (*TestOutput, error) {
		// TMDB refusing the key is the answer to the test, not a failed request.
		res := TestResult{OK: true, Message: "TMDB accepted the key."}
		if err := deps.TMDB.Verify(ctx, in.Body.APIKey); err != nil {
			res = TestResult{OK: false, Message: err.Error()}
		}
		return &TestOutput{Body: res}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "checkPath",
		Method:      http.MethodPost,
		Path:        Prefix + "/settings/check-path",
		Summary:     "Check a library folder on the server (admin)",
		Tags:        []string{"settings"},
	}), func(ctx context.Context, in *PathInput) (*PathCheckOutput, error) {
		return &PathCheckOutput{Body: checkFolder(ctx, deps, in.Body.Path)}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "browseFolders",
		Method:      http.MethodGet,
		Path:        Prefix + "/settings/browse",
		Summary:     "List folders on the server for picking a library path (admin)",
		Tags:        []string{"settings"},
	}), func(ctx context.Context, in *BrowseInput) (*BrowseOutput, error) {
		return &BrowseOutput{Body: browseFolders(in.Path)}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID:   "createLibrary",
		Method:        http.MethodPost,
		Path:          Prefix + "/libraries",
		Summary:       "Add a library (admin)",
		Tags:          []string{"libraries"},
		DefaultStatus: http.StatusCreated,
	}), func(ctx context.Context, in *CreateLibraryInput) (*LibraryOutput, error) {
		if err := requireConfirmed(ctx, deps, "createLibrary", nil); err != nil {
			return nil, err
		}
		path, err := libraryPath(in.Body.Path)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		if err := overlapping(ctx, deps, "", path); err != nil {
			return nil, err
		}
		row, err := deps.Queries.CreateLibrary(ctx, db.CreateLibraryParams{Type: in.Body.Type, Name: strings.TrimSpace(in.Body.Name), Path: path})
		if err != nil {
			if db.IsUniqueViolation(err) {
				return nil, huma.Error409Conflict("a library already uses that folder")
			}
			return nil, err
		}
		setAdminAuditTarget(ctx, row.ID)
		// From now on the configured folders are never added at startup.
		if err := library.MarkSeeded(ctx, deps.Queries); err != nil {
			deps.Log.WarnContext(ctx, "could not record that the server has a library", "err", err)
		}
		if deps.Scanner != nil {
			deps.Scanner.Request(row.ID)
		}
		body, err := libraryReply(ctx, deps, row)
		if err != nil {
			return nil, err
		}
		return &LibraryOutput{Status: http.StatusCreated, Body: body}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "updateLibrary",
		Method:      http.MethodPut,
		Path:        Prefix + "/libraries/{id}",
		Summary:     "Rename a library or move its first folder (admin)",
		Tags:        []string{"libraries"},
	}), func(ctx context.Context, in *UpdateLibraryInput) (*LibraryOutput, error) {
		old, err := getLibrary(ctx, deps, in.ID)
		if err != nil {
			return nil, err
		}
		if filepath.Clean(strings.TrimSpace(in.Body.Path)) != old.Path {
			if err := requireConfirmed(ctx, deps, "updateLibrary", in.ID); err != nil {
				return nil, err
			}
		}
		path, err := libraryPath(in.Body.Path)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		if err := overlapping(ctx, deps, old.Path, path); err != nil {
			return nil, err
		}
		row, err := deps.Queries.UpdateLibrary(ctx, db.UpdateLibraryParams{Name: strings.TrimSpace(in.Body.Name), Path: path, ID: in.ID})
		if err != nil {
			if db.IsUniqueViolation(err) {
				return nil, huma.Error409Conflict("a library already uses that folder")
			}
			return nil, err
		}
		if deps.Scanner != nil {
			deps.Scanner.Request(row.ID)
		}
		body, err := libraryReply(ctx, deps, row)
		if err != nil {
			return nil, err
		}
		return &LibraryOutput{Status: http.StatusOK, Body: body}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID:   "deleteLibrary",
		Method:        http.MethodDelete,
		Path:          Prefix + "/libraries/{id}",
		Summary:       "Remove a library and everything indexed from it (admin)",
		Description:   "Files on disk are untouched. Watch history for its items is removed. Away from home it needs the password entered again (confirmPassword).",
		Tags:          []string{"libraries"},
		DefaultStatus: http.StatusNoContent,
	}), func(ctx context.Context, in *LibraryIDInput) (*struct{}, error) {
		if _, err := getLibrary(ctx, deps, in.ID); err != nil {
			return nil, err
		}
		if err := requireConfirmed(ctx, deps, "deleteLibrary", in.ID); err != nil {
			return nil, err
		}
		if err := deps.Queries.DeleteLibrary(ctx, in.ID); err != nil {
			return nil, err
		}
		forgetLibraryRows(ctx, deps, in.ID)
		return nil, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID:   "createBackup",
		Method:        http.MethodPost,
		Path:          Prefix + "/backups",
		Summary:       "Write a backup archive into the data directory now (admin)",
		Tags:          []string{"settings"},
		DefaultStatus: http.StatusCreated,
	}), func(ctx context.Context, _ *struct{}) (*BackupInfoOutput, error) {
		if err := requireConfirmed(ctx, deps, "createBackup", nil); err != nil {
			return nil, err
		}
		if deps.Conn == nil {
			return nil, huma.Error503ServiceUnavailable("backups not available")
		}
		keep, _ := strconv.Atoi(mustGet(ctx, deps, settings.KeyBackupKeep, "7"))
		path, err := backup.Save(ctx, deps.Conn, deps.DataDir, deps.ConfigFile, keep)
		if explained := backupError(err); explained != nil {
			deps.Log.WarnContext(ctx, "backup failed", "err", err)
			return nil, explained
		}
		if err != nil {
			return nil, err
		}
		st, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		return &BackupInfoOutput{Body: backup.Info{Name: filepath.Base(path), Size: st.Size(), ModTime: st.ModTime()}}, nil
	})

	// Preflight lets the typed web client confirm without fetching an archive
	// into memory or asking again while this session's confirmation is fresh.
	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "prepareBackupDownload", Method: http.MethodPost, Path: Prefix + "/backups/download",
		Summary: "Check password confirmation before navigating to the backup download", Tags: []string{"settings"}, DefaultStatus: http.StatusNoContent,
	}), func(ctx context.Context, _ *struct{}) (*struct{}, error) {
		return nil, requireConfirmed(ctx, deps, "prepareBackupDownload", nil)
	})

	// Downloads stay on chi so the archive can stream.
	r.Get(Prefix+"/backups/download", func(w http.ResponseWriter, req *http.Request) {
		if err := requireConfirmed(req.Context(), deps, "downloadBackup", nil); err != nil {
			writeAdminError(w, err)
			return
		}
		if deps.Conn == nil {
			writeAdminError(w, huma.Error503ServiceUnavailable("backups not available"))
			return
		}
		w.Header().Set("Content-Type", "application/gzip")
		w.Header().Set("Content-Disposition", `attachment; filename="watchmymedia-backup.tar.gz"`)
		if err := backup.Write(req.Context(), deps.Conn, deps.DataDir, deps.ConfigFile, w); err != nil {
			deps.Log.Error("backup download failed", "err", err)
		}
	})
}

// ScanInterval is the time between scheduled scans: the one saved in
// Settings, else def from config.yaml or the environment.
func ScanInterval(ctx context.Context, store *settings.Store, def time.Duration) time.Duration {
	v, _ := store.Get(ctx, settings.KeyScanInterval, "")
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return time.Duration(n) * time.Minute
	}
	return def
}

func mustGet(ctx context.Context, deps Deps, key, def string) string {
	if deps.Settings == nil {
		return def
	}
	v, _ := deps.Settings.Get(ctx, key, def)
	return v
}

func currentSettings(ctx context.Context, deps Deps) Settings {
	s := Settings{RemoteAdmin: &RemoteAdminSettings{Enabled: deps.Net != nil && deps.Net.RemoteAdmin(), FromConfig: deps.RemoteAdminConfig != nil}, DataDir: deps.DataDir, ConfigFile: backup.ConfigElsewhere(deps.DataDir, deps.ConfigFile), Backups: []backup.Info{}, HWAccel: "auto",
		TMDBKeyFromConfig: deps.TMDBKeyFromConfig}
	if deps.Upload != nil {
		snapshot := deps.Upload.Snapshot()
		s.Upload = &snapshot
	}
	s.Subtitles = subtitles.SubtitleStatus{Languages: subtitles.Languages(ctx, deps.Settings), Downloads: subtitles.DownloadsEveryone}
	if deps.OnlineSubtitles != nil {
		// Reading the account asks OpenSubtitles; don't let it hold up the page.
		sctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		s.Subtitles = deps.OnlineSubtitles.Status(sctx)
		cancel()
	}
	s.Subtitles.FixTiming = mustGet(ctx, deps, settings.KeySubtitleFixTiming, "") == "1"
	if deps.TMDB != nil {
		s.TMDBConfigured = deps.TMDB.Configured()
	}
	if deps.Settings != nil {
		if key, _ := deps.Settings.Get(ctx, settings.KeyTMDBAPIKey, ""); len(key) >= 4 {
			s.TMDBKeyHint = "…" + key[len(key)-4:]
		}
		s.HWAccel, s.HWDevice, _ = deps.Settings.HardwarePreference(ctx, deps.DefaultHWAccel, deps.DefaultHWDevice)
		s.BackupKeep, _ = strconv.Atoi(mustGet(ctx, deps, settings.KeyBackupKeep, "7"))
		if deps.Scanner != nil {
			s.ScanIntervalMin = int(deps.Scanner.Interval() / time.Minute)
		}
		s.ServerName = mustGet(ctx, deps, settings.KeyServerName, "")
		s.OutsideAddress = deps.Settings.OutsideAddress(ctx)
	}
	s.ServerNameDefault = settings.DefaultServerName()
	if g := deps.Challenge; g != nil {
		s.Challenge, s.Turnstile = challengeSettings(g)
	}
	s.Activity = activitySettings(ActivityConfig(ctx, deps.Settings))
	s.TrailersYouTube = deps.Trailers.YouTube()
	s.SortSkipArticles = deps.Articles.Skip()
	s.RestoreKeys = deps.Auth != nil && deps.Auth.RestoreKeysOn()
	s.RatingsEnabled = deps.Ratings.Enabled()
	s.RatingsSources = deps.Ratings.Sources()
	if deps.Lists != nil {
		if key := deps.Lists.MDBList().Key(); key != "" {
			s.ListsMDBListConfigured = true
			if len(key) >= 4 {
				s.ListsMDBListKeyHint = "…" + key[len(key)-4:]
			}
			s.ListsMDBListKeyRefused = deps.Lists.MDBList().Refused()
		}
	}
	s.Places = placesSettings(deps)
	setupSettings(ctx, deps, &s)
	s.Cast = CastSettings{Enabled: deps.Cast.Enabled, AppID: deps.Cast.AppID, URL: deps.Cast.URL,
		ReceiverOrigins: append([]string{}, deps.Cast.ReceiverOrigins...), URLs: castURLs(requestFrom(ctx), deps)}
	if deps.Playback != nil {
		resources, scanErr := deps.Playback.LastResources()
		s.Storage = &PlaybackCacheLoad{TemporaryBytes: resources.TemporaryBytes, TemporaryFiles: resources.TemporaryFiles,
			FreeBytes: resources.FreeBytes, MaxCacheBytes: resources.MaxCacheBytes, MaxSessionBytes: resources.MaxSessionBytes,
			MinFreeBytes: resources.MinFreeBytes, EventAheadMs: resources.EventAheadMs,
			EventKeepBehindMs: resources.EventKeepBehindMs, ScanComplete: scanErr == nil && resources.ScanComplete}
		caps := deps.Playback.Capabilities()
		s.Capabilities = &caps
		s.HardwareDiagnostics = caps.Diagnostics
		s.HardwareAdapters = deps.Playback.HardwareAdapters()
	}
	if deps.DataDir != "" {
		if list := backup.List(deps.DataDir); list != nil {
			s.Backups = list
		}
	}
	if deps.Trickplay != nil {
		if t, err := deps.Trickplay.Status(ctx); err != nil {
			deps.Log.WarnContext(ctx, "could not read seek thumbnail status", "err", err)
		} else {
			s.Trickplay = &t
		}
	}
	return s
}

// challengeSettings is sign-in protection as Settings shows it, and as
// clients that know only Turnstile read it: empty while another check is on.
func challengeSettings(g *challenge.Gate) (*ChallengeSettings, TurnstileSettings) {
	p, site, secret := g.Keys()
	out := &ChallengeSettings{Enabled: g.Required(), FromConfig: g.Fixed, Disabled: g.Disabled}
	ts := TurnstileSettings{FromConfig: g.Fixed, Disabled: g.Disabled}
	if p == nil {
		return out, ts
	}
	out.Provider, out.SiteKey = p.Name(), site
	if len(secret) >= 4 {
		out.SecretKeyHint = "…" + secret[len(secret)-4:]
	}
	if m := p.Meter(); m != nil {
		out.ChecksThisMonth, out.FreeChecks, out.OverQuota = m.Count(), m.Free, m.OverQuota()
	}
	if p.Name() == turnstile.Name {
		ts.Enabled, ts.SiteKey, ts.SecretKeyHint = out.Enabled, out.SiteKey, out.SecretKeyHint
	}
	return out, ts
}

// challengeUpdate is the sign-in protection change a settings update asks
// for, from either field, or nil. One a config file decides is refused here,
// before the password is asked for, since entering it would not help.
func challengeUpdate(deps Deps, update *ChallengeUpdate, ts *TurnstileUpdate) (*ChallengeUpdate, error) {
	if update != nil && ts != nil {
		return nil, huma.Error422UnprocessableEntity("send challenge or turnstile, not both")
	}
	if ts != nil {
		update = &ChallengeUpdate{Provider: turnstile.Name, SiteKey: ts.SiteKey, SecretKey: ts.SecretKey}
	}
	if update == nil {
		return nil, nil
	}
	if g := deps.Challenge; g != nil && g.Fixed {
		block := "auth.turnstile or auth.recaptcha"
		if p, _, _ := g.Keys(); p != nil {
			block = "auth." + p.Name()
		}
		return nil, huma.Error409Conflict("sign-in protection is set in config.yaml or the environment (" + block + "); change it there")
	}
	return update, nil
}

// saveChallenge turns sign-in protection on with checked keys, switches it
// to another check, or turns it off. A secret the check's provider does not
// know is refused, so a typo cannot lock everyone out; saving one check's
// keys forgets the other's in the same write.
func saveChallenge(ctx context.Context, deps Deps, in ChallengeUpdate) error {
	g := deps.Challenge
	if g == nil || deps.Settings == nil {
		return huma.Error503ServiceUnavailable("sign-in protection is not available")
	}
	site, secret := strings.TrimSpace(in.SiteKey), strings.TrimSpace(in.SecretKey)
	was, _, saved := g.Keys()
	if site == "" {
		if err := g.Save(ctx, deps.Settings, nil, "", ""); err != nil {
			return err
		}
		if was != nil {
			deps.Log.InfoContext(ctx, "sign-in protection turned off", "challenge", was.Name())
		}
		return nil
	}
	p := g.Provider(in.Provider)
	if p == nil {
		return huma.Error422UnprocessableEntity("choose a check: turnstile or recaptcha")
	}
	if secret == "" && was == p {
		secret = saved
	}
	if secret == "" {
		return huma.Error422UnprocessableEntity("enter the secret key too")
	}
	words := p.Words()
	// Keys made for the other check get its name, before this one is asked.
	for _, other := range g.Providers() {
		if other != p && other.Recognizes(site) && !p.Recognizes(site) {
			return huma.Error422UnprocessableEntity(fmt.Sprintf("those look like %s keys, not %s ones; copy the site key and secret key from %s, or choose %s",
				other.Words().Product, words.Product, words.KeysFrom, other.Words().Title()))
		}
	}
	if !p.ValidKey(site) || !p.ValidKey(secret) {
		return huma.Error422UnprocessableEntity(fmt.Sprintf("that does not look like a %s key; copy the site key and secret key from %s", words.Product, words.KeysFrom))
	}
	if err := p.CheckSecret(ctx, secret); err != nil {
		if errors.Is(err, challenge.ErrBadSecret) {
			return huma.Error422UnprocessableEntity(challenge.Public(err))
		}
		deps.Log.WarnContext(ctx, "sign-in check's secret check failed", "challenge", p.Name(), "err", err)
		return otherService(words.Company, huma.Error503ServiceUnavailable(fmt.Sprintf("could not reach %s to check the secret key; try again in a minute", words.Company)))
	}
	if err := g.Save(ctx, deps.Settings, p, site, secret); err != nil {
		return err
	}
	if was != p {
		from := "off"
		if was != nil {
			from = was.Name()
		}
		deps.Log.InfoContext(ctx, "sign-in protection switched", "challenge", p.Name(), "from", from)
	}
	return nil
}

// checkSignInToken verifies a token from Settings' Try it with the check
// that is on, as sign-in would, and says what happened in its provider's
// words. Over the free limit it says so: that's not the widget's fault.
func checkSignInToken(ctx context.Context, deps Deps, token string) *TestOutput {
	p, _ := deps.Challenge.On()
	if p == nil {
		return &TestOutput{Body: TestResult{OK: false, Message: "Sign-in protection is off."}}
	}
	company := p.Words().Company
	// The provider is told the client's address as sign-in tells it: none
	// for a client behind a proxy the server doesn't trust, never the
	// proxy's own.
	if err := deps.Challenge.Verify(ctx, token, netguard.ClientIP(ctx)); err != nil {
		deps.Log.WarnContext(ctx, "sign-in check from settings failed", "challenge", p.Name(), "err", err)
		msg := company + " did not accept the token. If the widget showed an error, the site key may be wrong or not allow this host name."
		switch {
		case errors.Is(err, challenge.ErrOverQuota):
			msg = challenge.Public(err) + "."
		case errors.Is(err, challenge.ErrUnavailable):
			msg = "Could not check the token with " + company + ": it is unreachable, or the secret key no longer works."
		}
		return &TestOutput{Body: TestResult{OK: false, Message: msg}}
	}
	return &TestOutput{Body: TestResult{OK: true, Message: company + " accepted the check. Sign-in is protected."}}
}

// libraryPath cleans and validates a folder for a library.
func libraryPath(p string) (string, error) {
	p = filepath.Clean(strings.TrimSpace(p))
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("path must be absolute")
	}
	st, err := os.Stat(p)
	if err != nil {
		return "", fmt.Errorf("folder not found: %s", p)
	}
	if !st.IsDir() {
		return "", fmt.Errorf("not a folder: %s", p)
	}
	return p, nil
}

// checkFolders caps the folders checkPath reads, so a large library answers
// about as fast as a small one.
const checkFolders = 1000

// checkPath looks at a folder before it becomes a library: whether it can
// be read, a few of its names, and its video files down to three levels, as
// in Show/Season 1/episode.
func checkPath(p string) PathCheck {
	out := PathCheck{Path: filepath.Clean(p), Sample: []string{}}
	st, err := os.Stat(out.Path)
	if errors.Is(err, fs.ErrPermission) {
		// Not allowed to look, as inside a home folder closed to the
		// server's user: a folder it can't read, not one that isn't there.
		out.Exists = true
		return out
	}
	if err != nil || !st.IsDir() {
		return out
	}
	out.Exists = true
	entries, err := os.ReadDir(out.Path)
	if err != nil {
		return out
	}
	out.Readable = true
	for _, e := range entries {
		if len(out.Sample) < 5 && !strings.HasPrefix(e.Name(), ".") {
			out.Sample = append(out.Sample, e.Name())
		}
	}
	read := 1
	var count func(dir string, entries []os.DirEntry, depth int)
	count = func(dir string, entries []os.DirEntry, depth int) {
		for _, e := range entries {
			name := e.Name()
			if !e.IsDir() {
				if !strings.HasPrefix(name, ".") && parser.IsVideo(name) {
					out.VideoFiles++
				}
				continue
			}
			if depth == 3 || parser.IgnoreDir(name) {
				continue
			}
			if read >= checkFolders {
				out.Truncated = true
				continue
			}
			read++
			sub := filepath.Join(dir, name)
			if subEntries, err := os.ReadDir(sub); err == nil {
				count(sub, subEntries, depth+1)
			}
		}
	}
	count(out.Path, entries, 1)
	return out
}

// overlapping refuses a folder inside another of the libraries' folders, or
// holding one: its files would be indexed twice. Every folder of every
// library counts, the folder's own library's too. moving is the folder
// being given a new place, which is left out, or "" for a new one. Accents
// are composed before comparing, as folder names on real servers are often
// decomposed.
func overlapping(ctx context.Context, deps Deps, moving, path string) error {
	libs, err := library.EachFolder(ctx, deps.Queries)
	if err != nil {
		return err
	}
	p := norm.NFC.String(filepath.Clean(path))
	skip := norm.NFC.String(filepath.Clean(moving))
	for _, l := range libs {
		other := norm.NFC.String(filepath.Clean(l.Path))
		if moving != "" && other == skip {
			continue
		}
		if rel, ok := below(other, p); ok && rel == "." {
			return huma.Error409Conflict("a library already uses that folder")
		} else if ok {
			return huma.Error409Conflict(fmt.Sprintf("that folder is inside the %q library (%s)", l.Name, l.Path))
		}
		if _, ok := below(p, other); ok {
			return huma.Error409Conflict(fmt.Sprintf("that folder holds the %q library (%s)", l.Name, l.Path))
		}
	}
	return nil
}

// below reports whether p is dir or below it, and the path from one to the
// other ("." for the same folder). filepath.Rel compares as the platform
// does, so case doesn't matter on Windows.
func below(dir, p string) (string, bool) {
	rel, err := filepath.Rel(dir, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

func browseFolders(p string) BrowseResult {
	p = strings.TrimSpace(p)
	if p == "" {
		return BrowseResult{Path: "", Entries: folderRoots()}
	}
	if filepath.VolumeName(p) == p {
		p += string(filepath.Separator) // "D:" alone means D's current folder
	}
	p = filepath.Clean(p)
	out := BrowseResult{Path: p, Entries: []BrowseEntry{}}
	if parent := filepath.Dir(p); parent != p {
		out.Parent = parent
	}
	entries, err := os.ReadDir(p)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && !parser.IgnoreDir(e.Name()) && !hiddenFolder(e) {
			out.Entries = append(out.Entries, BrowseEntry{Name: e.Name(), Path: filepath.Join(p, e.Name())})
		}
	}
	sort.Slice(out.Entries, func(i, j int) bool {
		return strings.ToLower(out.Entries[i].Name) < strings.ToLower(out.Entries[j].Name)
	})
	return out
}

func saveSubtitles(ctx context.Context, deps Deps, u SubtitlesUpdate) error {
	if u.FixTiming != nil {
		// Files beside the video need no online provider.
		on := "0"
		if *u.FixTiming {
			on = "1"
		}
		if err := deps.Settings.Set(ctx, settings.KeySubtitleFixTiming, on); err != nil {
			return err
		}
		if u.Username == nil && u.Languages == nil && u.Downloads == nil {
			return nil
		}
	}
	if deps.OnlineSubtitles == nil {
		return huma.Error503ServiceUnavailable("online subtitles are not available on this server")
	}
	if u.Username != nil {
		err := deps.OnlineSubtitles.SetAccount(ctx, *u.Username, u.Password)
		switch {
		case errors.Is(err, opensubtitles.ErrSignIn):
			return huma.Error422UnprocessableEntity("OpenSubtitles refused that username and password.")
		case errors.Is(err, opensubtitles.ErrNoAPIKey):
			return huma.Error503ServiceUnavailable("this build has no OpenSubtitles API key")
		case err != nil:
			return otherService("OpenSubtitles", huma.Error502BadGateway("could not reach OpenSubtitles: "+err.Error()))
		}
	}
	if u.Languages != nil {
		langs := subtitles.ParseLanguages(strings.Join(u.Languages, ","))
		if err := deps.Settings.Set(ctx, settings.KeySubtitleLanguages, strings.Join(langs, ",")); err != nil {
			return err
		}
	}
	if u.Downloads != nil {
		if err := deps.Settings.Set(ctx, settings.KeySubtitleDownloads, *u.Downloads); err != nil {
			return err
		}
	}
	return nil
}

// saveMDBListKey checks a new MDBList key with MDBList before keeping it,
// so lists don't start failing on a typo; an empty key forgets it.
func saveMDBListKey(ctx context.Context, deps Deps, key string) error {
	if deps.Lists == nil || deps.Settings == nil {
		return huma.Error503ServiceUnavailable("lists are not available")
	}
	key = strings.TrimSpace(key)
	if key != "" {
		if err := deps.Lists.MDBList().Verify(ctx, key); errors.Is(err, mdblist.ErrKey) {
			return huma.Error422UnprocessableEntity("MDBList refused the key")
		} else if err != nil {
			// Not the key's fault: nothing is saved, and trying again may work.
			deps.Log.WarnContext(ctx, "could not check an MDBList key", "err", err)
			return otherService("MDBList", huma.Error503ServiceUnavailable("couldn't reach MDBList to check the key; try again"))
		}
	}
	if err := deps.Settings.Set(ctx, settings.KeyListsMDBListKey, key); err != nil {
		return err
	}
	deps.Lists.MDBList().SetKey(key)
	if deps.Ratings != nil {
		// No key turns review scores off; a new one is tried at once.
		if err := deps.Ratings.KeyChanged(ctx); err != nil {
			return err
		}
	}
	return nil
}

// saveRatingsEnabled turns review scores on or off; on needs a stored
// MDBList key.
func saveRatingsEnabled(ctx context.Context, deps Deps, on bool) error {
	if deps.Ratings == nil {
		return huma.Error503ServiceUnavailable("review scores are not available")
	}
	if err := deps.Ratings.SetEnabled(ctx, on); errors.Is(err, ratings.ErrNoKey) {
		return huma.Error422UnprocessableEntity("add an MDBList key before turning review scores on")
	} else if err != nil {
		return err
	}
	return nil
}

// saveRatingsSources changes the sources shown and their order, checked
// before anything was saved.
func saveRatingsSources(ctx context.Context, deps Deps, names []string) error {
	if deps.Ratings == nil {
		return huma.Error503ServiceUnavailable("review scores are not available")
	}
	return deps.Ratings.SetSources(ctx, names)
}

// forgetLibraryRows clears a deleted library's screen: everyone's layout
// of it and the household's default go, and lists made on it first show
// on Home.
func forgetLibraryRows(ctx context.Context, deps Deps, libraryID int64) {
	ref := screenRef{Name: libraryScreenName(libraryID), LibraryID: libraryID}
	for _, key := range []string{ref.prefKey(), ref.stylesKey()} {
		if err := deps.Queries.DeleteUserPreferencesByKey(ctx, key); err != nil {
			deps.Log.WarnContext(ctx, "could not forget a deleted library's layouts", "library", libraryID, "err", err)
		}
	}
	if deps.Settings != nil {
		if err := deps.Settings.SetMany(ctx, map[string]string{ref.defaultKey(): "", ref.defaultStylesKey(): ""}); err != nil {
			deps.Log.WarnContext(ctx, "could not forget a deleted library's default layout", "library", libraryID, "err", err)
		}
	}
	if err := deps.Queries.MoveMediaListsToHome(ctx, ref.Name); err != nil {
		deps.Log.WarnContext(ctx, "could not move a deleted library's lists to Home", "library", libraryID, "err", err)
	}
}
