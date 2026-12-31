# Contributing

Thank you for helping. Please write issues, pull requests and docs in English.

Toolips is open source under the [AGPL-3.0](LICENSE), and is also sold under a
[commercial license](COMMERCIAL_LICENSE.md) that pays for its work. Before your
first pull request is merged, please sign the
[Contributor License Agreement](CLA.md): type its
sentence in the pull request description (every commit author signs), and a
check looks for it. You keep the copyright of what you wrote.

Toolips is one command line, for people and AI agents, for the jobs people
upload files to websites for, done on their own machine: PDFs, images, QR
codes, checksums, JSON, YAML and CSV, text encodings, and lookups of a host,
a domain or a token. One static
binary, no menus, no accounts.

## Report a bug or suggest a feature

Open a GitHub issue. For a security problem, see [SECURITY.md](SECURITY.md).

## Before you add something

- It fits the goal in [docs/plan.md](docs/plan.md): a job people upload files
  to websites for, or a lookup of one thing you name. Toolips shows; it does
  not judge whether something is safe (that is the job of Cops).
- It works as `toolips TYPE [KIND] [AREA] VERB INPUT [flags]`, for a person
  and for an agent ([command standard](docs/design/command-standard.md)).
- Dependencies are MIT, BSD, ISC or Apache, and pure Go (`CGO_ENABLED=0`).
- No account, billing or feature gates.

Design rules live in [docs/design/](docs/design/).

## Build and test

You need [Go](https://go.dev/dl/) (the version in [`go.mod`](go.mod) or newer)
and `make`.

```bash
make build    # compile ./bin/toolips
make test     # unit tests
make e2e      # build, then run every command on fixtures (no network)
make lint     # gofmt, go vet, staticcheck
make security # govulncheck: known vulnerabilities in the code and its modules
```

`make e2e` runs [`scripts/e2e.sh`](scripts/e2e.sh), in POSIX `sh` (Git Bash
on Windows). When you add a command, add a run of it there: the script fails
when a command of `toolips schema` was not run.

## Add or change a command

1. Put work logic in the package of its kind: `internal/pdfx`,
   `internal/imgx`, `internal/secx`, `internal/hashx`, `internal/textx` or
   `internal/datax`.
2. Add the command as a row of the capability table,
   `internal/cli/table.go`, with its tier; wire its flags in `internal/cli/`.
   Print only via `out.P`.
3. Use typed errors: `out.E(out.CodeX, "hint", "message %s", arg)`, with a
   code from the catalogue in `internal/out/codes.go`.
4. Respect `--dry-run` on write commands.
5. Keep functions ≤100 lines and files ≤800 where practical.
6. Add a unit test; network tests should skip without network or use `httptest`.

## Send a pull request

1. Run `make lint`, `make test` and `make e2e`.
2. If users will notice, add a line to [`CHANGELOG.md`](CHANGELOG.md),
   under `## Unreleased` and there under Added, Changed, Removed or Fixed.
   The release pull request turns that section into `## vX.Y.Z - YYYY-MM-DD`.
3. Open the pull request. CI runs lint and `make security` on Linux, the
   unit tests and `make e2e` on Linux, macOS and Windows, a cross build for
   Linux, macOS and Windows, and the size, memory and start budgets below. It
   scans the new commits for committed secrets (`scripts/secret-scan.sh`), on
   a pull request, on main and on a release tag. When a pull request changes
   a version line of `CHANGELOG.md`, `install.sh` or `docs/plan.md`, it runs
   `scripts/pre-tag-check.sh`.

## Size and memory budgets

The CI job "Binary size and memory" runs
[`scripts/measure.sh`](scripts/measure.sh) on Linux and fails when a number
is over its budget. Each size budget is a whole MiB (1048576 bytes), about
20% over the binary size measured on 2026-12-28, rounded up. The peak memory
budget is about 40% over the measured peak, which moves more between systems
and Go versions. The headroom column is the budget over the measured value.

| What | Measured | Budget | Headroom |
|---|---|---|---|
| Binary, darwin/amd64 | 24.3 MiB | 30 MiB | 23% |
| Binary, linux/amd64 | 23.8 MiB | 29 MiB | 22% |
| Binary, windows/amd64 | 24.3 MiB | 30 MiB | 23% |
| Binary, darwin/arm64 | 22.4 MiB | 27 MiB | 20% |
| Binary, linux/arm64 | 21.8 MiB | 27 MiB | 24% |
| Binary, windows/arm64 | 22.0 MiB | 27 MiB | 23% |
| Peak memory, `document pdf merge` of five PDFs, 50 MiB in all | 66 to 67 MiB (Linux, CI), 70 MiB (macOS) | 100 MiB | 43% |
| Peak memory, `document pdf compress` of that PDF | 66 MiB (Linux, CI), 69 MiB (macOS) | 100 MiB | 45% |

The binaries are those of `make bins` (`-trimpath -s -w`). The memory is the
maximum resident set size that `/usr/bin/time` reports. The PDFs hold
random image data, so the runs read and write the whole 50 MiB. The memory
numbers were measured on 2026-12-22.

The start budget is 50 ms for `toolips version` on Linux, for the fastest
of 10 starts, from the start of the process to its end. In six CI runs of
2026-12-30, `make e2e` took 7 to 11 ms (the median of each run) from one
quick command to the next, with the check of its answer in between, and
50 ms is over four times the slowest of those medians. One command in those
runs took 470 ms, so a single start is no measure; the fastest of 10 is.

The size budgets were first set on 2026-12-22, about 20% over the v1.0.0
binaries. They were raised on 2026-12-28, for the 2026 command batch
(about 120 new commands on the way), to about 20% over the binaries of the
security password and certificate commands. From v1.2.0 to then the binaries
grew by 2.8 to 3.0 MiB, most of it from the data json, yaml, xml and toml
commands (1.7 MiB) and the built-in time zone database (0.4 MiB).

They were raised again on 2026-12-28, to about 20% over the binaries of the
document text commands, with about 40 commands of the batch still to come.
Those commands convert Markdown with goldmark, a parser tested against the
CommonMark spec, chosen over a converter of our own for safety. It is
about 1.0 MiB of their 1.1 MiB growth on darwin/amd64.

On a pull request the job also builds the base branch for linux/amd64 and
adds a table of each binary's size on the base, on the change and the
growth in MiB to the run's summary.

- Every pull request of a command batch states that growth in its text.
- A pull request that adds more than 0.5 MiB says why.
- A change that needs a higher budget raises it in `scripts/measure.sh` and
  in this table in the same pull request, with the measured numbers first:
  the size on each platform before and after, and which packages and
  modules the growth came from.

## Merging outside pull requests

For maintainers. When a co-author signs by a comment, re-run the CLA check
on the pull request: it runs on pull request events, not on comments.
GitHub maps a commit to a login by its email, which it does not verify; the
person who opened the pull request must still sign, so nothing unsigned is
merged.

Squash-merge a pull request from outside, and add one trailer per signer to
the merge commit, so git keeps the CLA record:

```
CLA-Signed-By: <login> (#<number>, <YYYY-MM-DD>)
```

## Make a release

For maintainers. A release is a tag `vX.Y.Z` on main; the
[release workflow](.github/workflows/release.yml) builds, signs and
publishes it.

1. In one pull request, give `CHANGELOG.md` its section
   `## vX.Y.Z - YYYY-MM-DD` (the release notes are taken from it, and the
   workflow adds a `Rollback:` line that installs the newest tag before this
   one), raise
   the `NEWEST="..."` line of [`install.sh`](install.sh) to `vX.Y.Z`, and
   raise the version under "Works today" in [docs/plan.md](docs/plan.md)
   with it (a test checks that the two agree).
   Without `TOOLIPS_VERSION`, `install.sh` refuses a release older than
   that line, so nobody who can replace release files can send users back
   to an older release. The signing step refuses a tag that is not on that
   line, and publishes nothing.
2. Merge it, then tag the merge commit with the kit's `release.sh`
   ([2ndBrain](https://github.com/sgnd/2ndBrain), `starter/tools/release.sh`):

   ```bash
   # the notes are the version's CHANGELOG section plus a Rollback line, which
   # release.sh requires; the release workflow writes the published entry
   sh release.sh vX.Y.Z notes.md
   ```

   It tags only the head of main, only when CI on that commit is green, the
   merged pull request has a ready review with its walk, no open high,
   critical or unknown-severity dependency alert ships and the alerts can be
   read, and `scripts/pre-tag-check.sh vX.Y.Z`
   passes (it refuses a tag whose three lines above do not name it). Never
   push a tag by hand: the release tag ruleset lets an admin through, so
   these checks are the only gate. A pushed tag is never moved or reused:
   Go's module proxy keeps it.

   Between the merge and the published release, the `install.sh` on main
   refuses the release before it and tells the user to run the line again
   soon, so keep that gap short.
3. After the release, the [verify-release workflow](.github/workflows/verify-release.yml)
   (it starts when the release workflow ends green, or by hand with the tag)
   must end green: it checks the signature, sums and provenance of the
   downloads and installs the release on Linux, macOS and Windows. On Linux
   and macOS it then installs the published release before it over the new
   one with `TOOLIPS_VERSION`, and runs it. It also builds the tag with
   `go install` and checks the version that binary prints.
4. Within the hour of the tag, open the pull request in the site repository
   ([efolusi/toolips](https://github.com/efolusi/toolips)) that moves the
   site to the new release. Its CI test `release-is-latest` names the files
   to change, and a daily run there fails while the site is behind.

## The Homebrew formula

For maintainers. `brew install sgnd/tap/toolips` reads `Formula/toolips.rb`
in [sgnd/homebrew-tap](https://github.com/sgnd/homebrew-tap). The
[release workflow](.github/workflows/release.yml) writes that file on
every release that is the highest `vX.Y.Z` tag, right after the Scoop
manifest, with [`scripts/homebrew-formula.sh`](scripts/homebrew-formula.sh)
and the `checksums.txt` it has just signed. Before it pushes, it runs
[`scripts/homebrew-tap-check.sh`](scripts/homebrew-tap-check.sh), the
same commands as the tap's own Formulae check (valid Ruby, only release
archives of `sgnd/toolips`, one SHA-256 per url); a formula that fails is
not pushed. When the tap's check changes, change that script with it.

The push uses a deploy key that can write to the tap only. Its private
half is the secret `HOMEBREW_TAP_DEPLOY_KEY` of the environment
`release`. To check the key without a release, run the workflow
[tap-key-check](.github/workflows/tap-key-check.yml) by hand on a release
tag, as the environment `release` takes only `v*` tags:
`gh workflow run tap-key-check.yml --ref vX.Y.Z` (from main it is refused
before it starts). It does one `git ls-remote` of the tap with that key; it
reads only and fails when the secret is missing or does not open the tap.
Until that secret exists, the step writes a warning and does nothing
else, so there is no formula, and the verify-release workflow skips its
Homebrew check. Once the tap has ever held `Formula/toolips.rb`, a
missing formula fails that check instead. Nobody edits the formula by
hand. The workflow tries the clone and the push three times, each from a
fresh clone; when all three fail, the release is out but the formula is
not. The Scoop manifest comes first, and this step runs also when the
Scoop step failed, so neither holds the other back; the job still ends
red when either failed. Then, in a
clone of sgnd/homebrew-tap, write the formula with
`scripts/homebrew-formula.sh vX.Y.Z checksums.txt >Formula/toolips.rb`
from that release's `checksums.txt` and open a pull request on the tap,
where its own check runs. To make a key: `ssh-keygen -t ed25519 -N "" -f KEY`,
add `KEY.pub` as a deploy key with write access on sgnd/homebrew-tap,
store `KEY` with
`gh secret set HOMEBREW_TAP_DEPLOY_KEY --repo sgnd/toolips --env release < KEY`,
then delete both files.

## The Scoop manifest

For maintainers. `scoop install sgnd/toolips` reads `bucket/toolips.json`
in [sgnd/scoop-bucket](https://github.com/sgnd/scoop-bucket). The
[release workflow](.github/workflows/release.yml) writes that file on
every release, right after it publishes it, with
[`scripts/scoop-manifest.sh`](scripts/scoop-manifest.sh) and the
`checksums.txt` it has just signed. Every release is the latest: the
signing step refuses a tag that is not on the `NEWEST` line of
`install.sh`. Before it pushes, it runs
[`scripts/scoop-bucket-check.sh`](scripts/scoop-bucket-check.sh), the
same commands as the bucket's own Manifests check without the install
(valid JSON with only the keys the check allows, so no install script
and no dependency, only release archives of `sgnd/toolips` at the
manifest's version, one url and one SHA-256 in each architecture); a
manifest that fails is not pushed. The bucket's check then
installs it with Scoop on Windows and runs `toolips version`. When the
bucket's check changes, change that script with it.

The push uses a deploy key that can write to the bucket only. Its private
half is the secret `SCOOP_BUCKET_DEPLOY_KEY` of the environment
`release`. Until that secret exists, the step writes a warning and does
nothing else, so the manifest stays at the version it has. Nobody edits
the manifest by hand. The workflow tries the clone and the push three
times, each from a fresh clone; when all three fail, the release is out
but the manifest is not. Then, in a clone of sgnd/scoop-bucket, write the
manifest with
`scripts/scoop-manifest.sh vX.Y.Z checksums.txt >bucket/toolips.json`
from that release's `checksums.txt` and open a pull request on the
bucket, where its own check runs. To make a new key: `ssh-keygen -t ed25519 -N "" -f KEY`,
add `KEY.pub` as a deploy key with write access on the bucket, store `KEY`
with `gh secret set SCOOP_BUCKET_DEPLOY_KEY --repo sgnd/toolips --env release < KEY`,
then delete both files.

## The release signing key

For maintainers. [`install.sh`](install.sh) installs a release from v0.5.0
on only when its `checksums.txt` is signed with a key whose public half is
on the `KEYS="..."` line of `install.sh`. The private half is the secret
`RELEASE_SIGNING_KEY` of the GitHub environment `release`, which only `v*`
tags may use. The [release workflow](.github/workflows/release.yml) signs
with it and writes `checksums.txt.sig`; it stops before it publishes
anything when the secret is missing or its public key is not on the `KEYS`
line.

Set it up once, in a terminal in this repository (Go and `gh` installed,
`gh auth login` done):

1. Make the key. The private key goes into the file you name, never on the
   screen:

   ```bash
   go run ./scripts/releasesig new ~/toolips-release.key
   ```

   It prints the public key (44 characters ending in `=`). Put it on the
   `KEYS="..."` line of `install.sh` with a pull request, merged before the
   tag.
2. Make the environment `release`, usable only by `v*` tags:

   ```bash
   gh api -X PUT repos/sgnd/toolips/environments/release -F 'deployment_branch_policy[protected_branches]=false' -F 'deployment_branch_policy[custom_branch_policies]=true'
   gh api -X POST repos/sgnd/toolips/environments/release/deployment-branch-policies -f name='v*' -f type=tag
   ```
3. Store the private key as the environment's secret:

   ```bash
   gh secret set RELEASE_SIGNING_KEY --env release --repo sgnd/toolips < ~/toolips-release.key
   ```
4. Keep a copy of the key file in a password manager, then delete the file.
   GitHub never shows the secret again. Without the key, no later release
   can be signed with the key that `install.sh` holds.
