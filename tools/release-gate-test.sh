#!/usr/bin/env bash
# Proves that steps 5 and 6 of tools/release-gate.sh are ARMED: they pass on the
# signed test vector (shared/testdata/release) and go red when it is damaged.
#
# WHY: both steps had never run (docs/was-fehlt.md, U3) - and step 6 turned out
# to call verify.sh with one argument where it needs three, so it could not have
# passed on any release. A gate that was only ever seen green has not been seen.
# Every red case below is a mutant of the green case beside it.
#
# Usage: bash tools/release-gate-test.sh [5] [6]    (default: both)
#   5 needs go (it builds cd-store), 6 needs jq (verify.sh is what the server
#   runs). A step asked for whose tool is missing is a FAILURE, not a skip. The
#   argument exists so a machine with only one of the two tools (a Windows
#   shell with go, a WSL with jq) can still run its half; the CI job runs both.
#
# Prints "release-gate-test: ok" only when every case of every asked step held.
set -euo pipefail
cd "$(dirname "$0")/.."
gate=$PWD/tools/release-gate.sh
vector=$PWD/shared/testdata/release

asked=${*:-5 6}
for s in $asked; do
	case $s in
	5) command -v go >/dev/null 2>&1 || { echo "release-gate-test: step 5 needs go" >&2; exit 1; } ;;
	6) command -v jq >/dev/null 2>&1 || { echo "release-gate-test: step 6 needs jq" >&2; exit 1; } ;;
	*) echo "release-gate-test: no such step: $s (5 or 6)" >&2; exit 1 ;;
	esac
done

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
fails=0

# run <name> <want rc> <want text or ""> <steps> [dir]
run() {
	local name=$1 want=$2 text=$3 steps=$4 got=0
	shift 4
	CD_GATE_STEPS=$steps bash "$gate" "$@" >"$work/out" 2>&1 || got=$?
	if [ "$got" = "$want" ] && { [ -z "$text" ] || grep -qF -- "$text" "$work/out"; }; then
		printf '  ok   %s\n' "$name"
	else
		printf '  BAD  %s: exit %s (want %s), text "%s"\n' "$name" "$got" "$want" "$text"
		sed 's/^/       /' "$work/out"
		fails=$((fails + 1))
	fi
}

for st in $asked; do
	echo "== step $st"
	# GREEN: the real vector. The line differs from the full gate's on purpose.
	run "step $st passes on the test vector" 0 "release-gate: partial ok (steps $st only) - NOT the release gate" "$st" "$vector"
	if grep -qx 'release-gate: ok' "$work/out"; then
		echo "  BAD  a partial run printed the line of the whole gate"
		fails=$((fails + 1))
	fi

	# MUTANT 1: one byte more at the end of the part. The signed hash no longer fits.
	d=$work/damaged-$st
	mkdir "$d"
	cp "$vector/release.json" "$vector/release-key.pem" "$vector/cd-web-all.tar" "$d/"
	printf 'x' >>"$d/cd-web-all.tar"
	run "step $st is red when the part is damaged" 1 "release-gate: NOT ok" "$st" "$d"

	# MUTANT 2: the signature is not the release key's any more (one letter of
	# the signature changed, same length).
	d=$work/badsig-$st
	mkdir "$d"
	cp "$vector/release-key.pem" "$vector/cd-web-all.tar" "$d/"
	sig=$(sed -n 's/.*"sig" *: *"\([^"]*\)".*/\1/p' "$vector/release.json" | head -n 1)
	[ -n "$sig" ] || { echo "release-gate-test: cannot find the signature in the vector's release.json" >&2; exit 1; }
	first=${sig%"${sig#?}"}
	if [ "$first" = A ]; then other=B; else other=A; fi
	sed "s/\"sig\" *: *\"$sig\"/\"sig\": \"$other${sig#?}\"/" "$vector/release.json" >"$d/release.json"
	cmp -s "$d/release.json" "$vector/release.json" && { echo "release-gate-test: the signature mutant changed nothing" >&2; exit 1; }
	run "step $st is red when the signature is changed" 1 "release-gate: NOT ok" "$st" "$d"

	# MUTANT 3: key and release.json, but no part: nothing was judged, so it
	# must not pass.
	d=$work/empty-$st
	mkdir "$d"
	cp "$vector/release.json" "$vector/release-key.pem" "$d/"
	run "step $st is red when the directory holds no part" 1 "release-gate: NOT ok" "$st" "$d"

	# MUTANT 4: no release key.
	d=$work/nokey-$st
	mkdir "$d"
	cp "$vector/release.json" "$vector/cd-web-all.tar" "$d/"
	run "step $st is red without release-key.pem" 1 "release-gate: NOT ok" "$st" "$d"

	# Asked for by name, but no directory: must not end green.
	run "step $st without a directory is refused" 1 "no release directory is given" "$st"
done

run "an unknown step is refused" 1 'names no step "9"' "9"

[ "$fails" = 0 ] || { echo "release-gate-test: $fails case(s) BAD"; exit 1; }
echo "release-gate-test: ok"
