# toolips design principles

In short: **one way to do each thing, words people understand, safe when
in doubt, and every error says what to do next.**

## What toolips is

toolips is a small CLI for everyday PDF, image and security checks. It is
for two users, equally:

- a person at a terminal (`-o text` or auto);
- an AI agent or script (`-o json`, never prompted).

There are no accounts, billing gates or feature flags in the CLI.

## Grammar

```
toolips TYPE [KIND] [AREA] VERB INPUT [flags]
```

Types in this release: `document`, `image`, `file`, `security`, `network`,
and `agent` for toolips' own setup, plus `list`, `version` and `schema`. The
verbs come from one closed list. `toolips schema` prints every command; the
capability table in `internal/cli/table.go` is where they are written.

## Output

- One JSON envelope on stdout for agents (`contract: 2`).
- Text for humans. Global `-o` is the format (`text|json|auto`).
- File destinations use `--to` / `--to-dir` (never overload `-o`).
- Exit codes 0 to 8: ok, local failure, invalid or usage, not found,
  unreachable or wrong password, denied or failed on the far side,
  approval needed, timeout, output exists. The codes of each are in the README table; a test holds it to
  the catalogue in `internal/out/codes.go`.
- Write commands honour `--dry-run`.

## Technical rules

- Pure Go, `CGO_ENABLED=0`.
- Dependencies MIT / BSD / ISC / Apache only.
- Functions ≤100 lines, files ≤800 where practical.
- If toolips later persists secrets locally, encrypt at rest and never
  print values in envelopes (same spirit as komando’s vault/masking).
