package playback

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"watchmymedia/server/internal/ffexec"
	"watchmymedia/server/internal/probe"
)

// What a converted track is encoded at.
const (
	// dolbyBitrate is E-AC-3's and AC-3's: a common rate for 5.1 Dolby
	// Digital Plus, and AC-3's ceiling (ffmpeg writes 640k when asked for more).
	dolbyBitrate = 640_000
	// aacChannelBitrate is AAC's per channel above stereo: 384 kbps for 5.1.
	aacChannelBitrate = 64_000
	// surroundFloor is the smallest video cap a play gets converted
	// surround at. A lower quality pick is for a slow link and keeps stereo.
	surroundFloor = 4_000_000
	// maxDolbyChannels: ffmpeg's E-AC-3 and AC-3 encoders stop at 5.1.
	maxDolbyChannels = 6
	// maxAACChannels: AAC is sent at 5.1 at most, as before.
	maxAACChannels = 6
	// maxFLACChannels: what the players' FLAC decoders take.
	maxFLACChannels = 8
)

// lossless says whether a is lossless: TrueHD, MLP, FLAC, ALAC, PCM, the
// other lossless codecs ffmpeg names, and DTS-HD Master Audio (ffprobe's
// "DTS-HD MA" profile, also "DTS-HD MA + DTS:X").
func lossless(a probe.AudioStream) bool {
	switch {
	case strings.HasPrefix(a.Codec, "pcm_"):
		return true
	case a.Codec == "dts":
		return strings.HasPrefix(a.Profile, "DTS-HD MA")
	}
	switch a.Codec {
	case "truehd", "mlp", "flac", "alac", "wavpack", "tta", "ape":
		return true
	}
	return false
}

// audioTarget is what a track that can't be copied is converted to,
// in this order:
//
//  1. FLAC, for a lossless source, when the video is copied, the play has
//     no rate cap and FLAC isn't ruled out (a download, or the person's
//     sound settings, which change the sound), and the result keeps every
//     channel or at least six of them: the source's own audio.
//  2. E-AC-3 (or AC-3 where only that is listed), for more than two
//     channels, when the play may spend the rate and the device takes six
//     channels as the format: what a receiver on HDMI or ARC takes as a
//     bitstream.
//  3. AAC, within the channels the output takes as PCM, stereo below the
//     surround floor.
//
// The plan keeps a's index. Its Bitrate is the encoder's rate, or for FLAC
// an estimate.
func audioTarget(a probe.AudioStream, p Profile, videoCopied, noFLAC bool) AudioPlan {
	n := a.Channels
	if n <= 0 {
		n = 2
	}
	pcmMax := p.MaxAudioChannels
	if p.MaxPcmChannels > 0 && (pcmMax == 0 || p.MaxPcmChannels < pcmMax) {
		pcmMax = p.MaxPcmChannels
	}
	within := func(limit, most int) int {
		c := min(n, most)
		if limit > 0 {
			c = min(c, limit)
		}
		return c
	}
	plan := AudioPlan{Index: a.Index, sourceRate: a.SampleRate}
	if lossless(a) && has(p.AudioCodecs, "flac") && videoCopied && p.MaxBitrate == 0 && !noFLAC {
		if c := within(pcmMax, maxFLACChannels); c == n || c >= 6 {
			plan.Codec, plan.Channels = "flac", c
			plan.Bitrate = flacBitrate(a, c)
			return plan
		}
	}
	roomy := p.MaxBitrate == 0 || p.MaxBitrate >= surroundFloor
	bitMax := p.MaxAudioChannels
	if n > 2 && roomy && (bitMax == 0 || bitMax >= 6) {
		for _, codec := range []string{"eac3", "ac3"} {
			if has(p.AudioCodecs, codec) {
				plan.Codec, plan.Channels, plan.Bitrate = codec, within(bitMax, maxDolbyChannels), dolbyBitrate
				return plan
			}
		}
	}
	plan.Codec, plan.Channels = "aac", within(pcmMax, maxAACChannels)
	if !roomy {
		plan.Channels = min(plan.Channels, 2)
	}
	plan.Bitrate = aacBitrate(plan.Channels)
	return plan
}

// AudioBitrate is about what the decision's audio needs: a converted
// track's encoder rate, else the copied track's own; 0 when unknown.
func (d Decision) AudioBitrate(info *probe.MediaInfo) int64 {
	if !d.Audio.Copy {
		return d.Audio.Bitrate
	}
	for _, a := range info.Audio {
		if a.Index == d.Audio.Index {
			return a.BitRate
		}
	}
	return 0
}

// aacBitrate is 192 kbps up to stereo, as before, and 64 kbps a channel above.
func aacBitrate(channels int) int64 {
	if channels <= 2 {
		return transcodeAudioBitrate
	}
	return int64(channels) * aacChannelBitrate
}

// flacBitrate estimates FLAC's rate: the source's when it is lossless at the
// same channels, else 60% of the PCM's (24-bit, 48 kHz unless the probe
// says otherwise), which FLAC typically reaches on film sound.
func flacBitrate(a probe.AudioStream, channels int) int64 {
	if a.BitRate > 0 && channels == a.Channels {
		return a.BitRate
	}
	rate := a.SampleRate
	if rate <= 0 {
		rate = 48_000
	}
	return int64(channels) * int64(rate) * 24 * 6 / 10
}

// audioReason says why a converted track was sent as it was, for the
// decision's reasons; empty for AAC, as before.
func audioReason(plan AudioPlan) string {
	switch plan.Codec {
	case "flac":
		return fmt.Sprintf("audio converted to FLAC %s, which keeps it lossless", channelLayout(plan.Channels))
	case "eac3", "ac3":
		return fmt.Sprintf("audio converted to %s %s, which keeps it surround", strings.ToUpper(plan.Codec), channelLayout(plan.Channels))
	}
	return ""
}

func channelLayout(channels int) string {
	switch channels {
	case 1:
		return "mono"
	case 2:
		return "stereo"
	case 6:
		return "5.1"
	case 8:
		return "7.1"
	}
	return strconv.Itoa(channels) + " channels"
}

// audioEncodeArgs are ffmpeg's arguments for a converted track: the
// effects' filters first, when the person has one on.
func audioEncodeArgs(plan AudioPlan) []string {
	return audioArgs(plan, plan.effectsFilter(), 0)
}

// vodAudioEncodeArgs are audioEncodeArgs for a VOD run that starts at
// startMs of the file, with its video copied or converted: after the
// effects, the audio is cut to start on a frame boundary every run shares
// (frameGrid), and the encoder is told the frame size the boundary assumes.
// A run that reads the file from earlier (readEarly) is cut at its start
// when there is no such boundary: the sound read early must not be heard.
func vodAudioEncodeArgs(plan AudioPlan, startMs int64, videoCopied, readEarly bool) []string {
	chain := plan.effectsFilter()
	cut, frame := plan.frameGrid(startMs, videoCopied)
	if cut == "" && readEarly {
		cut = "atrim=start=" + ffexec.Seconds(startMs)
	}
	if cut != "" {
		if chain != "" {
			chain += ","
		}
		chain += cut
	}
	return audioArgs(plan, chain, frame)
}

func audioArgs(plan AudioPlan, chain string, flacFrame int) []string {
	var a []string
	if chain != "" {
		a = append(a, "-af", chain)
	}
	switch plan.Codec {
	case "flac":
		// Sample format and depth follow the source: TrueHD and DTS-HD MA
		// decode to 24-bit s32, which FLAC keeps, downmixed or not.
		a = append(a, "-c:a", "flac")
		if flacFrame <= 0 {
			// The source's rate isn't known: still a frame that fits.
			flacFrame = flacBlockSize(48_000, plan.Channels)
		}
		a = append(a, "-frame_size:a", strconv.Itoa(flacFrame))
	case "eac3", "ac3":
		a = append(a, "-c:a", plan.Codec, "-b:a", strconv.FormatInt(dolbyBitrate/1000, 10)+"k")
	default:
		rate := plan.Bitrate
		if rate <= 0 {
			rate = transcodeAudioBitrate
		}
		a = append(a, "-c:a", "aac", "-b:a", strconv.FormatInt(rate/1000, 10)+"k")
	}
	if plan.Channels > 0 {
		a = append(a, "-ac", strconv.Itoa(plan.Channels))
	}
	return a
}

// frameGrid is the filter that starts a VOD run's converted audio on a
// frame boundary, for a run that starts at startMs of the file, and the
// frame size FLAC is to be given (0 for the other codecs, whose frames have
// one size). It is empty when the source's sample rate is not known.
//
// An encoder cuts its frames from the first sample it is given, so two runs
// that start at different places cut the same sound into different frames,
// and where a player goes from one run's pieces to the other's (runFromLocked)
// the last frame of one and the first of the other overlap or leave a gap
// of up to a frame: 5 to 19 ms, measured with AAC and E-AC-3. A player
// that counts samples does not see it. It plays the frames one after the
// other, so its clock moves away from the video's by that much at every
// such place, a run going on every minute and a half, until it is 200 ms
// out and jumps back.
//
// So every run's audio starts on a multiple of the frame size, counted in
// samples from the start of the file. Runs then cut the same frames, and
// their pieces meet on a frame boundary. The filter comes last, after the
// effects and a conversion to the rate the encoder takes, so that nothing
// after it moves the first sample.
//
// With copied video the boundary is the first at or after the run's start,
// which seekTarget has put on one already. With converted video it is the
// first one vodAudioLead after: ffmpeg starts reading at a keyframe, and
// when that is the run's own start, as in a file without B-frames with a
// keyframe there, the first audio frame it reads may begin a little after
// it. The run's audio must not start later than the boundary, or it starts
// between two. A run from the start of the file drops only what lies
// before zero: a track that starts after zero there, off a boundary, is
// still up to a frame out where that run's pieces meet another's.
func (p AudioPlan) frameGrid(startMs int64, videoCopied bool) (filter string, flacFrame int) {
	rate, frame, ok := p.frames()
	if !ok {
		return "", 0
	}
	if p.Codec == "flac" {
		flacFrame = int(frame)
	}
	first := int64(0)
	if startMs > 0 {
		if !videoCopied {
			startMs += vodAudioLead.Milliseconds()
		}
		per := 1000 * frame
		first = (startMs*rate + per - 1) / per * frame
	}
	return fmt.Sprintf("aresample=%d,atrim=start_pts=%d", rate, first), flacFrame
}

// vodAudioLead is how long after its start a run with converted video
// begins its converted audio (frameGrid): longer than one frame of the
// source's audio, which is at most 104 ms for the codecs films come in
// (FLAC's 4608 samples at 44.1 kHz).
const vodAudioLead = 125 * time.Millisecond

// frames is the sample rate a converted track is encoded at and how many
// samples one of its frames holds; ok is false when the track is copied or
// its source's sample rate is not known.
func (p AudioPlan) frames() (rate, frame int64, ok bool) {
	if p.Copy || p.sourceRate <= 0 {
		return 0, 0, false
	}
	r := encoderRate(p.Codec, p.sourceRate)
	switch p.Codec {
	case "eac3", "ac3":
		return int64(r), 1536, true
	case "flac":
		return int64(r), int64(flacBlockSize(r, p.Channels)), true
	}
	return int64(r), 1024, true // AAC
}

// frameAtOrBefore is the latest frame boundary (frameGrid) at or before us,
// in µs of file time rounded down; ok is false without a known frame size.
func (p AudioPlan) frameAtOrBefore(us int64) (at int64, ok bool) {
	rate, frame, ok := p.frames()
	if !ok || us <= 0 {
		return 0, false
	}
	samples := us * rate / 1_000_000 / frame * frame
	return samples * 1_000_000 / rate, true
}

// The sample rates ffmpeg's encoders take.
var (
	dolbyRates = []int{48_000, 44_100, 32_000}
	aacRates   = []int{96_000, 88_200, 64_000, 48_000, 44_100, 32_000, 24_000, 22_050, 16_000, 12_000, 11_025, 8_000, 7_350}
)

// encoderRate is the sample rate a converted track is encoded at: the
// source's where the encoder takes it, else the nearest it does.
func encoderRate(codec string, source int) int {
	var rates []int
	switch codec {
	case "flac":
		return source
	case "eac3", "ac3":
		rates = dolbyRates
	default:
		rates = aacRates
	}
	best := rates[0]
	for _, r := range rates {
		if max(r-source, source-r) < max(best-source, source-best) {
			best = r
		}
	}
	return best
}

// flacBlockSize is the frame size a converted FLAC track is encoded at: the
// largest standard block of at most 105 ms (ffmpeg's own choice) whose
// samples, as 24-bit and uncompressed, are within audioFrameMaxBytes
// (limits.go) for that many channels. FLAC never stores a frame larger than
// its samples uncompressed, so no frame of the track is larger. For 5.1 at
// 48 kHz that is 1152 samples; for stereo, ffmpeg's 4608.
func flacBlockSize(rate, channels int) int {
	channels = max(channels, 1)
	size := 192
	for _, b := range []int{576, 1152, 2304, 4608, 256, 512, 1024, 2048, 4096, 8192, 16384, 32768} {
		if b <= rate*105/1000 && b*channels*3 <= audioFrameMaxBytes && b > size {
			size = b
		}
	}
	return size
}
