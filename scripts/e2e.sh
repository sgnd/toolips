#!/bin/sh
# End to end check of the built binary: builds toolips, then runs every
# command of `toolips schema` at least once on the fixtures in
# scripts/e2e/testdata, plus refusals. Each run must end with the exit code
# asked for and print one JSON object whose ok (and error code) are the ones
# asked for. Network commands run only into a refusal or into a closed port
# on 127.0.0.1, so the script needs no network. POSIX sh: it also runs under
# Git Bash on Windows. Usage: sh scripts/e2e.sh (or make e2e).
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
# a shell that a signal ends skips the EXIT trap, so the signals exit
trap 'exit 130' INT
trap 'exit 143' TERM

exe=$(go env GOEXE)
bin=$work/toolips$exe
check=$work/e2e$exe
(cd "$root" && CGO_ENABLED=0 go build -o "$bin" ./cmd/toolips && go build -o "$check" ./scripts/e2e)

# Standard input is never a terminal, so toolips takes this run for an
# agent's whatever starts it: the stops that need a person or a --yes refuse
# instead of asking. Nothing reaches the real home folder or a proxy.
mkdir "$work/run" "$work/home"
HOME=$work/home
USERPROFILE=$work/home
XDG_CONFIG_HOME=$work/home/.config
APPDATA=$work/home/AppData
export HOME USERPROFILE XDG_CONFIG_HOME APPDATA
unset HTTP_PROXY HTTPS_PROXY http_proxy https_proxy ALL_PROXY all_proxy
cp "$root/scripts/e2e/testdata/photo.png" "$root/scripts/e2e/testdata/token.jwt" \
	"$root/scripts/e2e/testdata/message.eml" "$root/scripts/e2e/testdata/dmarc.xml" \
	"$root/scripts/e2e/testdata/book.epub" "$work/run/"
cp "$root/internal/markupx/testdata/doc.md" "$work/run/doc.md"
cp "$root/internal/markupx/testdata/message.eml" "$work/run/mail.eml"
cd "$work/run"

seen=$work/seen.txt
count=0

fail() {
	echo "e2e: FAIL: toolips $1" >&2
	echo "--- stdout" >&2
	cat "$work/out" >&2
	echo "--- stderr" >&2
	cat "$work/err" >&2
	exit 1
}

# run EXIT OK CODE ARGS...: run toolips ARGS -o json; want exit code EXIT,
# ok OK (true or false) and error code CODE ("-" for none).
run() {
	want_exit=$1 want_ok=$2 want_code=$3
	shift 3
	got_exit=0
	"$bin" "$@" -o json <"$work/null" >"$work/out" 2>"$work/err" || got_exit=$?
	[ "$got_exit" = "$want_exit" ] || fail "$* -o json: exit $got_exit, want $want_exit"
	"$check" result "$want_ok" "$want_code" "$seen" <"$work/out" 2>>"$work/err" || fail "$* -o json: wrong JSON"
	count=$((count + 1))
	echo "ok  toolips $* -o json"
}

# runin FILE EXIT OK CODE ARGS...: as run, with FILE as standard input.
runin() {
	in=$1
	shift
	cp "$in" "$work/stdin"
	want_exit=$1 want_ok=$2 want_code=$3
	shift 3
	got_exit=0
	"$bin" "$@" -o json <"$work/stdin" >"$work/out" 2>"$work/err" || got_exit=$?
	[ "$got_exit" = "$want_exit" ] || fail "$* -o json <$in: exit $got_exit, want $want_exit"
	"$check" result "$want_ok" "$want_code" "$seen" <"$work/out" 2>>"$work/err" || fail "$* -o json <$in: wrong JSON"
	count=$((count + 1))
	echo "ok  toolips $* -o json <$in"
}

# start_helper NAME SECONDS: start the helper's NAME for SECONDS in the
# background, wait until it printed its addresses (one full line in
# $work/NAME), and set helper_pid. A helper that ends first, or prints
# nothing in 120 seconds (a slow first start of a new program on a busy
# runner), fails the walk with its own error, which names the server.
start_helper() {
	: >"$work/$1"
	"$check" "$1" "$2" >"$work/$1" 2>"$work/$1.err" &
	helper_pid=$!
	waited=0
	until [ "$(($(wc -l <"$work/$1")))" -ge 1 ]; do
		if ! kill -0 "$helper_pid" 2>/dev/null; then
			echo "e2e: FAIL: the $1 helper ended before it listened:" >&2
			cat "$work/$1.err" >&2
			exit 1
		fi
		if [ "$waited" -ge 1200 ]; then
			echo "e2e: FAIL: the $1 helper printed no addresses in 120 seconds" >&2
			cat "$work/$1.err" >&2
			exit 1
		fi
		sleep 0.1
		waited=$((waited + 1))
	done
}

# exists FILE...: each FILE was written and is not empty.
exists() {
	for f in "$@"; do
		[ -s "$f" ] || { echo "e2e: FAIL: $f was not written" >&2; exit 1; }
	done
}

: >"$work/null"
: >"$seen"

# Built-ins.
run 0 true - version
run 0 true - list
run 0 true - schema
run 0 true - schema image qr create
"$bin" schema -o json <"$work/null" >"$work/schema.json"
for sh in bash zsh fish powershell; do
	# completion prints a shell script, not JSON.
	"$bin" completion "$sh" <"$work/null" >"$work/out" 2>"$work/err" || fail "completion $sh: exit $?"
	[ -s "$work/out" ] || fail "completion $sh: printed nothing"
	count=$((count + 1))
	echo "ok  toolips completion $sh"
done

# Images. image merge makes the PDF the document commands read.
run 0 true - image merge photo.png photo.png photo.png photo.png --to four.pdf
run 0 true - image convert photo.png --format jpg --to photo.jpg
run 0 true - image compress photo.jpg --to small.jpg
run 0 true - image crop photo.png --width 40 --height 30 --to cropped.png
run 0 true - image edit photo.png --grayscale --to gray.png
run 0 true - image resize photo.png --width 48 --to resized.png
run 0 true - image rotate photo.png --degrees 90 --to rotated.png
run 0 true - image strip photo.jpg --to clean.jpg
run 0 true - image qr create "toolips e2e" --to qr.png
# The image extras of batch 2: qr read reads the code qr create wrote.
run 0 true - image qr read qr.png
run 0 true - image compare photo.png photo.png
run 0 true - image compare photo.png gray.png --threshold 4 --to diff.png
run 0 true - image barcode create "TL-2026-0042" --to label.png
run 0 true - image barcode create 590123412345 --kind ean13 --to product.png
run 0 true - image icon create photo.png --sizes 16,32 --to favicon.ico
printf 'month,sales\nJan,10\nFeb,25\nMar,15\n' >sales.csv
run 0 true - image chart create sales.csv --to sales.svg
run 0 true - image chart create sales.csv --kind pie --to sales.png
run 0 true - image color convert "hsl(32, 100%, 50%)"
run 0 true - image color extract photo.png --colors 3
exists diff.png label.png product.png favicon.ico sales.svg sales.png
# The document text commands of batch 2.
run 0 true - document markdown convert doc.md --to doc.html
run 0 true - document markdown format doc.md
run 0 true - document html read doc.html
run 0 true - document html convert doc.html --to back.md
run 0 true - document html format doc.html --minify --to doc.min.html
run 0 true - document mail read mail.eml
run 0 true - document mail extract mail.eml --to-dir mailfiles
run 0 true - document ebook read book.epub --text
exists doc.html back.md doc.min.html mailfiles/report.csv mailfiles/escape.sh
exists four.pdf photo.jpg small.jpg cropped.png gray.png resized.png rotated.png clean.jpg qr.png

# PDFs.
printf 'e2e-password\n' >password.txt
printf 'not-the-password\n' >wrong.txt
run 0 true - document pdf show four.pdf
run 0 true - document pdf page list four.pdf
run 0 true - document pdf compress four.pdf --to compressed.pdf
run 0 true - document pdf encrypt four.pdf --password-file password.txt --to locked.pdf
run 0 true - document pdf decrypt locked.pdf --password-file password.txt --to unlocked.pdf
run 0 true - document pdf edit four.pdf --number --to numbered.pdf
run 0 true - document pdf image extract four.pdf --to-dir pictures
run 0 true - document pdf merge four.pdf four.pdf --to merged.pdf
run 0 true - document pdf page delete four.pdf --pages 2 --to deleted.pdf
run 0 true - document pdf page extract four.pdf --pages 1-2 --to extracted.pdf
run 0 true - document pdf page move four.pdf --pages 1 --after 4 --to moved.pdf
run 0 true - document pdf rotate four.pdf --degrees 90 --to turned.pdf
run 0 true - document pdf split four.pdf --to-dir parts
exists compressed.pdf locked.pdf unlocked.pdf numbered.pdf merged.pdf deleted.pdf extracted.pdf moved.pdf turned.pdf parts/four_4.pdf

# Files and tokens. The sum is of scripts/e2e/testdata/photo.png, worked
# out apart from toolips.
printf '1b19ec79df2b71199d741c10f7dff672599348a29a076ccf10450e8ebc925253  photo.png\n' >sums.txt
run 0 true - file hash photo.png
run 0 true - file check --sum-file sums.txt
run 0 true - file check photo.png --sum-file sums.txt
run 0 true - security jwt show token.jwt

# Archives: list, check and unpack a tar.gz made by the system's tar.
mkdir pack
cp photo.png sums.txt pack/
tar -czf pack.tar.gz pack
run 0 true - archive create pack --to packed.zip
run 0 true - archive convert packed.zip --to packed.tar
exists packed.zip packed.tar
run 2 false USAGE archive create pack --to pack/self.zip
run 0 true - archive list pack.tar.gz
run 0 true - archive check pack.tar.gz
run 0 true - archive extract pack.tar.gz --to-dir unpacked
exists unpacked/pack/photo.png unpacked/pack/sums.txt
run 8 false OUTPUT_EXISTS archive extract pack.tar.gz --to-dir unpacked
run 2 false ARCHIVE_INVALID archive list sums.txt
run 0 true - file hash photo.png --key-file password.txt
mkdir -p tree/sub
cp photo.png tree/a.png
cp photo.png tree/sub/b.png
run 0 true - file show photo.png
run 0 true - file list tree --recursive --duplicates
run 0 true - file compare tree/a.png photo.png
run 0 true - file move tree/a.png tree/c.png
exists tree/c.png
run 8 false OUTPUT_EXISTS file move tree/c.png tree/sub/b.png
printf 'e2e words\n' >pass.txt
run 0 true - file encrypt photo.png --passphrase-file pass.txt --to photo.png.age
run 0 true - file decrypt photo.png.age --passphrase-file pass.txt --to photo-dec.png
run 0 true - file compare photo.png photo-dec.png
run 4 false PASSWORD_WRONG file decrypt photo.png.age --passphrase-file sums.txt --to never.png
run 2 false USAGE file encrypt photo.png --to x.age
run 0 true - security secret create --bytes 16 --count 2
run 0 true - security uuid create --version 7
run 0 true - text encode "hello world"
run 0 true - text decode aGVsbG8gd29ybGQ=
run 0 true - text encode --file photo.png --to photo.b64
run 0 true - text decode --file photo.b64 --to photo-again.png
cmp photo.png photo-again.png || { echo "e2e: FAIL: text encode then decode changed photo.png" >&2; exit 1; }
run 0 true - text hash abc --key-file password.txt

# Data: JSON, YAML and CSV to each other; JSON to YAML to JSON keeps it.
printf '{"id":12345678901234567890,"name":"a, b","tags":["x"]}\n' >data.json
printf 'name,city\nann,"New\nYork"\n' >data.csv
run 0 true - data json format data.json --sort-keys
run 0 true - data json check data.json
run 0 true - data json convert data.json --to data.yaml
run 0 true - data yaml convert data.yaml --to data-again.json --minify
cmp data.json data-again.json || { echo "e2e: FAIL: data json to yaml to json changed data.json" >&2; exit 1; }
run 0 true - data csv convert data.csv --to data-csv.json
run 0 true - data json convert data-csv.json --to data-again.csv
cmp data.csv data-again.csv || { echo "e2e: FAIL: data csv to json to csv changed data.csv" >&2; exit 1; }

# Data, batch 2: show, query, compare and create; YAML, XML and TOML.
printf '{"id":1,"name":"b","tags":["x","y"]}\n' >data-b.json
printf '{"type":"object","properties":{"id":{"type":"integer"},"mail":{"type":"string","format":"email"}}}\n' >schema.json
printf '<?xml version="1.0"?>\n<feed><entry id="1"><title>a</title></entry><entry id="2"><title>b</title></entry></feed>\n' >data.xml
printf '<!DOCTYPE r [<!ENTITY x SYSTEM "file:///etc/passwd">]>\n<r>&x;</r>\n' >xxe.xml
printf 'title = "a"\n[owner]\nname = "b"\nborn = 1979-05-27T07:32:00Z\n' >data.toml
printf 'a: [1\n' >bad.yaml
printf '<a><b></a>\n' >bad.xml
printf 'a = \n' >bad.toml
run 0 true - data json show data.json
runin data.json 0 true - data json show
run 0 true - data json query '$.tags[*]' data.json
runin data.json 0 true - data json query '$.name'
run 2 false USAGE data json query '$[' data.json
run 0 true - data json compare data.json data-b.json
runin data.json 0 true - data json compare - data-b.json
run 0 true - data json create schema.json --count 3 --seed 7
run 0 true - data json create schema.json --seed 7 --to created.json --dry-run
[ ! -e created.json ] || { echo "e2e: FAIL: data json create --dry-run wrote created.json" >&2; exit 1; }
run 0 true - data json create schema.json --seed 7 --to created.json
run 8 false OUTPUT_EXISTS data json create schema.json --seed 7 --to created.json
run 0 true - data yaml format data.yaml --indent 4
run 0 true - data yaml check data.yaml
runin data.yaml 0 true - data yaml check
run 2 false YAML_INVALID data yaml check bad.yaml
run 0 true - data yaml compare data.yaml data.yaml
run 0 true - data xml format data.xml --to data-pretty.xml
run 0 true - data xml format data-pretty.xml --minify
run 0 true - data xml check data.xml
runin data.xml 0 true - data xml check
run 2 false XML_INVALID data xml check bad.xml
run 2 false DATA_UNSUPPORTED data xml check xxe.xml
run 0 true - data xml convert data.xml --to data-xml.json
run 0 true - data xml query '//entry/@id' data.xml
run 0 true - data toml format data.toml
run 0 true - data toml check data.toml
run 2 false TOML_INVALID data toml check bad.toml
run 0 true - data toml convert data.toml --to data-toml.yaml
run 3 false INPUT_NOT_FOUND data toml check missing.toml
run 8 false OUTPUT_EXISTS data toml convert data.toml --to data-toml.yaml
awk 'BEGIN { printf "<r>"; for (i = 0; i < 3000; i++) printf "<a/>"; print "</r>" }' >big.xml
run 7 false QUERY_TIMEOUT data xml query '//a[count(//a) > 0]' big.xml --timeout 1ns
run 0 true - data json query '$.name' data.json --timeout 1m

# Data, CSV: format, check, edit, split, compare and create.
printf 'id;name;city\n1;ann;"New\nYork"\n2;bob;Oslo\n3;cy;Rome\n4;di;Lima\n5;ed;Kyiv\n' >semi.csv
printf 'id,name\n1,ann\n2,"bob\n3,cy,extra\n' >bad.csv
printf 'id,name,city\n1,ann,Paris\n2,bob,Oslo\n6,fay,Bern\n' >next.csv
run 0 true - data csv format semi.csv --delimiter ';' --to-delimiter ,
run 0 true - data csv format semi.csv --delimiter ';' --to-delimiter , --to comma.csv
run 8 false OUTPUT_EXISTS data csv format semi.csv --delimiter ';' --to comma.csv
run 0 true - data csv check comma.csv
runin comma.csv 0 true - data csv check
run 2 false CSV_INVALID data csv check bad.csv
run 2 false CSV_INVALID data csv format bad.csv
run 0 true - data csv edit comma.csv --columns name,id --rename name=who
run 2 false USAGE data csv edit comma.csv --drop nope
run 0 true - data csv split comma.csv --rows 2 --to-dir parts-csv --dry-run
[ ! -e parts-csv ] || { echo "e2e: FAIL: data csv split --dry-run wrote parts-csv" >&2; exit 1; }
run 0 true - data csv split comma.csv --rows 2 --to-dir parts-csv
exists parts-csv/comma-001.csv parts-csv/comma-002.csv parts-csv/comma-003.csv
[ ! -e parts-csv/comma-004.csv ] || { echo "e2e: FAIL: data csv split wrote a fourth file" >&2; exit 1; }
head -n 1 parts-csv/comma-003.csv | grep -qx 'id,name,city' || { echo "e2e: FAIL: data csv split left out the header" >&2; exit 1; }
run 8 false OUTPUT_EXISTS data csv split comma.csv --rows 2 --to-dir parts-csv
run 0 true - data csv compare comma.csv next.csv --key id
run 0 true - data csv create schema.json --count 3 --seed 7
run 0 true - data csv create schema.json --seed 7 --to created.csv
run 8 false OUTPUT_EXISTS data csv create schema.json --seed 7 --to created.csv
run 0 true - time convert '2026-03-08 02:30' --in America/New_York --zone UTC
grep -q '"note"' "$work/out" || { echo "e2e: FAIL: time convert gave no note for a skipped local time" >&2; exit 1; }

# Text, subtitles, time and numbers: pure Go, no engine and no network.
printf '# One\nfirst\n# Two\nsecond\n  b \na\nb\n' >notes.md
printf '1\n00:00:01,000 --> 00:00:02,500\nHello\n\n2\n00:00:03,000 --> 00:00:04,000\nWorld\n' >movie.srt
printf '1\n00:00:02,000 --> 00:00:01,000\nbackwards\n' >bad.srt
run 0 true - text edit --file notes.md --trim --unique --sort
run 0 true - text edit --file notes.md --replace '[0-9]+' --with N --to edited.md
exists edited.md
run 2 false USAGE text edit --file notes.md
run 0 true - text query '^# (\w+)' --file notes.md
runin notes.md 0 true - text query 'second'
run 2 false USAGE text query '(' --file notes.md
run 0 true - text split --file notes.md --headings
run 0 true - text split --file notes.md --lines 2 --to-dir parts-text --dry-run
[ ! -e parts-text ] || { echo "e2e: FAIL: text split --dry-run wrote parts-text" >&2; exit 1; }
run 0 true - text split --file notes.md --lines 2 --to-dir parts-text
exists parts-text/notes-001.md parts-text/notes-004.md
run 6 false CONFIRM_REQUIRED text split --file notes.md --lines 2 --to-dir parts-text --overwrite
run 8 false OUTPUT_EXISTS text split --file notes.md --lines 2 --to-dir parts-text
run 0 true - text create lorem --words 12
run 0 true - text create ulid --count 3
run 2 false USAGE text create uuid
run 0 true - video subtitle convert movie.srt --to movie.vtt
exists movie.vtt
run 0 true - video subtitle convert movie.vtt --to movie-again.srt
cmp movie.srt movie-again.srt || { echo "e2e: FAIL: subtitles srt to vtt to srt changed movie.srt" >&2; exit 1; }
runin movie.srt 0 true - video subtitle convert --format vtt
run 0 true - video subtitle edit movie.srt --shift 1.5s --to movie-later.srt
run 0 true - video subtitle edit movie.vtt --stretch 25/23.976
run 2 false SUBTITLE_INVALID video subtitle convert bad.srt --format vtt
run 8 false OUTPUT_EXISTS video subtitle convert movie.srt --to movie.vtt
run 0 true - time show --zone UTC --zone Asia/Jakarta
run 0 true - time show 1798452000 --zone America/New_York
run 0 true - time convert '2026-12-28 09:30' --in Asia/Jakarta --zone UTC --format rfc1123
run 2 false USAGE time convert now --zone Mars/Base
run 0 true - time compare 2024-02-28 2024-03-01 --in UTC
run 0 true - time cron show '0 9 * * mon-fri' --zone UTC --count 3
run 2 false USAGE time cron show '0 0 30 2 *' --zone UTC
run 2 false USAGE time cron show '61 * * * *'
run 0 true - number convert 0xff
run 0 true - number convert MMXXVI
run 2 false USAGE number convert IIII
run 0 true - number unit convert '5 km' mi
run 0 true - number unit convert '1 GiB'
run 2 false USAGE number unit convert '5 km' kg

# Agent skill, into this folder only.
run 0 true - agent skill install --project
exists .claude/skills/toolips/SKILL.md .agents/skills/toolips/SKILL.md

# Network commands: a refused URL, or a closed TCP port on this computer.
run 2 false USAGE network http show ftp://127.0.0.1/
run 4 false HOST_UNREACHABLE network tls check 127.0.0.1 --port 1 --timeout 5s
run 4 false HOST_UNREACHABLE network domain list example.invalid --api http://127.0.0.1:1/

# The network commands of batch 2, against a DNS server of a test zone and
# a mail server and a web site that the helper runs on this computer for
# 120 seconds.
start_helper servers 120
servers_pid=$helper_pid
read -r dns_addr smtp_addr web_addr fail_dns <"$work/servers"
# A DNS server that answers SERVFAIL: the same answer on every system.
run 4 false HOST_UNREACHABLE network dns show example.invalid --server "$fail_dns" --timeout 1m
run 4 false HOST_UNREACHABLE network email check example.invalid --server "$fail_dns" --timeout 1m
# The name servers of the zone are 127.0.0.1 on port 53: they do not answer
# here, and dns check states that in its problems and succeeds.
run 0 true - network dns check example.test --server "$dns_addr" --timeout 2s
run 3 false DOMAIN_NOT_FOUND network dns check missing.test --server "$dns_addr" --timeout 2s
run 0 true - network domain check example.test --server "$dns_addr" --timeout 2s
run 0 true - network domain check missing.test --server "$dns_addr" --timeout 2s
run 2 false USAGE network domain check ""
run 0 true - network email test 127.0.0.1 --port "${smtp_addr##*:}" --relay --timeout 5s
run 6 false CONFIRM_REQUIRED network email test 127.0.0.1 --port "${smtp_addr##*:}" --send --sender me@example.net --recipient you@example.org
run 5 false SMTP_FAILED network email test 127.0.0.1 --port "${smtp_addr##*:}" --send --sender me@example.net --recipient you@example.org --yes --timeout 5s
run 2 false USAGE network email test 127.0.0.1 --send
run 0 true - network port list 127.0.0.1 --ports "${smtp_addr##*:}" --timeout 2s
run 6 false CONFIRM_REQUIRED network port list 192.0.2.1
run 6 false CONFIRM_REQUIRED network ip list 127.0.0.0/30
run 0 true - network ip list 127.0.0.0/30 --yes --timeout 500ms
run 2 false USAGE network ip list 8.8.8.0/24 --yes
run 2 false USAGE network route show 127.0.0.1 --hops 0
run 0 true - network email read message.eml
run 0 true - network email read dmarc.xml
run 2 false DATA_UNSUPPORTED network email read photo.png
# The web commands against the helper's site on 127.0.0.1.
web="http://$web_addr"
run 0 true - web page read "$web/"
run 0 true - web page extract "$web/about"
run 0 true - web page check "$web/"
run 0 true - web site list "$web/" --timeout 5s
run 6 false CONFIRM_REQUIRED web site list "$web/" --max-pages 21
run 0 true - web site list "$web/" --max-pages 21 --yes
run 5 false HTTP_DENIED web page read "$web/away"
run 5 false HTTP_DENIED web site list "$web/private/x"
run 2 false DATA_UNSUPPORTED web page extract "$web/data.json"
run 2 false USAGE web page check "ftp://$web_addr/"
run 4 false HOST_UNREACHABLE web page read http://127.0.0.1:1/
kill "$servers_pid" 2>/dev/null || true

# A host that takes the connection or the question and never answers:
# HOST_TIMEOUT (exit 7). The helper holds its two addresses for 60 seconds.
start_helper silent 60
silent_pid=$helper_pid
read -r silent_tcp silent_udp <"$work/silent"
run 7 false HOST_TIMEOUT network tls check 127.0.0.1 --port "${silent_tcp##*:}" --timeout 2s
run 7 false HOST_TIMEOUT network dns show example.invalid --server "$silent_udp" --timeout 2s
run 7 false HOST_TIMEOUT network email check example.invalid --server "$silent_udp" --timeout 2s
kill "$silent_pid" 2>/dev/null || true

# Passwords and certificates: hash then check, a score from stdin, and
# PEM to DER to PEM, PEM to PKCS#12 to PEM. The certificates are made here.
"$check" certs "$work/run"
printf 'correct horse battery staple\n' >pw.txt
printf 'not the password\n' >wrong-pw.txt
run 0 true - security password check --password-file pw.txt
runin pw.txt 0 true - security password check
"$bin" security password hash --password-file pw.txt -o text >hash.txt
run 0 true - security password hash --password-file pw.txt --algorithm bcrypt --cost 10
run 0 true - security password check --password-file pw.txt --hash-file hash.txt
run 4 false PASSWORD_WRONG security password check --password-file wrong-pw.txt --hash-file hash.txt
run 2 false PASSWORD_HASH_INVALID security password check --password-file pw.txt --hash-file data.csv
! grep -q 'correct horse' hash.txt || { echo "e2e: FAIL: password hash printed the password" >&2; exit 1; }
run 0 true - security certificate show chain.pem
run 0 true - security certificate check chain.pem --private-key leaf.key --host example.test
run 2 false CERTIFICATE_KEY_MISMATCH security certificate check leaf.pem --private-key other.key
run 2 false CERTIFICATE_CHECK_FAILED security certificate check leaf.pem --host other.test
run 0 true - security certificate convert leaf.pem --to leaf.der
run 0 true - security certificate convert leaf.der --to leaf-again.pem
cmp leaf.pem leaf-again.pem || { echo "e2e: FAIL: certificate PEM to DER to PEM changed it" >&2; exit 1; }
cat chain.pem leaf.key >bundle.pem
run 0 true - security certificate convert bundle.pem --to bundle.pfx --password-file pw.txt
run 4 false PASSWORD_WRONG security certificate show bundle.pfx --password-file wrong-pw.txt
run 0 true - security certificate convert bundle.pfx --password-file pw.txt --to bundle-again.pem --include-key
cmp bundle.pem bundle-again.pem || { echo "e2e: FAIL: certificate PEM to PKCS#12 to PEM changed it" >&2; exit 1; }
run 2 false CERTIFICATE_INVALID security certificate show data.csv

# The parts of a PDF: check, resize, crop, strip, pictures, bookmarks,
# attachments and the form, on a PDF made here that holds each of them.
"$check" pdfs "$work/run"
run 0 true - document pdf check sample.pdf four.pdf
run 0 true - document pdf check --strict sample.pdf
run 0 true - document pdf resize four.pdf --paper A5 --to a5.pdf
run 0 true - document pdf crop four.pdf --margin '10 20' --to cropped.pdf
run 0 true - document pdf strip sample.pdf --to stripped.pdf
"$bin" document pdf check stripped.pdf -o json | grep -q '"warnings":\[\]' || { echo "e2e: FAIL: strip left a script in the PDF" >&2; exit 1; }
run 0 true - document pdf image list sample.pdf
run 0 true - document pdf bookmark list sample.pdf
printf '{"bookmarks": [{"title": "Start", "page": 1}, {"title": "End", "page": 3}]}\n' >bookmarks.json
run 0 true - document pdf bookmark edit sample.pdf --from bookmarks.json --to bookmarked.pdf
"$bin" document pdf bookmark list bookmarked.pdf -o text | grep -q '^End  page 3$' || { echo "e2e: FAIL: bookmark edit did not write the bookmarks" >&2; exit 1; }
run 0 true - document pdf attachment list sample.pdf
mkdir outside
run 0 true - document pdf attachment extract sample.pdf --to-dir outside/files
[ -f outside/files/escape.txt ] && [ -f outside/files/note.txt ] && [ ! -e outside/escape.txt ] && [ ! -e escape.txt ] || { echo "e2e: FAIL: an attachment was written outside its folder" >&2; exit 1; }
run 8 false OUTPUT_EXISTS document pdf attachment extract sample.pdf --to-dir outside/files
run 0 true - document pdf form show sample.pdf
printf '{"name": "Grace Hopper", "agree": true}\n' >form.json
run 0 true - document pdf form edit sample.pdf --from form.json --to filled.pdf
"$bin" document pdf form show filled.pdf -o text | grep -q '"Grace Hopper"' || { echo "e2e: FAIL: form edit did not fill the form" >&2; exit 1; }
"$bin" document pdf form show filled.pdf -o text | grep -q 'agree  checkbox  true' || { echo "e2e: FAIL: form edit did not tick the box" >&2; exit 1; }
printf '{"nobody": "x"}\n' >unknown.json
run 2 false USAGE document pdf form edit sample.pdf --from unknown.json --to unfilled.pdf
run 2 false USAGE document pdf resize four.pdf --to none.pdf
run 2 false PDF_INVALID document pdf check data.csv
run 4 false PDF_PASSWORD_WRONG document pdf strip locked.pdf --to unlocked-strip.pdf
[ ! -e unfilled.pdf ] && [ ! -e none.pdf ] && [ ! -e unlocked-strip.pdf ] || { echo "e2e: FAIL: a refused PDF command wrote a file" >&2; exit 1; }

# Refusals: a bad argument, a missing file, an approval not given, and the
# other stops.
run 2 false USAGE image resize photo.png
run 2 false USAGE image resize photo.png --width 4000000000 --height 4000000000
run 2 false USAGE image resize photo.png --width 60000 --to huge.png
run 2 false USAGE image resize photo.png --height 100000000 --to tall.png
run 2 false USAGE image convert photo.png --format webp
run 2 false USAGE document pdf page extract four.pdf --pages 2-3-4
run 2 false USAGE document pdf page extract four.pdf --pages 9 --to beyond.pdf
run 2 false USAGE document pdf page delete four.pdf --pages 1-4 --to none.pdf
run 2 false USAGE document pdf rotate four.pdf --degrees 45 --to tilted.pdf
run 2 false USAGE image rotate photo.png --degrees 45 --to tilted.png
run 2 false IMAGE_INVALID image qr read photo.png
run 2 false USAGE image barcode create 4006381333932 --kind ean13
run 2 false USAGE image color convert "#12345"
run 3 false ENGINE_MISSING document markdown convert doc.md --to doc.pdf
run 3 false ENGINE_MISSING document html convert doc.html --format docx
run 2 false DATA_UNSUPPORTED document mail read doc.md
run 2 false FORMAT_UNSUPPORTED document ebook read doc.md
run 2 false CSV_INVALID image chart create photo.png --to bad.svg
run 2 false USAGE network tls check ""
run 2 false USAGE network dns show ""
run 3 false INPUT_NOT_FOUND document pdf show missing.pdf
run 3 false INPUT_NOT_FOUND security jwt show missing.jwt
run 2 false ENCODING_INVALID text decode 'not base64!'
run 2 false USAGE text decode AP8=
run 3 false INPUT_NOT_FOUND text encode --file missing.txt
run 2 false JSON_INVALID data json check data.csv
run 2 false DATA_UNSUPPORTED data json convert data.json --format csv
run 6 false CONFIRM_REQUIRED document pdf split four.pdf --to-dir parts --overwrite
run 0 true - document pdf split four.pdf --to-dir parts --overwrite --yes
run 6 false NEEDS_PERSON agent skill install
run 8 false OUTPUT_EXISTS image resize photo.png --width 48 --to resized.png
run 4 false PDF_PASSWORD_WRONG document pdf decrypt locked.pdf --password-file wrong.txt --to again.pdf
# pdf show reads what it can of a locked PDF without the password.
run 0 true - document pdf show locked.pdf
grep -q '"locked":true' "$work/out" || fail "document pdf show locked.pdf -o json: not shown as locked"
printf 'toolips-release v1.0.0 2027-01-05\n%s  photo.png\n0000000000000000000000000000000000000000000000000000000000000000  other.tar.gz\n' 1b19ec79df2b71199d741c10f7dff672599348a29a076ccf10450e8ebc925253 >release-sums.txt
run 0 true - file check photo.png --sum-file release-sums.txt
run 1 false HASH_MISMATCH file check --sum-file release-sums.txt
run 1 false HASH_MISMATCH file check token.jwt --sum-file release-sums.txt
printf '0000000000000000000000000000000000000000000000000000000000000000  photo.png\n' >bad-sums.txt
run 1 false HASH_MISMATCH file check --sum-file bad-sums.txt
: >empty-sums.txt
run 2 false SUM_FILE_INVALID file check --sum-file empty-sums.txt
[ ! -e "$work/home/.claude" ] && [ ! -e "$work/home/.agents" ] || { echo "e2e: FAIL: a refused install wrote to the home folder" >&2; exit 1; }

# Snippets and settings, in the config folder inside $work/home: create,
# list, show, exec (a read-only one with no yes; a writing one refused
# without --yes and run with it), edit, rename, remove; then the settings.
run 0 true - snippet create sums --step "file hash --algo sha512" --description "SHA-512 of files"
run 0 true - snippet create gray --step "image edit --grayscale --to-dir gray"
run 8 false OUTPUT_EXISTS snippet create sums --step "file hash"
run 2 false USAGE snippet create ../evil --step "file hash"
run 2 false USAGE snippet create bad --step "sh -c ls"
run 0 true - snippet list
run 0 true - snippet show gray
run 0 true - snippet exec sums photo.png token.jwt
run 6 false CONFIRM_REQUIRED snippet exec gray photo.png
[ ! -e gray ] || { echo "e2e: FAIL: a refused snippet wrote files" >&2; exit 1; }
run 0 true - snippet exec gray photo.png --yes
[ -n "$(ls gray)" ] || { echo "e2e: FAIL: snippet exec --yes wrote no result" >&2; exit 1; }
run 0 true - snippet exec sums --watch . --timeout 2s
run 0 true - snippet edit sums --step "file hash"
run 0 true - snippet rename sums sums2
run 0 true - snippet remove sums2
run 3 false INPUT_NOT_FOUND snippet show sums2
run 0 true - config show
run 0 true - config set pretty true
run 0 true - config get pretty
run 2 false USAGE config set yes true
run 0 true - config set pretty false
found=
for f in "$work/home/.config/toolips/snippets/gray.json" "$work/home/Library/Application Support/toolips/snippets/gray.json" "$work/home/AppData/toolips/snippets/gray.json"; do
	[ -e "$f" ] && found=1
done
[ -n "$found" ] || { echo "e2e: FAIL: the snippet is not in the test config folder" >&2; exit 1; }

# Engines: nothing downloads here. An agent without --yes is refused, a dry
# run fetches nothing, and the media commands refuse a --to they cannot
# write before they look for ffmpeg, so the result is the same with or
# without ffmpeg on the machine.
run 0 true - engine list
run 6 false CONFIRM_REQUIRED engine install ffmpeg
run 0 true - engine install ffmpeg --dry-run
run 2 false USAGE engine install nope --yes
run 0 true - engine uninstall ffmpeg
[ ! -e "$work/home/.config/toolips/engines" ] && [ ! -e "$work/home/Library/Application Support/toolips/engines" ] || { echo "e2e: FAIL: a refused engine install wrote files" >&2; exit 1; }
run 2 false USAGE video convert photo.png --to photo.txt
run 2 false USAGE audio convert photo.png --to photo.txt
run 2 false USAGE engine test nope
run 2 false USAGE video compress photo.png --crf 50 --to small.mp4
run 2 false USAGE video trim photo.png --to part.mp4
run 2 false USAGE video extract photo.png --start 1 --end 2 --to frame.png
run 3 false INPUT_NOT_FOUND video show missing.mov
run 2 false USAGE audio compress photo.png --bitrate 8 --to small.mp3
run 2 false USAGE audio trim photo.png --start 1:75 --to part.mp3
# The Office commands refuse an input they do not read before they look
# for LibreOffice.
# Windows has no pinned LibreOffice build, so the install is refused there.
if [ "$(go env GOOS)" = windows ]; then
  run 1 false COMMAND_FAILED engine install libreoffice
else
  run 6 false CONFIRM_REQUIRED engine install libreoffice
fi
run 2 false USAGE document word convert photo.png --to photo.pdf
run 2 false USAGE document sheet convert photo.png --to photo.pdf
run 2 false USAGE document slide convert photo.png --to photo.pdf
run 2 false USAGE document pdf convert photo.png --to photo.docx

# Linked content stays out of the output: documents that point at a local
# file (a Word INCLUDETEXT field, an OpenDocument linked section, spreadsheet
# formulas that read a file) are converted, and the file's text must not
# appear in the result. Runs only with soffice, zip and unzip on PATH.
if command -v soffice >/dev/null 2>&1 && command -v zip >/dev/null 2>&1 && command -v unzip >/dev/null 2>&1; then
	mkdir "$work/linked"
	marker=e2e-private-marker-7f3a
	echo "$marker" >"$work/linked/private.txt"
	printf 'a\n%s\n' "$marker" >"$work/linked/private.csv"
	priv="file://$work/linked/private.txt"
	(
		cd "$work/linked" || exit 1
		mkdir -p w/_rels w/word o/META-INF s/META-INF
		cat >w/'[Content_Types].xml' <<'XML'
<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>
XML
		cat >w/_rels/.rels <<'XML'
<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="r1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>
XML
		cat >w/word/document.xml <<XML
<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText> INCLUDETEXT "$work/linked/private.txt" </w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:t>cached</w:t></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r></w:p></w:body></w:document>
XML
		printf 'application/vnd.oasis.opendocument.text' >o/mimetype
		printf 'application/vnd.oasis.opendocument.spreadsheet' >s/mimetype
		for d in o s; do
			cat >$d/META-INF/manifest.xml <<XML
<?xml version="1.0" encoding="UTF-8"?><manifest:manifest xmlns:manifest="urn:oasis:names:tc:opendocument:xmlns:manifest:1.0" manifest:version="1.2"><manifest:file-entry manifest:full-path="/" manifest:media-type="$(cat $d/mimetype)"/><manifest:file-entry manifest:full-path="content.xml" manifest:media-type="text/xml"/></manifest:manifest>
XML
		done
		cat >o/content.xml <<XML
<?xml version="1.0" encoding="UTF-8"?><office:document-content xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" xmlns:xlink="http://www.w3.org/1999/xlink" office:version="1.2"><office:body><office:text><text:section text:name="s1"><text:section-source xlink:href="$priv" xlink:type="simple"/><text:p>cached</text:p></text:section></office:text></office:body></office:document-content>
XML
		cat >s/content.xml <<XML
<?xml version="1.0" encoding="UTF-8"?><office:document-content xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:table="urn:oasis:names:tc:opendocument:xmlns:table:1.0" xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" xmlns:of="urn:oasis:names:tc:opendocument:xmlns:of:1.2" office:version="1.2"><office:body><office:spreadsheet><table:table table:name="S"><table:table-row><table:table-cell table:formula="of:=WEBSERVICE(&quot;$priv&quot;)"/><table:table-cell table:formula="of:=['file://$work/linked/private.csv'#\$private.A2]"/></table:table-row></table:table></office:spreadsheet></office:body></office:document-content>
XML
		(cd w && zip -qX ../linked.docx '[Content_Types].xml' _rels/.rels word/document.xml)
		(cd o && zip -qX0 ../linked.odt mimetype && zip -qX ../linked.odt META-INF/manifest.xml content.xml)
		(cd s && zip -qX0 ../linked.ods mimetype && zip -qX ../linked.ods META-INF/manifest.xml content.xml)
	) || { echo "e2e: FAIL: could not make the linked documents" >&2; exit 1; }
	for pair in linked.docx:linked-word.odt linked.odt:linked-odt.docx linked.ods:linked-sheet.xlsx; do
		src=${pair%%:*} dst=${pair#*:}
		case $src in *.ods) kind=sheet ;; *) kind=word ;; esac
		run 0 true - document $kind convert "$work/linked/$src" --to "$work/linked/$dst"
		if unzip -p "$work/linked/$dst" | grep -q "$marker"; then
			echo "e2e: FAIL: linked content stays out of the output: $dst holds the linked file's text" >&2
			exit 1
		fi
		# The document itself was read: its cached text is there.
		if [ $kind = word ] && ! unzip -p "$work/linked/$dst" | grep -q cached; then
			echo "e2e: FAIL: $dst lacks the document's own text" >&2
			exit 1
		fi
	done
else
	echo "e2e: skip: linked content stays out of the output (no soffice, zip or unzip)"
fi

# Long runs: none yet; an ID that is not one names no run; --stop goes
# with --attach. Windows has no long runs and refuses both.
if [ "$(go env GOOS)" = windows ]; then
	run 2 false USAGE status
else
	run 0 true - status
	run 3 false INPUT_NOT_FOUND video show --attach ../../etc
fi
run 2 false USAGE audio convert photo.png --to part.mp3 --stop

# Every command of the schema ran.
"$check" missing "$work/schema.json" "$seen" || { echo "e2e: FAIL: the commands above were not run" >&2; exit 1; }
echo "e2e: $count checks passed; every command of toolips schema ran"
