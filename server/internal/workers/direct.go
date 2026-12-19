package workers

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"watchmymedia/server/internal/config"
	"watchmymedia/server/internal/library"
)

// A worker that has a play's library file itself, at the same path or one
// its WATCHMYMEDIA_WORKER_PATHS maps, reads it there rather than through
// the server. Before it reads a library folder's files itself, it proves
// it has the same files: the server names a file, its size, a nonce and a
// few short ranges at random offsets, and the worker returns the SHA-256
// of the nonce and those ranges as it reads them. The verdict holds for
// the folder while the worker stays joined; a worker whose copy then turns
// out different (another size) has the folder checked again. A worker
// that can't read the file, or proves wrong, reads it through the server,
// which the play doesn't notice.

// directOrder offers a run its library file to read itself.
type directOrder struct {
	// Path is the file on the server, Size its size, and Folder the
	// library folder it is in.
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Folder string `json:"folder"`
	// Nonce and Ranges, when set, ask the worker to prove it has the file
	// (proofOf) before reading the folder's files itself.
	Nonce  []byte      `json:"nonce,omitempty"`
	Ranges []byteRange `json:"ranges,omitempty"`
}

type byteRange struct {
	Offset int64 `json:"offset"`
	Length int64 `json:"length"`
}

// directReport is what a worker says of a file it was offered: its proof,
// or why it reads the file through the server.
type directReport struct {
	Proof []byte `json:"proof,omitempty"`
	Why   string `json:"why,omitempty"`
}

// directReply says whether the worker reads the file itself.
type directReply struct {
	Direct bool `json:"direct"`
}

// The ranges of a challenge: how many, and how long each is at most.
const (
	challengeRanges = 3
	challengeLength = 4 << 10
)

// rootsEvery is how long the library's folders, read for the verdicts'
// folders, are kept before they are read again.
const rootsEvery = time.Minute

// FolderRead is how a worker reads a library folder's files.
type FolderRead struct {
	Folder string
	// Direct is set when it reads them itself; otherwise Why says why it
	// reads them through the server.
	Direct bool
	Why    string
}

// folderOf is the library folder path is in: the longest of the library's
// folders it is under, else its own folder. The library's folders are
// read at most once a rootsEvery.
func (s *Server) folderOf(ctx context.Context, path string) string {
	s.rootsMu.Lock()
	defer s.rootsMu.Unlock()
	if s.folders != nil && time.Since(s.rootsAt) >= rootsEvery {
		if roots, err := s.folders(ctx); err == nil {
			s.roots, s.rootsAt = roots, time.Now()
		} else {
			s.log.Warn("library folders not read for workers", "err", err)
		}
	}
	best := ""
	for _, root := range s.roots {
		if _, ok := library.Below(root, path); ok && len(root) > len(best) {
			best = root
		}
	}
	if best == "" {
		return filepath.Dir(path)
	}
	return best
}

// within reports whether path is dir or under it, on a server of any
// system.
func within(path, dir string) bool {
	dir = strings.TrimRight(dir, `/\`)
	if !strings.HasPrefix(path, dir) {
		return false
	}
	rest := path[len(dir):]
	return rest == "" || rest[0] == '/' || rest[0] == '\\'
}

// offerDirect fills in each start order's offer of its library file: a
// challenge for a folder the worker hasn't proved it has, nothing for one
// it reads through the server. It runs as the orders are sent, outside
// the run's start.
func (s *Server) offerDirect(ctx context.Context, wk *worker, o *orders) {
	for i := range o.Start {
		st := &o.Start[i]
		s.mu.Lock()
		j := s.jobs[st.Job]
		s.mu.Unlock()
		if j == nil || j.source == "" {
			continue
		}
		info, err := os.Stat(j.source)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		offer := &directOrder{Path: j.source, Size: info.Size(), Folder: s.folderOf(ctx, j.source)}
		s.mu.Lock()
		if len(wk.folders) >= maxFolders {
			clear(wk.folders)
		}
		wk.folders[j.session] = offer.Folder
		read, known := wk.reads[offer.Folder]
		s.mu.Unlock()
		switch {
		case known && !read.Direct:
			continue
		case !known:
			offer.Nonce = make([]byte, 16)
			_, _ = rand.Read(offer.Nonce)
			offer.Ranges = challenge(offer.Size)
		}
		j.mu.Lock()
		j.direct = offer
		j.mu.Unlock()
		st.Direct = offer
	}
}

// challenge is challengeRanges ranges at random offsets in a file of size
// bytes.
func challenge(size int64) []byteRange {
	length := min(size, challengeLength)
	out := make([]byteRange, 0, challengeRanges)
	for range challengeRanges {
		off := int64(0)
		if size > length {
			n, _ := rand.Int(rand.Reader, big.NewInt(size-length+1))
			off = n.Int64()
		}
		out = append(out, byteRange{Offset: off, Length: length})
	}
	return out
}

// errNotAChallenge is a challenge the server doesn't make.
var errNotAChallenge = errors.New("not a challenge")

// proofOf is the SHA-256 of nonce and the ranges of f, a file of size
// bytes. It answers only a challenge as the server makes one: exactly
// challengeRanges ranges inside the file, each as long as it can be up to
// challengeLength, so a server can't have a worker read more of a file, or
// another part of it, than proving it has the file takes.
func proofOf(f io.ReaderAt, size int64, nonce []byte, ranges []byteRange) ([]byte, error) {
	if len(ranges) != challengeRanges {
		return nil, fmt.Errorf("%w: the wrong number of ranges", errNotAChallenge)
	}
	h := sha256.New()
	h.Write(nonce)
	for _, r := range ranges {
		if r.Length != min(size, challengeLength) || r.Offset < 0 || r.Offset > size-r.Length {
			return nil, fmt.Errorf("%w: a range of another length, or outside the file", errNotAChallenge)
		}
		if _, err := io.Copy(h, io.NewSectionReader(f, r.Offset, r.Length)); err != nil {
			return nil, err
		}
	}
	return h.Sum(nil), nil
}

// direct takes a worker's word on the file it was offered: its proof,
// which the server checks against its own file, or why it reads the file
// through the server.
func (s *Server) direct(w http.ResponseWriter, r *http.Request) {
	j := s.jobFor(w, r)
	if j == nil {
		return
	}
	defer j.requests.Done()
	var rep directReport
	if !readJSON(w, r, maxReport, &rep) {
		return
	}
	j.mu.Lock()
	offer := j.direct
	j.mu.Unlock()
	if offer == nil {
		http.Error(w, "the run was offered no file", http.StatusConflict)
		return
	}
	read := FolderRead{Folder: offer.Folder, Why: rep.Why}
	switch {
	case rep.Proof != nil && offer.Nonce != nil:
		want, err := s.proofHere(offer)
		read.Direct = err == nil && subtle.ConstantTimeCompare(want, rep.Proof) == 1
		if !read.Direct {
			read.Why = "its copy differs from the server's"
		}
	case read.Why == "":
		read.Why = "it gave no reason"
	}
	s.mu.Lock()
	before, known := j.w.reads[offer.Folder]
	switch {
	case read.Direct || offer.Nonce != nil:
		j.w.reads[offer.Folder] = read
	case known && before.Direct:
		// A folder it proved it has, and a file there it doesn't: it is
		// checked again.
		delete(j.w.reads, offer.Folder)
	}
	s.mu.Unlock()
	if read.Direct != before.Direct || !known {
		s.log.Info("worker reads a library folder", "worker", j.w.Name(), "session", j.session, "folder", offer.Folder, "direct", read.Direct, "why", read.Why)
	}
	_ = writeJSON(w, directReply{Direct: read.Direct})
}

// proofHere is the proof the server's own file gives.
func (s *Server) proofHere(offer *directOrder) ([]byte, error) {
	f, err := os.Open(offer.Path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return proofOf(f, offer.Size, offer.Nonce, offer.Ranges)
}

// folderReads are how wk reads each folder it was offered, by folder.
func folderReads(wk *worker) []FolderRead {
	out := make([]FolderRead, 0, len(wk.reads))
	for _, r := range wk.reads {
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b FolderRead) int { return strings.Compare(a.Folder, b.Folder) })
	return out
}

// mapPath is where a file on the server, at path, is on this worker: under
// the folder a mapping names for the server's folder it is in, else at the
// same path.
func mapPath(maps []config.PathMap, path string) string {
	var m config.PathMap
	for _, c := range maps {
		if within(path, c.Server) && len(c.Server) > len(m.Server) {
			m = c
		}
	}
	if m.Server == "" {
		return path
	}
	rest := strings.TrimLeft(path[len(strings.TrimRight(m.Server, `/\`)):], `/\`)
	if strings.Contains(m.Server, `\`) || (len(m.Server) > 1 && m.Server[1] == ':') {
		rest = strings.ReplaceAll(rest, `\`, "/") // a Windows server's path
	}
	if rest == "" {
		return filepath.Clean(m.Worker)
	}
	return filepath.Join(m.Worker, filepath.FromSlash(rest))
}

// The reasons a worker reads a play's file through the server, one for
// each refusal, which the server lists for the admin.
const (
	whyThroughServer = "it is set to read every file through the server"
	whyOutside       = "the server named a file outside the folder it offered"
	whyNotProved     = "it hasn't proved it has that folder"
	whyNoFile        = "it has no such file"
	whyNotAllowed    = "it may not read the file"
	whyNotAFile      = "what is there isn't a file"
	whyOtherSize     = "its file is of another size"
	whyNotAChallenge = "the server's challenge isn't one it answers"
	whyUnreadable    = "its file can't be read"
)

// readDirect is the run's library file on this worker, when it may read
// it itself: it has the file the server offered, of its size, and has
// proved it has the folder's files when asked. "" reads it through the
// server.
//
// It opens a file the server names only to answer the server's
// challenge, which tells the server nothing of a file it didn't have
// (proofOf), and hands ffmpeg only a file in a folder this worker maps
// (WATCHMYMEDIA_WORKER_PATHS) or proved it has since it joined: a server
// that offers any other file without a challenge is turned down, so it
// can't have the worker convert, and send it, a file of the worker's own.
func (c *Client) readDirect(ctx context.Context, o startOrder) string {
	offer := o.Direct
	if offer == nil {
		return ""
	}
	path := mapPath(c.cfg.Paths, offer.Path)
	rep := directReport{}
	var f *os.File
	var info os.FileInfo
	var err error
	switch {
	case c.cfg.ThroughServer:
		rep.Why = whyThroughServer
	case !inFolder(offer.Path, offer.Folder) || !filepath.IsAbs(path):
		rep.Why = whyOutside
	case offer.Nonce == nil && !mapped(c.cfg.Paths, offer.Path) && !c.provedFolder(offer.Folder, false):
		rep.Why = whyNotProved
	default:
		// Looked at before it is opened, so a pipe or a device is never
		// opened.
		if info, err = os.Stat(path); err == nil && info.Mode().IsRegular() {
			f, err = os.Open(path) //nolint:gosec // G304: a file in the folder the server offered, checked above
		}
		var opened os.FileInfo
		if err == nil && f != nil {
			defer func() { _ = f.Close() }()
			if opened, err = f.Stat(); err == nil && !os.SameFile(info, opened) {
				err = os.ErrNotExist // replaced as it was opened
			}
		}
		rep.Why = whyNotOpened(err, info)
	}
	switch {
	case rep.Why != "":
	case info.Size() != offer.Size:
		rep.Why = whyOtherSize
	case offer.Nonce == nil:
		return path // a folder it maps or proved it has
	default:
		if rep.Proof, err = proofOf(f, info.Size(), offer.Nonce, offer.Ranges); err != nil {
			rep.Why = whyUnreadable
			if errors.Is(err, errNotAChallenge) {
				rep.Why = whyNotAChallenge
			}
			rep.Proof = nil
		}
	}
	body, _ := json.Marshal(rep)
	res, err := c.call(ctx, o, http.MethodPost, "direct", bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return ""
	}
	defer func() { _ = res.Body.Close() }()
	var reply directReply
	if json.NewDecoder(io.LimitReader(res.Body, maxReport)).Decode(&reply) != nil || !reply.Direct || rep.Proof == nil {
		c.log.Info("worker reads a play's file through the server", "folder", offer.Folder, "why", cmpOr(rep.Why, "its copy differs"))
		return ""
	}
	c.provedFolder(offer.Folder, true)
	return path
}

// whyNotOpened is why a file looked at as info, with err, can't be read
// directly, "" when it can.
func whyNotOpened(err error, info os.FileInfo) string {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return whyNoFile
	case errors.Is(err, os.ErrPermission):
		return whyNotAllowed
	case err != nil:
		return whyUnreadable
	case !info.Mode().IsRegular():
		return whyNotAFile
	}
	return ""
}

// provedFolder reports whether the worker proved it has the server's
// folder since it joined, and with add notes that it has. A new join
// forgets them, as the server does.
func (c *Client) provedFolder(folder string, add bool) bool {
	token := ""
	if t := c.token.Load(); t != nil {
		token = *t
	}
	c.provenMu.Lock()
	defer c.provenMu.Unlock()
	if c.provenFor != token {
		c.provenFor, c.provenFolders = token, nil
	}
	if add {
		if c.provenFolders == nil || len(c.provenFolders) >= maxFolders {
			c.provenFolders = map[string]bool{}
		}
		c.provenFolders[folder] = true
	}
	return c.provenFolders[folder]
}

// mapped reports whether the server's path is under a folder maps names.
func mapped(maps []config.PathMap, path string) bool {
	return slices.ContainsFunc(maps, func(m config.PathMap) bool { return within(path, m.Server) })
}

// inFolder reports whether the server's path names a file in folder, on a
// server of any system: both whole paths, the file under the folder, and
// no step back up between them.
func inFolder(path, folder string) bool {
	whole := func(p string) bool {
		return strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\\`) ||
			(len(p) > 2 && p[1] == ':' && (p[2] == '\\' || p[2] == '/'))
	}
	if !whole(path) || !whole(folder) || len(path) <= len(strings.TrimRight(folder, `/\`)) || !within(path, folder) {
		return false
	}
	for _, step := range strings.FieldsFunc(path, func(r rune) bool { return r == '/' || r == '\\' }) {
		if step == "." || step == ".." {
			return false
		}
	}
	return true
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
