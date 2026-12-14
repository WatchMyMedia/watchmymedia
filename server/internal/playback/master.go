package playback

import (
	"cmp"
	"fmt"
	"strings"
)

// Apple's players (AVFoundation) can offer English subtitles they
// transcribe from the speech themselves. They do so
// only for a multivariant playlist, never for a bare media playlist, and
// only when the audio is English or undetermined, which they read from the
// master's AUDIO rendition, not from the media. A master that says nothing
// about closed captions also gets a "CC" option invented for it, made the
// default in the subtitles group, though the stream carries none. So the
// apps for those players are given masters that name the audio's language
// and say CLOSED-CAPTIONS=NONE where nothing carries captions: VOD masters
// with VODOptions.DeclaredAudio and NoClosedCaptions, and a OneVariant
// around an event session's or a Live TV session's media playlist. Other
// players get the playlists they always had.

// UndeterminedLanguage is the BCP 47 tag for audio whose language is not
// known: Apple's players transcribe it as they would English.
const UndeterminedLanguage = "und"

// declaredAudioGroup is the audio rendition group a master names for audio
// carried in its variant's own segments.
const declaredAudioGroup = "audio"

// writeDeclaredAudio writes the AUDIO rendition for audio muxed into the
// variant: no URI, so players read it from the variant's segments.
func writeDeclaredAudio(b *strings.Builder, language string) {
	if language == "" {
		language = UndeterminedLanguage
	}
	fmt.Fprintf(b, "#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=%q,NAME=\"Main\",LANGUAGE=%q,DEFAULT=YES,AUTOSELECT=YES\n", declaredAudioGroup, language)
}

// CaptionsGroup is the CLOSED-CAPTIONS group a master names for CEA-608
// captions carried in its video.
const CaptionsGroup = "cc"

// CC1Rendition is the CLOSED-CAPTIONS rendition for CEA-608 captions on
// the video's first caption channel, CC1, in BCP 47 language ("" names
// none). A variant that carries them says CLOSED-CAPTIONS="cc". Not the
// default, but selectable on its own: Apple's players then show them when
// the viewer's own settings ask for captions.
func CC1Rendition(language string) string {
	name := cmp.Or(LanguageName(language), "Captions")
	lang := ""
	if language != "" && language != UndeterminedLanguage {
		lang = fmt.Sprintf(",LANGUAGE=%q", language)
	}
	return fmt.Sprintf("#EXT-X-MEDIA:TYPE=CLOSED-CAPTIONS,GROUP-ID=%q,NAME=%q%s,DEFAULT=NO,AUTOSELECT=YES,INSTREAM-ID=\"CC1\"\n", CaptionsGroup, name, lang)
}

// OneVariant is a multivariant playlist with one variant: the media
// playlist Media, beside it.
type OneVariant struct {
	Media string
	// Bandwidth is the variant's peak bit rate; HLS requires one.
	Bandwidth int64
	// Codecs is the variant's CODECS, or "" to leave it out (the player
	// reads the segments).
	Codecs        string
	Width, Height int
	// Audio says the media carries sound, which is declared as an AUDIO
	// rendition in AudioLanguage (BCP 47; "" declares it undetermined).
	Audio         bool
	AudioLanguage string
	// NoClosedCaptions says CLOSED-CAPTIONS=NONE: the video carries none.
	// Leave it false for video that may carry broadcast captions, which
	// players then find in it.
	NoClosedCaptions bool
	// CC1 declares the CEA-608 captions the video carries on CC1, in
	// CaptionsLanguage (BCP 47, "" for one not known). It wins over
	// NoClosedCaptions.
	CC1              bool
	CaptionsLanguage string
}

// Playlist is the master's text.
func (o OneVariant) Playlist() []byte {
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:7\n")
	if o.Audio {
		writeDeclaredAudio(&b, o.AudioLanguage)
	}
	if o.CC1 {
		b.WriteString(CC1Rendition(o.CaptionsLanguage))
	}
	fmt.Fprintf(&b, "#EXT-X-STREAM-INF:BANDWIDTH=%d", max(o.Bandwidth, 1))
	if o.Codecs != "" {
		fmt.Fprintf(&b, ",CODECS=%q", o.Codecs)
	}
	if o.Width > 0 && o.Height > 0 {
		fmt.Fprintf(&b, ",RESOLUTION=%dx%d", o.Width, o.Height)
	}
	if o.Audio {
		fmt.Fprintf(&b, ",AUDIO=%q", declaredAudioGroup)
	}
	switch {
	case o.CC1:
		fmt.Fprintf(&b, ",CLOSED-CAPTIONS=%q", CaptionsGroup)
	case o.NoClosedCaptions:
		b.WriteString(",CLOSED-CAPTIONS=NONE")
	}
	b.WriteString("\n" + o.Media + "\n")
	return []byte(b.String())
}
