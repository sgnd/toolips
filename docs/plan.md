# What Toolips does

What Toolips does today and what is coming soon. The command line in this
repository is free and open source. The paid plan adds the apps and the
hosted service, in separate private repositories.

## Goal

Toolips is built to do the jobs people upload files to websites for, on your
own computer, so the file never leaves it: convert, compress, merge, split,
trim and read PDFs, Office files, images, video, audio, archives, data and
text. Today it works on PDFs, images, video, audio, Office files and archives, makes QR codes, checks file hashes,
converts JSON, YAML and CSV, encodes text, makes secrets and UUIDs, and looks
up a host, a domain or a token; "Works today" lists every command.
You and your AI agent use the same command. Every command that writes has a
dry run, and none replaces a file by accident.

Toolips looks up and converts one thing you name (a file, a token, a
domain) and shows what it found; judging whether code, dependencies,
secrets, configuration or a running service is safe is the job of Cops.

The online tools Toolips is built to replace are sites such as iLovePDF,
TinyPNG and file converters. Every command follows one grammar:
`toolips TYPE [KIND] [AREA] VERB INPUT [flags]`.

| Value | What it means for Toolips |
|---|---|
| Open source, for transparency | The CLI is AGPL. What happens to your file is code you can read. |
| Self-hosted, for ownership | Every command runs on your machine, with no account. Only the `network` commands connect to other hosts. |
| Private, for protection | `document`, `image`, `file`, `data`, `security` and `text` commands never use the network. |
| Secure, for trust | PDF and image inputs have size limits. An existing file is kept unless you add `--overwrite`. |
| Cloud, for convenience | Coming soon: the paid plan runs heavy jobs on a server, if you choose it. |
| Commercial, for sustainability | A commercial license for the CLI, and the paid plan, pay for the work. |

## Works today

As of v1.5.0. `toolips schema` prints every command with its flags as JSON.
The rows marked experimental may still change in the next minor release
(README, section "Stability").

| Type | Commands |
|---|---|
| PDF | `document pdf merge`, `split`, `compress`, `rotate`; `show` (pages, size, metadata, encryption); `encrypt` and `decrypt` (AES-256); `edit` (watermark, page numbers, several pages per sheet, booklet); `image extract` (the pictures inside) |
| PDF pages | `document pdf page list`, `move`, `extract`, `delete`. All four read PDFs of up to 10,000 pages; `move` keeps bookmarks and links with their pages |
| More PDF | `document pdf check` (the PDF specification and each digital signature, no network), `resize`, `crop`, `strip`, `image list`, `bookmark list` and `edit`, `attachment list` and `extract`, `form show` and `edit`. Every command that writes a changed copy of a signed PDF stops first: an agent gets `CONFIRM_REQUIRED`, a person adds `--yes` |
| Documents | `document markdown convert` and `format`, `document html read`, `convert` and `format`, `document mail read` and `extract`, `document ebook read` (EPUB) |
| Images | `image compress`, `resize`, `convert`, `crop`, `rotate`, `edit` (watermark, grayscale) on many files, a folder or a glob. Reads JPG, PNG, GIF, WebP, BMP, TIFF; writes JPG, PNG, GIF. `image strip` removes EXIF and GPS data from JPG and PNG without re-encoding. `image merge` puts images into one PDF |
| QR codes | `image qr create` makes a QR code PNG from a text or a URL |
| More images | `image compare`, `qr read`, `barcode create`, `icon create`, `chart create`, `color convert` and `color extract` |
| Files | `file hash` (SHA-256 and others, or an HMAC with `--key-file`) and `file check` against a `checksums.txt`. Experimental: `file show` (what a file holds by its first bytes), `list` (a folder, or files with the same content), `compare`, `move`, and `encrypt` and `decrypt` (age, to post-quantum keys or a passphrase) |
| Network | `network tls check`, `http show`, `dns show`, `email check`, `domain list`. `tls check` and `http show` connect to the host you name, and `http show` follows redirects to other hosts; `dns show` and `email check` ask your DNS resolver or `--server`; `domain list` asks crt.sh, a public certificate log service. `http show` and `domain list` use `HTTP_PROXY` or `HTTPS_PROXY` when set. `http show` reads at most 64 KiB of response headers and shows at most 100 values of up to 2048 bytes each, with names of up to 256 bytes |
| Local network | `network dns check`, `domain check`, `ip list`, `port list`, `route show`, `email read` and `email test`. `ip list`, `port list` on another host and `email test --send` need `--yes` from an agent |
| Web pages | `web page read` (a page as Markdown), `extract`, `check`, and `web site list` (one host, from its sitemap or links, paced and within robots.txt) |
| Security | `security jwt show` (the header and claims of a token); `security secret create` (random secrets) and `security uuid create` (UUID version 4 and 7); `security password check` and `hash`, `security certificate show`, `check` and `convert` |
| Data | `data json format`, `check` and `convert`, `data yaml convert`, `data csv convert`: JSON, YAML and CSV to each other; `data json show`, `query`, `compare` and `create`; `data yaml format`, `check` and `compare`; `data xml format`, `check`, `convert` and `query`; `data toml format`, `check` and `convert`; `data csv format`, `check`, `edit`, `split`, `compare` and `create` |
| Text | `text encode` and `decode` (base64, base64url, base32, hex, URL, HTML entities), `text hash` (a checksum or HMAC of a text); `text edit`, `query`, `split` and `create` |
| Time and numbers | `time show`, `convert`, `compare` and `cron show`; `number convert` and `number unit convert` |
| Subtitles | `video subtitle convert` (SubRip and WebVTT) and `edit` (`--shift`, `--stretch`) |
| Snippets and settings | `snippet create`, `edit`, `exec`, `list`, `show`, `rename`, `remove` (a saved chain of Toolips commands) and `config get`, `set`, `show`. Both are JSON files in the folder `toolips` of the user's config folder |
| Engines | `engine install`, `list`, `test`, `uninstall`, experimental. Some commands run an outside program: ffmpeg 9.1 or LibreOffice 26.8.4. Toolips uses the copy it installed and checked, else the one on PATH. It downloads one only on `engine install NAME`, after one yes, and checks its pinned size and SHA-256 before it unpacks it |
| Video and audio | `video convert`, `compress`, `trim`, `extract`, `show` and `audio convert`, `compress`, `trim` (ffmpeg), experimental. Local files only |
| Office | `document word convert`, `sheet convert`, `slide convert` (to PDF or another format of their kind) and `document pdf convert` (PDF to DOCX or ODT), through LibreOffice, experimental. Macros never run |
| Long runs | `status`, experimental. A `video`, `audio` or Office command that runs longer than `--wait` goes on in the background; `--attach ID` waits for it again, stops or removes it, and `status` lists the runs. On Windows these commands run in the foreground |
| Archives | `archive list`, `check`, `extract`, `create`, `convert` for zip, tar and tar.gz, experimental. An entry whose name or link leaves its folder is refused, and `extract` writes nothing then |
| Agents | `agent skill install` writes the Toolips skill for Claude Code, Codex, Cursor and Gemini CLI. Output is JSON with `-o json` or when piped; every error has an exit code and a hint. A command that takes several files answers one result per file, and one failure does not stop the others |
| Built in | `list`, `version`, `schema`, `completion` |
| Install | One file for macOS, Linux and Windows (amd64 and arm64), from `install.sh` (macOS, Linux), Scoop (Windows) or the release page |

## Coming soon

| Step | Commands |
|---|---|
| Read documents | `document pdf read`, `document word read`, `document sheet read`: the text and tables of a PDF, a Word file or a spreadsheet |
| Archives | zstd (`.zst`, `.tar.zst`) for the `archive` commands |
| Text | `text compare`, `show`, `convert` |
| Data | `data csv show` |
| Images | `image show`: what an image file holds, as `document pdf show` does for a PDF |
| Network | CAA records in `network dns show` |
| Agents | `agent skill uninstall`, a local MCP server (`agent mcp start`, `stop`), `doctor` and `update` |

| Group | What it adds |
|---|---|
| More file kinds | OCR for scanned PDFs and images; PDF pages to images; WebP output; HEIC and AVIF; the rest of the video and audio tools (split, merge, crop and more) |
| More data | SQL and SQLite |
| AI models on your machine | Transcribe audio and video, read text aloud, remove an image background, upscale an image. A model downloads only when a person says yes, after the size and checksum are shown |

## Paid plan: coming soon

No CLI command needs an account. The paid plan adds windows and a server. It
lives in separate private repositories: `efolusi/toolips-apps` (Mac, iPhone
and iPad) and `efolusi/toolips-cloud` (the hosted service and the web app).
Every app uses the same core as the CLI.

| What you get | Where |
|---|---|
| A web app where the tools run in your browser, so files stay on your device. The simple tools, one file at a time, are free | Web app |
| Drag and drop, previews, and editors for the jobs that need a view: crop, trim, page order, compare, redact, sign, form filling | Mac, iPhone and iPad apps; web app |
| Large files, batches and offline work on the desktop | Mac app; Windows and Linux apps coming soon |
| Heavy work such as AI models on a server, for devices without a strong graphics chip | Cloud |
| A hosted API, sync and teams | Cloud |
| The cloud service on your own server | Cloud, self-hosted |
| Sign in with your Efolusi ID, the same one other Efolusi products use | Efolusi ID and billing |

Login and billing come from Efolusi ID and the shared Efolusi billing service;
Toolips does not build its own.

## How this file is kept

An item moves from "Coming soon" to "Works today" in the release that ships
it, and that release raises the version under "Works today" (a test holds it
to the `NEWEST` line of `install.sh`). An item that is put off stays here with
the reason. The history of this file is in git.
