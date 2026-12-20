//go:build darwin

package macupdate

import (
	"context"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"testing"
)

// The app's service plist must carry exactly the trust's launch
// constraint, which launchd holds the helper it runs as root to. Each way
// it can be missing or wrong is refused with a detail of its own; a plist
// in binary form, as Xcode may write one, is read alike.
func TestCheckRequiresTheLaunchConstraint(t *testing.T) {
	if testing.Short() {
		t.Skip("runs codesign")
	}
	ctx := context.Background()
	trust := testTrust(newFeedServer(t))
	with := func(c map[string]string) string { return constraintXML(c) }
	changed := func(k, v string) map[string]string {
		c := maps.Clone(testConstraint)
		if v == "" {
			delete(c, k)
		} else {
			c[k] = v
		}
		return c
	}
	for _, tc := range []struct {
		name    string
		service func(t *testing.T, app string)
		ok      bool
	}{
		{"the release's", func(t *testing.T, app string) { writeService(t, app, testID, with(testConstraint)) }, true},
		{"in binary", func(t *testing.T, app string) {
			writeService(t, app, testID, with(testConstraint))
			sh(t, plutil, "-convert", "binary1", filepath.Join(app, ServicePlist(testID)))
		}, true},
		{"no plist", func(*testing.T, string) {}, false},
		{"a plist of another name", func(t *testing.T, app string) { writeService(t, app, "media.watchmy.other", with(testConstraint)) }, false},
		{"no constraint", func(t *testing.T, app string) { writeService(t, app, testID, "") }, false},
		{"an empty one", func(t *testing.T, app string) { writeService(t, app, testID, "<key>SpawnConstraint</key><dict/>") }, false},
		{"another team", func(t *testing.T, app string) {
			writeService(t, app, testID, with(changed("team-identifier", "ZYXWV98765")))
		}, false},
		{"another signing identifier", func(t *testing.T, app string) {
			writeService(t, app, testID, with(changed("signing-identifier", "media.watchmy.WatchMyMedia.ffmpeg")))
		}, false},
		{"no team, as an ad hoc build's", func(t *testing.T, app string) {
			writeService(t, app, testID, with(changed("team-identifier", "")))
		}, false},
		{"no signing identifier", func(t *testing.T, app string) {
			writeService(t, app, testID, with(changed("signing-identifier", "")))
		}, false},
		{"more than the two", func(t *testing.T, app string) {
			writeService(t, app, testID, with(changed("launch-type", "1")))
		}, false},
		{"the two in an $or", func(t *testing.T, app string) {
			writeService(t, app, testID, `<key>SpawnConstraint</key><dict><key>$or</key><array><dict>`+
				`<key>team-identifier</key><string>ABCDE12345</string><key>signing-identifier</key><string>watchmymedia</string>`+
				`</dict></array></dict>`)
		}, false},
		{"a team that isn't a string", func(t *testing.T, app string) {
			writeService(t, app, testID, `<key>SpawnConstraint</key><dict><key>team-identifier</key><array><string>ABCDE12345</string></array>`+
				`<key>signing-identifier</key><string>watchmymedia</string></dict>`)
		}, false},
		{"a link to the release's", func(t *testing.T, app string) {
			writeService(t, app, "elsewhere", with(testConstraint))
			if err := os.Symlink("elsewhere.worker.plist", filepath.Join(app, ServicePlist(testID))); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"a folder", func(t *testing.T, app string) {
			if err := os.MkdirAll(filepath.Join(app, ServicePlist(testID)), 0o755); err != nil {
				t.Fatal(err)
			}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := makeAppWith(t, t.TempDir(), testID, "3.3.1", func(app string) { tc.service(t, app) })
			err := (Mac{}).Check(ctx, app, trust, "3.3.1")
			if tc.ok {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			if CodeOf(err) != CodeNotSigned || DetailOf(err) != DetailLaunchConstraint {
				t.Errorf("%v (detail %q)", err, DetailOf(err))
			}
		})
	}

	// A trust with no constraint takes no plist: it never skips the check.
	app := makeApp(t, t.TempDir(), testID, "3.3.1")
	none := trust
	none.Constraint = nil
	if err := (Mac{}).Check(ctx, app, none, "3.3.1"); DetailOf(err) != DetailLaunchConstraint {
		t.Errorf("no constraint required: %v", err)
	}
	empty := makeAppWith(t, t.TempDir(), testID, "3.3.1", func(app string) {
		writeService(t, app, testID, "<key>SpawnConstraint</key><dict/>")
	})
	if err := (Mac{}).Check(ctx, empty, none, "3.3.1"); DetailOf(err) != DetailLaunchConstraint {
		t.Errorf("an empty constraint where none is required: %v", err)
	}
	// The app's signature seals the plist: one changed after signing is
	// refused by codesign before it is read.
	writeService(t, app, testID, with(changed("team-identifier", "ZYXWV98765")))
	if err := (Mac{}).Check(ctx, app, trust, "3.3.1"); CodeOf(err) != CodeNotSigned || DetailOf(err) != "" {
		t.Errorf("a plist changed after signing: %v (detail %q)", err, DetailOf(err))
	}
}

// A release whose app lacks the constraint, or names another team or
// helper, is refused before anything is drained or swapped, and the
// installed app is left as it was.
func TestAReleaseWithoutTheLaunchConstraintIsNotInstalled(t *testing.T) {
	if testing.Short() {
		t.Skip("mounts disk images")
	}
	for name, entries := range map[string]string{
		"none":                       "",
		"another team":               constraintXML(map[string]string{"team-identifier": "ZYXWV98765", "signing-identifier": "watchmymedia"}),
		"another signing identifier": constraintXML(map[string]string{"team-identifier": "ABCDE12345", "signing-identifier": "media.watchmy.other"}),
	} {
		t.Run(name, func(t *testing.T) {
			fs := newFeedServer(t)
			fs.add(release{version: "3.3.1", body: makeImageWith(t, testID, "3.3.1", func(app string) { writeService(t, app, testID, entries) })})
			root := t.TempDir()
			app := makeApp(t, root, testID, "3.3.0")
			in := &Installer{App: app, Dir: filepath.Join(root, "update"), Running: "3.3.0",
				Trust: testTrust(fs), Fetch: fs.fetcher(), Sys: Mac{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
			var told Progress
			in.Progress = func(p Progress) { told = p }
			err := in.Install(context.Background(), "3.3.1", func(context.Context) (func(), error) {
				t.Error("drained for an app that can't be installed")
				return func() {}, nil
			})
			if CodeOf(err) != CodeNotSigned || DetailOf(err) != DetailLaunchConstraint {
				t.Errorf("%v (detail %q)", err, DetailOf(err))
			}
			if v := versionOf(t, app); v != "3.3.0" {
				t.Errorf("installed %s", v)
			}
			sh(t, "codesign", "--verify", "--deep", "--strict", app)
			if told.State != StateFailed || told.Error != CodeNotSigned || told.Detail != DetailLaunchConstraint {
				t.Errorf("the status says %+v", told)
			}
		})
	}
}

// constraintGone is Mac with what the app swapped in holds replaced,
// between the swap and the check after it, by another app's of the same
// version, signed and whole but with no launch constraint, as another
// process of the installer's account could: the folder stays the one
// swapped in.
type constraintGone struct {
	Mac
	t          *testing.T
	app, other string
	swaps      int
}

func (c *constraintGone) Swap(from *os.File, name string, to *os.File, toName string) error {
	if err := c.Mac.Swap(from, name, to, toName); err != nil {
		return err
	}
	if c.swaps++; c.swaps == 1 {
		contents := filepath.Join(c.app, "Contents")
		if err := os.Rename(contents, filepath.Join(filepath.Dir(c.other), "swapped-in")); err != nil {
			c.t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(c.other, "Contents"), contents); err != nil {
			c.t.Fatal(err)
		}
	}
	return nil
}

// The app is checked again where it is installed, constraint and all, and
// the old app is put back when it fails.
func TestTheLaunchConstraintIsCheckedInPlace(t *testing.T) {
	if testing.Short() {
		t.Skip("mounts disk images")
	}
	fs := newFeedServer(t)
	fs.add(release{version: "3.3.1", body: makeImage(t, testID, "3.3.1")})
	root := t.TempDir()
	app := makeApp(t, root, testID, "3.3.0")
	other := makeAppWith(t, filepath.Join(root, "other"), testID, "3.3.1", func(app string) { writeService(t, app, testID, "") })
	sys := &constraintGone{t: t, app: app, other: other}
	in := &Installer{App: app, Dir: filepath.Join(root, "update"), Running: "3.3.0",
		Trust: testTrust(fs), Fetch: fs.fetcher(), Sys: sys, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	err := in.Install(context.Background(), "3.3.1", func(context.Context) (func(), error) { return func() {}, nil })
	if CodeOf(err) != CodeNotSigned || DetailOf(err) != DetailLaunchConstraint {
		t.Errorf("%v (detail %q)", err, DetailOf(err))
	}
	if sys.swaps != 2 {
		t.Errorf("%d swaps: the new app wasn't swapped in and back out", sys.swaps)
	}
	if v := versionOf(t, app); v != "3.3.0" {
		t.Errorf("installed %s", v)
	}
	sh(t, "codesign", "--verify", "--deep", "--strict", app)
}
