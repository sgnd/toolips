# Security

Toolips edits local files (PDFs, images, text and data files) and makes outbound requests
for its `network` commands: TLS, HTTP (which follows redirects), DNS and the
crt.sh certificate log. A security bug can overwrite a file, leak a password,
token or HMAC key given on a file or stdin, or trust a bad TLS answer.

## Report a problem

Please don't open a public issue for a security problem. Report it privately:

1. Open the [Security tab](https://github.com/sgnd/toolips/security) of this repo.
2. Click **Report a vulnerability**.

Or mail hi@efolusi.com, with "Toolips security" in the subject.

Include what you found, how to reproduce it, and what an attacker could do
with it. You get an answer within a week. Once it is fixed, a new release
says what changed.

## What counts

- A way to make `network http show` fetch a scheme other than http or https,
  or follow more than 4 redirects.
- Path traversal or unexpected overwrite from `--to` / `--to-dir`.
- Accepting a TLS connection that Go's verifier would reject, without an
  explicit insecure flag (Toolips has none on purpose).
- Anything that lets an AI agent read more than the user asked for from a
  file or network call.

A problem in pdfcpu, Go's TLS stack or crt.sh belongs to that project.

## How Toolips keeps you safe

- Pure Go (`CGO_ENABLED=0`); no account, billing or feature gates in the CLI.
- Write commands support `--dry-run`.
- `archive extract` checks every entry before it writes one: an archive
  with a name or link that leaves the target folder is refused whole. It
  writes through a folder handle that cannot leave the target, never over
  an existing file, and never writes links or devices. Archive reads stop
  at 100,000 entries and 4 GiB unpacked, counted while reading.
- Output for agents is one JSON envelope (`-o json`), and nothing is
  forwarded anywhere.
- Steps that need a person stop an AI agent. Toolips counts its caller as
  an agent when an agent variable is set, when standard input is not a
  terminal, or when a process above it is an agent's (more than 64
  processes above count as an agent too). One limit stays: a program that
  starts Toolips from a process that left the tree (it forked, and its
  parent exited) is not above Toolips any more, so the walk cannot see it;
  the other two checks still apply. A program that gives itself a terminal
  and controls its own environment is not told apart from a person:
  Toolips asks for no password or fingerprint.
- Toolips stores nothing on disk besides the files you ask it to write
  (and, while it writes them, a staging folder beside them), and the
  snippets (subfolder `snippets`), settings (file `config.json`) and
  engines (subfolder `engines`) you save (`snippet create`, `config set`,
  `engine install`), and the logs and answers of long runs (subfolder
  `runs`, removed when read or after 7 days), in the folder `toolips` of
  your config folder, mode 0600 in a 0700 folder. It stores no secret. A snippet step runs only Toolips itself, with no
  shell. An engine downloads only on `engine install`, after a person's yes
  (an agent needs `--yes`), over https with redirects only to the hosts
  pinned for it; its size and SHA-256 are pinned in the source and checked
  before the archive is unpacked or the program made executable, and an
  archive with a path that leaves its folder is refused whole. ffmpeg runs
  with no shell and reads and writes local files only (`file:` paths and
  `-protocol_whitelist file`), and reads only single media files
  (`-format_whitelist`), never a playlist or list of other files. The
  installed, checked copy runs before one on PATH, and the answer names
  which ran. LibreOffice runs with no shell, headless, with a new empty
  profile per run in which macros are off, links are not updated and
  linked content is blocked; the input is read with the import filter of
  its extension only, and soffice writes only into a private staging
  folder. Its install mounts the checked disk image read-only (macOS) or
  takes files from the checked Debian packages (Linux, through `xz -dc`)
  without running any installer or package script; a link or path that
  leaves the engine folder is refused. LibreOffice's font library may keep
  a font cache in `~/.cache/fontconfig`. The engines folder must be a real folder, yours, and not
  writable by others, or nothing in it is run or replaced (`WRITE_FAILED`). A PDF password is read from a file or
  stdin (`--password-file`), and a token for `security jwt show` from a file
  or stdin, and an HMAC key from `--key-file`, never from the command line.
- Releases are signed. The release workflow signs `checksums.txt` with the
  project's Ed25519 key (`checksums.txt.sig`); `checksums.txt` lists every
  archive and `install.sh`, and its first line names the version.
  [`install.sh`](install.sh) refuses a release whose signature does not
  match the public key written in it, or that names another version, and
  then checks the archive against `checksums.txt`.
- Without `TOOLIPS_VERSION`, `install.sh` refuses a release older than the
  newest release written in it (its `NEWEST` line, raised at every release;
  the release workflow signs no other tag), so someone who can replace
  release files cannot send users back to an older release. An older
  release asked for by version installs, with a note that it is not the
  newest. Releases up to v0.4.0 have no signature; `install.sh` installs
  one only when asked for by version, and only with the exact
  `checksums.txt` it was released with.
- Every archive has build provenance from the release workflow. Check a
  download with
  `gh attestation verify toolips_linux_amd64.tar.gz --repo sgnd/toolips`
  (any archive name of the release).

## Supported versions

Only the latest release gets security fixes. Older tags are unsupported.
