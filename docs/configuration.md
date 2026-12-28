# Configuration

The container needs very little. Everything else is on the Settings page.

| Variable | Default | What it is |
|---|---|---|
| `TZ` | `America/New_York` in the template | Your time zone, for reading dates |
| `PUID` | `99` | The user that files are written as. `99` is right for Unraid |
| `PGID` | `100` | The group that files are written as. `100` is right for Unraid |
| `PORT` | `7463` | The port inside the container |

| Path | What it is |
|---|---|
| `/recordings` | Your recordings. Read/write to label and file, read-only just to listen |
| `/data` | Settings, waveforms, listening copies, history, and what is needed to give back originals |

## What is in /data

| File or folder | Can it be deleted? |
|---|---|
| `settings.json` | It holds the password (scrambled) and your settings |
| `originals/` | Keep it. It is what **Give back the original** needs, about 1 KB per labeled recording |
| `history.jsonl` | Keep it. It is what undo needs |
| `index.gob`, waveforms, listening copies | Yes. They are made again |

## Settings on the page

- **Name the file too:** give a file its new name and date when you name the recording. On.
- **Never change my files:** labels go into text files beside the recordings. Off.
- **Draw waveforms ahead of time:** off, a waveform is drawn the first time you open a recording, which lets sleeping disks sleep. On.
- **Room for listening copies:** when a browser can't play a format, SineShelf makes an MP3 to listen to. The oldest go first when the room is full. 5 GB.
