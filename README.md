# YTDLP Minimal

YTDLP Minimal is a compact desktop interface for downloading video and audio
with yt-dlp. It runs locally and uses FFmpeg and FFprobe for media processing.

## Features

- Choose a maximum video quality from 360p to 2160p or use the best available.
  Formats are Auto, MP4, MKV, WebM and MP3 audio.
- A FIFO queue runs one download at a time with up to 10 waiting jobs. The queue
  is held in memory and is cleared when the application exits. The active job
  remains visible above a scrollable waiting list. The queue reserves space for
  two waiting jobs and adjusts the window height when it appears or disappears,
  subject to the available screen area.
- Cancel an active download and its child processes using Windows Job Objects,
  remove waiting jobs or clear the waiting queue.
- Video titles are fetched automatically. Progress, speed and ETA are shown
  when available.
- Check and update the local yt-dlp executable.
- Switch between light and dark themes. The selected theme, quality and format
  are saved between sessions.
- View download and update output in the eight-line Activity log. Opening or
  closing the activity and tools panels adjusts the window height within the
  available screen area. The live display reads the latest 16 KiB output buffer,
  so output produced faster than polling can be missed; the full output is
  written to the operation's log file. Completed logs are rotated to keep
  their combined size at or below 1 MiB.

## Technology and platforms

The current implementation targets **Windows 10/11 amd64**. Intel macOS
support is planned and is not yet implemented.

The project uses Go 1.26.1, Wails 3.0.0, Bootstrap 5.3.9, and vanilla
JavaScript, HTML and CSS. The frontend and Bootstrap files are embedded in the
application. Building and running the frontend requires no Node.js, npm or CDN.

## Requirements and setup

Install [Go 1.26.1](https://go.dev/dl/), the
[WebView2 Runtime](https://developer.microsoft.com/en-us/microsoft-edge/webview2/)
and Wails CLI 3.0.0. From PowerShell:

```powershell
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0
$env:Path += ";$(go env GOPATH)\bin"
```

Place Windows amd64 copies of `yt-dlp.exe`, `ffmpeg.exe` and
`ffprobe.exe` in `release/data/tools/`. They are required for downloads and
are supplied separately from the application build.

## Build and run

From the project root:

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\build.ps1
.\release\YTDLP-Minimal.exe
```

The execution-policy bypass applies only to the PowerShell process launched by
that command. It does not change the system execution policy.

The build script sets `GOMAXPROCS=2` and `GOFLAGS=-p=1`, generates Wails
bindings with `-b`, runs `go mod tidy`, and builds the production executable.
Generated bindings are placed under `frontend/dist/bindings/`.

## Runtime files

Paths are relative to the executable, normally `release/`:

| Path | Purpose |
| --- | --- |
| `data/tools/` | Local yt-dlp, FFmpeg and FFprobe executables |
| `Downloads/` | Completed downloads |
| `data/config/settings.json` | Theme, quality and format preferences |
| `data/logs/` | Download and update logs |

## Tests and code checks

```powershell
$env:GOMAXPROCS = "2"
$env:GOFLAGS = "-p=1"
go test ./...
go vet ./...
```

To exercise cancellation with a real FFmpeg process in the queue integration
test, set `YTDLP_TEST_FFMPEG` to the absolute path of an FFmpeg executable
before running the tests.

## Project layout

```text
cmd/ytdlp/             Application entry point and Windows resource object
internal/app/          Wails service, queue, settings and title handling
  formats/             Download format selection
  logs/                Log rotation
  metadata/            Video title lookup
  process/             Windows process and Job Object handling
frontend/assets.go     Embedded frontend filesystem
frontend/dist/         HTML, CSS, JavaScript, bindings and local Bootstrap
build/                 Application icon and Windows manifest sources
tests/                 Go tests
release/               Built application and runtime files
build.ps1              Windows production build
go.mod, go.sum         Go module dependencies
```

## Third-party licenses

- [Bootstrap](frontend/dist/vendor/bootstrap/LICENSE) and
  [Bootstrap Icons](https://github.com/twbs/icons/blob/main/LICENSE) are MIT licensed.
- [Wails](https://github.com/wailsapp/wails/blob/v3.0.0/LICENSE) is MIT licensed.
  Other Go modules have their own licenses in their source distributions.
- [yt-dlp](https://github.com/yt-dlp/yt-dlp#licensing) and
  [FFmpeg](https://ffmpeg.org/legal.html) are supplied separately. Licensing
  depends on the executable distribution and build configuration; consult the
  notices accompanying the binaries you use.
