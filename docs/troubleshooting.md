# Troubleshooting

Start with **Settings > Help and support > Check everything**. It walks the same steps the app does and says in plain words where it stops.

**"The recordings folder can't be changed."** The path is read-only, or `PUID` and `PGID` don't have the right to write there. On Unraid, use `99` and `100`, and if the files came from another computer, run **Tools > New Permissions** on that share.

**A recording says it can't be read.** The file may be unfinished, which happens when a recorder's battery dies. You can still label and file it.

**"Making a copy your browser can play."** Your browser doesn't know this format, so SineShelf makes an MP3 to listen to. For a recording of several hours that takes a minute or two, once.

**New files don't show up.** SineShelf looks for them when you open the page or come back to it, so that sleeping disks can sleep. **Settings > Waveforms and copies > Read the folder again** does it now.

**The recordings vanished.** If the share wasn't there when the container started, SineShelf shows an empty shelf. It keeps what it knew for 180 days, so everything comes back when the share does.

**No sound on an iPhone.** Check the silent switch on its side.

## Asking for help

**Make a report** gives you one file. Names of recordings and folders, labels, addresses and passwords are left out. For something that comes and goes, turn on **Debug mode**, press **Mark this moment** when it happens, and then make the report. Attach it to a [new issue](https://github.com/au12/SineShelf/issues/new).
