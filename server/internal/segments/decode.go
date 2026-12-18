package segments

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"watchmymedia/server/internal/ffexec"
)

// ErrNoDecoder is ffmpeg failing to start at all: no binary, or the system
// out of open files or processes. It says nothing about the file.
var ErrNoDecoder = errors.New("could not run ffmpeg")

// ErrNotNow is a decode that could not finish for a reason outside the file:
// the file was not there or could not be opened just then (being replaced
// in place, or its drive away), or ErrBusy. It says nothing about the file,
// so nothing is recorded and the file is decoded again on a later run.
var ErrNotNow = errors.New("could not decode now")

// ErrBusy is a decode that ran out of time having had almost no CPU: other
// work at normal priority kept every core busy (a low-priority process on
// macOS then gets next to nothing), so the next file would fare no better.
var ErrBusy = fmt.Errorf("%w: the machine was busy", ErrNotNow)

// decodeTimeout is how long one decode may take.
const decodeTimeout = 5 * time.Minute

// starved reports whether a decode stopped at its timeout was kept from the
// CPU rather than slow: it had under a quarter of the time on the CPU. An
// intro or credits window decodes in seconds of CPU; one that used minutes
// and still did not finish is a file that will not, and stays recorded.
func starved(cpu, timeout time.Duration) bool { return cpu < timeout/4 }

// unopenable reports whether ffmpeg's stderr says the file could not be
// opened for a reason that passes: it is not there (replaced, or its drive
// away; a scan marks a file that is really gone), or the open was
// interrupted.
func unopenable(stderr string) bool {
	return strings.Contains(stderr, "No such file or directory") || strings.Contains(stderr, "Interrupted system call")
}

// Decoder reads a stretch of a file's audio as mono samples at SampleRate.
type Decoder struct {
	FFmpeg string
	// Nice runs ffmpeg at low priority (under nice when it exists; below
	// normal priority on Windows), so detection does not compete with
	// playback.
	Nice bool
	// Timeout is how long one decode may take; zero is decodeTimeout.
	Timeout time.Duration
}

// PCM decodes lengthMs of audio stream index (an ffprobe stream index)
// from startMs.
func (d Decoder) PCM(ctx context.Context, path string, index int, startMs, lengthMs int64) ([]int16, error) {
	timeout := d.Timeout
	if timeout <= 0 {
		timeout = decodeTimeout
	}
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	bin := d.FFmpeg
	if bin == "" {
		bin = "ffmpeg"
	}
	cmd := ffexec.Command(ctx, bin, ffexec.FFmpegArgs(
		"-ss", ffexec.Seconds(startMs), "-i", path, "-t", ffexec.Seconds(lengthMs),
		"-map", "0:"+strconv.Itoa(index), "-vn", "-sn", "-ac", "1", "-ar", strconv.Itoa(SampleRate), "-f", "s16le", "-")...)
	cmd.LowPriority = d.Nice
	out, err := cmd.Output()
	if err != nil {
		msg := cmd.Tail()
		noDecoder := ctx.Err() == nil && !ffexec.RanOnFile(err, msg)
		timedOut := parent.Err() == nil && errors.Is(ctx.Err(), context.DeadlineExceeded)
		if timedOut && starved(cmd.CPUTime(), timeout) {
			return nil, fmt.Errorf("decode audio: %w: ffmpeg had %s of CPU in %s", ErrBusy, cmd.CPUTime().Round(time.Millisecond), timeout)
		}
		notNow := !noDecoder && ctx.Err() == nil && unopenable(msg)
		if i := strings.IndexByte(msg, '\n'); i > 0 {
			msg = msg[:i]
		}
		if notNow {
			return nil, fmt.Errorf("decode audio: %w: %s", ErrNotNow, msg)
		}
		// The message is the first line of stderr, not all the exit error carries.
		if exit, ok := errors.AsType[*ffexec.ExitError](err); ok {
			err = exit.Err
		}
		if noDecoder {
			return nil, fmt.Errorf("decode audio: %w: %w: %s", ErrNoDecoder, err, msg)
		}
		return nil, fmt.Errorf("decode audio: %w: %s", err, msg)
	}
	samples := make([]int16, len(out)/2)
	if err := binary.Read(bytes.NewReader(out), binary.LittleEndian, samples); err != nil {
		return nil, err
	}
	return samples, nil
}
