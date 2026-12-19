# Roadmap

Where toolips is going, what works today, and what comes next. The command
line in this repository is free and open source. The paid plan adds the
apps and the hosted service, which live in separate repositories.

## Goal

toolips does the jobs people upload files to websites for: convert,
compress, merge, split, trim, read. PDFs, Office files, images, video,
audio, archives, data and text, on your own computer, so the file never
leaves it. You and your AI agent use the same command. Every command that
writes has a dry run, and none replaces a file by accident.

The online tools it replaces are sites such as iLovePDF, TinyPNG and the
many file converters. toolips puts them behind one grammar:
`toolips TYPE [KIND] [AREA] VERB INPUT [flags]`.

| Value | What it means for toolips |
|---|---|
| Open source, for transparency | The CLI is AGPL. What happens to your file is code you can read. |
| Self-hosted, for ownership | Every tool runs on your machine, with no account. |
| Private, for protection | `document`, `image` and `file` commands never use the network. |
| Secure, for trust | PDF and image inputs have size limits. An existing file is kept unless you add `--overwrite`. |
| Cloud, for convenience | The paid plan does heavy work on a server. Optional. |
| Commercial, for sustainability | The paid plan and a commercial licence for the CLI pay for the work. |

## Works today

As of v0.3.0. `toolips schema` prints every command with its flags as JSON.

| Type | Commands |
|---|---|
| PDF | `document pdf merge`, `split`, `compress`, `rotate`; `show` (pages, size, metadata, encryption); `encrypt` and `decrypt` (AES-256); `edit` (watermark, page numbers, several pages per sheet, booklet); `image extract` (the pictures inside) |
| PDF pages | `document pdf page list`, `move`, `extract`, `delete`, for PDFs of up to 10,000 pages; bookmarks and links follow their pages |
| Images | `image compress`, `resize`, `convert`, `crop`, `rotate`, `edit` (watermark, grayscale) on many files, a folder or a glob. Reads JPG, PNG, GIF, WebP, BMP, TIFF; writes JPG, PNG, GIF. `image strip` removes EXIF and GPS data without re-encoding. `image merge` puts images into one PDF |
| QR codes | `image qr create` makes a QR code PNG from a text or a URL |
| Files | `file hash` (SHA-256 and others) and `file check` against a `checksums.txt` |
| Network and security | `network tls check`, `http check`, `dns show`, `email check`, `domain list`; `security secret check`, `jwt show` |
| Agents | `agent skill install` writes the toolips skill for Claude Code, Codex, Cursor and Gemini CLI. Output is JSON with `-o json` or when piped; every error has an exit code and a hint |
| Install | One file for macOS, Linux and Windows (amd64 and arm64), from `install.sh` or the release page |

## Comes next

One release per command group, in this order.

| Step | Commands |
|---|---|
| Read documents | `document pdf read`, `document word read`, `document sheet read`: the text and tables of a PDF, a Word file or a spreadsheet |
| Archives | `archive create`, `extract`, `list` for zip, tar, gz and zstd |
| Text | `text compare`, `show`, `convert`, `encode`, `decode` |
| Data | `data json format`, `check`, `convert`; `data csv show`, `convert`; `data yaml convert` |
| Images | `image show`: what an image file holds, as `document pdf show` does for a PDF |
| Agents | `agent skill uninstall`, a local MCP server (`agent mcp start`, `stop`), `doctor` and `update` |
| Engines | `engine install`, `uninstall`, `list`, `test`. Some jobs need an outside program (ffmpeg, LibreOffice). toolips uses the one on your machine, or installs it when a person says yes, showing its name, source, size, licence and checksum first. Nothing is bundled and nothing downloads by surprise. Long jobs can run in the background; `status` lists them |
| Video | `video convert`, `compress`, `trim`, `extract`, `show` (ffmpeg) |
| Audio | `audio convert`, `compress`, `trim` (ffmpeg) |
| Office | `document word convert`, `sheet convert`, `slide convert`, and PDF to Word (LibreOffice) |

Later, in groups:

| Group | What it adds |
|---|---|
| More file kinds | OCR for scanned PDFs and images; PDF pages to images; HEIC and AVIF; ebooks, Markdown, HTML and mail files; the rest of the PDF, image, video and audio tools (split, merge, crop, subtitles and more) |
| More data and text | XML, TOML, SQL and SQLite; text editing and queries; time and number conversion |
| Saved chains | `snippet`: save a chain of commands and run it on every new file in a folder |
| AI models on your machine | Transcribe audio and video, read text aloud, remove an image background, upscale an image. Models are downloaded only when a person says yes, with the size and checksum shown first |

## Paid plan

The CLI stays complete without an account. The paid plan adds windows and a
server. It lives in `efolusi/toolips-apps` (Mac, iPhone and iPad) and
`efolusi/toolips-cloud` (the hosted service and the web app). Every app
uses the same core as the CLI.

| What you get | Where |
|---|---|
| A web app where the tools run in your browser, so files stay on your device. The simple tools, one file at a time, are free | Web app |
| Drag and drop, previews, and editors for the jobs that need a view: crop, trim, page order, compare, redact, sign, form filling | Mac, iPhone and iPad apps; web app |
| Large files, batches and offline work on the desktop | Mac app (Windows and Linux later) |
| Later: heavy work such as AI models on a server, for devices without a strong graphics chip | Cloud |
| Later: a hosted API and teams | Cloud |
| Sign in with your Efolusi account, the same one other Efolusi products use | Efolusi account and billing |

None of the paid plan is built yet. Login and billing come from the shared
Efolusi account and billing service and are never built into toolips.

## How this file is kept

An item moves to "Works today" in the release that ships it. An item that
is put off stays here with the reason. The history of this file is in git.
