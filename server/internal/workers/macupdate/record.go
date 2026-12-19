package macupdate

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// recordName is the record's file in the private folder.
const recordName = "record.json"

// Record is what the installer keeps between tries, in its private folder:
// the version it last tried, how many tries in a row failed, the last
// failure's code and when it tries again, and the download it checked.
type Record struct {
	Version   string    `json:"version,omitempty"`
	Tries     int       `json:"tries,omitempty"`
	LastError string    `json:"lastError,omitempty"`
	Detail    string    `json:"detail,omitempty"`
	LastTry   time.Time `json:"lastTry,omitzero"`
	NextTry   time.Time `json:"nextTry,omitzero"`
	// Verified is the download whose signature was checked: it is used
	// again, never fetched again, and checked again before each use.
	Verified *Verified `json:"verified,omitempty"`
}

// Verified is a download the feed's key signed.
type Verified struct {
	Version   string `json:"version"`
	File      string `json:"file"`
	Length    int64  `json:"length"`
	Signature []byte `json:"signature"`
}

// Due reports whether a try may start at now.
func (r *Record) Due(now time.Time) bool { return !now.Before(r.NextTry) }

// Failed counts a failed try of version at now, and puts the next one off:
// an hour after the first failure in a row, doubling to a day.
func (r *Record) Failed(version, code, detail string, now time.Time) {
	r.Version, r.LastError, r.Detail, r.LastTry = version, code, detail, now
	r.Tries++
	r.NextTry = now.Add(backoff(r.Tries))
}

// Succeeded forgets the failures and the download, which is installed.
func (r *Record) Succeeded(version string, now time.Time) {
	*r = Record{Version: version, LastTry: now}
}

// backoff is how long to wait after the tries'th failure in a row.
func backoff(tries int) time.Duration {
	wait := firstWait
	for i := 1; i < tries && wait < mostWait; i++ {
		wait *= 2
	}
	return min(wait, mostWait)
}

// Progress is what the record says of a version while nothing runs: the
// last try's failure and when it tries again, or nothing.
func (r *Record) Progress(version string) Progress {
	p := Progress{Version: version}
	if r.LastError != "" {
		at := r.NextTry.UTC().Truncate(time.Second)
		p.State, p.Error, p.RetryAt = StateFailed, r.LastError, &at
	}
	return p
}

// maxRecord is the most of the record file read.
const maxRecord = 64 << 10

// loadRecord reads the record in dir; one that isn't there or can't be read
// is a new one. dir is the private folder, which only the installer writes.
func loadRecord(dir string) Record {
	var r Record
	f, err := openNoFollow(filepath.Join(dir, recordName))
	if err != nil {
		return r
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxRecord))
	if err != nil || json.Unmarshal(b, &r) != nil {
		return Record{}
	}
	return r
}

// save writes the record whole, through a file made new beside it.
func (r *Record) save(dir string) error {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, recordName+".tmp")
	if err := os.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f, err := createNew(tmp)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, recordName))
}
