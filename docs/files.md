# Your files

The folder is the library. If SineShelf goes away, your recordings are still there, in named folders, with their labels inside.

## Where labels go

| Format | Labels | How it is saved |
|---|---|---|
| WAV, RF64, AIFF | Inside, as ID3 and INFO chunks | Added behind the sound. No byte of sound moves, and a recorder's own bext, iXML and cue chunks stay |
| MP3, FLAC, M4A, Ogg, Opus | Inside, as the format's own tags | A copy is labeled, its stored sound is compared with the original's by SHA-256, and only then does it take the original's place |
| WMA, AMR, CAF, W64 and everything else | In `name.ext.labels.txt` beside the file | The recording isn't touched. The text file moves along with it |
| Damaged or unfinished files, and files over 2 GB that aren't WAV | In the same kind of text file | The recording isn't touched |

Other programs read the common labels (title, artist, date, comment). The rest are stored under plain names: `DATE_EDTF` for vague dates, `LOCATION`, `MEDIA` for the source, `KEYWORDS`, `RATING`, `ORIGINALFILENAME`, `ORIGINALFILEDATE` and `SINESHELF_ID`, a short code that lets SineShelf recognize the file later.

Labels that SineShelf doesn't know are left as they are. Only what you changed is written.

## If the power goes out during a save

A WAV or AIFF is written so that it plays and keeps its old labels at every step until the last one. The other formats are swapped in one move, so you have either the old file or the new one.

## File dates

A file's date is kept, plus two seconds for each save. That way backup programs notice that something changed, and the date still tells you when the recording was made.

## Give back the original

With the first label, SineShelf keeps a small record of what the file was like, about 1 KB. With it the file can be rebuilt exactly, byte for byte. The records are in `/data/originals`, so include `/data` in your backup.

## What SineShelf never does

- Delete a recording. There is no button for it. **Set aside** moves it to a folder.
- Convert or re-encode a recording.
- Change who owns your recordings folder.
- Send anything anywhere. It has no accounts, no statistics and no outside connections.
