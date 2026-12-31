# Tone mapping check

`tonemapcheck` measures how a machine turns HDR pictures into SDR, and
prints the result as Markdown. Use it on a kind of GPU or processor nobody
has measured yet, or after a new ffmpeg or driver. It is a developer's tool,
apart from the server: it reads only pictures it makes itself, and no
settings, library or network.

It runs every way of mapping HDR that the machine's ffmpeg has:

- each hardware path (Quick Sync, VAAPI, NVENC and so on) with the filters a
  play runs on it today, built by the server's own code;
- decoding and encoding on the GPU with `tonemapx` on the processor between;
- on the GPU with the BT.2390 curve the server chooses elsewhere: in OpenCL
  on Quick Sync and VAAPI, which needs the GPU's OpenCL driver installed, and
  in Metal on a Mac;
- on the processor alone, with `tonemapx` and with the `zscale` filters a
  play runs there today.

A way that can't run is listed with the reason. For each of the others it
prints:

- **Dark detail**, from a chart of gray patches of known brightness: how many
  of the eight patches from 0.005 to 1 nit can be told apart afterwards. A
  way that turns dark scenes black scores 0. The chart comes in HDR10 and
  HLG, on black and on gray, at 4K and 1080p.
- **Speed**, in frames a second, for one conversion and for several at once.
- **Levels**: every patch's brightness as it came out.

## Run it

It needs an ffmpeg with libx265 and libx264, as the ones WatchMyMedia ships
have. From `server/`, on the machine itself:

```sh
go run ./cmd/tonemapcheck -ffmpeg /path/to/ffmpeg > tone-mapping.md
```

On a Linux machine with only Docker, build it elsewhere and run it in the
released image, which has the ffmpeg and the GPU drivers people use. From
`server/` on the machine with Go (`GOARCH=arm64` for an arm64 one):

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o tonemapcheck ./cmd/tonemapcheck
```

Copy the file `tonemapcheck` over, and in the folder that holds it run:

```sh
chmod 755 tonemapcheck
docker run --rm --device /dev/dri \
  -v "$PWD/tonemapcheck:/usr/local/bin/tonemapcheck:ro" \
  ghcr.io/watchmymedia/watchmymedia tonemapcheck > tone-mapping.md
```

For an NVIDIA GPU use `--gpus all` in place of `--device /dev/dri`. Stop
everything else that uses the machine first, the server included, or the
speeds mean little. Timing takes 45 seconds for each way there is, so allow
ten minutes or more on a machine with two hardware paths; progress goes to
the terminal and the tables to the file.

`-hwaccel vaapi` measures one path, with `-device` for its adapter as
`watchmymedia probe-transcoder` takes it. `-at-once 0` reads the chart and
times nothing, which is much quicker. `-time 2s` shortens each timing.
