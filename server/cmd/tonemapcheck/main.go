// tonemapcheck measures how this machine turns HDR pictures into SDR: what
// each way of doing it keeps of a dark scene, and how fast it converts. It
// prints Markdown tables. It is for developers and testers, apart from the
// server: it reads only pictures it makes itself, and no settings, library
// or network.
package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"watchmymedia/server/internal/config"
	"watchmymedia/server/internal/hwdevice"
	"watchmymedia/server/internal/playback"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "tonemapcheck:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out, stderr io.Writer) error {
	flags := flag.NewFlagSet("tonemapcheck", flag.ExitOnError)
	flags.SetOutput(stderr)
	ffmpeg := flags.String("ffmpeg", config.ResolveTool("ffmpeg"), "FFmpeg to measure")
	hwaccel := flags.String("hwaccel", "auto", "one hardware path to measure ("+hwdevice.BackendList()+"); auto measures every one")
	device := flags.Int("device", -1, "adapter index for the path named with -hwaccel, as probe-transcoder takes it; -1 uses its default")
	atOnce := flags.Int("at-once", 3, "most conversions to time side by side; 0 times none")
	each := flags.Duration("time", 5*time.Second, "how long to run each timing")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q: tonemapcheck takes flags only", flags.Arg(0))
	}
	if !hwdevice.Known(*hwaccel) {
		return fmt.Errorf("unknown hardware path %q", *hwaccel)
	}
	if err := hwdevice.Validate(*hwaccel, device); err != nil {
		return err
	}
	report, err := playback.CheckToneMapping(ctx, playback.ToneMapCheck{
		FFmpeg: *ffmpeg, HWAccel: *hwaccel, Device: hwdevice.Index(device), AtOnce: *atOnce, Time: *each,
		Log: slog.New(slog.NewTextHandler(stderr, nil)),
	})
	if err != nil {
		return err
	}
	return write(out, report)
}

// write prints the report as Markdown.
func write(out io.Writer, r playback.ToneMapReport) error {
	var b strings.Builder
	fmt.Fprintf(&b, "%s on %s/%s, %d processors.\n", r.Version, runtime.GOOS, runtime.GOARCH, runtime.NumCPU())

	fmt.Fprintf(&b, "\n## Dark detail\n\nOf the %d patches from %s to %s nits, how many are 2 code values or more brighter than black and than the patch one darker.\n\n", r.Dark, number(r.Nits[1]), number(r.Nits[r.Dark]))
	header := []string{"Path", "Chain"}
	header = append(header, r.Charts...)
	row(&b, header...)
	rule(&b, len(header))
	for _, c := range r.Chains {
		cells := []string{c.Path, c.Name}
		if c.Err != "" {
			row(&b, append(cells, "can't run: "+brief(c.Err))...)
			continue
		}
		for _, reading := range c.Readings {
			detail := fmt.Sprintf("%d of %d", reading.Detail, r.Dark)
			if reading.Full {
				detail += " (full range)"
			}
			cells = append(cells, cmp.Or(failed(reading.Err), detail))
		}
		row(&b, cells...)
	}

	for _, c := range r.Chains {
		if c.Note != "" {
			fmt.Fprintf(&b, "\n%s, %s: %s.\n", c.Path, c.Name, brief(c.Note))
		}
	}

	if len(r.Sizes) > 0 {
		b.WriteString("\n## Speed\n\nFrames a second of each conversion to H.264, on average, alone and then with one more side by side each time. The film is a light one, made up for this: a real one costs more to decode.\n\n" + speeds(r))
	}

	b.WriteString("\n## Levels\n\nEach patch's average 8-bit code value in a 1080p picture. Limited range has black at 16 and white at 235. Charts that came out the same share a table.\n")
	var tables []string
	charts := map[string][]string{}
	for i, chart := range r.Charts {
		t := levels(r, i)
		if charts[t] == nil {
			tables = append(tables, t)
		}
		charts[t] = append(charts[t], chart)
	}
	for _, t := range tables {
		fmt.Fprintf(&b, "\n### %s\n\n%s", strings.Join(charts[t], "; "), t)
	}
	fmt.Fprintf(&b, "\nThe charts' own patches decode to within %s of the 10-bit code values they were drawn with.\n", number(r.ChartsOff))

	b.WriteString("\n## Filters\n\nEach chain's, from a 4K film to 1080p.\n\n")
	for _, c := range r.Chains {
		if c.Err != "" {
			continue
		}
		fmt.Fprintf(&b, "- %s, %s: `%s`\n", c.Path, c.Name, c.Filters)
	}
	b.WriteString(errorsInFull(r))
	_, err := io.WriteString(out, b.String())
	return err
}

// speeds is the table of how fast each chain ran, a column a size.
func speeds(r playback.ToneMapReport) string {
	var b strings.Builder
	row(&b, append([]string{"Path", "Chain"}, r.Sizes...)...)
	rule(&b, 2+len(r.Sizes))
	for _, c := range r.Chains {
		if c.Err != "" {
			continue
		}
		cells := []string{c.Path, c.Name}
		for _, s := range c.Speeds {
			var fps []string
			for _, f := range s.FPS {
				fps = append(fps, number(f))
			}
			if s.Err != "" {
				fps = append(fps, failed(s.Err))
			}
			cells = append(cells, strings.Join(fps, " / "))
		}
		row(&b, cells...)
	}
	return b.String()
}

// levels is the table of what every chain made of chart i, a row a patch.
func levels(r playback.ToneMapReport, i int) string {
	header, cells := []string{"Nits"}, make([][]string, len(r.Nits))
	for p, n := range r.Nits {
		cells[p] = []string{number(n)}
	}
	for _, c := range r.Chains {
		if c.Err != "" || c.Readings[i].Err != "" {
			continue
		}
		header = append(header, c.Path+", "+c.Name)
		for p, l := range c.Readings[i].Levels {
			cells[p] = append(cells[p], number(l))
		}
	}
	var b strings.Builder
	row(&b, header...)
	rule(&b, len(header))
	for _, c := range cells {
		row(&b, c...)
	}
	return b.String()
}

func row(b *strings.Builder, cells ...string) {
	for _, c := range cells {
		b.WriteString("| " + strings.ReplaceAll(c, "|", `\|`) + " ")
	}
	b.WriteString("|\n")
}

func rule(b *strings.Builder, columns int) { b.WriteString(strings.Repeat("|---", columns) + "|\n") }

func number(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }

// failed is a cell for something that didn't run; empty when it did.
func failed(why string) string {
	if why == "" {
		return ""
	}
	return "failed: " + brief(why)
}

// brief is the first line of a reason, which is where ffmpeg says what went
// wrong and all a table's cell has room for.
func brief(why string) string {
	first, _, _ := strings.Cut(why, "\n")
	return first
}

// errorsInFull are the reasons brief cut short, each once.
func errorsInFull(r playback.ToneMapReport) string {
	var b strings.Builder
	seen := map[string]bool{}
	add := func(c playback.ToneMapChain, why string) {
		if seen[why] || brief(why) == why {
			return
		}
		if len(seen) == 0 {
			b.WriteString("\n## Errors in full\n")
		}
		seen[why] = true
		fmt.Fprintf(&b, "\n%s, %s:\n\n```\n%s\n```\n", c.Path, c.Name, why)
	}
	for _, c := range r.Chains {
		add(c, c.Note)
		add(c, c.Err)
		for _, reading := range c.Readings {
			add(c, reading.Err)
		}
		for _, s := range c.Speeds {
			add(c, s.Err)
		}
	}
	return b.String()
}
