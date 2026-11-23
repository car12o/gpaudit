# gpaudit

`gpaudit` finds which local photos and videos are not yet in Google Photos.

Google Photos' Storage saver re-encodes every upload, so a local file and its stored copy share neither bytes, size nor hash. Since 31 March 2025 the Google Photos Library API only returns media an app uploaded itself, so tools such as `rclone` and `gphotos-sync` can no longer list a library. What remains is to compare local files against Google Takeout exports by the capture metadata embedded in each file, which needs an index of the local files that survives between exports.

This release builds and maintains that local index. Comparing it against a Takeout export is not implemented yet.

## Prerequisites

- Linux. gpaudit is not tested on other systems and does not run on Windows.
- [ExifTool](https://exiftool.org) 12.38 or later on `PATH`. gpaudit runs it to read each file's type and capture metadata, and refuses an older one: before 12.38, ExifTool runs a file name that ends in `|` as a command. Check it with:

  ```console
  $ exiftool -ver
  13.55
  ```

- Go 1.27 or later, to build gpaudit.

## Install

From a checkout of this repository:

```console
$ go install ./cmd/gpaudit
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

next: gpaudit db info
```

- **What is media.** A file is a photo or a video when ExifTool reports an `image/*` or `video/*` MIME type, whatever its extension. A file of any other known type, such as a text file, is counted as *other*. A file ExifTool cannot identify, such as an empty or damaged JPEG, is counted and listed as *unidentified* and is never indexed as a photo or video: check it by hand.
- **What is skipped.** Hidden directories (such as `.thumbnails` or a trash folder), extracted Takeout exports, and symbolic links. A Takeout export is a directory named `Takeout` that holds Takeout's `archive_browser.html`, or a folder named `Google Photos`, `Google Fotos`, `Google Foto` or `Fotky Google`. Files with *unsupported names* are listed and skipped: names that are not valid UTF-8, and names that contain a line break together with `$` or `@`, which ExifTool cannot be given.
- **Capture time.** For a photo it is `DateTimeOriginal`, else `CreateDate`; for a video, `CreateDate`, else `DateTimeOriginal`. *Without capture time* counts the files that carry neither.
- **Rescans are cheap.** A file of any type is read again only when its size or modification time changed. Running `gpaudit scan` with no directory rescans every registered root; files deleted from disk leave the index.
- **Roots do not overlap.** A directory inside or containing a registered root is refused, and so is a Takeout export or a directory inside one. Another spelling of a registered root, such as a relative path, one with a trailing slash or a symbolic link to it, rescans it. A `..` in a path is resolved from the text of the path, before any symbolic link is followed. A registered root whose directory was moved, with a symbolic link left in its place, is refused, and the error says how to index it where it is now.
- **Failures change nothing.** That root's index is left as it was, the other roots are still scanned, and the command exits with status 1, when a directory cannot be read, a file cannot be opened, ExifTool fails or does not finish 200 files within 15 minutes, the root's drive goes away during the scan, or no photo or video is found under a registered root while the index holds some for it (as when its drive is not mounted, or when its last photos were deleted: then run `gpaudit db forget root`). The top directory of an ext4 drive holds a `lost+found` that only root can read, so scan the directories below it. A file deleted while the scan runs is not a failure.

## Manage the database with `db`

`gpaudit db info` shows where the database is, how large it is and what each root holds:

```console
$ gpaudit db info
database  /home/you/.local/share/gpaudit/gpaudit.db (default)
size      32.0 KiB

ROOT                       PHOTOS  VIDEOS  UNDATED  SCANNED
/home/you/Pictures/Camera       2       0        0  2026-11-21 22:00
/home/you/Pictures/Phone        3       1        1  2026-11-21 22:00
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

`gpaudit db reset` replaces the database with an empty one. It works even on a database written by a newer gpaudit, which this version otherwise refuses to open, and it keeps the old database until the new one is ready, so a reset that fails or is interrupted changes nothing. The index can be rebuilt from disk with `gpaudit scan DIR...`.

```console
$ gpaudit db reset --yes
Reset the database at /home/you/Documents/gpaudit.db
next: gpaudit scan DIR...
```

`db forget root` and `db reset` ask before changing anything. `--yes` skips the question; without a terminal to ask on, they refuse unless `--yes` is given. Ctrl-C at the question changes nothing.

**Run one gpaudit command at a time on a database.** A scan that finishes after `db move` copied the database, or after `db reset` replaced it, is lost, and two scans started together can register roots that overlap.

## Where state lives

- The database is the file `--db FILE` names; else the location `db move` saved in `$XDG_CONFIG_HOME/gpaudit/config.json` (`~/.config/gpaudit/config.json`); else `$XDG_DATA_HOME/gpaudit/gpaudit.db` (`~/.local/share/gpaudit/gpaudit.db`).

  ```console
  $ gpaudit --db ~/trial.db scan ~/Pictures/Camera
  ```

- gpaudit creates a missing database only at the default location or where `--db` names it. If the database saved in `config.json` is missing, for example because its drive is not mounted, gpaudit stops with an error rather than start an empty one there.
- The database file is readable by its owner only.
- gpaudit never writes inside a scanned directory, unless you put its database there with `--db` or `db move`.

## Output

Colors and bold text are used only when the output is a terminal and `NO_COLOR` is unset or empty; piped output is plain text. The progress line while metadata is read goes to standard error, and only to a terminal.

## Development

```console
$ make deps
$ make
```

`make deps` downloads the Go modules and installs the latest golangci-lint 2.x and govulncheck 1.x with `go install`, into the same directory as `gpaudit` (see [Install](#install)) and replacing any other version there. It does not install ExifTool. `make` runs `go vet`, `golangci-lint` and the tests with the race detector. The other targets:

- `make fmt` formats the code with the formatters `.golangci.yml` enables.
- `make generate` rewrites the `stringer` output.
- `make test-integration` also runs the integration tests, which run the real `exiftool`.
- `make vuln` checks the dependencies against the Go vulnerability database with `govulncheck`.

## Versioning

Versions follow [Semantic Versioning](https://semver.org) from `v0.1.0`. While the major version is 0, a breaking change to commands or output is called out in the changelog below and in the release tag's message.

## Changelog

### Unreleased

- `scan` indexes local photos and videos; `db info`, `db move`, `db forget root` and `db reset` manage the database.
