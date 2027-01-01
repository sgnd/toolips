# Toolips

[![CI](https://github.com/sgnd/toolips/actions/workflows/ci.yml/badge.svg)](https://github.com/sgnd/toolips/actions/workflows/ci.yml)
[![License: AGPL-3.0](https://img.shields.io/badge/License-AGPL--3.0-blue.svg)](LICENSE)
[![toolips.efolusi.com](https://img.shields.io/badge/web-toolips.efolusi.com-0a7ea4)](https://toolips.efolusi.com)

**One local command line for your PDFs, images, QR codes, JSON, YAML and CSV files, and TLS checks. For you and your AI agent.**

To merge two PDFs, shrink a photo or check a certificate, most people
upload the file to a website. Toolips does the same jobs on your own
machine, with one command that you and an AI agent (Claude Code, Codex,
Cursor, Gemini CLI, your own bot) can both use:

- **Your files stay on your machine.** `document`, `image`, `video`, `audio`, `file`,
  `data`, `security`, `text`, `time` and `number` commands never use the network.
  `engine install` downloads only the engine you name, over https from the
  address pinned in Toolips, after you say yes. `network` and `web` commands connect to
  the host you name: `network http show` follows redirects to other hosts,
  `network dns show` and `network email check` ask your DNS resolver (or
  `--server`), `network dns check` also asks the domain's own name servers,
  `network domain check` asks only your DNS resolver, and `network domain
  list` asks crt.sh, a public certificate log service. `network ip list`
  knocks on the addresses of a local range, and `network email read` reads
  a file only. `network http show`, `network domain list`, the `web`
  commands and `engine install` use `HTTP_PROXY` or `HTTPS_PROXY` when
  set. `network http show` does not
  follow a redirect to an internal address (loopback, private, link-local,
  unique local, CGNAT or 0.0.0.0/8, also carried inside an IPv6 address), or
  to the host and port of a proxy, unless the first request was answered
  from such an address. Through a proxy it refuses a redirect to such an
  address, but any other host name is resolved by the proxy, not by
  Toolips, and is not checked. `web` commands fetch only the page or the
  host you name: `web page read`, `extract` and `check` one URL, and `web
  site list` that URL's host (its robots.txt, sitemap and links). They
  follow a redirect only on the same host, and refuse internal addresses
  after the first request as `network http show` does.
- **What Toolips keeps on disk.** Only what you save: snippets
  (`snippet create`, in its subfolder `snippets`), settings (`config set`,
  in the file `config.json`) and engines you install
  (`engine install`, in its subfolder `engines`), and the logs and answers
  of long runs (subfolder `runs`, removed when read or after 7 days), in the
  folder `toolips` inside your config folder (`~/.config/toolips` on Linux,
  or `$XDG_CONFIG_HOME/toolips` when that is set,
  `~/Library/Application Support/toolips` on macOS,
  `%AppData%\toolips` on Windows). The files are mode 0600 in a folder of
  mode 0700; on Windows they take the access rules of that folder, in your
  profile. Nothing else is stored, and nothing is sent anywhere.
- **Nothing is replaced by accident.** `--dry-run` shows what a command
  would write, and an existing file is kept unless you add `--overwrite`.
- **Readable text for you, JSON for an agent**, with an exit code and a
  hint on every error.
- **One file to install**, with no account and no sign-up.

Web: [toolips.efolusi.com](https://toolips.efolusi.com).

## Install

On macOS and Linux (amd64 and arm64):

```sh
curl -fsSL https://raw.githubusercontent.com/sgnd/toolips/main/install.sh | sh
```

`install.sh` installs a release only when its `checksums.txt` is signed with
the Toolips release key and names the version asked for, and the archive
matches it. It needs OpenSSL 3 or perl for that check. Without
`TOOLIPS_VERSION` it refuses a release older than the newest release it
knows. Ask for an older one by version (`TOOLIPS_VERSION=v0.3.0`); releases
up to v0.4.0 have no signature, and one installs only with the
`checksums.txt` it was released with.

On Windows, with [Scoop](https://scoop.sh):

```powershell
scoop bucket add sgnd https://github.com/sgnd/scoop-bucket
scoop install sgnd/toolips
```

Updates come with `scoop update`, then `scoop update toolips`.

On macOS and Linux, with [Homebrew](https://brew.sh), after the next
release:

```sh
brew install sgnd/tap/toolips
```

Updates come with `brew upgrade toolips`.

With [Go](https://go.dev/dl/) 1.27.5 or newer, on any of these systems:

```sh
go install github.com/sgnd/toolips/cmd/toolips@latest
```

This builds the newest release from source, into `$GOBIN`, or the
folder `bin` of `go env GOPATH` (`~/go/bin` by default) when that is not
set. It does not check the release signature; by default Go checks the
source against its public checksum database instead. Run the same line
again to update.

To check a download yourself, use the build provenance of the release
workflow:

```sh
gh attestation verify toolips_linux_amd64.tar.gz --repo sgnd/toolips
```

Or build from source (the Go version in `go.mod`):

```sh
make build   # → bin/toolips
```

## First five minutes

```sh
toolips version
toolips list
toolips document pdf merge a.pdf b.pdf --to out.pdf
toolips image resize photo.jpg --width 800 --to small.jpg
toolips network tls check example.com
```

A command is `toolips TYPE [KIND] [AREA] VERB INPUT [flags]`. Add `--help` at
any level to see what is under it. A level named without a command
(`toolips`, `toolips document`) shows that help at a terminal; piped, it
answers `USAGE` (exit 2) with the choices, so an agent gets an answer it can
read. `toolips --version` (or `-v`) prints what `toolips version` prints.
`toolips schema` prints every command, with its flags and tier, as JSON;
`completion`, which prints a shell script, is not in it.

Agents: add `-o json` (or pipe stdout). Read `error.hint` on failure.
The agent skill is [skills/toolips/SKILL.md](skills/toolips/SKILL.md).

## Connect your AI agent

Run this in your own terminal; in an AI tool's shell it stops with
`NEEDS_PERSON` (see below):

```sh
toolips agent skill install            # Claude Code, Codex, Cursor, Gemini CLI
toolips agent skill install --project  # only for the folder you are in
toolips agent skill install --dry-run  # show where it would write
```

It writes the Toolips skill to `~/.claude/skills/toolips/SKILL.md` (Claude
Code) and `~/.agents/skills/toolips/SKILL.md` (Codex, Cursor, Gemini CLI and
others), and nothing else. It sends nothing anywhere. It adds no guard
hook, because Toolips holds no secrets to guard. Installing for the whole
computer is for a person. Toolips counts its caller as a person only when
standard input is a terminal, no agent variable it knows is set, and no agent
program it knows runs above it. Any other caller gets `NEEDS_PERSON` (exit 6)
and should ask you to run it. A program that gives itself a terminal and
controls its own environment is not told apart from a person: Toolips asks for
no password or fingerprint. `--project` and `--dry-run` are open to an agent. Run it again after an
update: a changed file is kept as `.bak`. Agents that read no skills can
use [AGENTS.md](AGENTS.md).

## Commands

| Command | What it does |
|---|---|
| `document pdf merge / split / compress / rotate` | PDF editing (pdfcpu). `merge` reads a quoted glob (`"*.pdf"`) in name order, adds a bookmark per input named by its file name, and writes `merged.pdf` when `--to` is left out |
| `document pdf show` | Pages, page size, metadata, encryption |
| `document pdf encrypt / decrypt` | Add or remove a password (AES-256) |
| `document pdf edit` | Several changes in one run: `--watermark`, `--number`, then `--nup` (several pages per sheet) or `--booklet` (print and fold) |
| `document pdf page list` | Number, size in points (as a reader shows it) and rotation of each page (`--pages` to choose; PDFs of up to 10,000 pages) |
| `document pdf page move` | Move the chosen pages to just after another page, or to the front; bookmarks, links, form and title stay (`--pages`, `--after`; PDFs of up to 10,000 pages) |
| `document pdf page extract / delete` | Write the chosen pages, in the order given, or everything else (`--pages`; PDFs of up to 10,000 pages) |
| `document pdf image extract` | Save the **embedded** pictures (not page rasterization) |
| `document pdf image list` | The pictures a PDF holds, page by page: object, size in pixels, colour space, filter and stored bytes (`--pages` to choose) |
| `document pdf check` | Check that PDFs follow the PDF specification (`--strict` for the letter of it) and each digital signature, on this machine with no network: a signature found invalid is `PDF_SIGNATURE_INVALID`; one that cannot be checked in full here is `unknown`, with its problems. Scripts and other notes are listed as warnings |
| `document pdf resize` | Set the pages to one paper size (`--paper A4`), content scaled to fit, or scale them (`--factor 0.5`); `--pages` to choose |
| `document pdf crop` | Cut a margin off the pages: `--margin` is 1 to 4 numbers in points or percentages, in CSS order |
| `document pdf strip` | Remove the metadata, annotations (form fields stay), JavaScript and launch actions, and empty pages; flags choose some, none removes all four |
| `document pdf bookmark list` | The bookmarks (outline) of a PDF with their pages, nested |
| `document pdf bookmark edit` | Replace the bookmarks, or `--add` to them, from a JSON file (`--from`) in the shape that `bookmark list -o json` writes; an empty list removes them |
| `document pdf attachment list` | The files embedded in a PDF: name, description, date and size |
| `document pdf attachment extract` | Save the embedded files into a folder (`--to-dir`, `--name` to choose); each is written under the last part of its name, never outside the folder; up to 10,000 files, 1 GiB in all; a file stored as is or packed with Flate is copied a piece at a time, one packed another way may be up to 64 MiB |
| `document pdf form show` | The fields of a PDF form: name, type, value, default, options, locked, pages |
| `document pdf form edit` | Fill a PDF form from a JSON object of field names and values (`--from`); an unknown field or a value of the wrong kind writes nothing |
| `document markdown convert` | Markdown (CommonMark, GitHub tables and strikethrough) to a whole HTML5 document, or the body only with `--fragment`; raw HTML in the Markdown and links whose scheme may run code are left out, and a check refuses HTML with a script, event handler or `javascript:` address. PDF and Word need an engine: `ENGINE_MISSING` |
| `document markdown format` | Markdown written again in one style: `#` headings, `-` lists, fenced code with its language, pipe tables, task lists, links in place; front matter stays as it is; raw HTML keeps its text only; footnotes are read as plain Markdown |
| `document html read` | The title, meta data, headings, links (relative ones as written), images and number of words of an HTML file; nothing is fetched |
| `document html convert` | All of an HTML file's body as Markdown, code blocks with their language; scripts, styles, frames and form fields left out |
| `document html format` | HTML pretty-printed (`--indent`, 2 unless given) or with `--minify`; pre, textarea, script and style stay as they are |
| `document mail read` | A mail message (.eml, up to 64 MiB): its header as `network email read` shows it, its text (text/plain, else the HTML as Markdown) and its attachments |
| `document mail extract` | Save the attachments of a message into a folder (`--to-dir`, `--name` to choose); each is written under the last part of its name, never outside the folder; up to 500 files |
| `document ebook read` | An EPUB book: title, authors, language, publisher, date, identifier, the chapters in reading order with their words, and with `--text` the text as Markdown; read in memory, nothing written; other ebook formats are `FORMAT_UNSUPPORTED` |
| `image compress / resize / convert / crop / rotate / edit` | Read JPG, PNG, GIF, WebP, BMP, TIFF; write JPG, PNG, GIF (many files, a folder, or a glob; pictures of up to 100 megapixels, and `resize` makes none larger). `compress` writes a picture with transparent pixels as PNG and any other as JPEG; a result that is not smaller never takes the original's place (without `--to` nothing is written for it, with `--to` the file named gets the smaller of the two in its format), and the result says so. A JPEG of a transparent picture is on white. `edit` adds `--watermark` and `--grayscale` |
| `image strip` | Remove EXIF, GPS and other metadata from JPG and PNG, without re-encoding; a JPG keeps only its first picture (a second one stored after it, such as the video of a motion photo, is left out) |
| `image merge` | Put images into one PDF |
| `image qr create` | A QR code PNG from a text or URL (pure Go; `--level`, `--scale`; image at most 8192 pixels a side) |
| `image qr read` | The text of a clean QR code picture, such as one from `image qr create`: upright, dark on light, undamaged; photos, turned or damaged codes are not read |
| `image barcode create` | A Code 128 (printable ASCII, up to 80 characters) or EAN-13 (`--kind ean13`, the check digit added or checked) barcode PNG; `--scale`, `--height` |
| `image compare` | Two pictures pixel by pixel: how many pixels differ and the largest channel difference; `--threshold`, `--to` writes a diff picture in red; pictures that differ exit 0 |
| `image icon create` | An ICO file (such as `favicon.ico`) with one PNG picture of each of `--sizes`, 16 to 256 pixels by default |
| `image chart create` | A bar, line or pie chart from a CSV of label,value rows (up to 1000), as SVG or PNG by the extension of `--to`; `--kind`, `--title`, `--width`, `--height` |
| `image color convert` | A colour in hex, `rgb()`, `hsl()` or `cmyk()` written in all four forms; CMYK by the plain formula, no printer profile |
| `image color extract` | The main colours of a picture with their share of the pixels; `--colors` (5 unless given, at most 32) |
| `network tls check` | Expiry, chain, protocol; the host may be `host:port` or an `https://` URL |
| `network http show` | Status, redirects and response headers of a URL (follows up to 4 redirects, also to other hosts; reads at most 64 KiB of headers and shows at most 100 values of up to 2048 bytes each, with names of up to 256 bytes; a user name and password in the URL are not shown) |
| `network domain list` | Certificate transparency (crt.sh) |
| `network dns show` | A, AAAA, MX, SPF and DMARC records |
| `network email check` | MX, SPF and DMARC records, and which are missing, more than one SPF record, or a DMARC policy of p=none |
| `network dns check` | The health of a domain's DNS: each name server asked directly (answers with authority for the zone, SOA serial, open zone transfer) and DNSSEC (DNSKEY, DS, checked by the resolver); `data.problems` states what is wrong; on Windows give `--server` |
| `network domain check` | Whether a domain name is still free, from DNS only: `no` (it has name servers), `likely` (it does not exist in DNS) or `unknown`; the registry is not asked |
| `network ip list` | The devices on a local network: each address of an IPv4 range of at most 1024 that answers on a few common TCP ports; only private, shared, loopback and link-local ranges; an agent needs `--yes` |
| `network port list` | The open TCP ports of one host (`--ports`, else 27 common ones); a host other than this computer needs `--yes` from an agent; at most 16 connections at once to a host off the local network |
| `network route show` | The route to a host, hop by hop, with times and loss (ICMP echo, IPv4); on Linux it needs `net.ipv4.ping_group_range` or root |
| `network email read` | The header of a message (senders, the servers it passed with delays, SPF, DKIM and DMARC results) or a DMARC aggregate report (XML, gzip or zip); reads the file only, and the text form shows a line break inside a value as `\n` |
| `network email test` | Test a mail server: greeting, EHLO extensions, STARTTLS and its certificate, `--relay` for an open relay; sends a message only with `--send`, `--sender` and `--recipient`, and an agent then needs `--yes`; a refused step is `SMTP_FAILED` |
| `security jwt show` | A token's header and claims, with readable times; the token is read from a file or stdin |
| `security password check` | Score a password 0 to 4 on this machine (length, kinds of characters, repeats and sequences, a built-in list of 1000 common passwords; the method is in `--help`), or check it against a bcrypt or Argon2id hash with `--hash-file`: no match is `PASSWORD_WRONG`. The password comes from `--password-file` or stdin and is never printed; nothing is looked up online |
| `security password hash` | Hash a password with Argon2id (64 MiB, 3 passes, 4 lanes; the default) or bcrypt (`--cost` 10 to 16, 12 unless given) |
| `security certificate show` | The certificates of a PEM, DER or PKCS#12 file: subject, issuer, serial, dates and days left, names, key, signature, CA and self-signed, SHA-256 fingerprint; a private key is named by kind, never printed |
| `security certificate check` | Check each certificate's dates (`--days N` also fails one that ends within N days), that each is signed by the next, the host (`--host`), and that the key (`--private-key`, or the one in the file) belongs to the first; a key that does not is `CERTIFICATE_KEY_MISMATCH`, another failed check `CERTIFICATE_CHECK_FAILED` |
| `security certificate convert` | PEM, DER and PKCS#12 (.pfx, .p12) to each other; PKCS#12 is locked with `--password-file` (AES-256-CBC, PBKDF2-HMAC-SHA-256); a key goes into PEM only with `--include-key`, in a file of mode 0600 (on Windows the file takes the access rules of its folder). P7B is not read or written |
| `security secret create` | Random secrets for API keys and tokens: `--bytes` (16 to 1024, default 32) from the system's secure random source, as base64url, base64, base32 or hex (`--count` up to 1000) |
| `security uuid create` | Random UUIDs, version 4 or 7 (`--version`, `--count` up to 1000) |
| `text encode / decode` | base64, base64url, base32, hex, URL (percent) encoding and HTML entities, for TEXT, stdin or `--file` (at most 16 MiB); bytes that are not text are written with `--to` |
| `text hash` | SHA-256 (or SHA-512, SHA-1, MD5) of a text from an argument, stdin or `--file`, or its HMAC with `--key-file`; the key is never printed |
| `text edit` | Change a text line by line: `--replace PATTERN --with TEXT` (a regular expression, RE2), `--trim` spaces and blank lines, `--unique`, `--sort`, applied in that order |
| `text query` | Find what a regular expression (RE2, linear time) matches, with the line, column and groups of each match; `--ignore-case`, `--limit` (1000 unless given) |
| `text split` | Cut a long text into parts by `--lines`, `--bytes`, `--tokens` (an estimate: 4 characters a token) or Markdown `--headings`; printed, or one file each with `--to-dir` |
| `text create` | `lorem` placeholder text (`--words`), or `ulid` IDs that sort by time (`--count` up to 1000) |
| `web page read` | A web page as Markdown: its main content with headings, lists, links, images, code and tables; scripts, styles and forms left out; the text starts with a comment that names the page |
| `web page extract` | The title, description, language, canonical link, Open Graph values, headings, links and images of a web page |
| `web page check` | One page as a search engine and a browser see it: status and time, title and description length, h1 headings, lang, viewport, images without alt, http resources on an https page, noindex, and on https three security headers; follows no link; a page that answers 400 or more ends in `HTTP_DENIED` (exit 5) |
| `web site list` | The pages of one host, from its sitemap or else its links, one request at a time, keeping to robots.txt; more than 20 pages (`--max-pages`, at most 1000) needs `--yes` from an agent; a page that fails (status 400 or more, no answer, another host) is a problem and ends in `HTTP_DENIED` (exit 5); when `--max-pages` or robots.txt left pages out, it gives no verdict (`data.not_listed` or `data.disallowed` above 0) |
| `document word convert` | A Word, OpenDocument or RTF document (`.docx`, `.doc`, `.odt`, `.rtf`) to PDF, DOCX, ODT or RTF, the format of the `--to` extension, through LibreOffice |
| `document sheet convert` | An Excel or OpenDocument spreadsheet (`.xlsx`, `.xls`, `.ods`) to PDF (every sheet), XLSX or ODS, through LibreOffice |
| `document slide convert` | A PowerPoint or OpenDocument presentation (`.pptx`, `.ppt`, `.odp`) to PDF (one page per slide), PPTX or ODP, through LibreOffice |
| `document pdf convert` | A PDF to DOCX or ODT through LibreOffice; the pages become positioned text boxes and pictures, so the result looks like the PDF but is hard to edit |
| `video convert` | A video to MP4, MKV, WebM, MOV, AVI or GIF, the format of the `--to` extension, through ffmpeg |
| `audio convert` | Audio, or the sound of a video, to MP3, M4A, AAC, WAV, FLAC, Ogg or Opus, through ffmpeg |
| `video compress` | A smaller video as H.264 with AAC sound in MP4, MKV or MOV; `--crf` 18 (sharp) to 35 (small), 26 by default; through ffmpeg |
| `video trim` | The part of a video from `--start` to `--end` (seconds or `[HH:]MM:SS`), through ffmpeg |
| `video extract` | The sound of a video (`--to` an audio file, optionally from `--start` to `--end`), or one frame as PNG or JPG (`--to` a picture, the frame at `--start`), through ffmpeg |
| `video show` | The container format, length, bitrate and streams (codec, picture size, sample rate, channels) of a video or audio file; writes nothing; through ffmpeg |
| `audio compress` | Audio, or the sound of a video, at a lower `--bitrate` (32 to 320 kbit/s, 96 by default) in MP3, M4A, AAC, Ogg or Opus, through ffmpeg |
| `audio trim` | The part of an audio file from `--start` to `--end`, through ffmpeg |
| `video subtitle convert` | Subtitles from SubRip (.srt) to WebVTT (.vtt) and back; plain text, no video is read and no engine is needed |
| `video subtitle edit` | Move subtitles in time: `--shift 2.5s`, `--stretch 25/23.976` for another frame rate; a subtitle that would end before 0 is dropped |
| `time show` | A time (now unless given) in several zones (`--zone`, more than once), with its offset, week, day of the year and Unix time; the zone database is built in |
| `time convert` | A time in other zones (`--zone`) and forms (`--format` rfc3339, rfc1123, datetime, date, unix, unix-ms); reads RFC 3339, dates, RFC 1123 and Unix times in seconds or milliseconds; a note says when a local time is skipped or shown twice by a change of the clock |
| `time compare` | The difference between two times in calendar units and as elapsed time, which differ across daylight saving time |
| `time cron show` | A cron schedule (five fields or `@daily` and the like) in words, and its next runs (`--count`, `--since`, `--zone`); a schedule that never runs is `USAGE` |
| `number convert` | A whole number of any size in decimal, hex, octal and binary, and as a Roman numeral (1 to 3999); reads `0x`, `0o`, `0b`, Roman numerals and `--base` 2 to 36 |
| `number unit convert` | A quantity such as `"5 km"` to one unit, or to every unit of its kind: length, mass, temperature, data, time, area, volume, speed, pressure, energy, power |
| `data json format` | Pretty-print JSON (`--indent` 1 to 8, default 2), or `--minify` it to one line; `--sort-keys` sorts the keys of every object. Keys keep their order and numbers their digits |
| `data json check` | Check that the input is one valid JSON value; a mistake is `JSON_INVALID` with its line and column |
| `data json convert` | JSON to YAML or CSV: the target is the extension of `--to` or `--format`. No number is rounded. CSV takes a list of objects (a header of every key) or of lists; `--delimiter`, `--no-header` |
| `data json show` | The shape of JSON: the top value, its depth, the keys of a top object and how many values of each kind |
| `data json query` | Select values with a JSONPath query (RFC 9535), such as `'$.items[*].name'`; each match with its path, keys in order and numbers as written; `--timeout` stops a long query with `QUERY_TIMEOUT` |
| `data json compare` | The values added, removed or changed between two JSON files, by path; key order does not count, `1.0` equals `1` |
| `data json create` | Sample JSON that fits a JSON Schema (type, properties, items, enum, ranges, formats such as email and uuid); `--count`, `--seed` to make the same data again |
| `data yaml format` | Write YAML again with even indentation (`--indent` 2 to 8); comments, anchors and key order stay |
| `data yaml check` | Check that the input is one valid YAML document; a mistake is `YAML_INVALID` with its line |
| `data yaml convert` | YAML to JSON or CSV. Anchors and merge keys are expanded within a limit: a "billion laughs" file is `DATA_TOO_COMPLEX` |
| `data yaml compare` | The values added, removed or changed between two YAML files, as `data json compare` |
| `data xml format` | Indent XML (`--indent` 1 to 8) or `--minify` it. No DTD is read: a DOCTYPE that declares an entity is `DATA_UNSUPPORTED` |
| `data xml check` | Check that the input is one well-formed XML document; a mistake is `XML_INVALID` with its line |
| `data xml convert` | XML to JSON or YAML: attributes as `@name`, text as `#text`, a repeated element as a list |
| `data xml query` | Select with XPath 1.0, such as `'//item/@name'` or `'count(//entry)'`; `--timeout` stops a long query with `QUERY_TIMEOUT` |
| `data toml format` | Write TOML again in one layout, keys sorted; comments are not kept |
| `data toml check` | Check that the input is valid TOML; a mistake is `TOML_INVALID` with its line and column |
| `data toml convert` | TOML to JSON or YAML; dates and times become their text |
| `data csv convert` | CSV to JSON or YAML, one object per row keyed by the header (or one list per row with `--no-header`); cells stay text. Every `data` command reads FILE or stdin, at most 16 MiB and 512 levels deep |
| `data csv format` | Write CSV again: quotes only where needed, `--to-delimiter` for another separator, `--crlf` line ends. Read one row at a time; a result written to `--to` has no size limit |
| `data csv check` | Check CSV without stopping at the first mistake: every bad row with its row, line and column (`--limit`, 100 unless given); a file of any size in little memory; bad rows and an empty file are `CSV_INVALID` |
| `data csv edit` | Keep (`--columns`), drop (`--drop`) or rename (`--rename OLD=NEW`) columns, by header name or by number with `--no-header` |
| `data csv split` | Split into files of `--rows` N data rows in `--to-dir`, each with the header (`users-001.csv`); refuses to replace a file without `--overwrite`, before anything is written; an input that changes during the split is `READ_FAILED`, and nothing is written |
| `data csv compare` | Columns and rows added or removed and cells changed between two CSV files; rows by position or by `--key COLUMN` |
| `data csv create` | Sample CSV rows from a JSON Schema of one row, as `data json create` makes values; `--count` (10 unless given), `--seed` |
| `archive create` | Pack files and folders into a zip, tar or tar.gz (`--to` picks the format by its extension), in name order. Symlinks are not followed or packed; entries get mode 644 or 755 and no owner |
| `archive convert` | Write an archive again as zip, tar or tar.gz (`--to`): an archive with an entry that leaves its folder is `ARCHIVE_UNSAFE` and nothing is written; links are left out. A 7z or rar archive is `ENGINE_MISSING` |
| `archive list` | List the entries of an archive with their type, mode, size and time; nothing is unpacked |
| `archive check` | Read an archive whole without writing: a damaged one is `ARCHIVE_INVALID`, an entry whose name or link leaves its folder, on any system (also a colon, a Windows device name, a link under a link) is `ARCHIVE_UNSAFE`; devices and set-id files are listed as special. A zip whose directory is too large is refused before it is read. Up to 100,000 entries and 4 GiB unpacked, counted while reading |
| `archive extract` | Unpack an archive into `--to-dir` (the archive's name without its extension unless given), never outside it: every entry is checked first, and an archive with one entry whose name or link leaves the folder is `ARCHIVE_UNSAFE` with nothing written. Links and devices are not written; a folder that holds files needs `--overwrite` |
| `file show` | What files hold judged by their first bytes, never their name (pdf, png, zip, office, elf, text...), with MIME type, size, mode and time; a symlink is shown, not followed (experimental) |
| `file list` | The entries of a folder (`--recursive` for all below, `--all` for hidden ones, names that start with a dot; without it the text says how many were left out); `--duplicates` groups files with the same content by size and SHA-256. Symlinks below are never followed; a symlink to a folder named as the argument is (experimental) |
| `file compare` | Compare two files byte by byte: same or not, and the offset of the first byte that differs (experimental) |
| `file encrypt` | Encrypt a file in the age format, mode 0600: to post-quantum public keys (`--recipient-file`, `age1pq1...`, ML-KEM-768 with X25519; classic keys are refused) or with a passphrase (scrypt) from `--passphrase-file` or asked at a terminal, never an argument (experimental) |
| `file decrypt` | Decrypt an age file with `--identity-file` or a passphrase; the result appears only when the whole file was decrypted and checked, never replaces a file without `--overwrite`, and gets mode 0600. A wrong key is `PASSWORD_WRONG`, a changed file `ENCRYPTED_FILE_INVALID` (experimental) |
| `file move` | Move or rename a file or folder; the new path must not exist and is never replaced (the system call refuses it), a move to another disk is refused (experimental) |
| `file hash` | SHA-256 (or SHA-512, SHA-1, MD5) of files, or of every file in a folder, hidden ones too, or their HMAC with `--key-file` |
| `file check` | Compare files with a `checksums.txt` (`--sum-file`), such as that of a Toolips release, or with what `file hash` saved; name the files you downloaded to check only those (`toolips file check toolips_darwin_arm64.tar.gz --sum-file checksums.txt`) |
| `engine install / list / test / uninstall` | Install, list, try or remove an outside program that some commands run (`test` runs the copy commands use and prints its version); the first is ffmpeg 9.1. `install` shows the version, source, size, SHA-256 and licence and asks once (an agent needs `--yes`); the size and SHA-256 are pinned in Toolips and checked before the program can run, or nothing is kept (`HASH_MISMATCH`). A broken connection is tried again up to four times, resuming where the server allows it; if it keeps breaking, `HOST_UNREACHABLE`. Builds: macOS and Linux on amd64 and arm64, Windows on amd64. The engines folder must be yours and writable by you only, or it is `WRITE_FAILED`. A command that needs an engine uses the installed, checked copy first and the one on PATH otherwise, names which ran in its answer, never downloads one, and without it is `ENGINE_MISSING` with the install line |
| `agent skill install` | Teach Claude Code, Codex, Cursor and Gemini CLI to use Toolips |
| `snippet create / edit / show / list / rename / remove` | Save a chain of Toolips commands under a name (`--step "image compress --quality 70"` once per step), change, show, list, rename or remove it. A step is one Toolips command, read without a shell; a snippet command or a command for a person only cannot be a step |
| `snippet exec` | Run a saved snippet: each step as this same binary, with the INPUT files at the end, stopping at the first that fails; text output shows the answer of each step as it ends; `--watch DIR` runs it on each new file of a folder until Ctrl-C or `--timeout`. Its tier is the highest of its steps; a step that writes or uses the network makes it need `--yes` from an agent, one yes for every step |
| `config get / set / show` | The settings: `output` (`auto`, `text`, `json`) and `pretty` (`true`, `false`), applied at a terminal only, so piped output never changes. A flag on the command line wins; any other key is refused. A settings file that cannot be read is ignored by every other command |
| `status` | The long runs of the commands that run an engine, newest first: queued, running, and ended ones nobody came back to. A video or audio command runs ffmpeg in a process of its own and waits up to `--wait` (90s); a run that takes longer goes on and the command answers `RUN_WAIT_TIMEOUT` (exit 7) with its ID. `--attach ID` waits again (`--offset N` reads its log from byte N) and prints the run's own answer when it ends; `--attach ID --stop` stops it, `--attach ID --remove` removes an ended one. One engine runs at a time; the next waits and says it is queued. Runs live in the subfolder `runs` (mode 0700, files 0600) and an ended one nobody comes back to is removed after 7 days. Not on Windows: there a command runs in the foreground |
| `version` / `list` / `schema` / `completion` | About Toolips, the command list, the full command table as JSON, shell completion |

A signed PDF: every command that writes a changed copy of a PDF (`merge`,
`split`, `compress`, `rotate`, `encrypt`, `edit`, `page move`, `page extract`,
`page delete`, `resize`, `crop`, `strip`, `bookmark edit`, `form edit`) stops
at a signed input, because no signature holds in the copy. An agent gets
`CONFIRM_REQUIRED` (exit 6) and nothing is written; a person at a terminal is
asked. A person who agrees adds `--yes`, and the result's note says the
signatures are no longer valid. `--dry-run` says when `--yes` is needed.
`decrypt` is not stopped: it cannot see the signatures before the password
opens the file.

Global flags: `-o text\|json\|auto`, `--pretty`, `--dry-run` (writes), `--yes`
(a person's yes; an agent adds it only after you agreed).
File output: `--to` (one file; its extension names the format where the
command writes several, and a PDF merge writes a PDF whatever the name, and its
note says so when the name does not end in `.pdf`) and
`--to-dir` (many results); `-` is not taken for either. An argument that
names a file or folder that exists is that file or folder, also when its
name holds `*`, `?` or `[`; only one that names nothing is read as a glob,
and in a glob the longest leading folder path that exists is that folder
(`photos [2024]/sub*/*.png`). An existing output stops with exit 8 unless
you add `--overwrite`; an input is never replaced, also with
`--overwrite`. A command that takes several files gives one result per
file (`data.results`): one file that fails does not stop the others, and
the exit code is that of the first that failed.

Every failure answers with one error code (`error.code` in JSON), and each
code has one exit code:

| Exit | Meaning | Codes |
|---|---|---|
| 0 | ok | none |
| 1 | local failure | `READ_FAILED`, `WRITE_FAILED`, `HASH_MISMATCH`, `CANCELLED`, `COMMAND_FAILED` |
| 2 | invalid or usage | `USAGE`, `PDF_INVALID`, `PDF_TOO_LARGE`, `IMAGE_INVALID`, `FORMAT_UNSUPPORTED`, `QR_TOO_LONG`, `JWT_INVALID`, `SUM_FILE_INVALID`, `ENCODING_INVALID`, `INPUT_TOO_LARGE`, `JSON_INVALID`, `YAML_INVALID`, `CSV_INVALID`, `XML_INVALID`, `TOML_INVALID`, `DATA_TOO_COMPLEX`, `DATA_UNSUPPORTED`, `SUBTITLE_INVALID`, `CERTIFICATE_INVALID`, `CERTIFICATE_CHECK_FAILED`, `CERTIFICATE_KEY_MISMATCH`, `PASSWORD_HASH_INVALID`, `PDF_SIGNATURE_INVALID`, `ARCHIVE_INVALID`, `ARCHIVE_UNSAFE`, `ENCRYPTED_FILE_INVALID` |
| 3 | not found | `INPUT_NOT_FOUND`, `DOMAIN_NOT_FOUND`, `ENGINE_MISSING` (a target only an engine writes, such as a PDF from Markdown) |
| 4 | unreachable, or a password wrong or missing | `HOST_UNREACHABLE`, `TLS_FAILED`, `PDF_PASSWORD_WRONG` (also a locked PDF given to a command that takes no password), `PASSWORD_WRONG` |
| 5 | denied or failed on the far side | `HTTP_DENIED`, `SMTP_FAILED` |
| 6 | approval needed | `NEEDS_PERSON`, `CONFIRM_REQUIRED` |
| 7 | timeout | `HOST_TIMEOUT` (a host or DNS server did not answer in time), `QUERY_TIMEOUT` (a query ran past its `--timeout`), `RUN_WAIT_TIMEOUT` (a long run still goes on after `--wait`; come back with `--attach ID`) |
| 8 | output exists | `OUTPUT_EXISTS` |

A compare command (`image compare`, `file compare`, `data json compare`,
`data yaml compare`, `data csv compare`, `time compare`) gives exit 0 when
its inputs differ: the difference is its answer, in `data.same` and the
changes, not a failure. A check command fails when the check fails:
`file check` on a changed file is `HASH_MISMATCH` (exit 1).

A mistake in the arguments or flags is `USAGE`, before any work. Like every answer, it is text at a terminal and JSON when piped, also
when the `-o` value itself is not `text`, `json` or `auto`. A file
that cannot be read is `READ_FAILED` and one that cannot be written is
`WRITE_FAILED`, in every command.

A write goes into a hidden staging folder beside its output
(`.toolips-stage-*`) and is moved into place only when it is whole. Ctrl-C
(SIGINT), SIGTERM or SIGHUP stops a run: it removes the files it had not
finished and answers `CANCELLED` (exit 1); a signal that was ignored when
Toolips started (as `nohup` does) stays ignored. On Windows Ctrl-C and
Ctrl-Break do the same, but a file that is still open cannot be removed
there: when Toolips cannot close it first (a PDF that is being written),
the answer names the staging folder that is left. Closing the console
window, logging off or ending the process from outside can stop Toolips
before it removes anything. A staging folder that a stopped run left
behind is removed by the next run that writes into the same folder, once
the staging folder is an hour old.

Upgrading from v0.1.0? Every name changed and none is kept as an alias: see
[CHANGELOG.md](CHANGELOG.md) for the old and the new names.

## Stability

v1.0.0 is the first stable release. From v1.0.0 on, what this section
lists stays the same in every 1.x release; a change that breaks any of it
comes only in v2.0.0. Scripts and agents can rely on it.

| Part | What stays |
|---|---|
| Commands | Every command that `toolips schema` lists, and `completion`, keeps its name. A command is `toolips TYPE [KIND] [AREA] VERB INPUT [flags]` |
| Flags | Each flag of those commands keeps its name and meaning, also the global `-o text\|json\|auto`, `--pretty`, `--dry-run` and `--yes` |
| JSON | With `-o json` every answer of a command is one object (the help that `--help` prints and the script that `completion` prints stay text): `ok`, `command`, `data`, `error` (`code`, `message`, `hint`) and `meta` (`contract`, `version` and more). `meta.contract` stays 2. A field of `data` is never renamed or removed. For `document pdf show` on a locked PDF, `data.files[].locked` is true: then `pages`, `form` and `signatures` were not read and hold their zero values (0, false), so read `locked` first. |
| Errors | Each error code in the table of [Commands](#commands) keeps its meaning and its exit code, and the exit codes 0 to 8 keep their meaning |
| Files | An output file that exists is replaced only with `--overwrite`, and an input never; `agent skill install` alone updates its skill file and keeps the old one as `.bak`. `file check` reads `checksums.txt` files as it does now |
| Agent skill | `agent skill install` writes to the places it names now (see [Connect your AI agent](#connect-your-ai-agent)) |
| Settings | Toolips reads one settings file, `toolips/config.json` in the user's config folder, with only the keys `toolips config` lists. A setting applies at a terminal only and never changes piped output; a flag on the command line wins over it. A settings file that cannot be read never stops a command: the command runs on its defaults and says so once on stderr, and only `config get`, `set` and `show` fail on it |

What a minor release (1.1.0, 1.2.0) may add: a command, a flag, a field of
`data` or `meta`, an error code at one of the exit codes 0 to 8. What any
release may change: the text output for people, help text, and the words of
`error.message` and `error.hint`. A script reads `-o json` and branches on
`error.code` or the exit code, not on text.

A command added after v1.0.0 is experimental in its first minor release: this
section, the changelog and its own help say so, and that command may still
change in the next minor release. Then it joins this promise, and is stable:
until v2.0.0 it keeps its name, each of its flags keeps its name and meaning,
and each field of its `-o json` answer keeps its name and type. No command is
experimental in v1.0.0. Experimental in v1.1.1: `text encode`, `decode` and
`hash`, `security secret create` and `uuid create`, `file hash --key-file`,
and the `data` commands (`data json format`, `check` and `convert`, `data yaml
convert`, `data csv convert`); they are stable from v1.3.0 on. Experimental in
v1.3.0, and stable from v1.4.0 on: `data json show`, `query`, `compare` and
`create`, `data yaml format`, `check` and `compare`, `data xml format`,
`check`, `convert` and `query`, `data toml format`, `check` and `convert`,
`text edit`, `query`, `split` and `create`, `video subtitle convert` and
`edit`, `time show`, `convert`, `compare` and `cron show`, `number convert`
and `unit convert`, `data csv format`, `check`, `edit`, `split`, `compare`
and `create`, `security password check` and `hash`, and `security
certificate show`, `check` and `convert`, and `document pdf check`,
`resize`, `crop`, `strip`, `image list`, `bookmark list` and `edit`,
`attachment list` and `extract`, `form show` and `edit`, and `network dns
check`, `domain check`, `ip list`, `port list`, `route show`, `email read`
and `email test`, and `web page read`, `extract` and `check` and `web site
list`, and `image compare`, `qr read`, `barcode create`, `icon create`,
`chart create`, `color convert` and `color extract`, and `document markdown
convert` and `format`, `document html read`, `convert` and `format`,
`document mail read` and `extract`, and `document ebook read`, and `snippet
create`, `edit`, `exec`, `list`, `show`, `rename` and `remove`, and `config
get`, `set` and `show`. Experimental in v1.4.0, and stable from v1.5.0 on:
`engine install`, `list`,
`test` and `uninstall`, `status`, `video convert`, `compress`, `trim`,
`extract` and `show`, and `audio convert`, `compress` and `trim`, and
`document word convert`, `sheet convert`, `slide convert` and `pdf
convert`, and `archive create`, `convert`, `list`, `check` and `extract`.
Experimental in v1.5.0: `file show`, `list`,
`compare`, `move`, `encrypt` and `decrypt`.

## Size and memory

Measured on 2026-12-22 on a Mac with Apple silicon, with
[`scripts/measure.sh`](scripts/measure.sh): the size of the release binary
that `make bins` builds (`-trimpath -s -w`), and the peak memory that
`/usr/bin/time -l` reports:

| What | Result |
|---|---|
| Binary (darwin/arm64) | 15.4 MiB |
| `document pdf merge` of five PDFs, 50 MiB in all | 70 MiB peak memory, 0.1 s |
| `document pdf compress` of that 50 MiB PDF | 69 MiB peak memory, 0.1 s |

The test PDFs hold random image data, so compress cannot shrink them.
Your files will differ. Every CI run checks the size of the six release
binaries, the peak memory of these two runs and the start time of
`toolips version` on Linux against the budgets
in [CONTRIBUTING.md](CONTRIBUTING.md#size-and-memory-budgets), with the same
script, and fails when one is over.

## Uninstall

1. Remove the binary. `install.sh` puts it in `/usr/local/bin` when you may
   write there, otherwise in `~/.local/bin`, or in the folder
   `TOOLIPS_INSTALL_DIR` named:

   ```sh
   rm -f /usr/local/bin/toolips ~/.local/bin/toolips
   ```

   If you chose another folder, used `go install`, or built from source,
   `command -v toolips` shows where it is. On Windows, delete `toolips.exe` where you put it, or run
   `scoop uninstall toolips` when Scoop installed it, and on macOS and Linux
   run `brew uninstall toolips` when Homebrew installed it.
2. Remove the skill folders that `toolips agent skill install` wrote, with
   the `.bak` copies in them:

   ```sh
   rm -rf ~/.claude/skills/toolips ~/.agents/skills/toolips
   ```

   An install with `--project` wrote the same folders inside that project
   folder; run this there:

   ```sh
   rm -rf .claude/skills/toolips .agents/skills/toolips
   ```

   On Windows the folders are in `%USERPROFILE%`.
3. Remove the folder `toolips` in your config folder. It holds your
   snippets (subfolder `snippets`), settings (file `config.json`), the
   engines you installed (subfolder `engines`) and the logs and answers of
   long runs (subfolder `runs`). To keep your snippets and settings, run
   `toolips engine uninstall ffmpeg` and `libreoffice` and remove only the
   subfolder `runs` instead.

   ```sh
   rm -rf ~/.config/toolips "$HOME/Library/Application Support/toolips"
   ```

   On Linux with `$XDG_CONFIG_HOME` set, the folder is
   `$XDG_CONFIG_HOME/toolips`. On Windows it is `%AppData%\toolips`.
4. Besides the files you ask for, Toolips writes nothing outside that
   folder except a staging folder
   named `.toolips-stage-*`, which a stopped run can leave beside the file
   it was writing; remove it by hand.

Each line can be run again: a file or folder that is not there is skipped.

## Build and test

```sh
CGO_ENABLED=0 go build -o bin/toolips ./cmd/toolips
go test ./...
make e2e     # build, then run every command on fixtures (no network)
make lint
make dist    # linux/darwin/windows amd64+arm64 archives + checksums
```

CI runs the unit tests and `make e2e` on Linux, macOS and Windows.

## License

Toolips is free and open source under the
[GNU Affero General Public License v3.0](LICENSE) (AGPL-3.0). You can use it
for any purpose, at home or at work. If you change Toolips and give it to
others, or let them use it over a network, you must share the source code
of your version under the same license.

Want to build Toolips into a closed-source product, or does your company
not allow AGPL software? A [commercial license](COMMERCIAL_LICENSE.md) is
available. Contributors sign a short
[Contributor License Agreement](CLA.md) once.

The Go modules built into Toolips keep their own licences (MIT, BSD-3-Clause
and Apache-2.0): [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) has each
text, and every release archive holds a copy.

Contact: hi@efolusi.com. See also
[CONTRIBUTING.md](CONTRIBUTING.md) and [SECURITY.md](SECURITY.md).

© Sugeng Agung Suganda
