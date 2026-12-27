package geoip

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"watchmymedia/server/internal/settings"
)

// The two databases: one says where an address is, the other whose network
// it is on.
const (
	kindTown     = "city"
	kindProvider = "asn"
)

// kinds is both, in the order they are fetched: the town one last, so a
// lookup is ready when both are there.
var kinds = []string{kindProvider, kindTown}

// maxMindLasts is how long a database of MaxMind's may be used without
// MaxMind having said that it is still the newest: its terms give that long
// to destroy one a newer has replaced.
const maxMindLasts = 30 * 24 * time.Hour

// kept is what is in place, as the settings hold it.
type kept struct {
	Files []file `json:"files,omitempty"`
	// CheckedAt is when a newer one was last asked for, and Error why that
	// failed; empty when it didn't.
	CheckedAt time.Time `json:"checkedAt,omitzero"`
	Error     string    `json:"error,omitempty"`
}

// file is one database in the folder.
type file struct {
	Source string `json:"source"`
	Kind   string `json:"kind"`
	// Name is its name in the folder, which has its checksum in it: a newer
	// one is another file, so none is ever written over while it is open,
	// which Windows refuses.
	Name string `json:"name"`
	Size int64  `json:"size"`
	// Packed is the checksum DB-IP's list gave the file it came in, and
	// Modified when MaxMind last changed its own: what tells a newer one.
	Packed   string    `json:"packed,omitempty"`
	Modified time.Time `json:"modified,omitzero"`
	// Current is when its source last said that it is the newest.
	Current time.Time `json:"current"`
}

// openFile is a file in place, open to be read.
type openFile struct {
	file
	*database
	src    *os.File
	unread sync.Once
}

// pair is the databases that answer, both from one source, which is the one
// credited; provider is nil when its file is missing.
type pair struct{ town, provider *openFile }

// find is the file of a kind from a source; nil when there is none.
func (k *kept) find(source, kind string) *file {
	i := slices.IndexFunc(k.Files, func(f file) bool { return f.Source == source && f.Kind == kind })
	if i < 0 {
		return nil
	}
	return &k.Files[i]
}

// expired reports whether a file is MaxMind's and past its time.
func (s *Service) expired(f file) bool {
	return f.Source == SourceMaxMind && s.now().Sub(f.Current) >= maxMindLasts
}

// settle makes the folder, the open databases and the settings agree with
// what is turned on: a file whose place is taken or gone is closed and
// deleted, and one that is new is opened and used. work is held.
func (s *Service) settle(ctx context.Context) error {
	s.mu.RLock()
	on, source, k := s.on, s.sourceLocked(), kept{CheckedAt: s.CheckedAt, Error: s.Error}
	files := map[string]*openFile{}
	var barred []string // what may not be kept, whatever else goes wrong
	for _, f := range s.Files {
		switch {
		case !on, f.Source == SourceMaxMind && s.key == "":
			barred = append(barred, f.Name)
		case s.expired(f):
			barred = append(barred, f.Name)
			s.opts.Log.Info("deleting a database of MaxMind's that could not be replaced in time", "database", f.Kind, "current_at", f.Current)
		case s.open[f.Name] != nil:
			files[f.Name] = &openFile{file: f, database: s.open[f.Name].database, src: s.open[f.Name].src}
		default:
			db, src, err := openPath(filepath.Join(s.opts.Dir, f.Name), f.Kind)
			if err != nil {
				s.opts.Log.Warn("could not open a database of where addresses are; it is fetched again", "database", f.Kind, "err", err)
				continue
			}
			files[f.Name] = &openFile{file: f, database: db, src: src}
		}
	}
	if !on {
		k = kept{}
	}
	s.mu.RUnlock()

	// The other source's go once there is a whole set from the one chosen,
	// and answer until then.
	using := pairOf(files, source)
	if using != nil && using.provider != nil {
		for name, f := range files {
			if f.Source != source {
				delete(files, name)
			}
		}
	} else if using == nil {
		using = pairOf(files, other(source))
	}
	for _, f := range files {
		k.Files = append(k.Files, f.file)
	}
	slices.SortFunc(k.Files, func(a, b file) int { return strings.Compare(a.Name, b.Name) })

	s.mu.Lock()
	for name, f := range s.open {
		if files[name] == nil || files[name].src != f.src {
			_ = f.src.Close()
		}
	}
	s.kept, s.open, s.using = k, files, using
	s.near.Clear()
	s.mu.Unlock()

	stored := ""
	if !k.CheckedAt.IsZero() || k.Error != "" || len(k.Files) > 0 {
		b, err := json.Marshal(k)
		if err != nil {
			return err
		}
		stored = string(b)
	}
	// A server that is stopping stores it too: the files are there already.
	err := s.opts.Settings.Set(context.WithoutCancel(ctx), settings.KeyPlacesDatabases, stored)
	if err != nil && on {
		// The settings go on naming the files before these, which are the
		// ones a restart opens. They stay until this is stored.
		for _, name := range barred {
			if gone := os.Remove(filepath.Join(s.opts.Dir, name)); !errors.Is(gone, fs.ErrNotExist) {
				err = errors.Join(err, gone)
			}
		}
		return err
	}
	return errors.Join(err, s.sweep(files))
}

func other(source string) string {
	if source == SourceDBIP {
		return SourceMaxMind
	}
	return SourceDBIP
}

// pairOf is a source's databases among files; nil without a town one.
func pairOf(files map[string]*openFile, source string) *pair {
	var p pair
	for _, f := range files {
		switch {
		case f.Source != source:
		case f.Kind == kindTown:
			p.town = f
		case f.Kind == kindProvider:
			p.provider = f
		}
	}
	if p.town == nil {
		return nil
	}
	return &p
}

var errOtherKind = errors.New("it is a database of something else")

// openPath opens a database that must be of a kind.
func openPath(path, kind string) (*database, *os.File, error) {
	src, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	var db *database
	info, err := src.Stat()
	if err == nil {
		db, err = openDatabase(src, info.Size())
	}
	// DB-IP's are DBIP-City-Lite and DBIP-ASN-Lite, MaxMind's GeoLite2-City
	// and GeoLite2-ASN.
	if err == nil && !strings.Contains(strings.ToLower(db.what), "-"+kind) {
		err = errOtherKind
	}
	if err != nil {
		_ = src.Close()
		return nil, nil, err
	}
	return db, src, nil
}

// sweep deletes every file in the folder but those: databases that were
// replaced or have no place any more, and downloads that were cut short.
// With none to keep the folder goes too.
func (s *Service) sweep(keep map[string]*openFile) error {
	if len(keep) == 0 {
		return os.RemoveAll(s.opts.Dir)
	}
	entries, err := os.ReadDir(s.opts.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	for _, e := range entries {
		if keep[e.Name()] == nil {
			err = errors.Join(err, os.RemoveAll(filepath.Join(s.opts.Dir, e.Name())))
		}
	}
	return err
}
