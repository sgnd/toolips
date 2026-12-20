# The toolips command standard

## Grammar

- `toolips TYPE [KIND] [AREA] VERB INPUT [flags]`, at most four words before
  INPUT. A type has kinds when its kinds take different verbs; an area is a
  part inside a kind (`document pdf page delete`).
- The verbs are one closed list, with one meaning each. A test fails on a
  verb outside it.
- Top-level about: `list`, `version`, `schema`, `completion`. There is no
  `help` command: help is `--help` at each level.
- One need, one command. There are no aliases: a removed or renamed name
  answers "unknown command".
- The capability table (`internal/cli/table.go`) builds the tree, `schema`,
  the help and the completions. Add a command by adding a row.

## Flags

- `-o` / `--output`: `text`, `json` or `auto` (terminal → text, else JSON).
- `--pretty`: indent JSON.
- `--dry-run`: on write verbs; print destinations, write nothing.
- `--to`: the file to write; its extension names the format. `--to-dir`:
  the folder for many results. `--format`: the format where `--to` does not
  say it.
- `--overwrite`: on write verbs; replace output files that already exist.
  Without it an existing file stops the command with `OUTPUT_EXISTS`
  (exit 8), before anything is written (a batch checks every output first).
- `--yes`: a person said yes. An agent adds it only after the user agreed.
- One flag has one type and one meaning in every command (a test checks the
  flag dictionary).

## Help and errors

- `Short` is one line: an imperative phrase, sentence case, no full stop.
  `Long` only when behaviour is surprising (e.g. `document pdf image
  extract` saves embedded pictures, it does not draw pages).
- A level above the verbs ends its help with one worked example.
- Typed errors via `out.E` with a code from the catalogue in
  `internal/out/codes.go` (`SUBJECT_OUTCOME`, one code, one meaning, one
  exit code) and a hint with the next step.
- Usage mistakes are exit 2 (`USAGE`).

## Safety

- Every command has a tier in the table: read, change, confirm, safety or
  person. A test fails when a command has none. An agent gets
  `NEEDS_PERSON` (exit 6) at a person step, and `CONFIRM_REQUIRED` (exit 6)
  where `--yes` is needed.

## Output contract

- Field names are only added, never renamed or removed, within contract 2.
  The rule protects the fields of a command that stays. Before 1.0, a MINOR
  release may remove or replace a whole command, and its fields go with it;
  `meta.contract` stays 2.
- The input of a command is in `data.<type>`, a list (`data.document`).
- Success and failure share the same envelope shape (`ok`, `command`,
  `data`, `error`, `meta`).
