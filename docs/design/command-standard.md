# The Toolips command standard

## Grammar

- `toolips TYPE [KIND] [AREA] VERB INPUT [flags]`, at most four words before
  INPUT. A type has kinds when its kinds take different verbs; an area is a
  part inside a kind (`document pdf page delete`).
- The verbs are one closed list, with one meaning each. A test fails on a
  verb outside it.
- Top-level about: `list`, `version`, `schema`, `completion`. There is no
  `help` command: help is `--help` at each level, and `toolips help [COMMAND]`
  is read as that flag.
- One need, one command. There are no aliases: a removed or renamed name
  answers "unknown command".
- The capability table (`internal/cli/table.go`) builds the tree, `schema`,
  the help and the completions. Add a command by adding a row.

## Flags

- `-o` / `--output`: `text`, `json` or `auto` (terminal → text, else JSON).
- `--pretty`: indent JSON.
- `--dry-run`: on write verbs; print destinations, write nothing.
- `--to`: the file to write; its extension names the format where the
  command writes several. `--to-dir`:
  the folder for many results. `--format`: the format where `--to` does not
  say it.
- `-` is not taken as `--to` or `--to-dir`, by any command: standard output
  carries the result (JSON or text), so a file there would break it. It is
  `USAGE` (exit 2), before any work. No command makes a file named `-`.
- `--pages`: a page selection, one or more items split by commas: a page
  (`3`), a range with one dash (`2-5`, `2-`, `-5`), `l` for the last page,
  `even` or `odd`, each may start with `!` to leave pages out. Anything else
  (`2-3-4`) is `USAGE` before any work.
- `--overwrite`: on write verbs; replace output files that already exist.
  Without it an existing file stops the command with `OUTPUT_EXISTS`
  (exit 8), before anything is written. A batch checks every output first
  and refuses as a whole: it does not skip the inputs whose output exists.
  A run then writes every output it can or none, and a second run with
  `--overwrite` means the same files as the first. Two inputs that would
  write one file are refused the same way (`USAGE`), and so is an output
  that is one of the files the run reads (a file of its folder or glob),
  also with `--overwrite`: an input is never replaced.
- `--yes`: a person said yes. An agent adds it only after the user agreed.
- One flag has one type and one meaning in every command (a test checks the
  flag dictionary).

## Help and errors

- `Short` is one line: an imperative phrase, sentence case, no full stop.
  `Long` only when behaviour is surprising (e.g. `document pdf image
  extract` saves embedded pictures, it does not draw pages).
- The root help ends with a `Start:` list, a level above the verbs with one
  worked example, and a command with one or more of its own (`Example` where
  the command is built). A test reads each one against the command tree: the
  command, its flags and the number of its arguments.
- Typed errors via `out.E` with a code from the catalogue in
  `internal/out/codes.go` (`SUBJECT_OUTCOME`, one code, one meaning, one
  exit code) and a hint with the next step.
- Usage mistakes are exit 2 (`USAGE`); the hint points to the help of the
  command that was run (`toolips image resize --help`).
- The kinds of error every command meets have one code each, set in one
  place (`classify` in `internal/cli/errors.go`): a file the run reads and
  cannot read is `READ_FAILED` (not there: `INPUT_NOT_FOUND`), a file it
  cannot write is `WRITE_FAILED`, and a host or DNS server that does not
  answer in time is `HOST_TIMEOUT` (exit 7). The command's own mapping
  gives the codes of its domain. The README table lists every code by exit
  code; a test holds it to the catalogue.

## Safety

- Every command has a tier in the table: read, change, confirm, safety or
  person. A test fails when a command has none. An agent gets
  `NEEDS_PERSON` (exit 6) at a person step, and `CONFIRM_REQUIRED` (exit 6)
  where `--yes` is needed.
- The caller is an agent when an agent variable is set (`CLAUDECODE`,
  `CODEX_SANDBOX` and the others in `internal/procx`), when standard input
  is not a terminal, or when a process above Toolips is an agent's: it holds
  an agent variable, or its name or command line names an agent harness
  (`claude`, `codex`, `node .../claude-code/cli.js`). The process walk runs
  on Linux, macOS and Windows (Windows reads names and command lines, not
  the variables of other processes); elsewhere the first two checks decide.
  More than 64 processes above Toolips count as an agent. A process that
  left the tree (it forked, and its parent exited) has nothing of its
  starter above it, so the walk cannot see that starter.

- A write goes into a staging folder beside its output
  (`.toolips-stage-` and 16 hex digits) and is moved into place only when
  it is whole (`internal/filex`). SIGINT, SIGTERM and SIGHUP stop a run:
  it removes its staging folders, waiting for a move that has begun, and
  answers `CANCELLED` (exit 1). It closes the files it holds open first;
  a folder it still cannot remove (on Windows, a file that a library holds
  open) is named in the answer instead. A signal that was ignored when
  Toolips started (`nohup`) stays ignored. The first write into a folder
  removes the staging folders there that are an hour old or older: a run
  that was killed left them. A folder of files that a write replaced
  (`.toolips-aside-`) is never removed that way.

## Output contract

- Field names are only added, never renamed or removed, within contract 2.
  From v1.0.0 no command is removed or renamed before v2.0.0 (README,
  "Stability"). A command added after v1.0.0 is experimental in its first
  MINOR release and may still change in the next one; the README section
  "Stability" and the changelog say so. `meta.contract` stays 2.
- The input of a command is in `data.<type>`, a list (`data.document`);
  in `snippet exec`, `data.snippet` is the name of the snippet.
- An input argument that names a file or folder that exists is that file
  or folder, also when its name holds `*`, `?` or `[` (`scan [1].jpg`).
  Only an argument that names nothing is read as a glob. The same holds
  for the folder part of a glob: its longest leading folder path that
  exists is that folder (`photos [2024]/*.png`, `photos [2024]/sub*/*.png`),
  and only the rest is matched inside it.
- A command that takes several inputs (a list, a folder or a glob) answers
  one result per input in `data.results`, in input order. Input order is
  the order of the arguments; the files of a glob or a folder come in
  sorted order (byte order of their paths), at the place of that argument,
  and a file named twice counts once. Each result has
  the input under the type word (`"image": "a.png"`), its own `ok`, the
  file it wrote (`output`) or its `error` (`code`, `message`, `hint`), and
  a `note` where the way it was written needs one (`image compress` that
  kept the original, and then wrote no file without `--to`). One
  failed input does not stop the others. The envelope's `ok` is true only
  when every input went well; otherwise its `error` and its exit code are
  those of the first input that failed, in that input order (so the same
  folder or glob gives the same exit code on every run). `schema` marks
  these commands with `"results": true`. A command with one input, and a
  merge, which makes one file from all its inputs, keep their shape. Text
  output has one line per input.
- Success and failure share the same envelope shape (`ok`, `command`,
  `data`, `error`, `meta`).
