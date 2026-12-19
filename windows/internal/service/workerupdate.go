package service

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"

	"watchmymedia/windows/internal/release"
)

// The worker's service updates with no one there: its program writes
// update.json, {"version": "3.3.1"}, in its folder when its server runs
// another version, as a worker only converts on its server's. A scheduled
// task installs that version as SYSTEM (-service worker-update), since the
// installer needs an administrator and WinSparkle asks first. The service
// writes an event when the program asks, which starts the task; the task
// also looks every 15 minutes, in case it missed one.
const (
	UpdateFile   = "update.json"
	UpdateTask   = `\WatchMyMedia\Worker update`
	UpdateSource = "WatchMyMedia worker"
	UpdateEvent  = 100
	// updateRetry is how long a version that couldn't be installed waits to
	// be tried again.
	updateRetry = time.Hour
)

// UpdateArgs follow the tray app's path in the task's command line.
var UpdateArgs = []string{"-no-browser", "-service", "worker-update"}

// An Updater installs the version the worker's program asks for, once.
type Updater struct {
	// Dir is the worker service's folder, with update.json.
	Dir string
	// Installed is the version installed here.
	Installed string
	// Work is a folder only SYSTEM and Administrators may write: the
	// installer waits there, checked, until it runs, and tried.json says
	// what was last tried.
	Work string
	// Get downloads and checks the installer of exactly a version
	// (release.Fetcher.Get).
	Get func(ctx context.Context, version, dir string) (release.Release, string, error)
	// Run starts the installer, which stops this app to replace it, so it
	// doesn't wait for it.
	Run func(file, args string) error
	Now func() time.Time
	Log func(line string)
}

// Once installs the version update.json names, if it isn't installed and
// wasn't tried within the hour. A version that isn't released for Windows,
// fails to download, or isn't signed for that version by WatchMyMedia
// installs nothing; why goes to the log, and the worker still says it
// needs an update.
func (u Updater) Once(ctx context.Context) error {
	b, err := os.ReadFile(filepath.Join(u.Dir, UpdateFile))
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil
	case err != nil:
		return u.fail(fmt.Errorf("couldn't read what the worker asked for: %w", err))
	}
	var asked struct {
		Version string `json:"version"`
	}
	if err = json.Unmarshal(b, &asked); err != nil || !release.Valid(asked.Version) {
		return u.fail(fmt.Errorf("the worker asked for %q, which isn't a version", asked.Version))
	}
	v := strings.TrimPrefix(asked.Version, "v")
	if v == strings.TrimPrefix(strings.TrimSpace(u.Installed), "v") {
		return nil
	}
	now := u.Now()
	type tried struct {
		Version string    `json:"version"`
		At      time.Time `json:"at"`
	}
	record := filepath.Join(u.Work, "tried.json")
	var last tried
	if b, err := os.ReadFile(record); err == nil && json.Unmarshal(b, &last) == nil && last.Version == v && now.Sub(last.At) < updateRetry {
		return nil
	}
	b, _ = json.Marshal(tried{v, now})
	if err = os.WriteFile(record, b, 0o600); err != nil {
		return u.fail(err)
	}
	// Installers from earlier tries; one still running stays.
	if old, _ := filepath.Glob(filepath.Join(u.Work, "*.exe")); len(old) > 0 {
		for _, f := range old {
			_ = os.Remove(f)
		}
	}
	r, file, err := u.Get(ctx, v, u.Work)
	if err != nil {
		return u.fail(fmt.Errorf("WatchMyMedia %s, which the worker's server runs, isn't installed: %w", v, err))
	}
	u.Log("Installing WatchMyMedia " + v + ", which the worker's server runs, in place of " + cmp.Or(u.Installed, "this version"))
	if err = u.Run(file, r.Arguments); err != nil {
		return u.fail(fmt.Errorf("the installer for %s didn't start: %w", v, err))
	}
	return nil
}

func (u Updater) fail(err error) error {
	u.Log(err.Error())
	return err
}

// UpdateTaskXML is the scheduled task that runs exe -service worker-update
// as SYSTEM, when the worker's service writes its event and every 15
// minutes, as Task Scheduler reads it: UTF-16 with a byte order mark.
func UpdateTaskXML(exe string) []byte {
	type repetition struct {
		Interval          string
		StopAtDurationEnd bool
	}
	type task struct {
		XMLName      xml.Name `xml:"http://schemas.microsoft.com/windows/2004/02/mit/task Task"`
		Version      string   `xml:"version,attr"`
		Registration struct {
			Author      string
			Description string
			URI         string
		} `xml:"RegistrationInfo"`
		Triggers struct {
			Event struct {
				Enabled      bool
				Subscription string
			} `xml:"EventTrigger"`
			Time struct {
				Repetition    repetition
				StartBoundary string
				Enabled       bool
			} `xml:"TimeTrigger"`
		}
		Principal struct {
			ID       string `xml:"id,attr"`
			UserID   string `xml:"UserId"`
			RunLevel string
		} `xml:"Principals>Principal"`
		Settings struct {
			MultipleInstancesPolicy    string
			DisallowStartIfOnBatteries bool
			StopIfGoingOnBatteries     bool
			StartWhenAvailable         bool
			AllowStartOnDemand         bool
			Enabled                    bool
			ExecutionTimeLimit         string
		}
		Actions struct {
			Context string `xml:",attr"`
			Exec    struct {
				Command   string
				Arguments string
			}
		}
	}
	var t task
	t.Version = "1.4"
	t.Registration.Author = "WatchMyMedia"
	t.Registration.Description = "Installs the version of WatchMyMedia that the worker's server runs, when the worker asks for it."
	t.Registration.URI = UpdateTask
	t.Triggers.Event.Enabled = true
	t.Triggers.Event.Subscription = fmt.Sprintf(`<QueryList><Query Id="0" Path="Application"><Select Path="Application">*[System[Provider[@Name='%s'] and EventID=%d]]</Select></Query></QueryList>`, UpdateSource, UpdateEvent)
	t.Triggers.Time.Repetition = repetition{Interval: "PT15M"}
	t.Triggers.Time.StartBoundary = "2026-01-01T00:00:00"
	t.Triggers.Time.Enabled = true
	t.Principal.ID, t.Principal.UserID, t.Principal.RunLevel = "System", "S-1-5-18", "HighestAvailable"
	t.Settings.MultipleInstancesPolicy = "IgnoreNew"
	t.Settings.StartWhenAvailable, t.Settings.AllowStartOnDemand, t.Settings.Enabled = true, true, true
	t.Settings.ExecutionTimeLimit = "PT1H"
	t.Actions.Context = "System"
	t.Actions.Exec.Command = exe
	t.Actions.Exec.Arguments = strings.Join(UpdateArgs, " ")
	b, err := xml.MarshalIndent(t, "", "  ")
	if err != nil {
		panic(err) // the types above always marshal
	}
	text := []rune(`<?xml version="1.0" encoding="UTF-16"?>` + "\n" + string(b) + "\n")
	var out bytes.Buffer
	out.Write([]byte{0xff, 0xfe})
	for _, c := range utf16.Encode(text) {
		out.Write([]byte{byte(c), byte(c >> 8)})
	}
	return out.Bytes()
}
