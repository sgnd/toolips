# Changelog

All notable changes to Toolips are listed here.

## v1.5.3 - 2027-01-01

A patch: Markdown keeps the language of code blocks, and smaller fixes found in a newcomer walk.

### Changed

- The help of every command and level ends with examples (`completion` aside), and `toolips --help` with a short list of where to start. The help of `-o` says what `auto` is.
- `snippet exec --timeout` without `--watch` answers `CANCELLED`, not `COMMAND_FAILED`, when the time ends a step that had printed its ok answer but not ended, or a step that had not started. The exit code stays 1.
- A backtick and a backslash in a web address are written as `%60` and `%5C`: link, image and canonical addresses in `web page read`, `web page extract`, `document html read`, the Markdown commands, and the text of HTML mail and EPUB books. The address means the same.
- `toolips schema` no longer lists `--help` as a flag of `schema` itself; no other command listed it.
- `toolips help [COMMAND]` prints the help of that command, as `toolips [COMMAND] --help` does (exit 0). Before, it was an unknown command (exit 2).
- `web page check` on an answer of 400 or more that is no web page is `HTTP_DENIED` (exit 5) and names the status, as for an HTML page. Before, it was `DATA_UNSUPPORTED` (exit 2), without the status.
- `image compress`, `resize`, `crop`, `rotate`, `edit` and `strip` refuse a `--to` that names a format Toolips does not write (`.webp`, `.bmp`, `.tif`, `.tiff`, `.heic`, `.heif`, `.avif`) as `USAGE` (exit 2). Before, they wrote another format under that name (exit 0).
- `snippet exec` shows the answer of each step in text output, up to 64 KiB for each step. The JSON is the same.
- `file list` says in text how many hidden files and folders it left out; its help and that of `file hash` say what each does with them.
- An everyday synonym of a command, such as `info` for `show` or `join` for `merge`, gets that command as a suggestion. It stays an unknown command (exit 2).
- `document markdown format` keeps front matter as it is: keys between lines of `---` or `+++` at the start of the file. Before, it became a rule and a heading.
- A line break inside a paragraph is written as two spaces at the end of the line by `document markdown format`, `document html convert`, `web page read` and in the text of HTML mail and EPUB books, where it was read as a space.

### Fixed

- `network http show` and the `web` commands name a server that answers in plain HTTP on an https address, with the command to run instead. The command keeps the path of the address, unless the address has a query.
- `--help` and `-h` show the help also right before `-o` (`toolips --help -o text`), where they gave a usage error (exit 2).
- `snippet exec -o json` has the key `snippet` once in `data`: the name of the snippet.
- `web page read`, `extract` and `check` say in a sentence that an answer without a Content-Type is no web page, where they said `answered -`.
- `image convert` says that WebP, BMP and TIFF are read but not written, and that HEIC and AVIF are neither.
- `file encrypt` says where `age-keygen` comes from.
- `snippet exec --watch` counts a file as stopped (`data.stopped`), not failed, when `--timeout` ends its step after the step printed its answer but before its process ended, or right before the step started.
- The README says how to install with `go install`.
- The README and the agent skill say that the `web` commands and `engine install` use `HTTP_PROXY` or `HTTPS_PROXY` when set, as `network http show` and `network domain list` do.
- `document markdown format` and `document html convert` keep the language of code blocks, table alignment, link and image titles, task list boxes, the lines of a code block and the text of table cells. The help says what is left out. `web page read` and the text of HTML mail and EPUB books get the same, but `web page read` leaves titles out.
- In all of these, text that looks like a list, a rule or a mark stays text; a link around blocks gives each block the link; and a link with no text and a relative address is written as a link.
- Every PDF command names a PDF that is damaged, empty or no PDF in plain words, where it gave the last words of the PDF library. `document pdf check` names `--strict` only when it was given.
- `document pdf compress` says when the copy is larger than the input.
- `-` given to a command that does not read standard input says so, where it said `-: no such file`.
- A command that writes one PDF (`document pdf merge` and the others, `image merge`) says in its note when the name of `--to` does not end in `.pdf`.

## v1.5.2 - 2026-12-31

A patch: smaller fixes found in a newcomer walk.

### Changed

These change the exit code of stable commands for an input that a script should not take as good:

- `data yaml check` and `data toml check` on an empty input (0 bytes) are `YAML_INVALID` and `TOML_INVALID` (exit 2), as `data csv check`, `json check` and `xml check` are, not valid (exit 0). An empty file is valid by both specs, but it is how a failed download or export looks.
- `file check --sum-file` refuses a list saved from `file hash --key-file` as `SUM_FILE_INVALID` (exit 2) with a hint about the key. Such a list holds HMACs, not checksums; before, every file was a mismatch (`HASH_MISMATCH`, exit 1) with a hint to download it again.
- `file move` to a folder that does not exist, or of a folder into itself, says so in plain words, also in a dry run, where it printed the system's error with a hint about write access (and a dry run answered ok).

### Fixed

- A misspelt command name after a flag that takes a value (`toolips document pdf --to x.pdf mrege a.pdf`) names the misspelt word, not the flag's value.
- The summary of `file check` names the states that failed (`1 of 2 files are not ok: 1 missing`), not "did not match" for a file that is missing or not in the list.
- The help of `file hash` says that a folder gives its dot files too and that a symlink is hashed as the file it points to, where `file list` hides dot names without `--all` and shows links as links.
- `NEEDS_PERSON` names the test the caller failed (`standard input is not a terminal`, `the variable CLAUDECODE is set`, or the agent program above Toolips) and says what to change, where it said "an agent may not run it" also to a person with a pipe on standard input.
- `security certificate check --host` on a certificate with no subject alternative name says so, and that its common name does not count, where it said only "does not name" the host. The help says the same.
- `network http show` and the `web` commands answer `TLS_FAILED` (exit 4, as before) for a host whose certificate this machine does not trust, with the reason and a hint to run `network tls check` on it, where they answered `HOST_UNREACHABLE` with Go's error text. Without a scheme, the hint says that https:// was used.
- `schema` gives `network port list` the tier `read`, and its short help says that another host needs `--yes`. The command asks only for a host other than this computer; the schema said `confirm` for every host.
- The table of exit codes in the README and the agent skill says that `PDF_PASSWORD_WRONG` also answers a locked PDF given to a command that takes no password.
- `image compare` says `less than 0.01%` in text for a few different pixels in a large picture, where it said `0%`. In `-o json`, `different_percent` stays cut to two decimals and `different_pixels` has the count.
- The help of `--pretty` says when it matters: it indents JSON when output is piped; JSON at a terminal is indented already, and text output has no JSON.
- `document pdf compress` says the size before and after (`9198 bytes to 8040 bytes (87%)`) in its note, also in `-o json` (`data.note`).
- The help of `--to`, the README and the agent skill say that its extension names the format only where the command writes several; a command with one output format, such as `document pdf merge`, writes that format whatever the name.
- A `--pages` list with a comma (`1-2,l`, `1,3`) works in `document pdf rotate`, `edit --watermark` and `--number`, `resize` and `crop`, where it failed with `PDF_INVALID` "invalid syntax": the list reached the PDF library as one item.
- A bad `-o` value (`-o xml`) is a usage error that follows `-o auto`: text at a terminal, JSON when piped. Before, it was JSON at a terminal too.
- The help of `document pdf show` and the README section "Stability" say that on a locked PDF, `data.files[].locked` is true and `pages`, `form` and `signatures` were not read and hold their zero values, so a reader checks `locked` first. No field changes.

## v1.5.1 - 2026-12-30

A patch: commands that answered ok on a wrong or partial result now say so.

### Changed

These change the exit code or answer of stable commands; each corrects a wrong answer (details under Fixed). A script that relied on the old answer sees a different exit code:

- `document pdf check`, `show`, `merge` and every other PDF command answer `PDF_INVALID` (exit 2) for a PDF cut short (no `%%EOF` in its last 1024 bytes), where `check` said `valid PDF` and the others answered ok (exit 0).
- `web page check` on a page that answers 400 or more ends in `HTTP_DENIED` (exit 5) instead of ok (exit 0); the result still prints.
- A `--pages` that names a page the PDF does not have is `USAGE` (exit 2), also in a dry run, in `document pdf rotate`, `page delete`, `page extract`, `page move`, `page list`, `image list`, `edit --watermark` and `--number`, `resize` and `crop`. Before, the range was clipped or the page skipped and the command answered ok (exit 0), or `page list` and `image list` gave an empty list.
- `data csv check` on an empty input (0 bytes) is `CSV_INVALID` (exit 2), as `data json check` and `data xml check` are, not `valid CSV: 0 rows`.
- `document pdf merge --dry-run` reads each input as the real run does: a locked or broken input fails the dry run as it fails the run.

Other text in the answers:

- A usage error found before the command runs (a missing argument, an unknown flag) follows `-o auto` as every other answer does: text at a terminal, JSON when piped. Before, it was JSON at a terminal too.
- A misspelt command name with a flag after it (`toolips documnet pdf merge a.pdf b.pdf --to x.pdf`) says `unknown command "documnet"` with the close name, not `unknown flag: --to`.
- `document pdf show` on a locked PDF says `pages unknown (locked), form unknown (locked), signatures unknown (locked)` in text. In `-o json` the types stay as they are: `pages` 0, `form` and `signatures` false, and `data.files[].locked` true says they were not read.
- `web site list` prints "not everything was checked (see above): no verdict" in place of "no problems found" when `--max-pages` or robots.txt left pages out.

### Fixed

- `document pdf check` no longer says `valid PDF` for a PDF cut short after its objects: pdfcpu rebuilt the missing cross-reference table and reported nothing. The one input check every PDF command runs now looks for the end-of-file marker.
- `file check --sum-file` reads the JSON answer of `file hash`, which is what `toolips file hash FILE > sums.txt` saves (output that is not a terminal is JSON). The help of `file hash` says so, and that `-o text` gives the sha256sum format.
- `document pdf merge` with a locked input names that input in the error and in the `decrypt` hint, not the first input.

## v1.5.0 - 2026-12-30

New `file` commands (experimental: the README section "Stability" and each command's help say so), the engine, video, audio, Office and archive commands of v1.4.0 made stable, and fixes that make checking commands give no clean verdict after a failure.

### Now stable

The 22 commands that were experimental in v1.4.0 are now stable, as the v1.4.0 notes promised: `engine install`, `list`, `test` and `uninstall`, `status`, `video convert`, `compress`, `trim`, `extract` and `show`, `audio convert`, `compress` and `trim`, `document word convert`, `sheet convert`, `slide convert` and `pdf convert`, and `archive list`, `check`, `extract`, `create` and `convert`. Until v2.0.0 each keeps its name, each of its flags keeps its name and meaning, and each field of its `-o json` answer keeps its name and type; its error codes keep their meaning and exit code. Their help no longer ends with the experimental sentence. A test runs each of them on local files, with stand-in engines, and pins every field of its `data` with its JSON type. The `file` commands added in this release are experimental.

### Added

- `file show`, `list`, `compare` and `move` (experimental). `show` names what a file holds by its first bytes, never its name, with a MIME type, size, mode and time; symlinks are shown, not followed. `list` lists a folder (`--recursive`, `--all` for dot names) and with `--duplicates` groups files with the same content (same size, then SHA-256). `compare` gives the offset of the first byte that differs. `move` renames a file or folder and never replaces what is at the new path: the system call refuses it (`renameat2` with no-replace on Linux, `renamex_np` with exclusive on macOS, `MoveFileEx` without replace on Windows), so nothing that appears there in the meantime is lost; other systems and moves to another disk are refused.
- `file encrypt` and `decrypt` (experimental), in the age format through `filippo.io/age` v1.4.0: to post-quantum public keys (`--recipient-file` with `age1pq1...` recipients, ML-KEM-768 with X25519; a classic `age1...` key is refused) or with a passphrase (scrypt) from `--passphrase-file` or asked at a terminal with no echo, never as an argument. Outputs get mode 0600 and appear only when whole, through the no-replace rename of `file move`: without `--overwrite` neither command replaces a file, also one that appears while it runs. A recipient file is read whole (up to 1 MiB, at most 100 recipients) or refused. A key or passphrase that does not open the file is `PASSWORD_WRONG` (exit 4); a damaged or changed file is the new `ENCRYPTED_FILE_INVALID` (exit 2). Make a key pair with `age-keygen -pq`.
- New flags in the shared dictionary: `--recursive`, `--all`, `--passphrase-file`, `--recipient-file`, `--identity-file`.
- New modules: `filippo.io/age` v1.4.0 and `filippo.io/hpke` v0.4.0 (both BSD-3-Clause).
- `toolips --version` and `toolips -v` print what `toolips version` prints, as text, like `--help`.
- `document pdf merge` reads a quoted glob (`"*.pdf"`) as its files, in name order, as the image commands do. A file it finds that way is never the output.
- `install.sh` shows curl's progress bar while it downloads the archive, when its error output is a terminal.

### Changed

- The help of `agent skill install`, the README, AGENTS.md and the skill say exactly which callers the person tier stops: a caller counts as a person only when standard input is a terminal, no agent variable Toolips knows is set, and no agent program it knows runs above it. More agent environment variables are recognised: `AI_AGENT`, `CLAUDE_CODE`, `CODEX_CI`, `CODEX_THREAD_ID`, `OPENCODE_CLIENT`, `AUGMENT_AGENT`, `ANTIGRAVITY_AGENT`, `COPILOT_CLI` and `COPILOT_AGENT_SESSION_ID`.

These change the exit code or result of stable commands; each corrects a wrong answer (details under Fixed):

- `web site list` exits 5 (`HTTP_DENIED`) instead of 0 when a page or a named sitemap fails; the list still prints first.
- `snippet exec --watch` ends with an error instead of ok when a step failed on a watched file.
- `document pdf show` on a PDF that needs a password answers ok (exit 0, with `locked`) instead of `PDF_PASSWORD_WRONG` (exit 4).

Four answers change for an input that is missing or empty. A script that relied on the old answer sees a different exit code or message:

- A `text` command with no TEXT, no `--file` and nothing on standard input is `USAGE` (exit 2), not the answer for an empty text (`text hash` gave the SHA-256 of nothing). Give `""` for the empty text.
- An empty password, token, key or passphrase read from standard input (as `security password check` reads one) says "no password was given: standard input was empty", with the hint on how to give it, not only "the password is empty".
- A wrong number of arguments says it in words with the usage line: `toolips document pdf show needs at least 1 argument, got 0`, hint `usage: toolips document pdf show FILE [FILE...]`, not cobra's "requires at least 1 arg(s), only received 0". The code stays `USAGE` (exit 2).
- `document pdf merge` with fewer than two PDFs, after a glob is read, says `merge needs at least 2 PDFs, got 1`.

Other text in the answers:

- `snippet exec` in text mode prints each step line once, on stderr as the step ends; the answer no longer prints them again. The hint of a failed step leaves out the `-o json` the step ran with.
- `snippet create`, `show`, `list` and `exec` say what the tier means: `tier confirm: needs a yes`, `tier read: only looks`. The help of the snippet commands explains the tiers.
- A PDF command whose input is not a PDF names it: `fake.pdf is not a PDF (no header version available)`.
- `document html read` labels a link with no host in a file on disk `relative`, not `other host`.
- `web page read` and `document html convert` keep a space between a link or picture and the next one.
- An output folder that is missing and cannot be made says so: `cannot write /x: the folder does not exist and could not be made (...)`. Missing folders that can be made are still made; the help of `--to` now says so.
- A dry run onto an output that exists still stops with `OUTPUT_EXISTS` (exit 8), as the real run would, and now says that in its message.
- The help of `document pdf merge` says it adds a bookmark per input and writes `merged.pdf` without `--to`; the help of `schema` says `completion` is not in it. The README says a bare level answers `USAGE` when piped, and to run `agent skill install` in your own terminal.

### Fixed

- A checking command no longer prints "no problems found" after a failure or skipped work. The clean verdict is now printed only when the check ran to its end; above an error there is none.
- `web site list`: a page that answers 400 or more (also the start page), a page that cannot be fetched or is redirected to another host, and a sitemap that robots.txt names but that cannot be read are problems; the list still prints and ends in `HTTP_DENIED` (exit 5). Before, it said "no problems found" and exit 0. New field `data.failed` counts them. A start page robots.txt disallows no longer prints an empty word (`from the ,`).
- `network email test`: a server that is no mail server, cannot be reached, or fails the TLS handshake of `--tls` no longer prints "no problems found" above the error.
- `snippet exec --watch`: a step that fails on a watched file no longer ends the run as ok. The watch goes on; at `--timeout` the run ends with the error of the first file that failed, and the new field `data.failed` counts those files. A step that `--timeout` cuts off while it runs is no failure: the new field `data.stopped` counts it.
- `document pdf check`: a signature that cannot be checked in full here is named on the file's line ("1 signature (1 not checked in full: read its problems)"), so "valid PDF" never reads as a valid signature.
- `document pdf show` on a PDF that needs a password (as `document pdf encrypt` makes it) shows its version, size and that it is encrypted, without the password, and says how to read the rest; before, it failed with `PDF_PASSWORD_WRONG`. New field `data.files[].locked`.
- `network tls check` on a host whose certificate this machine does not trust (self-signed, a private CA, another name, expired) shows the certificate's dates, subject and issuer, and says in plain words why it is not trusted, still with `TLS_FAILED` (exit 4). New field `data.untrusted`.
- `document pdf image extract` on a PDF without pictures says "the PDF holds no pictures", not that it saved them.
- A mistyped command offers the close spelling in text too ("Did you mean "merge"?"), as JSON did in `error.suggestion`.
- README, Uninstall: an install with `--project` has its own line (`rm -rf .claude/skills/toolips .agents/skills/toolips`); a docs test holds the section to every folder Toolips writes on each system.
- README: a compare command gives exit 0 when its inputs differ, and a check command fails when its check fails; this was said in each command's help only.
- README, Uninstall: step 4 said Toolips keeps no cache or log, untrue since v1.4.0. Step 3 now names everything in the folder `toolips`: `snippets`, `config.json`, `engines` and `runs`. A docs test holds the README to the names the code writes.

## v1.4.0 - 2026-12-29

### Experimental commands

Every command added in this release is experimental: the list is in the README section "Stability", and the help of each ends with the same sentence. For you this means:

- The command works and is tested, as any other.
- Its flags, its output and its error codes may still change before it is called stable, in the next minor release at the latest. A script or agent that relies on one should pin the Toolips version.
- A bug in it counts like a bug in any other command: report it and it gets fixed.

### Now stable

The 84 commands that were experimental in v1.3.0 are now stable, as the v1.3.0 notes promised: the `data json`, `yaml`, `xml`, `toml` and `csv` commands added then, `text edit`, `query`, `split` and `create`, `video subtitle convert` and `edit`, `time` and `number`, `security password` and `certificate`, the `document pdf` commands added then (`check`, `resize`, `crop`, `strip`, `image list`, `bookmark`, `attachment`, `form`), `document markdown`, `html`, `mail` and `ebook`, `network dns check`, `domain check`, `ip list`, `port list`, `route show`, `email read` and `email test`, `web page` and `web site list`, `image compare`, `qr read`, `barcode create`, `icon create`, `chart create` and `color`, and `snippet` and `config`. The full list is in the README section "Stability". Until v2.0.0 each keeps its name, each of its flags keeps its name and meaning, and each field of its `-o json` answer keeps its name and type; its error codes keep their meaning and exit code. Their help no longer ends with the experimental sentence. A test runs each of them on local files and pins every field of its `data`, nested ones too, with its JSON type.

The README command table no longer marks `data json format`, `check` and `convert`, `data yaml convert` and `data csv convert` experimental: they have been stable since v1.3.0.

### Added

- `engine install`, `list` and `uninstall` (experimental): an outside program that some commands run, downloaded only on `engine install NAME`, one at a time, after one yes (an agent needs `--yes`). The size and SHA-256 of each build are pinned in Toolips and checked before the program is unpacked or made executable; a download that differs is `HASH_MISMATCH` and nothing is kept. Only https, redirects only to the pinned hosts. Engines live in the folder `engines` of Toolips' own folder. A connection that breaks during the download is tried again up to four times, from the bytes already received when the server allows it, else from the start; the size and SHA-256 of the whole file are still checked at the end. A connection that keeps breaking is `HOST_UNREACHABLE` (exit 4), with a hint about the connection.
- `engine test NAME` (experimental): runs the copy of an engine that commands use with its version flag and prints its version, path and whether it is the installed copy or the one on PATH.
- The first engine: ffmpeg 9.1 (GPL-3.0-or-later), builds by Martin Riedl for macOS and Linux (amd64, arm64) and by gyan.dev for Windows (amd64). Windows on arm64 has no pinned build: put ffmpeg on PATH.
- `video convert` and `audio convert` (experimental), through ffmpeg: the installed, checked copy first, else the one on PATH, and the answer names which ran (`data.engine`); without either `ENGINE_MISSING` (exit 3) with the install line. ffmpeg reads and writes local files only, and reads only single media files, never a playlist or a list of other files. An engines folder that is a symlink, another user's, or writable by others is `WRITE_FAILED`.
- `video compress`, `trim`, `extract` and `show`, and `audio compress` and `trim` (experimental), through ffmpeg with the same rules as `convert`. `--start` and `--end` take seconds or `[HH:]MM:SS`; `video compress --crf` 18 to 35; `audio compress --bitrate` 32 to 320 kbit/s; `video extract` writes the sound or one frame (PNG, JPG); `video show` reports format, length, bitrate and streams and writes nothing.
- Long runs and `status` (experimental): every `video` and `audio` command that runs ffmpeg runs it in a process of its own and waits up to `--wait` (90s by default). A run that takes longer goes on, and the command answers `RUN_WAIT_TIMEOUT` (exit 7) with the run's ID, state and log. `--attach ID` waits again (`--offset N` reads the log from byte N) and prints the run's own answer and exit code when it ends; `--attach ID --stop` stops a run, `--attach ID --remove` removes an ended one. `toolips status` lists the runs. One engine runs at a time; the next run says it is queued. Runs live in `runs` in Toolips' own folder, are removed once read or after 7 days. On Windows the commands run in the foreground and `--attach` and `status` are refused.
- The second engine: LibreOffice 26.8.4 (MPL-2.0) from The Document Foundation, for macOS (arm64 288 MiB, amd64 296 MiB, the app copied out of the disk image, which is mounted read-only and hidden) and Linux (amd64 212 MiB, arm64 201 MiB, the files of the Debian packages taken without installing them; needs `xz`). No package script or installer runs, and no admin rights are needed. Windows has no pinned build: put `soffice` on PATH.
- `document word convert`, `sheet convert` and `slide convert` (experimental), through LibreOffice: a text document (DOCX, DOC, ODT, RTF) to PDF, DOCX, ODT or RTF, a spreadsheet (XLSX, XLS, ODS) to PDF, XLSX or ODS, a presentation (PPTX, PPT, ODP) to PDF, PPTX or ODP. `document pdf convert` (experimental) writes a PDF as DOCX or ODT. Each run has a new empty LibreOffice profile with macros off and no link updates, the input is read with the filter of its extension only, and the answer names the copy that ran (`data.engine`); without one `ENGINE_MISSING` (exit 3) with the install line. They run as long runs like the ffmpeg commands (`--wait`, `--attach`, `status`).
- `archive list` and `check` (experimental): zip, tar and tar.gz with the standard library, read by their first bytes; nothing is written. `list` shows each entry's name, type, mode, size, time and link target. `check` reads every entry to its end: a damaged archive or a zip entry with a wrong checksum is `ARCHIVE_INVALID` (exit 2), and an entry whose name or link leaves the archive's folder is listed and makes the check `ARCHIVE_UNSAFE` (exit 2). Names are judged the same on every system: an absolute path, `..`, a backslash, a colon, a control character, a name Windows keeps for a device, a symlink whose target holds `..`, and an entry under a link an earlier entry made are all unsafe. Devices, FIFOs and setuid, setgid or sticky files are listed under `special`. A zip whose end record states more entries than the cap, or a directory over 64 MiB, is refused before its directory is read. Up to 100,000 entries and 4 GiB unpacked, counted while reading, not from the sizes the archive claims: past that it is `INPUT_TOO_LARGE`. A damaged archive is `ARCHIVE_INVALID` (exit 2). New error codes: `ARCHIVE_INVALID`, `ARCHIVE_UNSAFE`.
- `archive extract` (experimental): unpacks into `--to-dir`. Every entry is checked before one is written: an entry whose name or link leaves the folder makes the whole archive `ARCHIVE_UNSAFE` (exit 2), and nothing is written (`--dry-run` runs the same check). Files are written through a folder handle that cannot leave the target, never over a file of the same name, with mode 644 (755 when marked executable) less the umask; links and devices are not written and the answer names them. The files reach the folder only when every one is written. The caps of `list` and `check` hold while writing, and a target folder that is a symlink is refused.
- `archive create` and `convert` (experimental): `create` packs files and folders into a zip, tar or tar.gz (`--to` picks the format), folders in name order; symlinks are not followed or packed, and entries get mode 644 or 755 and no owner. `convert` writes an archive again in another of the three formats, after the same check as `extract`: an entry that leaves its folder is `ARCHIVE_UNSAFE` and nothing is written; links are left out. A 7z or rar archive is `ENGINE_MISSING` (exit 3) for every archive command: Toolips has no 7-Zip engine yet.

## v1.3.0 - 2026-12-28

### Experimental commands

Every command added in this release is experimental: the list is in the README section "Stability", and the help of each ends with the same sentence. For you this means:

- The command works and is tested, as any other.
- Its flags, its output and its error codes may still change before it is called stable, in the next minor release at the latest. A script or agent that relies on one should pin the Toolips version.
- A bug in it counts like a bug in any other command: report it and it gets fixed.

The commands that were experimental in v1.1.1 (`text encode`, `decode` and `hash`, `security secret create` and `uuid create`, `file hash --key-file`, `data json format`, `check` and `convert`, `data yaml convert`, `data csv convert`) are now stable. Stable means: until v2.0.0 the command keeps its name, each of its flags keeps its name and meaning, and each field of its `-o json` answer keeps its name and type; its error codes keep their meaning and exit code. A later 1.x release may add a flag or a field, and may change the text output for people. This is the promise of the README section "Stability"; a test pins the JSON fields of each of these commands.

### Added

- `data json show`: the shape of JSON (top value, depth, keys, how many values of each kind).
- `data json query`: select values with a JSONPath query (RFC 9535); each match keeps its key order and number digits, with its normalized path in `-o json`.
- `data json compare` and `data yaml compare`: the values added, removed or changed between two files, by path. Key order does not count; `1.0` equals `1`. Files that differ exit 0 with `same: false`.
- `data json create`: sample JSON that fits a JSON Schema, with `--count` and `--seed`.
- `data yaml format` and `data yaml check`.
- `data xml format`, `check`, `convert` (to JSON or YAML) and `query` (XPath 1.0). No DTD is read: a DOCTYPE that declares an entity is `DATA_UNSUPPORTED` (the input cannot be read), and nothing is fetched.
- `data toml format`, `check` and `convert` (to JSON or YAML).
- Two error codes at exit 2: `XML_INVALID` and `TOML_INVALID`, input that is not valid in that format, with the line.
- `THIRD_PARTY_NOTICES.md`: the licence of every module built into the binary.
- `github.com/pelletier/go-toml/v2` v2.4.3, `github.com/theory/jsonpath` v0.13.1 and `github.com/antchfx/xmlquery` v1.5.2 (all MIT) for the TOML, JSON query and XML commands, in the third-party notices; they bring `github.com/antchfx/xpath` and `github.com/golang/groupcache`, and move `gopkg.in/yaml.v3` to v3.0.6.
- `text edit`: replace what a regular expression matches (`--replace`, `--with`), tidy spaces and blank lines (`--trim`), drop repeated lines (`--unique`) and sort lines (`--sort`).
- `text query`: the matches of a regular expression, with the line, column and groups of each; `--ignore-case`, `--limit`.
- `text split`: cut a text into parts by `--lines`, `--bytes`, `--tokens` (an estimate of 4 characters a token) or Markdown `--headings`; printed, or written with `--to-dir`.
- `text create`: `lorem` placeholder text (`--words`) and `ulid` IDs (`--count`). UUIDs stay at `security uuid create`.
- `video subtitle convert` (SubRip to WebVTT and back) and `video subtitle edit` (`--shift`, `--stretch`). Subtitles are read as text: no engine is needed.
- `time show`, `time convert` and `time compare`: times in any zone of the built-in IANA database, Unix times, calendar and elapsed differences; `time cron show`: a cron schedule in words and its next runs.
- `number convert` (bases 2 to 36 and Roman numerals) and `number unit convert` (eleven kinds of units).
- `data csv format`, `check`, `edit`, `split`, `compare` and `create`, with the standard library's `encoding/csv`. `format`, `check`, `edit` and `split` read one row at a time: `check` lists every bad row with its row, line and column; `split` writes files of `--rows` N rows, each with the header, and refuses to replace a file before it writes any. A row may be at most 1 MiB.
- `security password check`: a strength score of 0 to 4 worked out on this machine (length, kinds of characters, repeats and sequences, and a built-in list of the 1000 most common passwords from SecLists, MIT licence); the method is in the help. With `--hash-file` it checks the password against a bcrypt or Argon2id hash; an Argon2id hash that asks for more than 256 MiB or 16 passes is `PASSWORD_HASH_INVALID`. No breach service is asked.
- `security password hash`: Argon2id (the default) or bcrypt (`--cost`). A password comes from `--password-file` or stdin only and is never printed.
- `security certificate show`, `check` and `convert`: PEM, DER and PKCS#12 certificate files, read locally. `check` lists the dates, chain, host and key checks; `convert` writes PKCS#12 with AES-256-CBC and a key only to a file of mode 0600 (on Windows the file takes the access rules of its folder). P7B is not supported.
- Five error codes: `CERTIFICATE_INVALID`, `CERTIFICATE_CHECK_FAILED`, `CERTIFICATE_KEY_MISMATCH` and `PASSWORD_HASH_INVALID` (exit 2); `PASSWORD_WRONG` (exit 4), a password that does not match its hash or does not open a PKCS#12 file.
- `software.sslmate.com/src/go-pkcs12` v0.8.0 (BSD-3-Clause) for PKCS#12, in the third-party notices with the SecLists list.
- `document pdf check`: checks PDFs against the PDF specification (`--strict` for the letter of it) and each digital signature, on this machine with no network; active content such as scripts is listed as warnings.
- `document pdf resize` (`--paper` or `--factor`) and `document pdf crop` (`--margin`, in points or percentages, CSS order).
- `document pdf strip`: removes the metadata, annotations (form fields stay), JavaScript and launch actions, and empty pages; `--metadata`, `--annotations`, `--scripts`, `--empty-pages` choose.
- `document pdf image list`, `bookmark list` and `edit` (from JSON, `--add`), `attachment list` and `extract` (each file under the last part of its name, inside `--to-dir`; up to 10,000 files and 1 GiB), `form show` and `edit` (fill from a JSON object of names and values).
- Error code `PDF_SIGNATURE_INVALID` (exit 2): a PDF signature that does not match its bytes or certificate.
- `--from FILE` in the flag dictionary: the JSON data of `bookmark edit` and `form edit`.
- `data json query --timeout` and `data xml query --timeout`: stop a query that runs longer; no limit unless given.
- `network dns check`: the name servers of a domain, each asked directly (answers with authority for the zone, SOA serial, open zone transfer), and DNSSEC (DNSKEY and DS records, and whether the resolver checked them); `data.problems` states what is wrong. It connects only to the DNS resolver and the domain's own name servers.
- `network domain check`: whether a domain name is still free, from DNS only (`no`, `likely` or `unknown`); the registry's RDAP service is not asked.
- `network ip list`: the devices on a local IPv4 network of at most 1024 addresses (private, shared, loopback or link-local ranges only), found by a TCP knock on a few common ports. An agent needs `--yes`.
- `network port list`: the open TCP ports of one host (`--ports`, else 27 common ones). A host other than this computer needs `--yes` from an agent; such a host gets at most 16 connections at once, a local network 64.
- `network route show`: the route to a host, hop by hop, with times and loss, by ICMP echo (IPv4). Without an ICMP socket (Linux without `net.ipv4.ping_group_range`) it is `COMMAND_FAILED` with the setting to change.
- `network email read`: the header of a message (senders, the servers it passed with delays, SPF, DKIM and DMARC results, DKIM signatures, notes such as a Reply-To of another domain) or a DMARC aggregate report (XML, gzip or zip, up to 32 MiB unpacked). Reads the file only. The text form shows a line break inside a value as `\n` or `\r`, so each value stays on its line.
- `network email test`: a mail server's greeting, EHLO extensions, STARTTLS with its certificate, and with `--relay` whether it relays for anyone (no data is sent). A test message is sent only with `--send`, `--sender` and `--recipient`, and an agent needs `--yes`.
- `web page read`: a web page as Markdown, its main content only (main, article, role="main", else the body without navigation, header, footer and forms); the text form starts with a comment naming the page.
- `web page extract`: the meta data (title, description, lang, canonical, robots, viewport, Open Graph), headings, links and images of a web page; at most 1000 links and images and 500 headings.
- `web page check`: status, redirects and time; title and description length, h1 count, lang, viewport, images without alt, http resources on an https page, noindex, and on https the HSTS, CSP and X-Content-Type-Options headers. Follows no link.
- `web site list`: the pages of one host from its sitemap (robots.txt Sitemap lines, else /sitemap.xml) or else from its links, one request at a time with at least 0.5 s between two (or robots.txt's Crawl-delay, up to 10 s), never a page robots.txt disallows; `--max-pages` (default 20, at most 1000), more than 20 needs `--yes` from an agent.
- The `web` commands fetch only the URL or host named: http and https, up to 4 redirects on the same host, internal addresses after the first request only when that one was internal, 8 MiB of a page, `--timeout` for each request. The HTML is read with `golang.org/x/net/html`, already in the binary.
- `image compare`: two pictures pixel by pixel, the pixels that differ and the largest channel difference; `--threshold`, and `--to` writes a diff picture (the differing pixels in red). Pictures that differ exit 0 with `same: false`.
- `image qr read`: the text of a clean QR code picture, read by our own reader (no new module): upright, dark on light, undamaged, such as one from `image qr create`. Every error correction byte is checked and none corrected, so a damaged code is `IMAGE_INVALID`; photos and turned codes are not read. Kanji and codes split over several symbols are `FORMAT_UNSUPPORTED`.
- `image barcode create`: a Code 128 (up to 80 printable ASCII characters) or EAN-13 (`--kind ean13`) barcode PNG, with `--scale` and `--height`.
- `image icon create`: an ICO file with one PNG picture of each of `--sizes` (16 to 256 pixels by default), written by our own code.
- `image chart create`: a bar, line or pie chart from a CSV of label,value rows, as SVG (our own code) or PNG (drawn with `golang.org/x/image/vector`, from the `golang.org/x/image` module already in go.mod).
- `image color convert` (hex, `rgb()`, `hsl()`, `cmyk()`, each written in all four forms) and `image color extract` (the main colours of a picture, `--colors`).
- `github.com/boombuler/barcode` v1.1.1 (MIT) for `image barcode create`, in the third-party notices.
- `document markdown convert`: Markdown to HTML (a whole document, or `--fragment`), with `github.com/yuin/goldmark/v2` v2.1.17 (MIT). Raw HTML in the Markdown and links whose scheme may run code are left out; a check refuses HTML that holds a script, an event handler or a `javascript:` address. `document markdown format`: Markdown written again in one style.
- `document html read` (title, meta data, headings, links, images, words), `document html convert` (to Markdown, with the converter of `web page read`) and `document html format` (`--indent`, `--minify`; our own code, no minifier module).
- `document mail read`: the header, text and attachments of a mail message; `document mail extract`: its attachments into a folder, through `os.Root`, never outside it. Up to 64 MiB, 1000 parts and 500 attachments.
- `document ebook read`: the details and chapters of an EPUB book, and its text as Markdown with `--text`; read in memory with caps on files, chapters and unpacked bytes.
- Error code `ENGINE_MISSING` (exit 3) is now in use: `document markdown convert` and `html convert` give it for a PDF or Word target; its hint says engines come in a later release.
- Error code `SMTP_FAILED` (exit 5): a mail server that refused a step of `network email test`, or does not speak SMTP.
- `github.com/miekg/dns` v1.1.74 (BSD-3-Clause) for `network dns check` and `domain check`, in the third-party notices; it moves `golang.org/x/net` to v0.63.0 and `golang.org/x/crypto` to v0.59.0.
- Two error codes: `SUBTITLE_INVALID` (exit 2), a subtitle file that is not valid SubRip or WebVTT, with the line; `QUERY_TIMEOUT` (exit 7), a query that ran past its `--timeout`.
- `snippet create`, `edit`, `exec`, `list`, `show`, `rename` and `remove`: a saved chain of Toolips commands. Each step is one Toolips command, read without a shell, and runs as the same binary; no other program runs. `exec` adds the INPUT files to each step, stops at the first step that fails, and with `--watch DIR` runs on each new file of a folder until Ctrl-C (`CANCELLED`) or `--timeout`. Its tier is the highest of its steps; a step that writes or uses the network makes it need `--yes` from an agent, one yes for every step.
- `config get`, `set` and `show`: two settings, `output` and `pretty`, applied at a terminal only, so piped output never changes. A flag on the command line wins; any other key is refused. A settings file that cannot be read never stops another command: it runs on its defaults and says so once on stderr.
- The help of every experimental command ends with one sentence: "Experimental: this command works and is tested, but its flags, output and error codes may still change before it is called stable." A test walks the command table and fails when an experimental command lacks it, or a stable one has it.
- Toolips now keeps files on disk, only those you save: snippets and settings as JSON files (with a version field, at most 64 KiB) in the folder `toolips` of the user's config folder (`os.UserConfigDir`), mode 0600 in a folder of mode 0700, written whole or not at all. On Windows the files take the access rules of that folder, in the user's profile. The README sections on privacy, stability and uninstall say so.
  - Snippets: one file per snippet, `toolips/snippets/NAME.json`.
  - Settings: one file, `toolips/config.json`.
- The README section "Stability" has a new row, "Settings": Toolips reads only `toolips/config.json` and only the keys `toolips config` lists; a setting never changes piped output, a flag wins over it, and a settings file that cannot be read never stops a command other than `config get`, `set` and `show`.

### Changed

- The help of `--indent` and `--minify` no longer names JSON, as XML, YAML and TOML take them too.
- A file of `--password-file`, `--hash-file` or `--key-file` that cannot be opened is named by its flag: the message and the command in the hint show `FILE`, not the path.
- Every command that writes a changed copy of a PDF stops at a signed input, as `page move` did: `merge`, `split`, `compress`, `rotate`, `encrypt`, `edit`, `page extract`, `page delete`, `resize`, `crop`, `strip`, `bookmark edit` and `form edit`. An agent gets `CONFIRM_REQUIRED` (exit 6) and nothing is written; a person who agrees adds `--yes`, and the result's note says the signatures are no longer valid. `--dry-run` says when `--yes` is needed. The help of each says so in the same words.
- `document pdf attachment extract` and `attachment list` copy a file stored as is or packed with Flate a piece at a time, so a large attachment no longer takes memory of its size (a 4 GiB packed file took about 1.1 GB before it was refused). A file packed with another filter is read whole, and may be up to 64 MiB.

### Fixed

- `document ebook read` reads and lists each document of the spine once, also when the spine names it many times, and cuts a long description on a character boundary.
- `document mail read` streams the parts of a message and only counts an attachment, so a large message needs little more memory than its own bytes.
- The `ENGINE_MISSING` hint no longer names an engine command: engines come in a later release.
- `time convert` says when a local time falls in a change of the clock, in a `note:` line and in `data.note`: a time the clock skips is read with the offset before the change (02:30 becomes 03:30 on the day New York skips an hour), a time it shows twice is the earlier one. `time show` and `time compare` read such times the same way. The help says so.
- `time cron show`: an hour out of range says "is not an hour" (it said "is not a hour").
- `data csv split` writes its files to a staging folder and moves them into `--to-dir` only when every row was written: an input that changes between its two passes stops the run with `READ_FAILED`, and no file is written.
- Help lines are at most 80 columns, also in `data csv format`, `data csv edit` and the text commands; a test keeps them so.

## v1.2.0 - 2026-12-27

### Added

- `network tls check` takes `host:port` and an `https://` URL as well as a host name. A port there that differs from `--port` is a usage error.
- `network domain list --timeout` (30 seconds unless given), like the other network commands.

### Changed

- `image strip`: the note of each result names the metadata removed, such as `removed exif, xmp`, or says `no metadata found`.
- `network domain list`: `data.entries` is `[]` when no certificate is logged (it was `null`). A server error of the log (5xx) is `HOST_UNREACHABLE`, exit 4 (it was `HTTP_DENIED`, exit 5); a 4xx stays `HTTP_DENIED`. A failure is printed once, as the error, without a `FAIL` line before it.
- A flag value out of its range is `USAGE` (exit 2) instead of being changed without a word: `document pdf split --span` below 1 (was 1), `image compress --quality` outside 1 to 100 (0 was 85, above 100 was 100), and `--to` together with `--to-dir` on the image commands (`--to-dir` was dropped).

### Fixed

- Text output: `document pdf show` says `1 page`; `network tls check` prints a failure once, as the error, without a `FAIL` line before it; `image qr create` and the `text` commands name a file they could not write once (it was `write X: write X: ...`).
- `install.sh` says "Updated" when it replaces a Toolips in a folder that is not on `PATH` (it said "Next"), and after an update reminds you to run `toolips agent skill install` again when the skill is installed.
- `file hash --help` says that a control character in a file name is written escaped in text (`a\x01b`), so that line does not match the file in `file check`, and that `-o json` keeps the exact name.
- `image merge` takes a folder and a quoted glob like the other image commands (a folder was `READ_FAILED`).

## v1.1.1 - 2026-12-26

v1.1.0 was tagged but never published, because its release stopped before signing. v1.1.1 is the same set of changes, and `go.mod` retracts v1.1.0.

### Added

These commands are experimental in their first minor release (see the README section "Stability").

- `text encode` and `text decode`: base64, base64url, base32, hex, URL (percent) encoding and HTML entities, for a text, stdin or a file (`--file`, at most 16 MiB). Bytes that are not text are written with `--to`.
- `text hash`: the SHA-256 (or SHA-512, SHA-1, MD5) of a text, or its HMAC with `--key-file`.
- `file hash --key-file`: the HMAC of files; `data.hmac` says whether the sums are HMACs.
- `security uuid create`: UUIDs of version 4 or 7. `security secret create`: random secrets from the system's secure random source.
- `data json format` (pretty-print, `--minify`, `--sort-keys`, `--indent`) and `data json check`.
- `data json convert`, `data yaml convert` and `data csv convert`: JSON, YAML and CSV to each other, from a file or stdin (at most 16 MiB). Keys keep their order and numbers keep their digits; YAML anchors and merge keys are expanded within a limit; CSV cells stay text. A key written twice in one JSON object or YAML mapping is refused, and so are YAML keys that would become the same JSON string.
- Five error codes at exit 2 for the `data` commands: `JSON_INVALID`, `YAML_INVALID` and `CSV_INVALID` (input that is not valid, with the line), `DATA_TOO_COMPLEX` (nesting deeper than 512 levels, or YAML aliases that expand too far) and `DATA_UNSUPPORTED` (data the target format cannot hold, such as an object as CSV or `.inf` as JSON).
- Two error codes at exit 2: `ENCODING_INVALID` (input that `text decode` cannot read in its encoding) and `INPUT_TOO_LARGE` (a `text` input over 16 MiB).

## v1.0.0 - 2026-12-22

v1.0.0 is the first stable release. The commands, flags, JSON fields, error
codes and exit codes it has stay the same until v2.0.0: the README section
"Stability" lists what is promised and what may still change.

### What you must know

These changes since v0.5.1 can change what a script or an agent sees.

- Error and exit codes are set in one place, so each kind of error has one code in every command. The README has the table of every exit code and its codes.
  - A host or DNS server that does not answer in time is the new code `HOST_TIMEOUT`, exit 7, in `network tls check`, `http show`, `dns show`, `email check` and `domain list`, where it was `HOST_UNREACHABLE` or `TLS_FAILED` (exit 4). Exit 7 was never given before.
  - A run stopped by Ctrl-C (SIGINT), SIGTERM or SIGHUP answers `CANCELLED` (exit 1), a code no command gave before. It removes the files it had not finished. On Windows a file that is still open cannot be removed: when Toolips cannot close it first (a PDF that is being written), the answer names the staging folder that is left.
  - An image command that cannot write its output answers `WRITE_FAILED` (exit 1), and one that cannot read its input `READ_FAILED` (exit 1), where they answered `IMAGE_INVALID` (exit 2); `image merge` too. An empty picture file is `IMAGE_INVALID`, where it was `FORMAT_UNSUPPORTED`.
  - A `--degrees` that is not a multiple of 90 is `USAGE` (exit 2) before any work, where `image rotate` read the picture first and answered `IMAGE_INVALID`, and `document pdf rotate` answered `PDF_INVALID`. Any multiple of 90 is taken, as before (`-90` turns left), and the help says so.
  - `document pdf page extract` and `page delete` answer `USAGE` (exit 2) for a page selection the PDF cannot meet (a page it does not have, a number too large, every page deleted), where they answered `PDF_INVALID`; `page list` and `page move` did so already.
  - An empty host or domain (`""`, spaces) is `USAGE` (exit 2) in `network tls check`, `dns show`, `email check` and `domain list`, where it was `HOST_UNREACHABLE` (exit 4); `tls check ""` connected to port 443 of this computer.
  - A password or token file that exists and cannot be read is `READ_FAILED` (exit 1), where it was `INPUT_NOT_FOUND` (exit 3); one that is not there stays `INPUT_NOT_FOUND`. A `--sum-file` that cannot be read is `READ_FAILED`, where it was `SUM_FILE_INVALID` (exit 2).
  - An image command stops with `USAGE` (exit 2) before any write when it would replace a file it reads in the same run, also with `--overwrite`. A second run of an image batch whose earlier outputs are among its inputs (a folder or glob that the first run wrote into) is such a run: it exits 2 where it exited 8 (`OUTPUT_EXISTS`).
  - `image resize` refuses a size over 100 megapixels with `USAGE` (exit 2) before it makes the picture: from the flags alone (`--width 4000000000 --height 4000000000`), or from one flag and the shape of the input (`--width 60000` on a square picture). Such a size stopped Toolips with a Go panic (exit 2, no JSON answer), or asked for gigabytes of memory. A negative `--width` or `--height` is `USAGE` too, where it was read as 0, and a side that the shape makes smaller than one pixel is one pixel.
  - `network email check` and `network dns show` fail when the DMARC lookup fails (`HOST_UNREACHABLE`, exit 4, or `HOST_TIMEOUT`, exit 7), as they do for the other lookups. They stated "no DMARC record" and exited 0 when the DNS server did not answer for `_dmarc`.
  - `file check` with a list that holds no checksum (an empty file, or blank lines only) answers `SUM_FILE_INVALID` (exit 2), where it answered ok, exit 0, as if every file had matched.
  - `file check` reads the `checksums.txt` of a Toolips release: its first line, `toolips-release TAG DAY`, is skipped, where it answered `SUM_FILE_INVALID` (exit 2). A byte order mark at the start of a list is skipped too.
- Exit 5 is "denied or failed on the far side", as the code always gave it: `network domain list` answers `HTTP_DENIED` (exit 5) when crt.sh refuses or fails the request (an HTTP 502, for one). The README, the skill and `AGENTS.md` called exit 5 "denied" only.
- A hint that names the command to run next (with `--overwrite` or `--yes` added) puts the added flag before a `--` that ends the flags, and keeps every word after it; a `--` that is the value of a flag (`--watermark --`) stays that value. The command works as shown. It put the flag after `--`, where it is read as a file name. A dry run of an image command that would write one file says `would write 1 file`.
- When an agent runs `agent skill install` for the whole computer, the `NEEDS_PERSON` hint asks the user to run that same command, and says that an agent may run it with `--project` instead. It asked the user to run it with `--project`, which is the one an agent may run itself.
- Removed: `TOOLIPS_OUTPUT`. It was not documented, and it set the format only of an error found before the flags were read, so one run could mix formats. `-o` is the one way to choose the format. No flag was removed.
- File names:
  - An argument of an image command or `file hash` that names a file or folder that exists is that file or folder, also when its name holds `*`, `?` or `[` (`scan [1].jpg`); only an argument that names nothing is read as a glob.
  - In a glob, the longest leading folder path that exists is that folder, also when its names hold `*`, `?` or `[` (`photos [2024]/*.png`, `photos [2024]/sub*/*.png`): only the rest is matched inside it.
  - A write goes into a staging folder named `.toolips-stage-*` beside its output. The next run that writes into a folder removes the staging folders there that are an hour old or older, which a stopped run left behind. Folders named `.toolips-*` that earlier versions left behind are not removed: check them and remove them by hand.
- `image compress` writes a picture with transparent pixels as PNG, at the best compression PNG has, and any other picture as JPEG at `--quality`; a `--to` with a `.jpg`, `.png` or `.gif` name writes that format. It wrote JPEG always, also into a `--to` named `.png`. A result that is not smaller than its input never takes its place, and its result says `kept the original` (`data.results[].note`): without `--to` nothing is written for that input (no `output`), and with `--to` the file named gets the smaller of the two, a copy of the input when `--to` names the input's format, otherwise the result, which says it is larger. A transparent `a.png` and an `a.jpg` in one folder now write two files, where they clashed.
- `image compress --dry-run` says what the real run would do: an input that compressing would not make smaller lists no output, and its result says `would keep the original`. It listed an output for every input.
- A JPEG written from a picture with transparent pixels (`image compress`, `convert`, `resize` and the other image commands) has them on white; they were black.
- `image strip` keeps only the first picture of a JPG: a second one stored after it (a depth or gain map, the video of a motion photo) is left out.

### New

- `file check` takes the files to check as arguments: `toolips file check toolips_darwin_arm64.tar.gz --sum-file checksums.txt` checks the one archive you downloaded against a list that holds others. A file is found in the list as the same file, by its path as the list writes it, or by its name when one line has that name; a file the list does not hold is `unlisted` and fails the check. With no file named, every file of the list is checked, as before.
- The README has a Stability section (what v1.0.0 promises) and an Uninstall section (the binary, the skill folders of `agent skill install` and a staging folder a stopped run left).
- The release notes end with the command that installs the previous release, to go back to it.
- CI runs the unit tests and a new end to end check (`make e2e`, `scripts/e2e.sh`) on Linux, macOS and Windows. The check builds the binary and runs every command on fixtures, with refusals, and needs no network.
- CI holds the size of the six release binaries and the peak memory of `document pdf merge` and `compress` to budgets (`CONTRIBUTING.md`), and fails when one is over. It only measured them before, and a failed measurement did not fail the job.

### Security

- Safety fixes in image strip, batches, file names and stopped runs.

## v0.5.1 - 2026-12-22

### Fixed

- Security: install.sh refuses an older release unless one is asked for.

## v0.5.0 - 2026-12-21

This release fixes behaviour before v1.0.0, when it becomes a promise. The
JSON of the commands that take several inputs gains `data.results`; no field
is renamed or removed, and `meta.contract` stays 2.

### Added

- Releases are signed; install.sh checks the signature. The release workflow signs `checksums.txt` (`checksums.txt.sig`, Ed25519), whose first line names the version and which lists `install.sh` too, and adds build provenance to every archive (`gh attestation verify FILE --repo sgnd/toolips`). `install.sh` installs a release from v0.5.0 on only when the signature matches the key written in it and the version is the one asked for; it needs OpenSSL 3 or perl. Releases up to v0.4.0 install only with the `checksums.txt` each was released with; without `TOOLIPS_VERSION` the newest release must not be older than v0.4.0.

### Changed

- Commands that take several inputs answer one result per input in `data.results`, in input order: `image compress`, `resize`, `convert`, `crop`, `rotate`, `edit` and `strip`, `document pdf show` and `file hash`. Each result holds the input under the type word (`"image": "a.png"`), its own `ok`, the file it wrote (`output`) or its `error` (`code`, `message`, `hint`). One input that fails (a missing file, a glob or a folder with no match, a file that cannot be read) no longer stops the others. The run is `ok` only when every input went well; otherwise `error` and the exit code are those of the first input that failed. `data.files` lists what was written or read, as before. Text output has one line per input. `toolips schema` marks these commands with `"results": true`.
- What stops a batch as a whole is still decided before anything is written: an output that exists without `--overwrite` (`OUTPUT_EXISTS`), an input that is also an output, and the `--yes` needed to replace more than three files. A batch does not skip the inputs whose output exists.
- A usage mistake points to the help of the command you ran (`toolips image resize --help`), not to `toolips list`.
- `--to -` and `--to-dir -` are `USAGE` (exit 2) for every command: standard output carries the result, and they used to write a file or folder named `-`.
- `--pages` takes only a page selection: `2-3-4` was read as `2-3`, and is now `USAGE`, before any work.
- `document pdf page extract` and `page delete` read PDFs of up to 10,000 pages, as `page list` and `page move` do, and stop with `PDF_TOO_LARGE` above that.
- `document pdf show`: `signatures` is true only for a signed PDF, by the same rule that makes `page move` ask for `--yes`; an empty signature field no longer counts. `page_size` is the first page as a reader shows it (the crop box, times the user unit, after the page's rotation), as `page list` gives it; it was the media box.
- `document pdf page extract`, `page delete` and `split` stop on a PDF locked with an owner password, one that opens without a password: `PDF_PASSWORD_WRONG` (exit 4), and the hint names `document pdf decrypt`. `page move` keeps the lock and its permissions.
- `image merge` answers a failure inside the PDF library with `COMMAND_FAILED` (exit 1), where it said `IMAGE_INVALID`.
- Toolips detects an AI agent also by its parent process: a process above Toolips that holds an agent variable, or whose name or command line names an agent harness, makes the caller an agent, also when Toolips itself runs at a terminal with no agent variable. Linux, macOS and Windows.

### Fixed

- Security fixes in the PDF page commands.
- A PDF or image command that fails part of the way through writing leaves no partial output file.
- `document pdf split` and `document pdf image extract` write their files into a staging folder and move them in only when every file is written: one that fails part of the way leaves the output folder as it was. The staging folder is a new folder beside an output folder that does not exist yet, and a hidden folder inside one that does, so a folder under a parent that is not writable (the home folder, the root of a volume) or a `--to-dir` that links to another volume works as before; the hidden folder is gone when the command ends. With `--overwrite`, the new files replace the files of the same name and the other files stay; a move that fails puts the replaced files back, and a file whose name is a folder there stops the write with `WRITE_FAILED` before anything moves.
- Two inputs of an image batch that would write the same file (`a.png` and `a.jpg` converted to png) are refused with `USAGE` before any write; the second replaced the first.
- The v0.3.0 note on unsigned signature fields now says that a form whose `/SigFlags` says signatures exist makes a PDF signed.
- Security: stricter checks in the PDF and network commands.

## v0.4.0 - 2026-12-20

Toolips looks up and converts one thing you name and shows what it found.
Judging whether code, dependencies, secrets, configuration or a running
service is safe is the job of [Cops](https://github.com/sgnd/cops). This
release removes the two commands that did that job. Neither old name is kept:
each answers `unknown command`.

### Added

- `network http show URL`: the URL asked, each redirect (its status and the URL it points to), the final status and every response header, in text or JSON (`url`, `redirects`, `status`, `headers`). A header sent twice is listed twice. The limits are those of the command it replaces: 15 seconds for the whole request, at most 4 redirects (the fifth stops the request with `HOST_UNREACHABLE`), at most 64 KiB of the body read and then dropped, and http or https only. A URL without a scheme gets `https://`; a URL with another scheme, or with no host, is `USAGE` (exit 2). A redirect may lead to another host.

### Removed

- `network http check`, which graded six security headers with a score and listed the missing ones. Use `network http show` to see the headers as they are.
- `security secret check`. To find keys and tokens left in files, use Cops. `security jwt show` stays.

### Changed

- The README, the roadmap and the help say where each `network` command connects: `tls check` and `http show` to the host you name, and `http show` also to the hosts it is redirected to; `dns show` and `email check` to your DNS resolver or `--server`; `domain list` to crt.sh. They also say that `http show` and `domain list` use `HTTP_PROXY` or `HTTPS_PROXY` when set.
- Security: `network http show` got stricter limits on what it reads and shows.
- `network email check` states facts in `problems`: which of MX, SPF and DMARC is missing, how many SPF records there are, and what a DMARC policy of `p=none` asks for, with the RFC that says so. It no longer says what could happen to the domain's mail, and its text no longer prints "no problems found". A DMARC record with `sp=none` is no longer read as `p=none`. The field names are unchanged.
- The command standard says that the field rule of contract 2 protects the fields of a command that stays; before 1.0 a MINOR release may remove or replace a whole command, and its fields go with it.
- The roadmap lists CAA records in `network dns show` under "Comes next".

## v0.3.0 - 2026-12-19

### Added

- `document pdf page list`: the number, size in points and rotation of each page of a PDF. The size is what a reader shows: the crop box where the page has one (clipped to its media box), times its user unit, after the page's rotation. `--pages` lists only the pages you choose, and a selection that matches nothing lists none and says so.
- `document pdf page move`: write a new PDF with the pages in `--pages` moved to just after page `--after` of the input; `--after 0` puts them first. The moved pages keep their own order, and `--dry-run` names the pages it would move. `--after` cannot name a page that is being moved, and a page that does not exist is a usage error.
- A move changes only the order of the pages. Bookmarks and links follow their pages; the form, the page mode and the title and author stay. Page labels (i, ii, 1, 2) belong to positions, not to pages: the first page of the new file gets the first label. Each page keeps its size, rotation and resources, also when it sat in a page tree node that the new file leaves out, whichever node its `/Parent` names.
- A move of a signed PDF stops with `CONFIRM_REQUIRED` (exit 6), because it makes every signature invalid. A person who agrees adds `--yes`: the signatures stay in the file, and a reader shows them as changed after signing. `--dry-run` says that `--yes` is needed. A signature field that nobody has signed does not make a PDF signed, unless the form's `/SigFlags` says that signatures exist (bit 1) or that the file may only be appended to (bit 2): such a PDF is treated as signed.
- Both commands read PDFs of up to 10,000 pages and stop with `PDF_TOO_LARGE` above that. 10,000 pages move in about 0.3 s.

### Changed

- A PDF command answers with the code of what went wrong, where every failure was `PDF_INVALID` (exit 2). A PDF locked with a password is `PDF_PASSWORD_WRONG` (exit 4), and the hint names the command that unlocks it. A file that cannot be read is `READ_FAILED` and one that cannot be written, such as an output folder that is read-only or a `--to` that names a folder, is `WRITE_FAILED` (both exit 1); the message names the file and the cause. A folder given where a PDF is expected is `READ_FAILED` too: every PDF command stops on it before it does any work, with `--dry-run` as well. `document pdf decrypt` tells a wrong password by the error that pdfcpu gives for it, not by the word "password" in a message.
- The text of `--pages` says only what a selection is. Each command adds what it does without it: `page move`, `extract` and `delete` need it; `page list`, `rotate` and `edit` take every page. `--after` of `page move` says it is required.

### Fixed

- Text from a file or the network no longer reaches a terminal as a control sequence. A name inside a PDF could carry an escape sequence into an error message, and file names reached the note under a result, the version of a PDF, and the question before files are replaced. The text of every result and every message, hint and code is cleaned where it is printed: control characters show as `\x1b` and the like; tab and newline stay. A byte that is not UTF-8 shows as its value too (`\x9b`), because a terminal in 8-bit mode acts on a raw `0x9b`. JSON output also escapes DEL and the C1 controls now; the values do not change.
- `document pdf show` no longer ends in a Go panic, without a JSON answer, on a PDF whose page tree root is a page with an empty `/Kids` list. A PDF that makes the PDF library panic is `PDF_INVALID` ("the PDF has a structure that Toolips cannot read") in every `document pdf` command.

## v0.2.0 - 2026-12-17

Also: every error hint ends in an exact `toolips` command (the command's `--help` for a usage error, the same command again for the rest). The stop for a person-only command comes from the tier table, not from the command. In `schema`, `--overwrite` shows `tier_when: confirm`. `image qr create` no longer repeats its text under `data.image`.

Also: on a DNS failure `network dns show` and `network email check` answer with the error and the domain only, without the records found before it. The input is never replaced: a `--to` that is the input stops with `USAGE`, also with `--overwrite`.

This release changes every command name, many flags, the exit codes and the
error codes at once. Nothing from v0.1.0 is kept as an alias: an old name
answers `unknown command`. The output contract is now 2.

### Changed

- Every command is `toolips TYPE [KIND] [AREA] VERB INPUT`. The types here are `document`, `image`, `file`, `security`, `network` and `agent`. `toolips schema` lists every command.

  | v0.1.0 | v0.2.0 |
  |---|---|
  | `pdf merge`, `split`, `compress`, `rotate` | `document pdf merge`, `split`, `compress`, `rotate` |
  | `pdf info` | `document pdf show` |
  | `pdf protect`, `unlock` | `document pdf encrypt`, `decrypt` |
  | `pdf watermark` | `document pdf edit --watermark TEXT` (`--text` is now the value; `--desc` is `--watermark-style`) |
  | `pdf number` | `document pdf edit --number` (`--text` is `--number-text`, `--position` is `--number-position`) |
  | `pdf nup`, `pdf booklet` | `document pdf edit --nup N`, `--booklet N` (`--per-sheet` is the value; there is no default value) |
  | `pdf pages --keep`, `--remove` | `document pdf page extract`, `page delete`, both with `--pages` |
  | `pdf to-image` | `document pdf image extract` |
  | `pdf from-image` | `image merge` |
  | `image watermark`, `image grayscale` | `image edit --watermark TEXT`, `--grayscale` |
  | `qr make` | `image qr create` |
  | `tls check` | `network tls check` |
  | `headers check` | `network http check` |
  | `ct search` | `network domain list` |
  | `dns check` | `network dns show` for the records and `network email check` for the mail problems |
  | `secret scan` | `security secret check` |
  | `jwt decode` | `security jwt show` |
  | `hash sum` | `file hash` |
  | `hash verify LIST` | `file check --sum-file LIST` |
  | `guide install` | `agent skill install` |
  | `guide` | gone: its text is in `--help`, the README and the skill |

- `--out` is `--to`, `--outdir` is `--to-dir`, `--force` is `--overwrite`. With `image convert`, the format is the extension of `--to`; `--format` names it where no file name does, and a conflict is a usage error.
- An existing output stops with `OUTPUT_EXISTS` and exit 8 (was `EXISTS`, exit 1). `document pdf split` and `document pdf image extract` also stop when their folder already holds files.
- Exit codes are 0 to 8 (ok, local failure, invalid or usage, not found, unreachable, denied, approval needed, timeout, output exists). Error codes are `SUBJECT_OUTCOME` values from one catalogue; the codes named after a command (`PDF_MERGE`, `TLS_CHECK`, `HASH`) are gone. A PDF that cannot be read is `PDF_INVALID` and exits 2; a wrong PDF password is `PDF_PASSWORD_WRONG` and exits 4.
- The result holds the input under the word of its type, as a list (`data.document`, `data.image`).
- Output contract 2: `error.suggestion` offers a close command name for a typing mistake, and `meta.would_need` lists the approvals a dry run found.
- A bare level (`toolips document`) shows its help at a terminal, and answers `USAGE` with the choices when piped. There is no `help` command: help is `--help`.
- `network dns show` no longer reports the missing A or AAAA record as a problem; `network email check` reports mail problems only.

### Added

- `toolips schema [TYPE [KIND [VERB]]]`: every command with its path, flags, tier and the field of its input, as JSON.
- `network email check`: the MX, SPF and DMARC records of a domain, with the mail problems found.
- `--yes`: an agent needs it to replace more than three files with `--overwrite` (`CONFIRM_REQUIRED`, exit 6), and only after the user agreed. A person at a terminal is asked instead.
- `agent skill install` for the whole computer is for a person: an agent gets `NEEDS_PERSON` (exit 6). `--project` and `--dry-run` stay open to an agent.

## v0.1.0 - 2026-11-22

### Added

- `dns check`: A, AAAA, MX, SPF and DMARC records of a domain, with missing MX, SPF or DMARC, several SPF records and DMARC `p=none` flagged. `--server` asks one DNS server instead of the system's.
- `hash sum` and `hash verify`: SHA-256, SHA-512, SHA-1 or MD5 checksums of files, and a check of a sha256sum-style list such as a release's `checksums.txt` (`HASH_MISMATCH` when a file changed or is missing).
- `jwt decode`: a token's header and claims, with `exp`, `iat` and `nbf` as RFC 3339 times and an `expired` flag. The token comes from a file or stdin, and the signature is not checked.
- `pdf nup` and `pdf booklet`: several pages per sheet (`--per-sheet`), or a booklet to print and fold, on A4 or Letter (`--paper`).
- `qr make`: a QR code PNG from a text or URL (or `-` for stdin), with `--level` (L, M, Q, H) and `--scale` (the image may be at most 8192 pixels on a side). Pure Go, using `rsc.io/qr` (BSD-3-Clause).
- `guide install`: adds the Toolips skill for Claude Code (`~/.claude/skills`) and for Codex, Cursor and Gemini CLI (`~/.agents/skills`). `--project` installs into the current folder, `--dry-run` shows the plan, and a changed file is kept as `.bak`. It writes those two files and sends nothing anywhere.
- `skills/toolips/SKILL.md`, `AGENTS.md` and the README list exactly the commands the binary has; a test fails when they drift.

### Fixed

- PDF commands refuse files over 512 MiB and streams that decode to more than 256 MiB (`PDF_TOO_LARGE`), so a small PDF bomb cannot exhaust memory.

## v0.0.1 - 2026-11-18

The first release.

### Added

- PDF: `merge`, `split`, `compress`, `rotate`, `watermark`, `from-image`,
  `to-image` (extracts embedded images; it does not render pages), `info`,
  `pages` (`--keep` extracts and reorders, `--remove` deletes), `number`
  (page numbers with `%p` and `%P`), and `protect` / `unlock` (AES-256, the
  password read from `--password-file` or stdin, never from a flag value).
- Images: `compress`, `resize`, `convert`, `crop`, `rotate`, `watermark`,
  `grayscale` and `strip`. They read JPG, PNG, GIF, WebP, BMP and TIFF, and
  write JPG, PNG and GIF; WebP, BMP and TIFF input is written as PNG by
  default. `strip` removes EXIF, GPS, XMP, IPTC and comments from JPG and
  text, eXIf and time chunks from PNG without re-encoding, and keeps a JPG's
  orientation. They take several files, a folder or a quoted glob.
- Security: `tls check`, `headers check`, `secret scan` and `ct search`.
  `secret scan` redacts what it finds and lists every file it did not read
  in full under `skipped`.
- One JSON envelope for agents and text for people (`-o text|json|auto`),
  with exit codes 0 ok, 1 error, 2 usage, 3 not found, 4 network, and a
  hint on every error.
- `--dry-run` on every write. An existing output file stops the command
  with `EXISTS` unless `--force` is given; a batch checks every output
  before writing any.
- Private by default: PDF, image and secret commands never use the network
  (pdfcpu runs offline). Only `tls`, `headers` and `ct` connect, to the host
  you name, and help and `toolips list` mark them.
- Safe with untrusted files: images that declare more than 100 megapixels
  are refused before decoding, and file names and remote text are escaped
  before they reach the terminal.
- `toolips guide`, `toolips list`, shell `completion`, and an agent skill in
  `skills/toolips/SKILL.md`.
- Install script with checksum check, and release archives for Linux, macOS
  and Windows on amd64 and arm64.
