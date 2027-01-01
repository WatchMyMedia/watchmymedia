package subcheck

import (
	"cmp"
	"context"
	"iter"
	"slices"
	"strconv"
	"strings"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/probe"
	"watchmymedia/server/internal/subsync"
)

// What a subtitle can be compared with, best first.
const (
	byText     = "text"     // a text track inside the file
	byDownload = "download" // a download that is an exact match
	byPicture  = "picture"  // when a picture track puts its pictures up
)

// maxPictures bounds the picture tracks whose times are read for one file: a
// disc can hold thirty, one for each language, all timed alike.
const maxPictures = 8

// maxAsked bounds the references of one kind a subtitle is compared with: a
// film can carry its lines in thirty languages, all timed alike.
const maxAsked = 3

// reference is something known to fit the file, and when its lines start.
type reference struct {
	kind   string
	starts []int64
}

// whole is the stretch of the file a reference speaks for: all of it.
func (r reference) whole(durationMs int64) []subsync.Span {
	if n := len(r.starts); n > 0 {
		durationMs = max(durationMs, r.starts[n-1]+1)
	}
	return []subsync.Span{{From: 0, To: durationMs}}
}

// maxUnlike is how many times more lines one of a subtitle and a reference
// may have than the other for the reference to say that the subtitle is of
// another film. With more between them one holds the film's talk and the
// other its signs or its foreign lines, which are never at the same times.
const maxUnlike = 2

// source is a reference that hasn't been opened yet. known says it was, and
// that its lines could be read.
type source struct {
	id     string
	read   func(context.Context) ([]int64, error)
	starts []int64
	opened bool
	known  bool
}

// references are what a file's subtitles can be compared with now, without
// reading the file.
type references struct {
	kinds [3]struct {
		kind    string
		sources []*source
	}
	// text and pictures are the file's own tracks that could be references
	// and haven't been read out of it, each in the format it is being read
	// in now, if it is.
	text, pictures []playback.Track
}

// references finds a file's references. Tracks that only translate foreign
// lines are left out: they have too few to say anything.
func (s *Service) references(f File, downloads []db.DownloadedSubtitle) *references {
	r := &references{}
	r.kinds[0].kind, r.kinds[1].kind, r.kinds[2].kind = byText, byDownload, byPicture
	own := func(kind int, t probe.SubtitleStream, unread *[]playback.Track, formats ...string) {
		format, ok := s.subs.Extracted(f.ID, f.Path, t.Index, formats...)
		if !ok {
			if format, ok = s.subs.Underway(f.ID, t.Index, formats...); !ok {
				format = formats[0]
			}
			*unread = append(*unread, playback.Track{Index: t.Index, Format: format})
			return
		}
		r.kinds[kind].sources = append(r.kinds[kind].sources, &source{id: "s" + strconv.Itoa(t.Index), read: func(ctx context.Context) ([]int64, error) {
			data, err := s.subs.Embedded(ctx, f.ID, f.Path, t.Index, format)
			if err != nil {
				return nil, err
			}
			return playback.CueStarts(data, format), nil
		}})
	}
	for _, t := range f.Subtitles {
		if !t.Forced && !t.Image && probe.SubtitleKind(t.Codec) == probe.SubtitleText {
			own(0, t, &r.text, "webvtt", "ass")
		}
	}
	for _, d := range downloads {
		if d.HashMatch == 1 && d.Forced == 0 {
			r.kinds[1].sources = append(r.kinds[1].sources, &source{id: Download(d).Key, read: func(ctx context.Context) ([]int64, error) {
				return s.starts(ctx, Download(d).File)
			}})
		}
	}
	for _, t := range pictureTracks(f.Subtitles) {
		own(2, t, &r.pictures, playback.TimesFormat)
	}
	return r
}

// pictureTracks are the picture tracks whose times can be a reference: PGS
// and DVB. A DVD's (VobSub) came a third of a second late on both of the
// films measured, too few to say by how much others would, so a subtitle put
// in step with one could be made worse.
func pictureTracks(streams []probe.SubtitleStream) []probe.SubtitleStream {
	var out []probe.SubtitleStream
	for _, t := range streams {
		if !t.Forced && (t.Codec == "hdmv_pgs_subtitle" || t.Codec == "dvb_subtitle") && len(out) < maxPictures {
			out = append(out, t)
		}
	}
	return out
}

// PictureTracks are a file's picture tracks as playback.Subtitles.Prepare
// takes them, for a read of the file that is made anyway to note their
// times. There are none while the server doesn't fix timing.
func (s *Service) PictureTracks(ctx context.Context, info *probe.MediaInfo) []playback.Track {
	if info == nil || !s.On(ctx) {
		return nil
	}
	var out []playback.Track
	for _, t := range pictureTracks(info.Subtitles) {
		out = append(out, playback.Track{Index: t.Index, Format: playback.TimesFormat})
	}
	return out
}

// ids names the references there are, or only those whose lines were read.
func (r *references) ids(read bool) []string {
	var out []string
	for _, k := range r.kinds {
		for _, src := range k.sources {
			if src.known || !read {
				out = append(out, src.id)
			}
		}
	}
	return out
}

// newer reports whether there is a reference that isn't in tried, a list of
// ids as a check that wasn't sure keeps.
func (r *references) newer(tried string) bool {
	had := strings.Split(tried, ",")
	return slices.ContainsFunc(r.ids(false), func(id string) bool { return !slices.Contains(had, id) })
}

// each gives the references to try for a subtitle of so many lines, a few of
// each kind. Of the file's text tracks the ones with the most lines come
// first: a track that only translates signs has few, though it draws each of
// them many times over (subsync.Firsts). Of its picture tracks it is the ones
// whose pictures come nearest to the subtitle's lines in number: others put
// up more than one for a line, or hold only part of them. Each is read once,
// however many subtitles are compared with it; one that can't be read is
// passed over.
func (r *references) each(ctx context.Context, lines int) iter.Seq[reference] {
	return func(yield func(reference) bool) {
		for _, k := range r.kinds {
			var have []*source
			for _, src := range k.sources {
				src.open(ctx)
				if len(src.starts) > 0 {
					have = append(have, src)
				}
			}
			slices.SortStableFunc(have, func(a, b *source) int {
				if k.kind == byPicture {
					return cmp.Compare(apart(len(a.starts), lines), apart(len(b.starts), lines))
				}
				return len(b.starts) - len(a.starts)
			})
			for _, src := range have[:min(len(have), maxAsked)] {
				if !yield(reference{kind: k.kind, starts: src.starts}) {
					return
				}
			}
		}
	}
}

// open reads a reference's lines, the first time. A failure is left for the
// next check to try again: the subtitle cache can be busy.
func (src *source) open(ctx context.Context) {
	if src.opened {
		return
	}
	starts, err := src.read(ctx)
	src.starts, src.known, src.opened = subsync.Firsts(starts), err == nil, ctx.Err() == nil
}

// apart is how many times larger one count is than the other.
func apart(a, b int) float64 {
	return float64(max(a, b)) / float64(cmp.Or(min(a, b), 1))
}
