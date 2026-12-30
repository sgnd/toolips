#!/bin/sh
# Install the latest Toolips release.
#
#   curl -fsSL https://raw.githubusercontent.com/sgnd/toolips/main/install.sh | sh
#
# Installs to /usr/local/bin when writable, otherwise ~/.local/bin.
# Override with TOOLIPS_INSTALL_DIR=/some/dir.
# Install one version with TOOLIPS_VERSION=v0.5.0.
#
# A release is installed only when its checksums.txt is signed with the
# Toolips project's key (checksums.txt.sig), names the version asked for,
# and the archive matches it. The check needs OpenSSL 3 or perl; a computer
# with neither installs nothing. Without TOOLIPS_VERSION, a release older
# than NEWEST (below) is refused. A release up to v0.4.0 (they have no
# signature) installs only when TOOLIPS_VERSION names it, and only with the
# checksums.txt it was released with, which this script knows. To check as
# well that an archive was built by the Toolips release workflow, download
# it and run `gh attestation verify FILE --repo sgnd/toolips` (see
# SECURITY.md).
set -eu

REPO="sgnd/toolips"
# The Toolips project's release keys: Ed25519 public keys in base64, with a
# space between two. The release workflow signs with the private key and
# checks the signature with this line before it publishes anything. Until
# the maintainer puts the key here, a signed release is refused, and the
# release workflow stops before it publishes one.
KEYS="U6yIX+7CBBtS77b66S9sMAZAElB+6erjeMo/Y3aumVU="
# The newest release this script knows. Without TOOLIPS_VERSION, an older
# release is refused, so nobody who can replace the release's files can send
# a user back to an older release. Each release raises it to its own tag
# before the tag is made; the release workflow signs nothing for another tag
# (CONTRIBUTING.md, "Make a release").
NEWEST="v1.5.1"

os=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$os" in
  linux | darwin) ;;
  mingw* | msys* | cygwin*)
    echo "This installer is for Linux and macOS. On Windows, download" >&2
    echo "toolips_windows_amd64.zip (or _arm64.zip) from https://github.com/$REPO/releases," >&2
    echo "or run this line inside WSL." >&2
    exit 1 ;;
  *) echo "Toolips supports Linux, macOS and Windows; there is no release for $os." >&2; exit 1 ;;
esac

case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) echo "There is no Toolips release for this CPU ($(uname -m)): amd64 and arm64 only." >&2; exit 1 ;;
esac
for tool in curl tar; do
  command -v "$tool" >/dev/null 2>&1 || { echo "The installer needs $tool. Install it, then run the line again." >&2; exit 1; }
done

if [ -n "${TOOLIPS_INSTALL_DIR:-}" ]; then
  dir="$TOOLIPS_INSTALL_DIR"
  mkdir -p "$dir" 2>/dev/null || true
  if [ ! -d "$dir" ] || [ ! -w "$dir" ]; then
    echo "TOOLIPS_INSTALL_DIR=$dir is not a folder you can write to." >&2
    echo "Choose another folder, or leave TOOLIPS_INSTALL_DIR out to use /usr/local/bin or ~/.local/bin." >&2
    exit 1
  fi
else
  dir="/usr/local/bin"
  if [ ! -w "$dir" ]; then
    dir="$HOME/.local/bin"
    mkdir -p "$dir"
  fi
fi

file="toolips_${os}_${arch}.tar.gz"
base="https://github.com/$REPO/releases/latest/download"
# v: the version asked for; empty: the newest release
v=
if [ -n "${TOOLIPS_VERSION:-}" ]; then
  case "$TOOLIPS_VERSION" in
    *[!A-Za-z0-9.+-]* | *..* | .* | -*)
      echo "TOOLIPS_VERSION=$TOOLIPS_VERSION is not a Toolips version. Write it as v0.5.0; see https://github.com/$REPO/releases" >&2
      exit 1 ;;
    v*) v=$TOOLIPS_VERSION ;;
    *) v=v$TOOLIPS_VERSION ;;
  esac
  base="https://github.com/$REPO/releases/download/$v"
fi
tmp=$(mktemp -d "${TMPDIR:-/tmp}/toolips-install.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
prev=$(command -v toolips 2>/dev/null || true)

# fetch URL FILE: download over HTTPS only, redirects included
fetch() {
  curl --proto '=https' --proto-redir '=https' --tlsv1.2 -fsSL -o "$2" "$1"
}

# fetch_shown URL FILE: fetch, with curl's progress bar when the error
# output is a terminal (the archive is about 9 MB; a slow line takes minutes)
fetch_shown() {
  if [ -t 2 ]; then
    curl --proto '=https' --proto-redir '=https' --tlsv1.2 -fSL --progress-bar -o "$2" "$1"
  else
    fetch "$1" "$2"
  fi
}

# get URL FILE [shown]: download, or say in words why not
get() {
  if [ "${3:-}" = shown ]; then
    if fetch_shown "$1" "$2"; then return 0; fi
  elif fetch "$1" "$2"; then return 0; fi
  if [ -n "$v" ]; then
    echo "Could not download Toolips $v. Is there such a version? See https://github.com/$REPO/releases" >&2
  else
    echo "Could not download Toolips. Check the internet connection (and HTTPS_PROXY), then run the line again." >&2
  fi
  exit 1
}

# sha256_of FILE: the sha256 of FILE, in hex
sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d' ' -f1
  else
    shasum -a 256 "$1" | cut -d' ' -f1
  fi
}

# The releases made before releases were signed (up to v0.4.0), oldest
# first, each with the sha256 of the checksums.txt it was released with. One
# of them installs only when asked for by version, and only with exactly that
# file, so nobody can put other files in its place. Any other version needs a
# signature.
UNSIGNED="
v0.0.1 56c72b67f985d4da727e1443106802101dedd11dd7328be1069fc4093c9ef32a
v0.1.0 f4c17e2d79781e18dc41c7a4e8d896684b422760c98862c37f8643290bf76205
v0.2.0 813899f93c6ac151ae3581d31fa1a53cb2d6913d8d2d6f77c4fb452071536c28
v0.3.0 19500fe4f826ca524721769679a65c581555e4bb37b4d7388399aed87fbfec8e
v0.4.0 c06d0c58a2ef5625107888d56f69117b69811b60d4f50501c511400198ee0de3
"

# old_release VERSION: the sha256 of the checksums.txt that VERSION was
# released with, or nothing for a version that needs a signature
old_release() {
  printf '%s\n' "$UNSIGNED" | awk -v v="$1" '$1 == v { print $2 }'
}

# old_version SHA256: the unsigned release whose checksums.txt has this
# sha256, or nothing (only to name it when it is refused as the newest)
old_version() {
  printf '%s\n' "$UNSIGNED" | awk -v s="$1" '$2 == s { print $1 }'
}

# newest_unsigned: the last release made before releases were signed
newest_unsigned=$(printf '%s\n' "$UNSIGNED" | awk 'NF { v = $1 } END { print v }')

# older A B: version A (vX.Y.Z) comes before version B
older() {
  printf '%s %s\n' "$1" "$2" | awk '{
    n = split(substr($1, 2), a, "."); m = split(substr($2, 2), b, ".")
    if (n != 3 || m != 3) exit 0
    for (i = 1; i <= 3; i++) {
      if (a[i] + 0 < b[i] + 0) exit 0
      if (a[i] + 0 > b[i] + 0) exit 1
    }
    exit 1
  }'
}

# checked_by PROGRAM KEY SIGNATURE: PROGRAM finds that SIGNATURE (base64) is
# the signature of checksums.txt by KEY (base64)
checked_by() {
  case "$1" in
    openssl)
      # the key as OpenSSL reads it: the 12 bytes that say "Ed25519 public
      # key" (MCowBQYDK2VwAyEA in base64), then the key
      printf '%s\n' '-----BEGIN PUBLIC KEY-----' "MCowBQYDK2VwAyEA$2" '-----END PUBLIC KEY-----' >"$tmp/key"
      printf '%s' "$3" | openssl base64 -d -A >"$tmp/sig" 2>/dev/null || return 1
      openssl pkeyutl -verify -pubin -inkey "$tmp/key" -rawin -in "$tmp/checksums.txt" -sigfile "$tmp/sig" >/dev/null 2>&1
      ;;
    perl) perl -e "$ed25519_pl" "$2" "$3" "$tmp/checksums.txt" >/dev/null 2>&1 ;;
  esac
}

# can_check PROGRAM: PROGRAM is here and can check an Ed25519 signature
# (the openssl of macOS is LibreSSL, which cannot; OpenSSL 3 can)
can_check() {
  command -v "$1" >/dev/null 2>&1 || return 1
  case "$1" in
    openssl) openssl pkeyutl -help 2>&1 | grep -q -e -rawin ;;
    perl) perl -MMath::BigInt -MDigest::SHA -MMIME::Base64 -e 1 >/dev/null 2>&1 ;;
  esac
}

# Ed25519 (RFC 8032) in perl, for a computer without OpenSSL 3: ends with 0
# when the signature (base64) of the file is by the key (base64).
# shellcheck disable=SC2016 # perl's variables, not the shell's
ed25519_pl='
use strict; use warnings;
use Math::BigInt; use Digest::SHA qw(sha512); use MIME::Base64;
my ($key, $sig) = map { decode_base64($_) } @ARGV[0, 1];
exit 1 unless length($key) == 32 && length($sig) == 64;
open(my $fh, "<:raw", $ARGV[2]) or exit 1;
my $msg = do { local $/; <$fh> };
my $two255 = Math::BigInt->new(2)->bpow(255);
my $p = $two255 - 19;
my $L = Math::BigInt->new(2)->bpow(252) + Math::BigInt->new("27742317777372353535851937790883648493");
my $d = (Math::BigInt->new(-121665) * Math::BigInt->new(121666)->bmodinv($p)) % $p;
my $sqrtm1 = Math::BigInt->new(2)->bmodpow(($p - 1) / 4, $p);
# a number from its bytes, lowest first
sub num { Math::BigInt->new("0x" . unpack("H*", scalar reverse $_[0])) }
# the point with this y whose x is odd (sign 1) or even (sign 0), if any
sub point {
  my ($y, $sign) = @_;
  return if $y >= $p;
  my $xx = (($y * $y - 1) * (($d * $y * $y + 1) % $p)->bmodinv($p)) % $p;
  my $x = $xx->copy->bmodpow(($p + 3) / 8, $p);
  $x = ($x * $sqrtm1) % $p if ($x * $x - $xx) % $p != 0;
  return if ($x * $x - $xx) % $p != 0;
  return if $x == 0 && $sign == 1;
  $x = $p - $x if $x % 2 != $sign;
  return [$x, $y, Math::BigInt->new(1), ($x * $y) % $p];
}
sub add {
  my ($P, $Q) = @_;
  my $A = (($P->[1] - $P->[0]) * ($Q->[1] - $Q->[0])) % $p;
  my $B = (($P->[1] + $P->[0]) * ($Q->[1] + $Q->[0])) % $p;
  my $C = (2 * $P->[3] * $Q->[3] * $d) % $p;
  my $D = (2 * $P->[2] * $Q->[2]) % $p;
  my ($E, $F, $G, $H) = ($B - $A, $D - $C, $D + $C, $B + $A);
  return [($E * $F) % $p, ($G * $H) % $p, ($F * $G) % $p, ($E * $H) % $p];
}
sub mul {
  my ($n, $P) = @_;
  my $Q = [Math::BigInt->new(0), Math::BigInt->new(1), Math::BigInt->new(1), Math::BigInt->new(0)];
  for my $bit (split //, substr($n->as_bin, 2)) {
    $Q = add($Q, $Q);
    $Q = add($Q, $P) if $bit;
  }
  return $Q;
}
sub bytes {
  my $P = shift;
  my $zi = $P->[2]->copy->bmodinv($p);
  my ($x, $y) = (($P->[0] * $zi) % $p, ($P->[1] * $zi) % $p);
  $y = $y + $two255 if $x % 2 == 1;
  my $h = substr($y->as_hex, 2);
  return scalar reverse pack("H*", ("0" x (64 - length $h)) . $h);
}
my $base = point((4 * Math::BigInt->new(5)->bmodinv($p)) % $p, 0);
my $ky = num($key);
my $A = point($ky % $two255, $ky >= $two255 ? 1 : 0) or exit 1;
my $s = num(substr($sig, 32));
exit 1 if $s >= $L;
my $h = num(sha512(substr($sig, 0, 32) . $key . $msg)) % $L;
my $negA = [($p - $A->[0]) % $p, $A->[1], $A->[2], ($p - $A->[3]) % $p];
exit(bytes(add(mul($s, $base), mul($h, $negA))) eq substr($sig, 0, 32) ? 0 : 1);
'

refused="nothing was installed. Do not install it another way: someone may have replaced the release's files.
Run the line again; if it happens again, report it privately at https://github.com/$REPO/security"

# check_signature: stop unless checksums.txt is signed with one of KEYS
check_signature() {
  # a key is 32 bytes: 44 characters of base64
  keys=
  for key in $KEYS; do
    if printf '%s\n' "$key" | grep -Eq '^[A-Za-z0-9+/]{43}=$'; then keys="$keys $key"; fi
  done
  if [ -z "$keys" ]; then
    echo "The release key is not set yet in this install.sh, so it cannot check a signed release (v0.5.0 and later); nothing was installed." >&2
    echo "Install $newest_unsigned with TOOLIPS_VERSION=$newest_unsigned, or take install.sh from a later commit of https://github.com/$REPO" >&2
    exit 1
  fi
  rc=0
  fetch "$base/checksums.txt.sig" "$tmp/checksums.txt.sig" 2>/dev/null || rc=$?
  # curl ends with 22 when the release has no such file
  if [ "$rc" -eq 22 ]; then
    echo "This release has no signature (checksums.txt.sig), so the installer cannot tell it comes from the Toolips project; $refused" >&2
    exit 1
  elif [ "$rc" -ne 0 ]; then
    echo "Could not download the release's signature (checksums.txt.sig), so nothing was installed. Check the internet connection (and HTTPS_PROXY), then run the line again." >&2
    exit 1
  fi
  # a signature is 64 bytes: 88 characters of base64, one signature a line
  sigs=$(tr -d '\r' <"$tmp/checksums.txt.sig" | head -n 8 | grep -E '^[A-Za-z0-9+/]{86}==$' || true)
  if [ -z "$sigs" ]; then
    echo "This release has no signature (its checksums.txt.sig holds none), so the installer cannot tell it comes from the Toolips project; $refused" >&2
    exit 1
  fi
  able=
  for program in openssl perl; do
    can_check "$program" || continue
    able=yes
    for key in $keys; do
      for sig in $sigs; do
        if checked_by "$program" "$key" "$sig"; then return 0; fi
      done
    done
  done
  if [ -z "$able" ]; then
    echo "The installer checks that a release is signed by the Toolips project, and needs OpenSSL 3 or perl (with Math::BigInt) for that. This computer has neither, so nothing was installed." >&2
    echo "Install one (the package is named openssl or perl), then run the line again." >&2
    exit 1
  fi
  echo "This release is not signed with the Toolips project's key; $refused" >&2
  exit 1
}

# too_old VERSION: stop, because the newest release holds VERSION, which is
# older than NEWEST, and say how to install it on purpose
too_old() {
  echo "The newest release holds Toolips $1, older than $NEWEST, the newest release this install.sh knows; nothing was installed." >&2
  echo "If $NEWEST came out minutes ago, run the line again soon. Otherwise someone may have replaced the release's files: report it privately at https://github.com/$REPO/security" >&2
  echo "To install Toolips $1 on purpose, ask for it by version:" >&2
  echo "  curl -fsSL https://raw.githubusercontent.com/$REPO/main/install.sh | TOOLIPS_VERSION=$1 sh" >&2
  exit 1
}

# check_version: stop unless the signed checksums.txt is the release asked
# for: its first line names that version (for the newest, NEWEST or later).
# Without this the signed files of an older release, put under a newer
# tag, would install.
check_version() {
  # shellcheck disable=SC2046 # the line's words, one argument each
  set -- $(head -n 1 "$tmp/checksums.txt" | tr -d '\r')
  if [ $# -ne 3 ] || [ "$1" != toolips-release ]; then
    echo "This release does not name its version, though every signed release does; $refused" >&2
    exit 1
  fi
  if [ -n "$v" ] && [ "$2" != "$v" ]; then
    echo "The release under $v holds Toolips $2; $refused" >&2
    exit 1
  fi
  if [ -z "$v" ] && older "$2" "$NEWEST"; then
    too_old "$2"
  fi
  echo "Installing Toolips $2 (released $3)"
}

echo "Downloading $file ..."
get "$base/$file" "$tmp/$file" shown
get "$base/checksums.txt" "$tmp/checksums.txt"

# A release up to v0.4.0 has no signature. Asked for by version, it
# installs through the checksums.txt it was released with; as the newest
# release it is older than NEWEST, and refused.
sum=$(sha256_of "$tmp/checksums.txt")
pin=
if [ -n "$v" ]; then
  pin=$(old_release "$v")
else
  old=$(old_version "$sum")
  if [ -n "$old" ]; then too_old "$old"; fi
fi
if [ -n "$pin" ]; then
  echo "Note: Toolips $v has no signature (releases up to $newest_unsigned have none); its files are checked against the checksums it was released with."
  if [ "$sum" != "$pin" ]; then
    echo "This is not the checksums.txt Toolips $v was released with; $refused" >&2
    exit 1
  fi
else
  echo "Verifying signature ..."
  check_signature
  check_version
fi
if [ -n "$v" ] && older "$v" "$NEWEST"; then
  echo "Note: Toolips $v is not the newest release ($NEWEST); it installs because TOOLIPS_VERSION asks for it."
fi

echo "Verifying checksum ..."
expected=$(awk -v f="$file" '$2 == f { print $1 }' "$tmp/checksums.txt")
actual=$(sha256_of "$tmp/$file")
if [ -z "$expected" ] || [ "$expected" != "$actual" ]; then
  echo "The download does not match checksums.txt of its release; nothing was installed." >&2
  echo "Run the line again; if it happens again, report it at https://github.com/$REPO/issues" >&2
  exit 1
fi

tar --no-same-owner -xzf "$tmp/$file" -C "$tmp"

# a Toolips already in the folder is an update too, also when the folder
# is not on PATH
[ -z "$prev" ] && [ -e "$dir/toolips" ] && prev="$dir/toolips"
new="$dir/.toolips.new.$$"
trap 'rm -rf "$tmp"; rm -f "$new"' EXIT
cp "$tmp/toolips" "$new"
chmod 755 "$new"
mv -f "$new" "$dir/toolips"

echo "Installed: $dir/toolips"
case ":$PATH:" in
  *":$dir:"*) ;;
  *)
    case "${SHELL:-}" in
      */zsh) rc="$HOME/.zshrc" ;;
      */bash) if [ "$os" = darwin ]; then rc="$HOME/.bash_profile"; else rc="$HOME/.bashrc"; fi ;;
      *) rc="your shell's startup file" ;;
    esac
    echo
    echo "Your terminal does not look in $dir yet. Run this line now,"
    echo "and add it to $rc so it stays:"
    echo
    echo "  export PATH=\"$dir:\$PATH\""
    ;;
esac
hash -r 2>/dev/null || true
now=$(command -v toolips 2>/dev/null || true)
if [ -n "$now" ] && [ "$now" != "$dir/toolips" ]; then
  echo
  echo "Note: your terminal runs another Toolips first: $now"
  echo "Remove that one, or install into its folder:"
  echo "  curl -fsSL https://raw.githubusercontent.com/$REPO/main/install.sh | TOOLIPS_INSTALL_DIR=${now%/*} sh"
fi
echo
if [ -n "$prev" ]; then
  echo "Updated. Try: toolips version"
  if [ -e "$HOME/.claude/skills/toolips/SKILL.md" ] || [ -e "$HOME/.agents/skills/toolips/SKILL.md" ]; then
    echo "Your agents have the Toolips skill: run this to update it too:"
    echo "  toolips agent skill install"
  fi
else
  echo "Next:"
  echo "  toolips list"
  echo "  toolips schema"
fi
echo "Help: toolips --help, or https://github.com/$REPO"
