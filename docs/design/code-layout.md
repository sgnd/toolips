# Code layout

| Package | Role |
|---|---|
| `cmd/toolips` | `main` → `cli.Execute()` |
| `internal/cli` | Cobra commands, flags, dry-run, printing |
| `internal/out` | Envelope, errors, exit codes |
| `internal/pdfx` | pdfcpu wrappers |
| `internal/imgx` | stdlib + `x/image` transforms |
| `internal/secx` | TLS, HTTP, DNS, JWT, CT, UUIDs and random bytes |
| `internal/hashx` | Checksums and HMACs of files and text, sha256sum-style lists |
| `internal/textx` | base64, base32, hex, URL and HTML encoding and decoding |
| `internal/datax` | JSON, YAML and CSV through one ordered value tree; nesting and alias limits |
| `internal/filex` | Staged writes: an output file or folder appears whole or not at all |
| `internal/enginex` | Engines (ffmpeg): the pinned builds, download with size and SHA-256 check before unpacking, where an engine is found |
| `internal/procx` | Whether an AI agent started Toolips: agent variables and the processes above it |

Rules:

- Built in only; pure Go (`CGO_ENABLED=0`).
- Open-source deps: MIT, BSD, ISC, Apache.
- Work logic stays out of `cli`; `cli` only wires flags and `out.P`.
- Functions ≤100 lines, files ≤800 where practical.
