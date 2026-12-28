<p align="center"><img src="docs/logo.svg" alt="SineShelf" width="760"></p>

<p align="center"><b>Point it at a folder of recordings. Listen, say what each one is, and put it on the shelf.</b><br>One small container for Unraid or any Docker host. Your folders stay plain folders, and the labels live inside your files.</p>

![SineShelf with a recording playing](docs/screenshots/desktop-shelf.jpg)

## What it does

**Sort**
- Loose files wait in a pile. Each one starts playing, you type one line such as `Grandpa boat story, the lake, summer 1994`, and press a folder. The next one is already playing.
- Folders and subfolders are real folders on the disk, as deep as you like.
- It reads dates the way people write them: `summer 1994`, `about 1987`, `June 3 2019`, `the early 80s`.
- It looks for clues in the file name, the recorder's own notes and other recordings of that day, and suggests a folder and date.

**Listen**
- A wheel you can turn, flick and spin. One turn is ten seconds, and you hear the sound go by under your hand.
- **Skim** plays the liveliest few seconds from all over a recording, so an hour goes by in half a minute.
- **On air** turns every folder into a radio station that never stops.
- It plays nearly anything: WAV, FLAC, AIFF, MP3, M4A, Ogg, Opus, WMA, AMR, CAF, W64, WavPack, APE, DSF and more.

**Keep**
- Title, date, people, place, source, tags, star, notes and marks are saved inside the file, so they go where the file goes.
- The stored sound is checked before and after a save. If it would change by a single bit, nothing is saved.
- **Give back the original** rebuilds the file exactly as it was, byte for byte.
- Nothing is ever deleted, and there is undo for every step.

All of it: [Features](docs/features.md)

| | |
|---|---|
| ![Sorting the pile](docs/screenshots/desktop-sort.jpg) | ![On air](docs/screenshots/desktop-on-air.jpg) |

<p align="center"><img src="docs/screenshots/mobile-sort.jpg" width="30%" alt="Sorting on a phone"> <img src="docs/screenshots/mobile-recording.jpg" width="30%" alt="A recording on a phone"> <img src="docs/screenshots/mobile-folders.jpg" width="30%" alt="Folders on a phone"></p>

## Install on Unraid

1. In the Unraid terminal, run:
   ```
   wget -P /boot/config/plugins/dockerMan/templates-user https://raw.githubusercontent.com/au12/SineShelf/main/unraid/sineshelf.xml
   ```
2. Open **Docker**, **Add Container**, and pick **sineshelf** under Template.
3. Set **Recordings** to the folder with your audio. It has to be read/write for labeling and filing.
4. Apply, open the web page and choose a password.

## Install with Docker

```yaml
services:
  sineshelf:
    image: ghcr.io/au12/sineshelf:latest
    ports: ["7463:7463"]
    volumes:
      - /path/to/recordings:/recordings
      - ./data:/data
    environment: { TZ: America/New_York, PUID: 1000, PGID: 1000 }
    restart: unless-stopped
```

The image is about 15 MB to download, for `amd64` and `arm64`. It uses port 7463, which is SINE on a phone keypad. Every setting: [Configuration](docs/configuration.md)

## Reverse proxy

In Nginx Proxy Manager, forward to `http://your-server:7463` and turn on SSL. WebSockets aren't needed. Set a password first: without one, visitors from outside your home are turned away. Two-step sign-in is under **Settings > Password**. More: [Security](docs/security.md)

## Good to know

- **Keep a backup.** SineShelf is careful with your files, but it is not a backup, and no app should be the only thing between you and a lost tape.
- Rather have your files left alone? **Settings > Names and labels > Never change my files** puts the labels in small text files beside the recordings.
- Formats that can't hold labels, such as WMA and AMR, get such a text file by themselves.
- There is one shared password and no separate accounts.
- This is a first release. It has been tested with generated recordings on a Linux server and in Chrome at desktop and phone sizes. It has not yet been tried on a real iPhone or Android phone, in Safari, on an Unraid share or on an ARM computer. [Reports are welcome](https://github.com/au12/SineShelf/issues).

## More

[Features](docs/features.md) · [Configuration](docs/configuration.md) · [Your files](docs/files.md) · [Shortcuts](docs/shortcuts.md) · [Security](docs/security.md) · [Troubleshooting](docs/troubleshooting.md) · [Development](docs/development.md) · [Changelog](CHANGELOG.md) · [Roadmap](ROADMAP.md)

## Credits

Built on [FFmpeg](https://ffmpeg.org), [TagLib](https://taglib.org) through [go-taglib](https://github.com/sentriz/go-taglib), and the typeface [Archivo](https://github.com/Omnibus-Type/Archivo). [Their licenses](docs/licenses.md). SineShelf itself is [MIT](LICENSE).

The logo is the app in one picture: letters standing on a shelf that is a sine wave. In the app you can pluck it, and the wave you see is the tone you hear.
