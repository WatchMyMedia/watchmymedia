//go:build unix

package macupdate

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"watchmymedia/server/internal/workers/floor"
)

// ErrNothingToPutBack is PutBack asked for a version the record keeps no
// app for, or by a program other than the one that version replaced.
var ErrNothingToPutBack = errors.New("the installer keeps no app to put back for that version")

// PutBack puts back the app the last install swapped out (Record.Kept),
// for the Mac app, which refused the worker program of the app put in its
// place: the program's signature failed the app's check before it ran it
// or once it had started. It runs from the kept app's own program, so it
// asks only for the version kept, and only as the version that version
// replaced (Kept.From). It holds the installer's lock, takes the installed
// app's path from the record (App then names it), waits with quiesce until
// nothing runs from that app, and swaps the kept app back only while the
// app's name still holds the copy the install put there (swapBack). The
// version is recorded as failed, not_signed with DetailHelper, once, and
// backs off as any failure does; the refused app is removed with the kept
// folder. A put back that fails leaves the record as it was, the failure
// recorded, for the app to ask again.
func (in *Installer) PutBack(ctx context.Context, version string, quiesce Quiesce) error {
	dir, err := Private(in.Dir)
	if err != nil {
		return fmt.Errorf("the installer's folder: %w", err)
	}
	unlock, err := in.waitLock(ctx, dir)
	if err != nil {
		return err
	}
	defer unlock()
	rec := loadRecord(dir)
	k := rec.Kept
	switch {
	case k == nil:
		return fmt.Errorf("%w: it keeps none", ErrNothingToPutBack)
	case !floor.Same(k.Version, version):
		return fmt.Errorf("%w: it keeps the app %s replaced, not %s", ErrNothingToPutBack, k.Version, version)
	case !floor.Same(in.Running, k.From):
		return fmt.Errorf("%w: this program is %s, and %s replaced %s", ErrNothingToPutBack, in.Running, k.Version, k.From)
	}
	if k.App != "" {
		in.App = k.App
	}
	qctx, cancel := context.WithTimeout(ctx, Ceiling)
	_, err = quiesce(qctx)
	cancel()
	if err != nil {
		return fmt.Errorf("the app didn't quit within %s: %w", Ceiling, err)
	}
	parent, err := holdDir(filepath.Dir(in.App))
	if err != nil {
		return fmt.Errorf("the installed app's folder: %w", err)
	}
	defer func() { _ = parent.Close() }()
	base := filepath.Base(in.App)
	if at, _, err := identity(parent, base); err != nil || at != k.In {
		return errors.Join(fmt.Errorf("%s doesn't hold the copy of %s the install put there", in.App, k.Version), err)
	}
	now := in.now()
	if k.Swapping {
		k.Swapping = false
		rec.Succeeded(k.Version, k.At)
	}
	if !k.Failed {
		rec.Failed(k.Version, CodeNotSigned, DetailHelper, "the Mac app refused the worker program of the app installed: it isn't signed as the release is", now)
		k.Failed = true
	}
	if err := in.putBack(dir, parent, base, k); err != nil {
		in.save(dir, &rec)
		return fmt.Errorf("putting back %s: %w", k.From, err)
	}
	in.Log.Warn("the Mac app refused the worker program of the app the last update put in place: the old one is back", "version", k.Version, "back", k.From)
	rec.wentBack(k, in.App, in.now())
	in.drop(dir, &rec)
	return nil
}

// waitLock takes the private folder's lock, waiting while another holds
// it, until ctx ends.
func (in *Installer) waitLock(ctx context.Context, dir string) (unlock func(), err error) {
	for {
		unlock, err := lock(dir)
		if !errors.Is(err, ErrBusy) {
			return unlock, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-in.poll():
		}
	}
}
