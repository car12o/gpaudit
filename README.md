# gpaudit

`gpaudit` finds which local photos and videos are not yet in Google Photos.

Google Photos' Storage saver re-encodes every upload, so a local file and its stored copy share neither bytes, size nor hash. Since 31 March 2025 the Google Photos Library API only returns media an app uploaded itself, so a library can no longer be listed through it. What remains is to compare local files against Google Takeout exports by the capture metadata embedded in each file, which needs an index of the local files that survives between exports.

gpaudit keeps that index, imports Takeout exports one batch of months at a time, and remembers which months each export covers. It then gives every indexed file a verdict: *present* in Google Photos, *shared* when it is there only as an item someone else added, *missing* from it, *pending* an export of its month, *ambiguous*, or *undated*. The missing files are the ones to upload.

## Prerequisites

- Linux. gpaudit is not tested on other systems and does not run on Windows.
- [ExifTool](https://exiftool.org) 12.38 or later on `PATH`. gpaudit runs it to read the type and capture metadata of each local file and of each file in an export, and refuses an older one: before 12.38, ExifTool runs a file name that ends in `|` as a command. Check it with:

  ```sh
  exiftool -ver
  ```

  It prints the version, such as `13.55`.

- Go 1.27 or later, to build gpaudit.

## Install

```sh
go install github.com/car12o/gpaudit/cmd/gpaudit@latest
```

Or, from a checkout of this repository:

```sh
go install ./cmd/gpaudit
```

The binary lands in `$(go env GOBIN)`, or `$(go env GOPATH)/bin` when `GOBIN` is unset; that directory must be on your `PATH`.

## Index local media with `scan`

`gpaudit scan DIR...` indexes the photos and videos under each directory and registers it as a root. The examples below were run with the home directory `/home/you`.

```console
$ gpaudit scan ~/Pictures/Phone
/home/you/Pictures/Phone
new                   4
changed               0
unchanged             0
removed               0

photos                3
videos                1
without capture time  1

other files           1
unidentified          1
unsupported names     0

Unidentified files, not indexed:
  /home/you/Pictures/Phone/broken.jpg

next: gpaudit status
```

- **What is media.** A file is a photo or a video when ExifTool reports an `image/*` or `video/*` MIME type, whatever its extension. A file of any other known type, such as a text file, is counted as *other*. A file ExifTool cannot identify, such as an empty or damaged JPEG, is counted and listed as *unidentified* and is never indexed as a photo or video: check it by hand.
- **What is skipped.** Hidden directories (such as `.thumbnails` or a trash folder), extracted Takeout exports, and symbolic links. A Takeout export is a directory named `Takeout` that holds Takeout's `archive_browser.html`, or a folder named `Google Photos`, `Google Fotos`, `Google Foto` or `Fotky Google`. Files with *unsupported names* are listed and skipped: names that are not valid UTF-8, and names that contain a line break together with `$` or `@`, which ExifTool cannot be given.
- **Capture time.** For a photo it is `DateTimeOriginal`, else `CreateDate`; for a video, `CreateDate`, else `DateTimeOriginal`. *Without capture time* counts the files that carry neither.
- **Rescans are cheap.** A file of any type is read again only when its size or modification time changed. Running `gpaudit scan` with no directory rescans every registered root; files deleted from disk leave the index.
- **Roots do not overlap.** A directory inside or containing a registered root is refused, and so is a Takeout export or a directory inside one. Another spelling of a registered root, such as a relative path, one with a trailing slash or a symbolic link to it, rescans it. A `..` in a path is resolved from the text of the path, before any symbolic link is followed. A registered root whose directory was moved, with a symbolic link left in its place, is refused, and the error says how to index it where it is now.
- **Failures change nothing.** That root's index is left as it was, the other roots are still scanned, and the command exits with status 1, when a directory cannot be read, a file cannot be opened, ExifTool fails or does not finish 200 files within 15 minutes, the root's drive goes away during the scan, or no photo or video is found under a registered root while the index holds some for it (as when its drive is not mounted, or when its last photos were deleted: then run `gpaudit db forget root`). The top directory of an ext4 drive holds a `lost+found` that only root can read, so scan the directories below it. A file deleted while the scan runs is not a failure.

## Import a Takeout export with `import`

`gpaudit import DIR` reads an extracted Google Takeout export of Google Photos and records it as one import, with the months it covers. `DIR` is the folder into which every part of the export was extracted (`Takeout`, `Takeout (1)`, …), or a `Takeout` folder itself. The parts are merged, and each media file is paired with the JSON sidecar that gives its original name, its Google Photos link and how it arrived (`googlePhotosOrigin`).

```console
$ gpaudit import ~/Downloads/gpaudit-2023-10
Imported /home/you/Downloads/gpaudit-2023-10 as import 1
items with media      2
sidecar-only          0

unpaired media        0
unreadable            0
undecodable sidecars  0

covers  2023-10

next: gpaudit status
```

- **Coverage.** An import covers the months its album names: an album called `gpaudit-2023-10`, `gpaudit-2023` or `gpaudit-2023-10..2023-12` covers that month, year or range. `--covers RANGE`, in the same forms, replaces the album names, which `import` then lists as ignored. With neither, `import` refuses. Covering a month is a claim that the export holds every item Google Photos shows for it; gpaudit cannot check it.
- **Incomplete exports.** An export with sidecars that have no media file, media files that have no sidecar, media files ExifTool cannot read, or no item at all is refused, and the files are listed: a part of the export may be missing. Sidecars and media files that lack each other refuse it before any file is read. `--incomplete` imports it anyway, with a warning. A sidecar without its media file becomes an item known only by its name and sidecar time, and a media file without a sidecar takes its file name as its title.
- **What is skipped.** Hidden directories, album `metadata.json` files, and the `X-edited.jpg` copy Google Photos keeps beside an edited `X.jpg`, unless that copy has a sidecar of its own. A sidecar that does not decode is listed and ignored.
- **One import per export.** An export already imported, a folder inside one or a folder containing one is refused, whatever spelling of its path is given: move a different export to a folder of its own, or, to import the same export again, forget the earlier import first. The same file in two parts of one export is refused too.
- **Exports must be extracted, and in English** (a `Google Photos` folder inside each `Takeout` folder). Nothing is written to the export, and a refused import changes nothing in the database.

## Find what is missing with `status`, `plan`, `list` and `show`

Verdicts are worked out each time a command needs them, from the index and the imports, so they follow every `scan`, `import` and `db forget`.

`gpaudit status` counts the files of each verdict:

```console
$ gpaudit status
present    2  ██████████  33.3%
shared     0               0.0%
missing    1  █████       16.7%
pending    2  ██████████  33.3%
ambiguous  0               0.0%
undated    1  █████       16.7%
total      6

next: gpaudit list missing
```

`--by period` breaks the counts down by capture month, with a last row for the files without a capture time, and `--by root` by root:

```console
$ gpaudit status --by root
ROOT                       PRESENT  SHARED  MISSING  PENDING  AMBIGUOUS  UNDATED  TOTAL
/home/you/Pictures/Camera        0       0        0        2          0        0      2
/home/you/Pictures/Phone         2       0        1        0          0        1      4
```

`gpaudit plan` lists the months that pending files wait for, so you know which exports to make next:

```console
$ gpaudit plan
MONTH    FILES     SIZE
2023-11      2  6.0 MiB

1 file has no capture time, so no export can cover it.
next: gpaudit list undated

To cover a month, create an album in Google Photos named gpaudit-<month>, such as gpaudit-2023-11,
holding every item Google Photos shows for that month. Export the album with Google Takeout,
extract every part of the export into one folder, and import that folder.
next: gpaudit import FOLDER
```

`gpaudit list VERDICT` prints the files with a verdict, optionally only those captured in `--period RANGE` or under the root `--root DIR`. On a terminal a count follows the paths. On a pipe it prints one absolute path per line and nothing else, quoting a path that holds a control character, so its output can feed another command:

```console
$ gpaudit list missing
/home/you/Pictures/Phone/VID_20231007_101500.mp4
1 missing file
$ gpaudit list pending --period 2023-11 --root ~/Pictures/Camera | wc -l
2
```

`gpaudit show FILE` prints what gpaudit knows about one file, the rule that decided its verdict, and each imported item behind it with the outcome of every check of the match rule:

```console
$ gpaudit show ~/Pictures/Phone/IMG_20231006_144923.jpg
/home/you/Pictures/Phone/IMG_20231006_144923.jpg
verdict     present
rule        an imported item matches it
root        /home/you/Pictures/Phone
kind        photo
taken       2023-10-06 14:49:23
sub-second  059
dimensions  4032 × 3024
camera      Google Pixel 7
size        3.1 MiB

Matched by:
  IMG_20231006_144923.jpg (import 1, /home/you/Downloads/gpaudit-2023-10, mobileUpload)
    https://photos.google.com/photo/AF1QipExample
    passed: kind, capture time, sub-second, camera, aspect ratio, title; skipped: duration
```

Each item carries its origin as the export records it, here `mobileUpload`; an item that someone else added says so, as in `fromSharedAlbum, added by someone else`. For a file that no item matches, `show` lists instead the imported items that share its capture time or name, with the checks each failed, or says that there are none.

### Verdicts

- **present**: an imported item that you added matches the file. A match has the same kind and capture time, sub-seconds equal when both sides have one, video durations at most 0.1 s apart, and photo make and model equal and aspect ratios at most 1 % apart where both sides have them; pixel sizes are not compared, because Storage saver resizes photos above 16 MP. A photo matched without a sub-second on both sides counts only when the item's title is the file name.
- **shared**: the file would be present, but someone else added every item whose match counts. Google Photos holds the file, but not as an upload of yours: nothing is missing, and whether to upload it yourself as well is up to you. An item was added by someone else when its origin is `fromSharedAlbum` or `fromPartnerSharing`; an item of any other origin is taken as yours.
- **missing**: no imported item matches the file, and an import covers its month, and the neighboring month too when the file was captured less than 24 hours from the boundary between them. Upload it.
- **pending**: no import covers the file's month yet. A file captured less than 24 hours from a month boundary waits for both months, because Google Photos may show it in either.
- **ambiguous**: the evidence does not settle it; check the file with `show`. This happens when several local files match the same item and their names do not tell them apart, when a photo's match is confirmed by neither sub-seconds nor title, when an imported item of the same name has no capture time from its media and a sidecar time within 14 hours of the file's, and when a file without a capture time shares its name with an imported item.
- **undated**: the file has no capture time, so no export can cover it. Check it by hand.

Copies of a file, files that share kind, capture time, sub-second and size, get one verdict; files without a capture time are never taken for copies. An item seen in two imports is counted once; when the two disagree on who added it, it is taken as yours.

### Limits

- **Coverage is a claim.** An export that lacks some items of a month it covers, such as one with a part missing, turns their local files into false *missing*: the cost is a duplicate upload. `import` refuses an export that shows a lost part unless `--incomplete` is given, and `db info` keeps those counts.
- **Present is a snapshot.** It says that the item was in Google Photos when the export was made.
- **Same-second files.** Files captured in the same second are told apart by sub-second, else by name. When neither tells them apart, they are ambiguous rather than present.
- **Who added an item is what the export says.** *Shared* rests on the origin in each item's sidecar. An item without one, such as a media file imported without its sidecar, is taken as yours when present and shared are told apart; it does not make a match count.
- **A renamed upload can read as shared.** A photo of yours that Google Photos holds under another name, without sub-seconds, does not count as a match. When someone else's copy bears the file's name, the file is *shared*; `show` lists both items.

## Audit in batches

A full export of a library is too large to handle at once, so audit a few months at a time:

1. Run `gpaudit plan` to see which months pending files wait for.
2. In Google Photos, create an album named `gpaudit-<range>`, such as `gpaudit-2023-10`, holding every item Google Photos shows for those months.
3. Export the album with Google Takeout, and extract every part of the export into one folder.
4. Run `gpaudit import FOLDER`, then `gpaudit plan` and `gpaudit list missing`, and upload the missing files.
5. Copy the database file somewhere safe; `gpaudit db info` shows where it is. An import cannot be rebuilt once its export is deleted.
6. Delete the export. Keep the first export that holds photos until you have checked a few of its photo verdicts with `gpaudit show`: the photo rule has not yet been checked against a real photo and its exported copy.

## Manage the database with `db`

`gpaudit db info` shows where the database is, how large it is, what each root holds and each import, with what its export lacked:

```console
$ gpaudit db info
database  /home/you/.local/share/gpaudit/gpaudit.db (default)
size      48.0 KiB

ROOT                       PHOTOS  VIDEOS  UNDATED  SCANNED
/home/you/Pictures/Camera       2       0        0  2026-11-21 22:00
/home/you/Pictures/Phone        3       1        1  2026-11-21 22:00

IMPORT  SOURCE                               COVERS   ITEMS  SIDECAR-ONLY  UNPAIRED  UNREADABLE  IMPORTED
     1  /home/you/Downloads/gpaudit-2023-10  2023-10      2             0         0           0  2026-11-23 18:00
```

`gpaudit db move PATH` moves the configured database to `PATH`, or into it when `PATH` is a directory, and uses it there from then on. It cannot be combined with `--db`: move a database named that way with `mv`.

```console
$ gpaudit db move ~/Documents
Moved the database to /home/you/Documents/gpaudit.db
next: gpaudit db info
```

`gpaudit db forget root DIR` removes a root and its files from the index. `DIR` need not exist any more, and may be a symbolic link to the root:

```console
$ gpaudit db forget root ~/Pictures/Camera
Forget /home/you/Pictures/Camera and its 2 indexed files? [y/N] y
Forgot /home/you/Pictures/Camera and its 2 files
```

`gpaudit db forget import ID` removes an import, its coverage and its items; every file then has the verdict it would have had without that import. It cannot be undone once the export is deleted:

```console
$ gpaudit db forget import 1
Forget import 1 of /home/you/Downloads/gpaudit-2023-10, covering 2023-10, and its 2 items? It cannot be rebuilt once its export is deleted. [y/N] y
Forgot import 1 of /home/you/Downloads/gpaudit-2023-10
next: gpaudit status
```

`gpaudit db reset` replaces the database with an empty one. It works even on a database written by a newer gpaudit, which this version otherwise refuses to open, and it keeps the old database until the new one is ready, so a reset that fails or is interrupted changes nothing. The roots can be scanned again with `gpaudit scan DIR...`, but the imports are lost, and cannot be rebuilt once their exports are deleted: copy the database file first.

```console
$ gpaudit db reset --yes
Reset the database at /home/you/Documents/gpaudit.db
next: gpaudit scan DIR...
```

`db forget root`, `db forget import` and `db reset` ask before changing anything. `--yes` skips the question; without a terminal to ask on, they refuse unless `--yes` is given. Ctrl-C at the question changes nothing.

**Run one gpaudit command at a time on a database.** A scan or import that finishes after `db move` copied the database, or after `db reset` replaced it, is lost, and two scans started together can register roots that overlap.

The shell completes the verdicts of `list`, the roots of `list --root` and `db forget root`, and the ids of `db forget import`; load it in bash with `source <(gpaudit completion bash)`; `gpaudit completion --help` covers the other shells. Completion only reads a database that already exists at this version's schema, and never creates or migrates one.

## Where state lives

- The database is the file `--db FILE` names; else the location `db move` saved in `$XDG_CONFIG_HOME/gpaudit/config.json` (`~/.config/gpaudit/config.json`); else `$XDG_DATA_HOME/gpaudit/gpaudit.db` (`~/.local/share/gpaudit/gpaudit.db`).

  ```sh
  gpaudit --db ~/trial.db scan ~/Pictures/Camera
  ```

- gpaudit creates a missing database only at the default location or where `--db` names it. If the database saved in `config.json` is missing, for example because its drive is not mounted, gpaudit stops with an error rather than start an empty one there.
- The database file is readable by its owner only.
- The imports live only in the database. Copy the database file before deleting an export: a `db reset`, a lost disk or a return to an older gpaudit, which refuses the newer database, would otherwise lose them.
- gpaudit never writes inside a scanned directory or an imported export, unless you put its database there with `--db` or `db move`.

## Output

Colors and bold text are used only when the output is a terminal and `NO_COLOR` is unset or empty; piped output is plain text. The progress line while metadata is read goes to standard error, and only to a terminal. The warnings of `import` go to standard error whatever it is.

## Development

```sh
make deps
make
```

`make deps` downloads the Go modules and installs the latest golangci-lint 2.x and govulncheck 1.x with `go install`, into the same directory as `gpaudit` (see [Install](#install)) and replacing any other version there. It does not install ExifTool. `make` runs `go vet`, `golangci-lint` and the tests with the race detector. The other targets:

- `make fmt` formats the code with the formatters `.golangci.yml` enables.
- `make generate` rewrites the `stringer` output.
- `make test-integration` also runs the integration tests, which run the real `exiftool`.
- `make vuln` checks the dependencies against the Go vulnerability database with `govulncheck`.
