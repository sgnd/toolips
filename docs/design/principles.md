# Toolips design principles

In short: **one way to do each thing, words people understand, safe when
in doubt, and every error says what to do next.**

## What Toolips is

Toolips is a small CLI for everyday PDF and image work, QR codes,
checksums, and lookups of a host, a domain or a token. It is for two users,
equally:

- a person at a terminal (`-o text` or auto);
- an AI agent or script (`-o json`, never prompted).

There are no accounts, billing gates or feature flags in the CLI.

## Grammar

```
toolips TYPE [KIND] [AREA] VERB INPUT [flags]
```

Types: `document`, `image`, `file`, `security`, `text`, `network`, and `agent` for
Toolips' own setup, plus `list`, `version`, `schema` and `completion`. The
verbs come from one closed list. `toolips schema` prints every command; the
capability table in `internal/cli/table.go` is where they are written.

## Output

- One JSON envelope on stdout for agents (`contract: 2`).
- Text for humans. Global `-o` is the format (`text|json|auto`).
- File destinations use `--to` / `--to-dir` (never overload `-o`).
- Exit codes 0 to 8: ok, local failure, invalid or usage, not found,
  unreachable, or a password wrong or missing, denied or failed on the far side,
  approval needed, timeout, output exists. The codes of each are in the
  README table; a test holds it to the catalogue in `internal/out/codes.go`.
- Write commands honour `--dry-run`.

## Technical rules

- Pure Go, `CGO_ENABLED=0`.
- Dependencies MIT / BSD / ISC / Apache only.
- Functions ≤100 lines, files ≤800 where practical.
- Toolips stores no secret on disk. A password or token is read from a
  file or stdin, never from a flag value on the command line.
