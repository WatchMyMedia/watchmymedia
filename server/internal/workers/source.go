package workers

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The worker's ffmpeg reads a run's library file from the server through a
// source: an HTTP server on the loopback interface that holds the run's
// token, so the token is never in ffmpeg's arguments, and reads the file
// from the server in blocks. ffmpeg seeks while it opens a file (an MKV's
// index at its end, an MP4's moov, the run's start) and reads on from
// there: a block crosses the network once, a few of the latest are kept,
// and while ffmpeg reads on, the blocks after it are read ahead, in one
// request for several, as far as Blocks.Ahead. A seek reads just the block
// it lands in, so a run starts without waiting for what it may never read.

// Blocks is how a source reads the file: Size bytes a block, at most Ahead
// blocks read ahead of a reader reading on, and Keep blocks kept.
type Blocks struct {
	Size        int64
	Ahead, Keep int
}

// defaultBlocks keeps 16 MB for each run that is converting, and reads up
// to 8 MB ahead.
var defaultBlocks = Blocks{Size: 1 << 20, Ahead: 8, Keep: 16}

// remoteFile is a file on the server, read in blocks.
type remoteFile struct {
	ctx    context.Context // the run's: reads end with it
	client *http.Client
	url    string
	token  string
	blocks Blocks
	size   int64

	mu    sync.Mutex
	cache map[int64]*block
	used  []int64 // the cached blocks, the latest last

	// requests and bytes count what was asked of the server, and asked
	// what ffmpeg asked of the source.
	requests, bytes, asked atomic.Int64
}

// block is a block being read or read.
type block struct {
	ready chan struct{}
	data  []byte
	err   error
}

// openRemote reads the file's first block, which says how big it is.
func openRemote(ctx context.Context, client *http.Client, url, token string, b Blocks) (*remoteFile, error) {
	b.Size = cmp.Or(b.Size, defaultBlocks.Size)
	b.Keep = max(b.Keep, 1+b.Ahead)
	f := &remoteFile{ctx: ctx, client: client, url: url, token: token, blocks: b, cache: map[int64]*block{}}
	first := &block{ready: make(chan struct{})}
	size, err := f.fetch(0, b.Size-1, func(r io.Reader, n int64) error { return fill(first, r, n) })
	close(first.ready)
	if err != nil {
		return nil, err
	}
	f.size = size
	f.cache[0], f.used = first, []int64{0}
	return f, nil
}

// get is block i, waiting for it as long as ctx lasts, with as many
// blocks after it as window read ahead.
func (f *remoteFile) get(ctx context.Context, i int64, window int) ([]byte, error) {
	f.mu.Lock()
	f.readLocked(i, i)
	// Read ahead once less than half the window is: a request for several
	// blocks, not one for each block read.
	end := min(i+int64(window), f.blocks.count(f.size)-1)
	from := i + 1
	for from <= end && f.cache[from] != nil {
		from++
	}
	if from <= end && from-i <= int64(window+1)/2 {
		f.readLocked(from, end)
	}
	b := f.cache[i]
	f.touchLocked(i)
	f.evictLocked()
	f.mu.Unlock()
	select {
	case <-b.ready:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if b.err != nil {
		f.mu.Lock()
		if f.cache[i] == b { // read it again next time
			delete(f.cache, i)
			f.used = deleteValue(f.used, i)
		}
		f.mu.Unlock()
		return nil, b.err
	}
	return b.data, nil
}

// count is how many blocks a file of size bytes is.
func (b Blocks) count(size int64) int64 { return (size + b.Size - 1) / b.Size }

// readLocked starts reading the blocks from first to last that are not
// cached, each run of them in one request.
func (f *remoteFile) readLocked(first, last int64) {
	for i := first; i <= last; {
		if f.cache[i] != nil {
			i++
			continue
		}
		var span []*block
		from := i
		for ; i <= last && f.cache[i] == nil; i++ {
			b := &block{ready: make(chan struct{})}
			f.cache[i] = b
			f.used = append(f.used, i)
			span = append(span, b)
		}
		go f.readSpan(from, span)
	}
}

// readSpan reads blocks from first on, in one request.
func (f *remoteFile) readSpan(first int64, span []*block) {
	from := first * f.blocks.Size
	to := min(from+int64(len(span))*f.blocks.Size, f.size) - 1
	done := 0
	_, err := f.fetch(from, to, func(r io.Reader, n int64) error {
		for ; done < len(span) && n > 0; done++ {
			size := min(n, f.blocks.Size)
			if err := fill(span[done], r, size); err != nil {
				return err
			}
			close(span[done].ready)
			n -= size
		}
		return nil
	})
	if err == nil && done < len(span) {
		err = errors.New("the run's file: the server sent less of it")
	}
	for ; done < len(span); done++ {
		span[done].err = err
		close(span[done].ready)
	}
}

// fill reads n bytes of r into b.
func fill(b *block, r io.Reader, n int64) error {
	b.data = make([]byte, n)
	_, err := io.ReadFull(r, b.data)
	return err
}

// touchLocked makes block i the latest used.
func (f *remoteFile) touchLocked(i int64) {
	if _, ok := f.cache[i]; ok {
		f.used = append(deleteValue(f.used, i), i)
	}
}

// evictLocked forgets the least recently used blocks past Keep; whoever
// reads one still has it.
func (f *remoteFile) evictLocked() {
	for len(f.used) > f.blocks.Keep {
		delete(f.cache, f.used[0])
		f.used = f.used[1:]
	}
}

func deleteValue(s []int64, v int64) []int64 {
	for k, x := range s {
		if x == v {
			return append(s[:k], s[k+1:]...)
		}
	}
	return s
}

// fetch asks the server for bytes from to to, and hands the reply's body
// and length to body; it returns the file's size.
func (f *remoteFile) fetch(from, to int64, body func(io.Reader, int64) error) (int64, error) {
	req, err := http.NewRequestWithContext(f.ctx, http.MethodGet, f.url, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+f.token)
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", from, to))
	f.requests.Add(1)
	res, err := f.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusPartialContent {
		return 0, fmt.Errorf("the run's file: %w", replyError(res))
	}
	start, end, size, ok := contentRange(res.Header.Get("Content-Range"))
	if !ok || start != from || end > to || res.ContentLength != end-start+1 {
		return 0, errors.New("the run's file: the server sent another part of it")
	}
	f.bytes.Add(res.ContentLength)
	return size, body(res.Body, res.ContentLength)
}

// contentRange reads "bytes 0-99/1234".
func contentRange(h string) (start, end, size int64, ok bool) {
	h, ok = strings.CutPrefix(h, "bytes ")
	span, total, ok2 := strings.Cut(h, "/")
	a, b, ok3 := strings.Cut(span, "-")
	if !ok || !ok2 || !ok3 {
		return 0, 0, 0, false
	}
	var errs [3]error
	start, errs[0] = strconv.ParseInt(a, 10, 64)
	end, errs[1] = strconv.ParseInt(b, 10, 64)
	size, errs[2] = strconv.ParseInt(total, 10, 64)
	return start, end, size, errors.Join(errs[:]...) == nil && start <= end && end < size
}

// cursor reads a remoteFile from where it was last moved to, for one of
// ffmpeg's requests: ffmpeg's inputs (the file, and again for picture
// subtitles) each read on from where they last asked. last is the block
// it read last, and window how many after it are read ahead: it doubles
// while blocks are read in order, and is 0 after a seek.
type cursor struct {
	f      *remoteFile
	ctx    context.Context
	off    int64
	last   int64
	window int
}

func (c *cursor) Read(p []byte) (int, error) {
	if c.off >= c.f.size {
		return 0, io.EOF
	}
	i := c.off / c.f.blocks.Size
	switch i {
	case c.last:
	case c.last + 1:
		c.window = min(max(1, 2*c.window), c.f.blocks.Ahead)
	default:
		c.window = 0
	}
	c.last = i
	data, err := c.f.get(c.ctx, i, c.window)
	if err != nil {
		return 0, err
	}
	at := c.off - i*c.f.blocks.Size
	if at >= int64(len(data)) { // the server sent less than the file's size said
		return 0, io.ErrUnexpectedEOF
	}
	n := copy(p, data[at:])
	c.off += int64(n)
	return n, nil
}

func (c *cursor) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		offset += c.off
	case io.SeekEnd:
		offset += c.f.size
	}
	if offset < 0 {
		return 0, errors.New("seek before the start")
	}
	c.off = offset
	return offset, nil
}

// source is the loopback server ffmpeg reads a run's library file from.
type source struct {
	file *remoteFile
	srv  *http.Server
	// URL is the file's address for ffmpeg. Its random path keeps another
	// user's processes from guessing it.
	URL string
}

// openSource opens the file at url, which token authorizes, for ffmpeg as
// a file with extension ext.
func openSource(ctx context.Context, client *http.Client, url, token, ext string, b Blocks) (*source, error) {
	f, err := openRemote(ctx, client, url, token, b)
	if err != nil {
		return nil, err
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	secret := make([]byte, 16)
	_, _ = rand.Read(secret)
	path := "/" + hex.EncodeToString(secret) + "/source" + ext
	s := &source{file: f, URL: "http://" + ln.Addr().String() + path}
	s.srv = &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
			http.NotFound(w, r)
			return
		}
		f.asked.Add(1)
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeContent(w, r, "", time.Time{}, &cursor{f: f, ctx: r.Context(), last: -2})
	})}
	go func() { _ = s.srv.Serve(ln) }()
	return s, nil
}

// Close stops serving the file.
func (s *source) Close() { _ = s.srv.Close() }
