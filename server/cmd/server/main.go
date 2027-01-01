// Command server runs the media server.
//
//	watchmymedia            start the server (default)
//	watchmymedia openapi    print the OpenAPI document as JSON and exit
//	watchmymedia probe-transcoder  report hardware probes without starting a server
//	watchmymedia gpu-adapters  list native Windows adapter ordinals without starting a server
//	watchmymedia folders    print the libraries' folders as JSON, for the Windows app
//	watchmymedia version    print the build version and exit
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"watchmymedia/server/internal/access"
	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/api"
	"watchmymedia/server/internal/artwork"
	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/backup"
	"watchmymedia/server/internal/bgwork"
	"watchmymedia/server/internal/challenge"
	"watchmymedia/server/internal/config"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/discovery"
	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/ffexec"
	"watchmymedia/server/internal/geoip"
	"watchmymedia/server/internal/images"
	"watchmymedia/server/internal/integrations"
	"watchmymedia/server/internal/library"
	"watchmymedia/server/internal/lists"
	"watchmymedia/server/internal/livetv"
	"watchmymedia/server/internal/livetv/dvr"
	"watchmymedia/server/internal/livetv/guide"
	"watchmymedia/server/internal/livetv/guide/enrich"
	"watchmymedia/server/internal/logline"
	"watchmymedia/server/internal/mdblist"
	"watchmymedia/server/internal/metadata"
	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/opensubtitles"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/playlog"
	"watchmymedia/server/internal/plexsync"
	"watchmymedia/server/internal/probe"
	"watchmymedia/server/internal/ratings"
	"watchmymedia/server/internal/recaptcha"
	"watchmymedia/server/internal/related"
	"watchmymedia/server/internal/scanner"
	"watchmymedia/server/internal/segments"
	"watchmymedia/server/internal/serverlog"
	"watchmymedia/server/internal/settings"
	"watchmymedia/server/internal/shares"
	"watchmymedia/server/internal/sidecars"
	"watchmymedia/server/internal/stallreset"
	"watchmymedia/server/internal/subcheck"
	onlinesubs "watchmymedia/server/internal/subtitles"
	"watchmymedia/server/internal/tmdb"
	"watchmymedia/server/internal/trailers"
	"watchmymedia/server/internal/trickplay"
	"watchmymedia/server/internal/updates"
	"watchmymedia/server/internal/upload"
	"watchmymedia/server/internal/watchstate"
	"watchmymedia/server/internal/webui"
	"watchmymedia/server/internal/workers"
)

// version is overridden at build time: -ldflags "-X main.version=1.2.3".
var version = "dev"

// openSubtitlesKey is WatchMyMedia's OpenSubtitles API key, set by release
// builds from a CI secret: -ldflags "-X main.openSubtitlesKey=…". The terms
// allow one key per application and no asking users for their own.
var openSubtitlesKey = ""

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(exitStatus(err))
	}
}

// exitRefused is the exit status of a worker the server refused (EX_CONFIG):
// the Linux package's worker unit doesn't restart on it, since starting
// again with the same key changes nothing.
const exitRefused = 78

// exitStatus is the exit status for an error run returned.
func exitStatus(err error) int {
	if errors.Is(err, workers.ErrRefused) {
		return exitRefused
	}
	return 1
}

func run(args []string) error {
	cmd := "serve"
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "serve":
		if service, err := isService(); err == nil && service {
			return runService()
		}
		return serve(context.Background())
	case "openapi":
		// OpenAPI 3.1 by default; -3.0 writes the 3.0.3 form that code
		// generators without full 3.1 support (openapi-generator) read.
		_, h := api.New(api.Deps{Version: version})
		var b []byte
		var err error
		if len(args) > 1 && args[1] == "-3.0" {
			b, err = api.OpenAPI30(h)
		} else {
			b, err = json.MarshalIndent(h.OpenAPI(), "", "  ")
		}
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(append(b, '\n'))
		return err
	case "backup":
		return backupCommand(args[1:])
	case "probe-transcoder", "gpu-adapters":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if cmd == "gpu-adapters" {
			return gpuAdaptersCommand(ctx, args[1:], os.Stdout, newAdapterScanner())
		}
		return probeCommand(ctx, args[1:], os.Stdout, os.Stderr, newAdapterScanner())
	case "folders":
		return foldersCommand(context.Background(), os.Stdout)
	case "worker":
		if len(args) > 1 && args[1] == "leave" {
			return workerLeaveCommand(os.Stdout, os.Stderr)
		}
		return workerCommand()
	case "worker-key":
		return workerKeyCommand(os.Stdout)
	case "worker-update":
		return workerUpdateCommand(args[1:])
	case "version":
		fmt.Println(version)
		return nil
	default:
		return fmt.Errorf("unknown command %q (expected serve, worker, worker-key, worker-update, backup, openapi, probe-transcoder, gpu-adapters, folders or version)", cmd)
	}
}

// backupCommand writes an archive of the data directory to the given file
// (or into <data_dir>/backups when no file is given), for cron jobs.
func backupCommand(args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	conn, err := db.Open(cfg.DBPath())
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	ctx := context.Background()
	if len(args) == 0 {
		path, err := backup.Save(ctx, conn, cfg.DataDir, cfg.File, 0)
		if err != nil {
			return err
		}
		fmt.Println(path)
		return nil
	}
	// The archive holds password and session hashes and API keys, so only
	// its owner may read it, as with the nightly backups. The path is the
	// operator's own argument.
	f, err := os.OpenFile(args[0], os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) //nolint:gosec // G703, G304: an operator's command-line argument
	if err != nil {
		return err
	}
	if err := backup.Write(ctx, conn, cfg.DataDir, cfg.File, f); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// startAuth is the sign-ins as the server starts. Machines' requests to
// join are kept in memory, so the sign-ins made to approve one ended with
// the server that held it: they are signed out (TestStartEndsApprovals).
// startAuth makes the accounts' service for the server of this version,
// which a new account's features-seen marks start at.
func startAuth(ctx context.Context, q *db.Queries, cfg config.AuthConfig, version string, log *slog.Logger) *auth.Service {
	s := auth.New(q, cfg.SessionTTL, cfg.SecureCookies)
	s.SetVersion(version)
	s.SetDeviceTTL(cfg.DeviceSessionTTL)
	s.SetPasskeysOff(cfg.Passkeys.Disabled)
	if err := s.EndEveryApproval(ctx); err != nil {
		log.Warn("could not sign out the sign-ins made to approve machines asking to join; they end within ten minutes", "err", err)
	}
	return s
}

// serve runs the server until parent ends (a Windows service's Stop), it is
// interrupted or, when asked to, its standard input closes.
func serve(parent context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	// Everything the server logs goes to the log as it is, and cleaned to a
	// play's own lines and to the log the server keeps, which wait in
	// memory until the database is open.
	playLines, kept := playlog.NewKeeper(), serverlog.New()
	log := slog.New(logline.Wrap(newLogger(cfg.Log).Handler(), playLines, kept))
	slog.SetDefault(log)
	// in is the logger of one part of the server.
	in := func(p logline.Part) *slog.Logger { return logline.In(log, logline.Scope{Part: p}) }

	for _, dir := range []string{cfg.DataDir, cfg.Transcode.Dir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create %s: %w", dir, err)
		}
	}
	// ffmpeg and ffprobe die with the server. On macOS that takes pid files,
	// read here for what a server killed before it could stop them left.
	procs := filepath.Join(cfg.DataDir, "processes")
	if n := ffexec.KillLeftovers(procs); n > 0 {
		log.Warn("stopped ffmpeg processes an earlier run left behind", "count", n)
	}
	if err := ffexec.Track(procs); err != nil {
		return fmt.Errorf("create %s: %w", procs, err)
	}

	ctx, stop := signal.NotifyContext(parent, syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	// The macOS app runs the server with a pipe on stdin: if the app dies
	// without stopping the server, the pipe closes and the server follows.
	if os.Getenv(config.EnvPrefix+"EXIT_ON_STDIN_EOF") == "1" {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			log.Info("stdin closed; shutting down")
			stop()
		}()
	}

	conn, err := db.Open(cfg.DBPath())
	if err != nil {
		return err
	}
	// The database closes last, after what still has something to write to
	// it: the workers server, Activity and the kept log (lastToClose).
	last := &lastToClose{database: conn, told: log}
	defer last.close()
	if err := db.Migrate(ctx, conn); err != nil {
		return err
	}
	queries := db.New(conn)
	bus := events.NewBus()
	// Values saved from the settings page win over config.yaml and env.
	store := settings.New(queries)
	// The kept log finds a line's play by its session, once there is a
	// playback manager.
	var playing atomic.Pointer[playback.Manager]
	playOf := func(session string) string {
		if m := playing.Load(); m != nil {
			if s, ok := m.Get(session); ok {
				return s.PlayID
			}
		}
		return ""
	}
	authSvc := startAuth(ctx, queries, cfg.Auth, version, in(logline.SignIn))
	logCtx, stopLog := context.WithCancel(context.Background())
	defer stopLog()
	if err := kept.Start(logCtx, serverlog.Options{Conn: conn, Queries: queries, Settings: store, Resolve: playOf,
		Changed: api.LogChangedPublisher(bus, kept), With: authSvc.SaveLogKeyUse, Log: log}); err != nil {
		return fmt.Errorf("the server's log: %w", err)
	}
	last.log = func() { stopLog(); <-kept.Done() }

	if err := library.EnsureFromConfig(ctx, queries, cfg.Libraries, in(logline.Library)); err != nil {
		return err
	}
	// A Windows service can't see drive letters mapped in someone's own
	// account: the shares they stood for replace them before any scan, and
	// it signs in to each share with the sign-in kept for its computer.
	if serviceAccount != "" {
		if err := library.ApplyDriveMap(ctx, queries, cfg.DataDir, in(logline.Library)); err != nil {
			log.Warn("folder: drive letters left as they were", "err", err)
		}
	}
	shareSignIns, err := shares.Open(shares.Options{DataDir: cfg.DataDir, Account: serviceAccount, Log: in(logline.Library)})
	if err != nil {
		return fmt.Errorf("share sign-ins: %w", err)
	}

	tmdbKey, _ := store.Get(ctx, settings.KeyTMDBAPIKey, cfg.TMDB.APIKey)
	hwaccel, hwdevice, err := store.HardwarePreference(ctx, cfg.Transcode.HWAccel, cfg.Transcode.HWDevice)
	if err != nil {
		return fmt.Errorf("hardware preference: %w", err)
	}
	tmdbClient := tmdb.New(tmdbKey, cfg.TMDB.BaseURL)
	// Every change to watch state goes through one service, which keeps
	// local choices safe from imports.
	watch := watchstate.New(queries, bus)
	// Plex imports stay off until an admin applies a preview and enables them.
	plexLink, err := plexsync.New(ctx, queries, watch, cfg.DataDir, plexsync.Options{Log: in(logline.Library), Bus: bus})
	if err != nil {
		return fmt.Errorf("plex: %w", err)
	}
	plexDone := make(chan struct{})
	go func() { defer close(plexDone); plexLink.Run(ctx) }()
	matcher := metadata.New(queries, tmdbClient, bus, in(logline.Library), metadata.Options{Workers: 4, Watch: watch})
	go matcher.Run(ctx)

	prober := &probe.Prober{Path: cfg.FFmpeg.FFprobe}
	subtitleFiles := sidecars.New()
	sc := scanner.New(queries, prober, bus, logline.In(log, logline.Scope{Part: logline.Library, Area: logline.AreaScan}), scanner.Options{
		Workers:      cfg.Scan.Workers,
		StableFor:    cfg.Scan.StableFor,
		Interval:     api.ScanInterval(ctx, store, cfg.Scan.Interval),
		MatchesAfter: matcher.Configured,
		Sidecars:     subtitleFiles,
		Reach:        shareSignIns.Reach,
	})
	go func() {
		// Shares are signed in to before the watcher and the first scans.
		if shareSignIns.Service() {
			if folders, err := library.EachFolder(ctx, queries); err == nil {
				paths := make([]string, 0, len(folders))
				for _, f := range folders {
					paths = append(paths, f.Path)
				}
				shareSignIns.ReachAll(ctx, paths)
			}
		}
		sc.Run(ctx)
	}()
	links := integrations.New(queries, sc, in(logline.Library))
	if err := links.Load(ctx); err != nil {
		return fmt.Errorf("integrations: %w", err)
	}
	links.Configure(tmdbClient, bus)
	matcher.SetHints(links.Hint)
	go links.Run(ctx)
	if cfg.Scan.DetectSegments {
		detector := segments.NewDetector(queries, conn, bus, segments.Decoder{FFmpeg: cfg.FFmpeg.FFmpeg, Nice: true}, in(logline.Library))
		go detector.Run(ctx)
	}
	// Movies' TMDB trailers come with their details when they are matched;
	// this asks again for those matched before, and for recent films.
	trailerJob := trailers.New(queries, tmdbClient, in(logline.Library), api.TrailersYouTube(ctx, store))
	go trailerJob.Run(ctx)
	relatedJob := related.New(queries, tmdbClient, in(logline.Library))
	go relatedJob.Run(ctx)
	// Lists that rows come from are fetched again in the background, from
	// TMDB and, with the admin's key, MDBList. Lists and review scores
	// share the one MDBList client: its key, its pace and the day's quota.
	mdbKey, _ := store.Get(ctx, settings.KeyListsMDBListKey, "")
	mdbClient := mdblist.New(mdbKey, mdblist.Options{})
	listService := lists.New(lists.Options{Queries: queries, Conn: conn, TMDB: tmdbClient, MDBList: mdbClient,
		Bus: bus, Log: in(logline.Library), Disabled: !cfg.Lists.Enabled, Changed: api.ListsChangedPublisher(bus)})
	listsDone := make(chan struct{})
	go func() { defer close(listsDone); listService.Run(ctx) }()
	// Review scores come from MDBList while an admin has them on, and
	// TMDB's own score is refreshed on the same schedule either way.
	ratingJob := ratings.New(ratings.Options{Queries: queries, MDBList: mdbClient, TMDB: tmdbClient, Changed: api.RatingsChangedPublisher(bus), Fetched: api.RatingsFetchedPublisher(bus), Log: in(logline.Library)})
	if err := ratingJob.Load(ctx); err != nil {
		log.Warn("review scores: could not read their settings", "err", err)
	}
	ratingsDone := make(chan struct{})
	go func() { defer close(ratingsDone); ratingJob.Run(ctx) }()
	// What each person with limits can see is worked out again at start,
	// the safety net for anything changed while the server was off, and
	// after every scan, match and change of folders.
	limits := access.New(queries, conn, in(logline.SignIn))
	if err := limits.RebuildAll(ctx); err != nil {
		log.Warn("limits: working out what people can see failed", "err", err)
	}
	go limits.Watch(ctx, bus, 2*time.Second)
	imageBase := cfg.TMDB.ImageBaseURL
	if imageBase == "" {
		imageBase = tmdb.DefaultImageBaseURL
	}
	customArt := artwork.New(filepath.Join(cfg.DataDir, backup.ArtworkDir))
	imageCache := images.New(filepath.Join(cfg.DataDir, "images"), imageBase).WithCustom(customArt)
	// Pictures left by an item that has since been removed or rematched.
	if err := api.SweepArtwork(ctx, queries, customArt, imageCache.Dir()); err != nil {
		log.Warn("could not clear unused posters", "err", err)
	}

	sessions := playback.NewManager(cfg.FFmpeg.FFmpeg, cfg.Transcode.Dir, playback.Capabilities{}, cfg.Transcode.IdleTimeout, cfg.Transcode.MaxSessions, in(logline.Playback))
	playing.Store(sessions)
	sessions.SetWindowsService(serviceAccount != "")
	sessions.SetResourceLimits(playback.ResourceLimits{MaxCacheBytes: cfg.Transcode.MaxCacheBytes,
		MaxSessionBytes: cfg.Transcode.MaxSessionBytes, MinFreeBytes: cfg.Transcode.MinFreeBytes,
		EventAhead: cfg.Transcode.EventAhead, EventKeepBehind: cfg.Transcode.EventKeepBehind, VODAhead: cfg.Transcode.VODAhead})
	sessions.SetDownloadLimit(cfg.Transcode.MaxDownloadSessions)
	sessions.SetAdapterScanner(newAdapterScanner())
	// Encoder detection takes seconds; the server listens meanwhile, and
	// what needs the result waits for it.
	sessions.DetectOnDeviceInBackground(hwaccel, hwdevice, filepath.Join(cfg.DataDir, "transcoder.json"))
	if err := sessions.Clean(); err != nil {
		return fmt.Errorf("clear old transcode sessions: %w", err)
	}
	sessionsDone := make(chan struct{})
	go func() {
		sessions.Run(ctx)
		close(sessionsDone)
	}()
	uploadPolicy, err := store.Upload(ctx, settings.UploadPreference{Bps: cfg.Network.RemoteUploadBps, Enforce: cfg.Network.EnforceUpload})
	if err != nil {
		return fmt.Errorf("load remote upload policy: %w", err)
	}
	uploadLimiter := upload.New(uploadPolicy.Bps, uploadPolicy.Enforce)
	tracker := activity.New(conn, bus, in(logline.Playback), activity.Options{Sessions: sessions, Config: api.ActivityConfig(ctx, store), OnEnd: uploadLimiter.Release,
		UpgradeReady: func(playID string, remote bool, bitrate int64) bool {
			if !remote || !uploadLimiter.Snapshot().Enforcing {
				return true
			}
			return uploadLimiter.Available(playID) >= bitrate+bitrate*2/5
		},
	})
	last.plays = runTracker(ctx, tracker)
	subtitles := playback.NewSubtitles(cfg.FFmpeg.FFmpeg, filepath.Join(cfg.DataDir, "subtitles"))
	osKey := openSubtitlesKey
	if cfg.OpenSubtitles.APIKey != "" {
		osKey = cfg.OpenSubtitles.APIKey
	}
	online := onlinesubs.New(queries, store, opensubtitles.New(osKey, "WatchMyMedia v"+version, cfg.OpenSubtitles.BaseURL),
		filepath.Join(cfg.DataDir, backup.DownloadedSubtitlesDir), in(logline.Playback))
	online.Load(ctx)
	log.Info("online subtitles", "available", online.Available())
	subtitleChecks := subcheck.New(queries, store, subtitles, in(logline.Playback))
	keyframes := playback.NewKeyframes(cfg.FFmpeg.FFprobe, filepath.Join(cfg.DataDir, "keyframes"), in(logline.Playback))
	// Seek thumbnails are made in the background, at low priority, and
	// wait while anything plays. Live TV and recordings are made further
	// down, while the thumbnail job already runs, so its check reads them
	// through atomic pointers.
	var liveNow atomic.Pointer[livetv.Sessions]
	var recordingNow atomic.Pointer[dvr.Service]
	thumbs := trickplay.New(queries, conn, bus, in(logline.Library), trickplay.Options{
		FFmpeg:  cfg.FFmpeg.FFmpeg,
		Dir:     filepath.Join(cfg.DataDir, "trickplay"),
		Enabled: api.TrickplayEnabled(ctx, store),
		ToneMapping: func() trickplay.ToneMapping {
			c := sessions.Capabilities()
			return trickplay.ToneMapping{CPU: c.CPUToneMap(), Dovi: c.DoviToneMap}
		},
		Busy: func() bool {
			if tracker.Playing() > 0 || len(sessions.Sessions()) > 0 {
				return true
			}
			if l := liveNow.Load(); l != nil && len(l.Activity(livetv.Owner{}, true)) > 0 {
				return true
			}
			r := recordingNow.Load()
			return r != nil && r.Active() > 0
		},
	})
	thumbsDone := make(chan struct{})
	go func() {
		thumbs.Run(ctx)
		close(thumbsDone)
	}()

	// Restore keys sign in past sign-in protection, so an admin's "off"
	// that can't be read counts as off until the switch is saved again.
	if v, err := store.Get(ctx, settings.KeyRestoreKeys, "1"); err != nil || v == "0" {
		if err != nil {
			log.Warn("could not read whether restore keys are on; they are off until Settings saves the switch", "err", err)
		}
		authSvc.SetRestoreKeysOff(true)
	}
	// Sign-in protection: Cloudflare Turnstile or Google reCAPTCHA, one at a
	// time. Keys in config or env win over the ones saved in Settings.
	googleChecks := challenge.NewMeter(recaptcha.FreeChecks, settings.KeyRecaptchaChecks, store)
	if err := googleChecks.Load(ctx); err != nil {
		log.Warn("could not read this month's reCAPTCHA check count; counting from zero", "err", err)
	}
	// The count is written in the background, not by the sign-in that
	// counted a check, and once more after the last request at shutdown.
	checksDone := make(chan struct{})
	go func() { defer close(checksDone); googleChecks.Run(ctx) }()
	bot, err := signInProtection(ctx, cfg.Auth, store, googleChecks, in(logline.SignIn))
	if err != nil {
		return err
	}
	authSvc.SetChallenge(bot)
	if err := loadMediaKey(ctx, store, authSvc); err != nil {
		return err
	}
	go func() {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if err := authSvc.Reap(ctx); err != nil {
					log.Warn("reap sessions", "err", err)
				}
			}
		}
	}()
	if need, _ := authSvc.SetupRequired(ctx); need {
		log.Info("no accounts yet: open the web UI to create the first admin")
	}
	go backup.RunNightly(ctx, conn, cfg.DataDir, cfg.File, func() int {
		v, _ := store.Get(ctx, settings.KeyBackupKeep, "7")
		n, _ := strconv.Atoi(v)
		return n
	}, log)

	// Announce the server to apps on the local network, unless it only
	// listens on loopback (behind Tailscale Serve or a proxy).
	var advertiser *discovery.Advertiser
	if cfg.Network.Discovery && !loopbackOnly(cfg.Host) {
		id, err := store.ServerID(ctx)
		if err != nil {
			return fmt.Errorf("server id: %w", err)
		}
		advertiser, err = discovery.New(discovery.Info{ID: id, Name: store.ServerName(ctx), Version: version, APILevel: api.APILevel, Port: cfg.Port,
			Model: func(ctx context.Context) string { return workers.ThisSystem(ctx).Model }}, log)
		if err != nil {
			log.Warn("local network announcement unavailable", "err", err)
		} else {
			go advertiser.Run(ctx)
		}
	}

	// Off, the checker gets no address, so it never fetches but still says
	// how this server was installed.
	updatesURL := cfg.Updates.URL
	if !cfg.Updates.Enabled {
		updatesURL = ""
	}
	checker := updates.New(updatesURL, version, cfg.Updates.Install)
	// Where the addresses in Activity are, while an admin has it on: from
	// databases on this disk, which are fetched as newer ones come out.
	places := geoip.New(geoip.Options{Settings: store, Dir: filepath.Join(cfg.DataDir, "geoip"), URL: cfg.Places.URL, Version: version, Log: log})
	if err := places.Load(ctx); err != nil {
		log.Warn("where addresses are: could not read its settings", "err", err)
	}
	placesDone := make(chan struct{})
	go func() { defer close(placesDone); places.Run(ctx) }()
	liveSources := livetv.New(queries, store, nil)
	liveSessions := livetv.NewSessions(liveSources, sessions, livetv.SessionOptions{
		Log:          in(logline.LiveTV),
		ShareSources: cfg.LiveTV.ShareSources,
		FFmpeg:       cfg.FFmpeg.FFmpeg, FFprobe: cfg.FFmpeg.FFprobe, Dir: filepath.Join(cfg.Transcode.Dir, playback.SessionsDir, "live"),
		OnEnd: uploadLimiter.Release,
		OnAdmit: func(ctx context.Context, id, quality string) error {
			if netguard.OnLocalNetwork(ctx) {
				return nil
			}
			bps := playback.StepByID(quality).MaxBitrate + 500_000
			_, err := uploadLimiter.Reserve(id, bps+bps/4)
			return err
		},
		OnAdmitDemand: func(_ context.Context, id string, bps int64, remote bool) error {
			if !remote {
				return nil
			}
			_, err := uploadLimiter.Reserve(id, bps)
			return err
		},
		Validate: api.LiveSignIn(authSvc),
		Count:    tracker.CountLive, MinPlay: tracker.MinPlay,
	})
	sessions.SetLiveCache(filepath.Join(cfg.Transcode.Dir, playback.SessionsDir, "live"), liveSessions.StopForStorage)
	liveNow.Store(liveSessions)
	liveDone := make(chan struct{})
	go func() { liveSessions.Run(ctx); close(liveDone) }()
	defer liveSessions.Close()
	recordingLog := logline.In(log, logline.Scope{Part: logline.LiveTV, Area: logline.AreaRecording})
	recordings := dvr.New(queries, store, liveSources, liveSessions, dvr.Options{Scanner: sc, Bus: bus, Watch: watch, Log: recordingLog})
	recordingNow.Store(recordings)
	matcher.SetHints(metadata.ChainHints(links.Hint, recordings.Hint))
	recordingsDone := make(chan struct{})
	go func() { defer close(recordingsDone); recordings.Run(ctx) }()
	defer recordings.Close()
	ads := segments.NewAdDetector(queries, conn, bus, recordingLog, segments.AdOptions{FFmpeg: cfg.FFmpeg.FFmpeg, Candidates: recordings.AdCandidates, Enabled: func(ctx context.Context) bool { v, err := recordings.Settings(ctx); return err == nil && v.FindAds }, Gate: bgwork.Gate{Dir: cfg.DataDir, MinFree: 5 << 30, Busy: func() bool {
		return tracker.Playing() > 0 || len(sessions.Sessions()) > 0 || len(liveSessions.Activity(livetv.Owner{}, true)) > 0 || recordings.Active() > 0
	}}})
	adsDone := make(chan struct{})
	go func() { defer close(adsDone); ads.Run(ctx) }()

	// Listings are off until an admin turns them on; then only the server
	// contacts SiliconDust, about once a day. After each fetch, TMDB
	// pictures and descriptions are matched to them unless the admin's
	// switch is off.
	var listings *guide.Service
	enricher := enrich.New(queries, tmdbClient, enrich.Options{Log: in(logline.LiveTV), On: func(ctx context.Context) bool { return listings.TMDB(ctx) }})
	listings = guide.New(queries, store, liveSources, guide.Options{
		Log: in(logline.LiveTV), ArtDir: filepath.Join(cfg.DataDir, "live-tv-art"), Enrich: enricher.Enrich, Bus: bus,
	})
	liveSources.OnLineup(listings.LineupChanged)
	listings.OnSaved(func(ctx context.Context) {
		if err := recordings.Reconcile(ctx); err != nil {
			log.Warn("recording schedule refresh failed", "err", err)
		}
	})
	listingsDone := make(chan struct{})
	go func() { listings.Run(ctx); close(listingsDone) }()
	guard := netguard.New(cfg.Network.TrustedProxyPrefixes, cfg.Network.AdminPrefixes, cfg.Network.AdminExcluded...)
	remoteAdmin, err := store.Get(ctx, settings.KeyRemoteAdmin, "1")
	if err != nil {
		return fmt.Errorf("read remote admin setting: %w", err)
	}
	guard.SetRemoteAdmin(remoteAdmin != "0")
	if cfg.Network.RemoteAdmin != nil {
		guard.SetRemoteAdmin(*cfg.Network.RemoteAdmin)
	}
	aiDeps, aiWait, err := startAI(aiInputs{ctx: ctx, cfg: cfg, version: version, log: log, conn: conn, queries: queries, settings: store, bus: bus, auth: authSvc, access: limits,
		tmdb: tmdbClient, matcher: matcher, scanner: sc, watch: watch, activity: tracker, lists: listService, integrations: links,
		playback: sessions, playLines: playLines, playOf: playOf, keptLog: kept, prober: prober, subtitles: subtitles, online: online})
	if err != nil {
		return fmt.Errorf("start the AI features: %w", err)
	}
	// New episodes of followed shows go to the browsers that turned
	// notifications on, through their makers' push services, off the
	// request path.
	webPush := api.NewWebPush(api.WebPushOptions{Queries: queries, Settings: store, Access: limits, Log: log})
	webPushDone := make(chan struct{})
	go func() { defer close(webPushDone); webPush.Run(ctx) }()
	// Other machines on the local network convert plays only while the
	// server has a workers key, in its configuration or made by an admin:
	// without one their routes are not there and every play stays here.
	// Whether there is one is kept in memory; nothing of theirs runs until
	// one joins.
	workerKeys, err := workers.NewKeyring(ctx, queries, cfg.Workers.Key)
	if err != nil {
		return fmt.Errorf("workers' keys: %w", err)
	}
	workerKeys.InTransactions(conn)
	libraryFolders := func(ctx context.Context) ([]string, error) {
		rows, err := queries.ListFolders(ctx)
		paths := make([]string, len(rows))
		for i, f := range rows {
			paths[i] = f.Path
		}
		return paths, err
	}
	pool, err := workers.NewServer(ctx, workers.Options{Keys: workerKeys, Queries: queries, Settings: store, Version: version, Log: in(logline.Workers), Folders: libraryFolders, Subtitles: subtitles,
		Placement: workers.Placement(cfg.Workers.Placement), Bus: bus})
	if err != nil {
		return fmt.Errorf("workers: %w", err)
	}
	last.workers = pool
	router, _ := api.New(api.Deps{Version: version, Host: cfg.Updates.Host, Queries: queries, Log: log, Bus: bus, Scanner: sc, Shares: shareSignIns, Matcher: matcher,
		AdaptiveHLS: cfg.Transcode.AdaptiveHLS, Images: imageCache.Handler(), Artwork: customArt, ImagesDir: imageCache.Dir(), Playback: sessions, Subtitles: subtitles, SubtitleChecks: subtitleChecks, OnlineSubtitles: online, Keyframes: keyframes, Sidecars: subtitleFiles, Prober: prober, Auth: authSvc,
		Settings: store, TMDB: tmdbClient, Conn: conn, DataDir: cfg.DataDir, ConfigFile: cfg.File, DefaultHWAccel: cfg.Transcode.HWAccel, DefaultHWDevice: cfg.Transcode.HWDevice,
		Net: guard, RemoteAdminConfig: cfg.Network.RemoteAdmin, TMDBKeyFromConfig: cfg.TMDB.APIKey != "",
		Upload: uploadLimiter,
		HSTS:   cfg.Auth.SecureCookies, Activity: tracker, Discovery: discoveryDep(advertiser), Challenge: bot,
		Cast: api.CastOptions{Enabled: cfg.Cast.Enabled, AppID: cfg.Cast.AppID, URL: cfg.Cast.URL, ReceiverOrigins: cfg.Cast.ReceiverOrigins,
			Host: cfg.Host, Port: cfg.Port},
		LiveTV: liveSources, LiveSessions: liveSessions, Recordings: recordings, Guide: listings, Updates: checker, Integrations: links, Watch: watch, Plex: plexLink, Places: places, Trickplay: thumbs, Trailers: trailerJob, Related: relatedJob, Lists: listService, Ratings: ratingJob, Access: limits, WebPush: webPush, AI: aiDeps, Workers: pool, ServerLog: kept})
	log.Info("network", "trusted_proxies", cfg.Network.TrustedProxies, "admin_networks", cfg.Network.AdminNetworks, "secure_cookies", cfg.Auth.SecureCookies)
	check := "off"
	if p, _, _ := bot.Keys(); p != nil {
		check = p.Name()
	}
	log.Info("sign-in", "challenge", check, "challenge_on", bot.Required(), "challenge_from_config", bot.Fixed, "challenge_disabled", bot.Disabled, "passkeys", authSvc.PasskeysOn())
	log.Info("updates", "enabled", cfg.Updates.Enabled, "url", cfg.Updates.URL, "install", cfg.Updates.Install, "host", cfg.Updates.Host)
	log.Info("where addresses are", "available", cfg.Places.URL != "", "state", places.Status().State, "url", cfg.Places.URL)
	log.Info("lists", "enabled", cfg.Lists.Enabled, "mdblist", listService.MDBList().Configured())
	log.Info("cast", "enabled", cfg.Cast.Enabled, "app_id", cfg.Cast.AppID, "url", cfg.Cast.URL, "receiver_origins", cfg.Cast.ReceiverOrigins)
	router.Handle("/*", webui.Handler())
	sessions.SetPlacer(pool)
	handler := workers.Front(router, guard.Middleware(pool), workerKeys.Any)
	// Stopping, the server forgets its workers first, so its plays' runs
	// on them end at once; lastToClose closes it again, waiting for what
	// it still writes, before the database.
	defer context.AfterFunc(ctx, pool.Close)()
	log.Info("workers", "key", workerKeys.Any(), "key_in_config", cfg.Workers.Key != "", "placement", pool.Placement(), "placement_in_config", pool.PlacementConfigured())

	// Request contexts derive from baseCtx so long-lived responses (the SSE
	// event stream, later HLS sessions) end as soon as shutdown begins instead
	// of holding the server open until the shutdown deadline.
	baseCtx, cancelRequests := context.WithCancel(context.Background())
	defer cancelRequests()
	srv := &http.Server{
		Addr:        net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)),
		Handler:     handler,
		BaseContext: func(net.Listener) context.Context { return baseCtx },
		// What net/http itself reports is an error: a panic in a workers'
		// route, which the API's middleware is not in front of, or a
		// connection it could not accept. Without this it goes through the
		// standard log, which slog writes as information. Whoever opens a
		// connection can have it say something.
		ErrorLog: slog.NewLogLogger(logline.In(log, logline.Scope{Part: logline.Everything, Outside: true, Relayed: true}).Handler(), slog.LevelError),
		// Playback's playlists and segments watch their connection and
		// reset it when their bytes stop reaching the player
		// (internal/api's resetStalledMedia).
		ConnContext: stallreset.WithConn,
		// Only the header read and idle keep-alive connections are bounded.
		// Whole-request/response timeouts would cut off long media streams,
		// so those stay unset; without IdleTimeout an idle connection, and
		// its file handle, was kept until the client closed it.
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	errCh := make(chan error, 1)
	go func() {
		l, err := listen(ctx, cfg.Host, cfg.Port, cfg.DataDir, log)
		if err != nil {
			if ctx.Err() != nil {
				return // stopping before the port was free: the shutdown below runs
			}
			errCh <- err
			close(errCh)
			return
		}
		log.Info("server listening", "addr", l.Addr().String(), "version", version, "data_dir", cfg.DataDir)
		if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	log.Info("shutting down")
	cancelRequests()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	err = srv.Shutdown(shutdownCtx)
	<-checksDone
	if ferr := googleChecks.Flush(shutdownCtx); ferr != nil {
		log.Warn("could not save this month's reCAPTCHA check count", "err", ferr)
	}
	select {
	case <-plexDone:
	case <-shutdownCtx.Done():
		log.Warn("Plex sync did not stop in time")
	}
	// Stop what still runs ffmpeg, so the server leaves none behind.
	select {
	case <-listingsDone:
	case <-shutdownCtx.Done():
		log.Warn("live TV listings did not stop in time")
	}
	select {
	case <-liveDone:
	case <-shutdownCtx.Done():
		log.Warn("live sessions did not stop in time")
	}
	select {
	case <-sessionsDone:
	case <-shutdownCtx.Done():
		log.Warn("playback sessions did not stop in time")
	}
	select {
	case <-thumbsDone:
	case <-shutdownCtx.Done():
		log.Warn("seek thumbnails did not stop in time")
	}
	select {
	case <-recordingsDone:
	case <-shutdownCtx.Done():
		log.Warn("recordings did not stop in time")
	}
	select {
	case <-adsDone:
	case <-shutdownCtx.Done():
		log.Warn("ad detection did not stop in time")
	}
	select {
	case <-listsDone:
	case <-shutdownCtx.Done():
		log.Warn("the list refresh did not stop in time")
	}
	select {
	case <-ratingsDone:
	case <-shutdownCtx.Done():
		log.Warn("the review score fetch did not stop in time")
	}
	select {
	case <-placesDone:
		places.Close()
	case <-shutdownCtx.Done():
		log.Warn("fetching where addresses are did not stop in time")
	}
	select {
	case <-webPushDone:
	case <-shutdownCtx.Done():
		log.Warn("new-episode notifications did not stop in time")
	}
	aiWait(shutdownCtx)
	keyframes.Close()
	subtitleChecks.Close() // it reads through the subtitle cache
	subtitles.Close()
	if advertiser != nil {
		// Let the goodbye go out, so apps drop the server from their list now.
		select {
		case <-advertiser.Done():
		case <-time.After(2 * time.Second):
		}
	}
	return err
}

// loopbackOnly reports whether the listen address is a loopback address.
func loopbackOnly(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// discoveryDep keeps a nil advertiser a nil interface.
func discoveryDep(a *discovery.Advertiser) interface{ Rename(string) } {
	if a == nil {
		return nil
	}
	return a
}

func newLogger(cfg config.LogConfig) *slog.Logger { return newLoggerTo(os.Stdout, cfg) }

func newLoggerTo(out io.Writer, cfg config.LogConfig) *slog.Logger {
	var level slog.Level
	if err := level.UnmarshalText([]byte(cfg.Level)); err != nil {
		level = slog.LevelInfo
	}
	opts := &slog.HandlerOptions{Level: level}
	var h slog.Handler
	if cfg.Format == "json" {
		h = slog.NewJSONHandler(out, opts)
	} else {
		h = slog.NewTextHandler(out, opts)
	}
	return slog.New(h)
}

// loadMediaKey gives the auth service the stored media token key, or makes
// and stores a new one when there is none, as on a first start or after
// restoring a backup (which leaves the key out).
func loadMediaKey(ctx context.Context, store *settings.Store, a *auth.Service) error {
	key, _ := store.Get(ctx, settings.KeyMediaTokenKey, "")
	if a.SetMediaKey(key) == nil {
		return nil
	}
	key = auth.NewMediaKey()
	if err := store.Set(ctx, settings.KeyMediaTokenKey, key); err != nil {
		return fmt.Errorf("store media token key: %w", err)
	}
	return a.SetMediaKey(key)
}
