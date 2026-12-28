# SineShelf: rules for this repo

**One goal:** get a folder of unnamed recordings heard, labeled and filed, and make that fun. The folder is the library. Take SineShelf away and nothing is lost.

## Never

- Change, convert or delete the sound of a recording. Every write goes through `internal/tags`, which compares the stored sound before and after.
- Add a delete button. Setting aside moves a file to `_Set aside`.
- Write labels from a copy of a record made earlier. `edit()` applies changes under the write lock, to labels just read. Doing it differently erased labels once.
- Match a moved file to its record when there is any doubt which file it was.
- Change the owner of the recordings folder.
- Load anything from another site, or need the internet.
- Copy the look, names or layout of real audio equipment. Principles are fine.

## Settled

- **Black plays, white files.** Dark keys and the wheel are for listening. White keys change files. The window is the only thing that gives light.
- Two paints (Slate, Zinc), three bulbs (Ice, Amber, White). No more themes.
- One turn of the wheel is ten seconds.
- `<audio>` plays. Sound under the hand is made by a script node, because AudioWorklet doesn't exist on a page without https, which is how most people open this at home.
- The logo makes no sound while a recording plays.
- A digit files after 420 ms, unless more typing follows.
- A file's date moves two seconds with each save, so backups notice.
- Labels go inside files by default. Formats that can't hold them get `name.ext.labels.txt`.
- Port 7463 (SINE on a keypad).
- US English everywhere. `TestSpelling` checks it.

## Before a push

`go vet ./... && go test -race ./...`, then `go build -o /tmp/sineshelf . && python3 tests/ui.py /tmp/sineshelf`. After a visible change, retake the pictures with `tools/screens.py` and look at them.

A change to the Dockerfile's FFmpeg list needs a run of the container against every format in `docs/files.md`.

## Releasing

Put the new version in `VERSION` and a section in `CHANGELOG.md`, and push to `main`. CI tests, publishes the image, makes the tag and the GitHub release. Never push a tag by hand. Notes: one line per paragraph and bullet.

## Not yet tried

A real iPhone or Android phone, Safari, a real Unraid share, ARM. Say so until somebody has.

## Open, for Adam

- Whether writing down speech (Roadmap 1) comes next.
