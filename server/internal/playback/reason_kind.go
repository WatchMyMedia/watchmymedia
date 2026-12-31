package playback

import (
	"slices"
	"strings"
)

// The kinds of reason a play was converted, for counting them. Decide's
// reasons are prose with figures in them ("bitrate 24000 kb/s exceeds the
// client's 8000 kb/s"); each is written in one of a few fixed shapes, which
// ReasonKind reads back.
const (
	ReasonVideoFormat   = "video-format"   // a codec, profile, bit depth or HDR the device can't play
	ReasonResolution    = "resolution"     // larger than the device takes
	ReasonBitrate       = "bitrate"        // more bits a second than the device takes
	ReasonSmaller       = "smaller"        // a quality below the original, chosen or Automatic's
	ReasonAudioFormat   = "audio-format"   // a sound format the device can't play
	ReasonAudioChannels = "audio-channels" // more channels than the device takes
	ReasonAudioTrack    = "audio-track"    // the chosen track needs a remux
	ReasonContainer     = "container"      // a file type the device can't open
	ReasonSubtitles     = "subtitles"      // subtitles burned into the picture
	ReasonSoundSettings = "sound-settings" // Boost dialogue or Reduce loud sounds, and nothing the device lacks
	ReasonOther         = "other"
)

// ReasonKinds are the kinds, in the order statistics list them.
var ReasonKinds = []string{ReasonVideoFormat, ReasonResolution, ReasonBitrate, ReasonSmaller, ReasonAudioFormat,
	ReasonAudioChannels, ReasonAudioTrack, ReasonContainer, ReasonSubtitles, ReasonSoundSettings, ReasonOther}

// reasonShapes match a reason's start (or, with a leading "*", its middle)
// to its kind, first match winning.
var reasonShapes = []struct{ shape, kind string }{
	{"no video stream", ReasonVideoFormat},
	{"client cannot play Dolby Vision", ReasonVideoFormat},
	{"Dolby Vision *is sent as its", ReasonVideoFormat},
	{"*video", ReasonVideoFormat}, // client cannot decode <codec> video
	{"the screen cannot show", ReasonVideoFormat},
	{"*exceeds the client's", ""}, // resolution or bitrate, below
	{"client cannot decode", ReasonAudioFormat},
	{"*audio channels exceed", ReasonAudioChannels},
	{"PCM audio is copied only", ReasonAudioFormat},
	{"TrueHD audio is copied only", ReasonAudioFormat},
	{"*frames can be larger than players take", ReasonAudioFormat},
	{"subtitle burn-in", ReasonSubtitles},
	{"selected audio track requires a remux", ReasonAudioTrack},
	{"audio track * from the person's audio languages", ReasonAudioTrack},
	{"client cannot play the", ReasonContainer},
}

// reasonNotes say what a conversion did, not why there was one: the play
// counts under its other reasons. The person's sound settings are notes
// too, a choice rather than something the device lacks, until they are all
// that converted the play (ReasonKindsOf).
var reasonNotes = []string{
	"audio converted to ",
	dialogueBoosted,
	loudSoundsReduced,
	"loud sounds not reduced",
	"sound settings not applied",
	"the server cannot convert Dolby Vision",
	" failed, so the transcode runs in software",
}

// ReasonKind is the kind of a reason Decide (or a play's start) wrote, ""
// for a note that says how rather than why, and ReasonOther for words it
// doesn't know.
func ReasonKind(reason string) string {
	for _, n := range reasonNotes {
		if strings.Contains(reason, n) {
			return ""
		}
	}
	for _, s := range reasonShapes {
		if !shapeMatches(reason, s.shape) {
			continue
		}
		if s.kind != "" {
			return s.kind
		}
		if strings.HasPrefix(reason, "bitrate ") {
			return ReasonBitrate
		}
		return ReasonResolution
	}
	return ReasonOther
}

// ReasonKindsOf are the kinds of a converted play's reasons, each once. A
// file type or an audio track by itself only has the file repackaged, so
// where nothing else but a sound setting is named, that is what converted
// the play. ReasonOther stands in when no reason says.
func ReasonKindsOf(reasons []string) []string {
	var kinds []string
	explained, setting := false, false
	for _, r := range reasons {
		k := ReasonKind(r)
		if k == "" {
			setting = setting || strings.HasPrefix(r, dialogueBoosted) || strings.HasPrefix(r, loudSoundsReduced)
			continue
		}
		explained = explained || (k != ReasonContainer && k != ReasonAudioTrack)
		if !slices.Contains(kinds, k) {
			kinds = append(kinds, k)
		}
	}
	if setting && !explained {
		kinds = append(kinds, ReasonSoundSettings)
	}
	if len(kinds) == 0 {
		kinds = append(kinds, ReasonOther)
	}
	return kinds
}

// shapeMatches reports whether reason has shape: its words in order, "*"
// standing for any words; a shape starting "*" may match mid-reason.
func shapeMatches(reason, shape string) bool {
	parts := strings.Split(shape, "*")
	if parts[0] != "" && !strings.HasPrefix(reason, parts[0]) {
		return false
	}
	rest := reason[len(parts[0]):]
	for _, p := range parts[1:] {
		i := strings.Index(rest, p)
		if i < 0 {
			return false
		}
		rest = rest[i+len(p):]
	}
	return true
}
