package playback

import (
	"strings"
	"testing"
)

func TestOneVariant(t *testing.T) {
	t.Parallel()
	got := string(OneVariant{Media: "index.m3u8", Bandwidth: 4_000_000, Codecs: "avc1.640028,mp4a.40.2", Width: 1920, Height: 1080,
		Audio: true, AudioLanguage: "fr", NoClosedCaptions: true}.Playlist())
	want := "#EXTM3U\n#EXT-X-VERSION:7\n" +
		`#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="audio",NAME="Main",LANGUAGE="fr",DEFAULT=YES,AUTOSELECT=YES` + "\n" +
		`#EXT-X-STREAM-INF:BANDWIDTH=4000000,CODECS="avc1.640028,mp4a.40.2",RESOLUTION=1920x1080,AUDIO="audio",CLOSED-CAPTIONS=NONE` + "\n" +
		"index.m3u8\n"
	if got != want {
		t.Errorf("master:\n%s\nwant:\n%s", got, want)
	}
	// A Live TV channel: the language unknown, copied video that may carry
	// the broadcast's captions, no rate known.
	got = string(OneVariant{Media: "live.m3u8", Audio: true}.Playlist())
	want = "#EXTM3U\n#EXT-X-VERSION:7\n" +
		`#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="audio",NAME="Main",LANGUAGE="und",DEFAULT=YES,AUTOSELECT=YES` + "\n" +
		`#EXT-X-STREAM-INF:BANDWIDTH=1,AUDIO="audio"` + "\nlive.m3u8\n"
	if got != want {
		t.Errorf("live master:\n%s\nwant:\n%s", got, want)
	}
	if got := string(OneVariant{Media: "index.m3u8", Bandwidth: 9, NoClosedCaptions: true}.Playlist()); strings.Contains(got, "TYPE=AUDIO") || strings.Contains(got, "AUDIO=") {
		t.Errorf("silent master declares audio:\n%s", got)
	}
	// A Spanish channel whose video carries its captions.
	got = string(OneVariant{Media: "live.m3u8", Bandwidth: 8_000_000, Audio: true, AudioLanguage: "es", CC1: true, CaptionsLanguage: "es", NoClosedCaptions: true}.Playlist())
	want = "#EXTM3U\n#EXT-X-VERSION:7\n" +
		`#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="audio",NAME="Main",LANGUAGE="es",DEFAULT=YES,AUTOSELECT=YES` + "\n" +
		`#EXT-X-MEDIA:TYPE=CLOSED-CAPTIONS,GROUP-ID="cc",NAME="Spanish",LANGUAGE="es",DEFAULT=NO,AUTOSELECT=YES,INSTREAM-ID="CC1"` + "\n" +
		`#EXT-X-STREAM-INF:BANDWIDTH=8000000,AUDIO="audio",CLOSED-CAPTIONS="cc"` + "\nlive.m3u8\n"
	if got != want {
		t.Errorf("captioned master:\n%s\nwant:\n%s", got, want)
	}
}

// Captions in a language the broadcast doesn't name are named so, with no
// LANGUAGE rather than an undetermined one.
func TestCC1Rendition(t *testing.T) {
	t.Parallel()
	for language, want := range map[string]string{
		"en":  `#EXT-X-MEDIA:TYPE=CLOSED-CAPTIONS,GROUP-ID="cc",NAME="English",LANGUAGE="en",DEFAULT=NO,AUTOSELECT=YES,INSTREAM-ID="CC1"`,
		"lat": `#EXT-X-MEDIA:TYPE=CLOSED-CAPTIONS,GROUP-ID="cc",NAME="Captions",LANGUAGE="lat",DEFAULT=NO,AUTOSELECT=YES,INSTREAM-ID="CC1"`,
		"und": `#EXT-X-MEDIA:TYPE=CLOSED-CAPTIONS,GROUP-ID="cc",NAME="Captions",DEFAULT=NO,AUTOSELECT=YES,INSTREAM-ID="CC1"`,
		"":    `#EXT-X-MEDIA:TYPE=CLOSED-CAPTIONS,GROUP-ID="cc",NAME="Captions",DEFAULT=NO,AUTOSELECT=YES,INSTREAM-ID="CC1"`,
	} {
		if got := CC1Rendition(language); got != want+"\n" {
			t.Errorf("CC1Rendition(%q) = %s, want %s", language, got, want)
		}
	}
}

func TestAudioLanguage(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"eng": "en", "fre": "fr", "spa": "es", "en": "en", "": "und", "und": "und", "  ": "und", "lat": "lat", "QAA": "qaa", "e1": "und", "english": "und"} {
		if got := AudioLanguage(in); got != want {
			t.Errorf("AudioLanguage(%q) = %q, want %q", in, got, want)
		}
	}
}

// The options Apple's apps get change only their masters: with neither
// set, a master is what it was.
func TestVODMasterDeclaredAudio(t *testing.T) {
	t.Parallel()
	spec := Spec{Video: VideoPlan{Width: 1280, Height: 720}}
	subs := []VODSubtitle{{ID: "s2", Name: "English", Language: "en"}}
	plain := string((&vodState{spec: spec, opts: VODOptions{Bandwidth: 3_000_000, Codecs: "avc1.64001f,mp4a.40.2", Subtitles: subs}}).Master())
	want := "#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-INDEPENDENT-SEGMENTS\n" +
		`#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID="subs",NAME="English",LANGUAGE="en",DEFAULT=NO,AUTOSELECT=YES,FORCED=NO,URI="sub-s2.m3u8"` + "\n" +
		`#EXT-X-STREAM-INF:BANDWIDTH=3000000,CODECS="avc1.64001f,mp4a.40.2",RESOLUTION=1280x720,SUBTITLES="subs"` + "\n" + VODMedia + "\n"
	if plain != want {
		t.Errorf("master without the options:\n%s\nwant:\n%s", plain, want)
	}
	apple := string((&vodState{spec: spec, opts: VODOptions{Bandwidth: 3_000_000, Codecs: "avc1.64001f,mp4a.40.2", Subtitles: subs, DeclaredAudio: "de", NoClosedCaptions: true}}).Master())
	if !strings.Contains(apple, `#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="audio",NAME="Main",LANGUAGE="de",DEFAULT=YES,AUTOSELECT=YES`+"\n") ||
		!strings.Contains(apple, `RESOLUTION=1280x720,AUDIO="audio",SUBTITLES="subs",CLOSED-CAPTIONS=NONE`+"\n") {
		t.Errorf("master for Apple's apps:\n%s", apple)
	}
	// Separate audio keeps its own rendition and takes the declared
	// language when the track names none.
	sep := string((&vodState{spec: spec, opts: VODOptions{SeparateAudio: true, AudioChannels: 2, DeclaredAudio: "und"}}).Master())
	if strings.Count(sep, "TYPE=AUDIO") != 1 || !strings.Contains(sep, `NAME="Audio",LANGUAGE="und",CHANNELS="2"`) {
		t.Errorf("separate audio:\n%s", sep)
	}
}
