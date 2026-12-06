#!/usr/bin/env bash
# pin-base-alter.sh - says when the pinned base image of the terminal app is
# too OLD. Question 26 in docs/thomas-entscheidet.md (decided 24.10.2026, (b)):
# "pin the digest AND a check that complains when it gets old".
#
# Usage: tools/pin-base-alter.sh [max-days]      (default 90, or CD_PIN_MAX_DAYS)
#
#   exit 0  the digest was put into the Containerfile at most max-days ago
#   exit 2  older: re-pin it (tools/pin-base.sh --write, its own commit)
#   exit 1  could not be measured - and that is never "fresh" and never "old"
#
# WHY AGE AND NOT "HAS THE TAG MOVED": tools/pin-base.sh --verify answers the
# second question and needs the registry. Measured 6.12.2026: the digest pinned
# on 15.10.2026 was already behind debian:13-slim 52 days later - the tag moves
# every few weeks. A check that goes red the day the tag moves is red on every
# pull request for no fault of theirs, and a watchman that goes red on good
# code gets switched off (docs/arbeitsweise.md). Age needs no network, gives
# the same answer on every machine, and still forces what Thomas decided on
# 15.10.2026: a person re-pins before the base is half a year behind. The moved
# tag is shown beside it, as a warning (the "basis-alter" job in linux.yml).
#
# THE AGE IS THE AGE OF THE COMMIT THAT PUT THIS DIGEST INTO THE FILE, read
# from git history (git log -S), not the mtime of the file: a checkout gives
# every file the checkout time. A shallow clone has no history to ask, so it
# is refused (exit 1) instead of answering with the date of the shallow edge.
#
# CD_PIN_FILE and CD_PIN_NOW (epoch seconds) exist for tools/pin-base-alter-test.sh.
set -eu

max=${1:-${CD_PIN_MAX_DAYS:-90}}
file=${CD_PIN_FILE:-$(dirname "$0")/../apps/server-controller/templates/terminal/Containerfile}
now=${CD_PIN_NOW:-$(date +%s)}

fail() { echo "pin-base-alter: $*" >&2; exit 1; }

case $max in '' | *[!0-9]*) fail "max-days must be a number, got \"$max\"" ;; esac
[ "$max" -ge 1 ] || fail "max-days must be at least 1"
[ -r "$file" ] || fail "cannot read $file"
command -v git >/dev/null 2>&1 || fail "git is missing"

# Exactly one FROM line with a digest, as pin-base.sh asks it: a second,
# unpinned stage would make the age of the first one meaningless.
froms=$(grep -c '^FROM ' "$file" || true)
[ "$froms" = 1 ] || fail "$file has $froms FROM lines, want exactly 1"
digest=$(sed -n 's/^FROM .*@\(sha256:[0-9a-f]\{64\}\)$/\1/p' "$file")
[ -n "$digest" ] || fail "the FROM line of $file carries no sha256 digest"

dir=$(dirname "$file")
name=$(basename "$file")
[ "$(git -C "$dir" rev-parse --is-shallow-repository 2>/dev/null)" = false ] ||
	fail "no full git history here (shallow clone or no repository) - fetch-depth: 0"

# Newest commit that changed how often the digest occurs in the file = the one
# that wrote it. A later commit that leaves the digest alone does not count,
# which is the point: editing the comments above the line must not make the
# pin look young.
when=$(git -C "$dir" log -S"$digest" --format=%ct -- "$name" | head -n 1)
[ -n "$when" ] ||
	fail "the digest is in $name but in no commit - commit the pin, then measure"

days=$(( (now - when) / 86400 ))
[ "$days" -ge 0 ] || fail "the commit lies $((-days)) days in the future - the clock is wrong"

echo "pin-base-alter: $digest was pinned $days days ago (limit $max)"
if [ "$days" -gt "$max" ]; then
	echo "pin-base-alter: TOO OLD. A pinned base gets no security fix by itself." >&2
	echo "pin-base-alter: run tools/pin-base.sh --write, commit it on its own, say which release it is for." >&2
	exit 2
fi
