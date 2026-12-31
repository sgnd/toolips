#!/bin/sh
# Checks the size, memory and start budgets in CONTRIBUTING.md and prints the
# numbers as a markdown table. It exits 1 when a number is over its budget,
# when a run wrote nothing, or when `toolips version` does not run.
#
# Usage: scripts/measure.sh BIN BINS
#   BIN   the binary to run here (./bin/toolips)
#   BINS  the folder `make bins` wrote, one toolips_OS_ARCH folder per
#         platform; each binary in it is held to its platform's size budget
#
# BASE_BINS, when set, names a folder of the same shape built from the pull
# request's base; each platform found in both gets a row with its base size
# and the growth in MiB. A platform missing from BASE_BINS is left out of
# that table.
#
# MAX_MEMORY_MB, MAX_SIZE_MB and MAX_START_MS replace the budgets, for the
# tests of this script.
set -eu

# Budgets in MiB (1048576 bytes). Measured values and headroom: CONTRIBUTING.md.
max_memory=${MAX_MEMORY_MB:-100}
# In milliseconds, for the fastest of 10 starts.
max_start=${MAX_START_MS:-50}
size_budget() {
  if [ -n "${MAX_SIZE_MB:-}" ]; then
    echo "$MAX_SIZE_MB"
    return
  fi
  case $1 in
    darwin_amd64 | windows_amd64) echo 30 ;;
    linux_amd64) echo 29 ;;
    darwin_arm64 | linux_arm64 | windows_arm64) echo 27 ;;
    *) echo "" ;;
  esac
}

bin=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
bins=$(cd "$2" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
over=0

mb() { awk -v b="$1" 'BEGIN { printf "%.1f", b / 1048576 }'; }

echo "| What | Result | Budget |"
echo "|---|---|---|"

found=0
growth=""
for dir in "$bins"/toolips_*; do
  [ -d "$dir" ] || continue
  found=1
  platform=${dir##*/toolips_}
  exe=$dir/toolips
  [ -f "$exe" ] || exe=$dir/toolips.exe
  budget=$(size_budget "$platform")
  if [ -z "$budget" ]; then
    echo "measure: no size budget for $platform; add one here and in CONTRIBUTING.md" >&2
    over=1
    continue
  fi
  if [ ! -f "$exe" ]; then
    echo "measure: no binary in $dir" >&2
    over=1
    continue
  fi
  size=$(wc -c <"$exe" | tr -d ' ')
  mark=""
  if [ "$size" -gt $((budget * 1048576)) ]; then
    mark=" (over)"
    over=1
    echo "measure: the $platform binary is $(mb "$size") MiB, over its budget of $budget MiB" >&2
  fi
  echo "| Binary $platform | $(mb "$size") MiB$mark | $budget MiB |"
  base=${BASE_BINS:-}/toolips_$platform/${exe##*/}
  if [ -n "${BASE_BINS:-}" ] && [ -f "$base" ]; then
    bsize=$(wc -c <"$base" | tr -d ' ')
    growth="$growth| Binary $platform | $(mb "$bsize") MiB | $(mb "$size") MiB | $(awk -v d=$((size - bsize)) 'BEGIN { printf "%+.2f", d / 1048576 }') MiB |
"
  fi
done
if [ "$found" = 0 ]; then
  echo "measure: no toolips_OS_ARCH folder in $bins; run make bins first" >&2
  exit 1
fi

python3 - "$work" <<'PY'
import os, struct, sys, zlib
def png(path, w=1600, h=2200):
    raw = b"".join(b"\0" + os.urandom(w * 3) for _ in range(h))
    def chunk(t, d):
        c = struct.pack(">I", len(d)) + t + d
        return c + struct.pack(">I", zlib.crc32(t + d) & 0xFFFFFFFF)
    open(path, "wb").write(b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0)) + chunk(b"IDAT", zlib.compress(raw, 1)) + chunk(b"IEND", b""))
for i in range(5):
    png(os.path.join(sys.argv[1], f"p{i}.png"))
PY

cd "$work"
for i in 0 1 2 3 4; do "$bin" image merge "p$i.png" --to "p$i.pdf" -o json >/dev/null; done

# peak resident memory in MiB of one command: GNU time (-v, kB) or BSD time (-l, bytes)
peak() {
  if /usr/bin/time -v true >/dev/null 2>&1; then
    /usr/bin/time -v "$@" 2>&1 >/dev/null | awk '/Maximum resident set size/ { printf "%d", $NF / 1024 }'
  else
    /usr/bin/time -l "$@" 2>&1 >/dev/null | awk '/maximum resident set size/ { printf "%d", $1 / 1048576 }'
  fi
}

# memory WHAT MIB: one row, held to the memory budget
memory() {
  mark=""
  if [ -z "$2" ]; then
    echo "measure: no peak memory for $1" >&2
    over=1
  elif [ "$2" -gt "$max_memory" ]; then
    mark=" (over)"
    over=1
    echo "measure: $1 took $2 MiB, over its budget of $max_memory MiB" >&2
  fi
  echo "| $1 | ${2:-?} MiB peak memory$mark | $max_memory MiB |"
}

in_bytes=$(cat p0.pdf p1.pdf p2.pdf p3.pdf p4.pdf | wc -c | tr -d ' ')
merge_mb=$(peak "$bin" document pdf merge p0.pdf p1.pdf p2.pdf p3.pdf p4.pdf --to merged.pdf --overwrite -o json)
compress_mb=$(peak "$bin" document pdf compress merged.pdf --to small.pdf --overwrite -o json)
[ -s merged.pdf ] && [ -s small.pdf ] || { echo "measure: merge or compress wrote nothing" >&2; exit 1; }

memory "\`document pdf merge\` of five PDFs, $(mb "$in_bytes") MiB in all ($(uname -s) $(uname -m))" "$merge_mb"
memory "\`document pdf compress\` of the merged $(mb "$(wc -c <merged.pdf)") MiB PDF ($(uname -s) $(uname -m))" "$compress_mb"

# The fastest of 10 starts: a busy runner slows some of them, a slower
# program slows all of them.
start_ms=$(python3 - "$bin" <<'PY'
import subprocess, sys, time
best = None
for _ in range(10):
    begin = time.perf_counter()
    subprocess.run([sys.argv[1], "version"], stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, check=True)
    took = (time.perf_counter() - begin) * 1000
    best = took if best is None else min(best, took)
print(f"{best:.1f}")
PY
) || { echo "measure: toolips version did not run" >&2; exit 1; }
mark=""
if awk -v t="$start_ms" -v max="$max_start" 'BEGIN { exit !(t > max) }'; then
  mark=" (over)"
  over=1
  echo "measure: toolips version took $start_ms ms to start and end, over its budget of $max_start ms" >&2
fi
echo "| \`toolips version\`, fastest of 10 starts ($(uname -s) $(uname -m)) | $start_ms ms$mark | $max_start ms |"

if [ -n "$growth" ]; then
  echo
  echo "| Growth over the base | Base | This change | Growth |"
  echo "|---|---|---|---|"
  printf '%s' "$growth"
fi
exit "$over"
