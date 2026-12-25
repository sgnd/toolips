# What Toolips does

What Toolips does today and what is coming soon. The command line in this
repository is free and open source. The paid plan adds the apps and the
hosted service, in separate private repositories.

## Goal

Toolips is built to do the jobs people upload files to websites for, on your
own computer, so the file never leaves it: convert, compress, merge, split,
trim and read PDFs, Office files, images, video, audio, archives, data and
text. Today it works on PDFs and images, makes QR codes, checks file hashes,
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

As of v1.0.0. `toolips schema` prints every command with its flags as JSON.
The rows marked experimental are on main for the next minor release and may
still change in it (README, section "Stability").

| Type | Commands |
|---|---|
| PDF | `document pdf merge`, `split`, `compress`, `rotate`; `show` (pages, size, metadata, encryption); `encrypt` and `decrypt` (AES-256); `edit` (watermark, page numbers, several pages per sheet, booklet); `image extract` (the pictures inside) |
| PDF pages | `document pdf page list`, `move`, `extract`, `delete`. All four read PDFs of up to 10,000 pages; `move` keeps bookmarks and links with their pages |
| Images | `image compress`, `resize`, `convert`, `crop`, `rotate`, `edit` (watermark, grayscale) on many files, a folder or a glob. Reads JPG, PNG, GIF, WebP, BMP, TIFF; writes JPG, PNG, GIF. `image strip` removes EXIF and GPS data from JPG and PNG without re-encoding. `image merge` puts images into one PDF |
| QR codes | `image qr create` makes a QR code PNG from a text or a URL |
| Files | `file hash` (SHA-256 and others, or an HMAC with `--key-file`, experimental) and `file check` against a `checksums.txt` |
| Network | `network tls check`, `http show`, `dns show`, `email check`, `domain list`. `tls check` and `http show` connect to the host you name, and `http show` follows redirects to other hosts; `dns show` and `email check` ask your DNS resolver or `--server`; `domain list` asks crt.sh, a public certificate log service. `http show` and `domain list` use `HTTP_PROXY` or `HTTPS_PROXY` when set. `http show` reads at most 64 KiB of response headers and shows at most 100 values of up to 2048 bytes each, with names of up to 256 bytes |
| Security | `security jwt show` (the header and claims of a token); `security secret create` (random secrets) and `security uuid create` (UUID version 4 and 7), experimental |
| Data | `data json format`, `check` and `convert`, `data yaml convert`, `data csv convert`: JSON, YAML and CSV to each other, experimental |
| Text | `text encode` and `decode` (base64, base64url, base32, hex, URL, HTML entities), `text hash` (a checksum or HMAC of a text), experimental |
| Agents | `agent skill install` writes the Toolips skill for Claude Code, Codex, Cursor and Gemini CLI. Output is JSON with `-o json` or when piped; every error has an exit code and a hint. A command that takes several files answers one result per file, and one failure does not stop the others |
| Built in | `list`, `version`, `schema`, `completion` |
| Install | One file for macOS, Linux and Windows (amd64 and arm64), from `install.sh` (macOS, Linux), Scoop (Windows) or the release page |

## Coming soon

| Step | Commands |
|---|---|
| Read documents | `document pdf read`, `document word read`, `document sheet read`: the text and tables of a PDF, a Word file or a spreadsheet |
| Archives | `archive create`, `extract`, `list` for zip, tar, gz and zstd |
| Text | `text compare`, `show`, `convert` |
| Data | `data csv show` |
| Images | `image show`: what an image file holds, as `document pdf show` does for a PDF |
| Network | CAA records in `network dns show` |
| Agents | `agent skill uninstall`, a local MCP server (`agent mcp start`, `stop`), `doctor` and `update` |
| Engines | `engine install`, `uninstall`, `list`, `test`. Some jobs need an outside program (ffmpeg, LibreOffice). Toolips uses the one on your machine, or installs it when a person says yes, after showing its name, source, size, license and checksum. Long jobs run in the background, and `status` lists them |
| Video | `video convert`, `compress`, `trim`, `extract`, `show` (ffmpeg) |
| Audio | `audio convert`, `compress`, `trim` (ffmpeg) |
| Office | `document word convert`, `sheet convert`, `slide convert`, and PDF to Word (LibreOffice) |

| Group | What it adds |
|---|---|
| More file kinds | OCR for scanned PDFs and images; PDF pages to images; WebP output; HEIC and AVIF; ebooks, Markdown, HTML and mail files; the rest of the PDF, image, video and audio tools (split, merge, crop, subtitles and more) |
| More data and text | XML, TOML, SQL and SQLite; text editing and queries; time and number conversion |
| Saved chains | `snippet`: save a chain of commands and run it on every new file in a folder |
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
