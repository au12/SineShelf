# Development

A Go server with one page of plain JavaScript built in. There is nothing to compile for the page.

```
tools/demo.sh /tmp/lib                                  # a made-up library
RECORDINGS=/tmp/lib DATA=/tmp/data go run .             # http://localhost:7463
go test ./...                                           # needs ffmpeg
go build -o /tmp/sineshelf . && python3 tests/ui.py /tmp/sineshelf    # needs Playwright and Chrome
python3 tools/screens.py /tmp/sineshelf                 # retakes docs/screenshots
python3 tools/logo.py                                   # redraws docs/logo.svg
```

| Where | What |
|---|---|
| `library.go` | The index, scanning, filing, undo |
| `labels.go`, `internal/tags` | Reading and writing labels without touching the sound |
| `internal/when`, `internal/names` | Dates as people write them, and names machines give |
| `sound.go` | FFmpeg: formats, waveforms, listening copies |
| `onair.go`, `page.go`, `trace.go` | Stations, the page to give away, checks and reports |
| `web/deck.js`, `web/scrub.js` | The window and the wheel, and sound under the hand |
| `web/shelf.js` | The logo |

Every voice in the demo library is synthesized and every recording is invented.
