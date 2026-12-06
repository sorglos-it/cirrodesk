#!/usr/bin/env bash
# Proves that tools/pin-base-alter.sh says what it claims, against throwaway
# git repositories with back-dated commits. Offline; needs git and bash only.
#
# A check that was only ever seen green has not been seen: every "red" case
# below is a mutant of a "green" case next to it (one number or one line
# moved), so a red answer cannot come from the wrong reason.
#
# Run: bash tools/pin-base-alter-test.sh        prints "pin-base-alter-test: ok"
set -euo pipefail
cd "$(dirname "$0")/.."
script=$PWD/tools/pin-base-alter.sh

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.invalid GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.invalid

day=86400
now=1800000000 # a fixed "today", so no case depends on the clock
d1=sha256:$(printf 'a%.0s' $(seq 64))
d2=sha256:$(printf 'b%.0s' $(seq 64))

fails=0
repo=$work/r
# hooksPath: a global post-commit hook of a developer machine must not fire in
# a throwaway repository; autocrlf: the digest line has to stay byte for byte.
new_repo() {
	rm -rf "$repo"
	mkdir -p "$repo"
	git -C "$repo" init -q
	git -C "$repo" config core.hooksPath /dev/null
	git -C "$repo" config core.autocrlf false
}
# commit <days ago> <message>: commits everything in the repo, dated that long before $now
commit() {
	local when=$((now - $1 * day))
	git -C "$repo" add -A
	GIT_AUTHOR_DATE="@$when +0000" GIT_COMMITTER_DATE="@$when +0000" git -C "$repo" commit -q -m "$2"
}
from() { printf 'FROM docker.io/library/debian:13-slim@%s\n' "$1"; }

# expect <name> <want rc> [args...]: runs the script on $repo/Containerfile
expect() {
	local name=$1 want=$2 got=0
	shift 2
	CD_PIN_FILE=$repo/Containerfile CD_PIN_NOW=$now bash "$script" "$@" >"$work/out" 2>&1 || got=$?
	if [ "$got" = "$want" ]; then
		printf '  ok   %s\n' "$name"
	else
		printf '  BAD  %s: exit %s, want %s\n' "$name" "$got" "$want"
		sed 's/^/       /' "$work/out"
		fails=$((fails + 1))
	fi
}

new_repo
from "$d1" >"$repo/Containerfile"
commit 10 pin
expect "10 days old, limit 90 is fresh" 0
expect "10 days old, limit 9 is too old (the limit is read)" 2 9
expect "10 days old, limit 10 is still fresh (the edge is inclusive)" 0 10

new_repo
from "$d1" >"$repo/Containerfile"
commit 91 pin
expect "91 days old, limit 90 is too old" 2
CD_PIN_MAX_DAYS=91 expect "limit from the environment" 0

# The mutant that matters: an edit of the comments must not make an old pin
# young. The age is the commit that wrote the digest, not the last commit
# that touched the file.
printf '# a new comment\n' | cat - "$repo/Containerfile" >"$work/c" && mv "$work/c" "$repo/Containerfile"
commit 1 "comment only"
expect "a comment edit yesterday does not make a 91 day old pin young" 2

# ... and re-pinning does.
from "$d2" >"$repo/Containerfile"
commit 2 "re-pin"
expect "a re-pin 2 days ago is fresh" 0

# Not measurable is 1, never 0 and never 2.
new_repo
printf 'FROM docker.io/library/debian:13-slim\n' >"$repo/Containerfile"
commit 5 "tag only"
expect "a FROM line without a digest cannot be measured" 1

new_repo
{ from "$d1"; from "$d2"; } >"$repo/Containerfile"
commit 5 "two stages"
expect "two FROM lines cannot be measured" 1

new_repo
from "$d1" >"$repo/Containerfile"
commit 5 pin
from "$d2" >"$repo/Containerfile"
expect "a digest that is in no commit cannot be measured" 1

new_repo
from "$d1" >"$repo/Containerfile"
commit -3 "pin from the future"
expect "a commit dated after now cannot be measured" 1

new_repo
from "$d1" >"$repo/Containerfile"
commit 200 pin
git clone -q --depth 1 "file://$repo" "$work/shallow" 2>/dev/null
CD_PIN_FILE=$work/shallow/Containerfile CD_PIN_NOW=$now bash "$script" >"$work/out" 2>&1 && got=0 || got=$?
if [ "$got" = 1 ]; then echo "  ok   a shallow clone is refused"; else echo "  BAD  shallow clone: exit $got, want 1"; fails=$((fails + 1)); fi

expect "a limit that is no number" 1 abc
expect "a limit of 0" 1 0
CD_PIN_FILE=$work/nowhere CD_PIN_NOW=$now bash "$script" >/dev/null 2>&1 && got=0 || got=$?
if [ "$got" = 1 ]; then echo "  ok   a missing file is 1"; else echo "  BAD  missing file: exit $got, want 1"; fails=$((fails + 1)); fi

[ "$fails" = 0 ] || { echo "pin-base-alter-test: $fails case(s) BAD"; exit 1; }
echo "pin-base-alter-test: ok"
