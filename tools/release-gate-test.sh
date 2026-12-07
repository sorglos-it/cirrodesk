#!/usr/bin/env bash
# The scripts written for the step 4 trees are single-quoted on purpose: their $ is for
# the shell that runs them, not for this one.
# shellcheck disable=SC2016
# Proves that steps 5 and 6 of tools/release-gate.sh are ARMED: they pass on the
# signed test vector (shared/testdata/release) and go red when it is damaged.
#
# WHY: both steps had never run (docs/was-fehlt.md, U3) - and step 6 turned out
# to call verify.sh with one argument where it needs three, so it could not have
# passed on any release. A gate that was only ever seen green has not been seen.
# Every red case below is a mutant of the green case beside it.
#
# STEP 4 (shellcheck) has no release directory, so it is tried on a small tree
# made in a temp directory: a copy of release-gate.sh, scripts of its own and
# the real verify.sh. Its cases are the green tree, one script at each of three
# levels (SC2086 and SC2015 are only INFO, SC2034 a warning), and a PATH without
# the tool - which has to be red, because a gate that calls a missing tool a
# pass has switched itself off. Then the gate itself is mutated (on copies, in
# this temp directory, never in the tree) and every one of those cases has to
# notice.
#
# Usage: bash tools/release-gate-test.sh [4] [5] [6]    (default: all three)
#   4 needs shellcheck, 5 needs go (it builds cd-store), 6 needs jq (verify.sh is
#   what the server runs). A step asked for whose tool is missing is a FAILURE, not a skip. The
#   argument exists so a machine with only one of the two tools (a Windows
#   shell with go, a WSL with jq) can still run its half; the CI job runs both.
#
# Prints "release-gate-test: ok" only when every case of every asked step held.
set -euo pipefail
cd "$(dirname "$0")/.."
gate=$PWD/tools/release-gate.sh
vector=$PWD/shared/testdata/release

asked=${*:-4 5 6}
for s in $asked; do
	case $s in
	4) command -v shellcheck >/dev/null 2>&1 || { echo "release-gate-test: step 4 needs shellcheck" >&2; exit 1; } ;;
	5) command -v go >/dev/null 2>&1 || { echo "release-gate-test: step 5 needs go" >&2; exit 1; } ;;
	6) command -v jq >/dev/null 2>&1 || { echo "release-gate-test: step 6 needs jq" >&2; exit 1; } ;;
	*) echo "release-gate-test: no such step: $s (4, 5 or 6)" >&2; exit 1 ;;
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
	# Step 4 takes no release directory; it has its own section below.
	if [ "$st" = 4 ]; then continue; fi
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

# ------------------------------------------------------------------ step 4
# tree4 <gate script> <kind>: a tree in which step 4 is run; prints its path.
tree4() {
	local t
	t=$(mktemp -d "$work/tree4-XXXXXX")
	mkdir -p "$t/tools" "$t/shared/testdata/release"
	cp "$1" "$t/tools/release-gate.sh"
	cp "$vector/verify.sh" "$t/shared/testdata/release/verify.sh"
	printf '#!/usr/bin/env bash\nset -eu\necho "$1"\n' >"$t/tools/clean.sh"
	case $2 in
	clean) ;;
	unquoted) printf '#!/usr/bin/env bash\nset -eu\necho $1\n' >"$t/tools/bad.sh" ;; # SC2086, info
	ifelse) printf '#!/usr/bin/env bash\nset -eu\n[ -n "$1" ] && echo a || { echo b; exit 1; }\n' >"$t/tools/bad.sh" ;; # SC2015, info
	unused) printf '#!/usr/bin/env bash\nset -eu\nunused=1\n' >"$t/tools/bad.sh" ;; # SC2034, warning
	esac
	printf '%s' "$t"
}

# run4 <gate script> <kind> [no-shellcheck]: output in $work/out4, exit code returned.
run4() {
	local t rc=0 bin
	t=$(tree4 "$1" "$2")
	if [ "${3:-}" = no-shellcheck ]; then
		# A PATH that holds dirname (the gate needs it to find its own directory)
		# and nothing else. bash is called by its full name.
		bin=$work/nopath
		mkdir -p "$bin"
		cp "$(command -v dirname)" "$bin/dirname"
		( cd "$t" && env -i PATH="$bin" CD_GATE_STEPS=4 "$BASH" tools/release-gate.sh ) >"$work/out4" 2>&1 || rc=$?
	else
		( cd "$t" && CD_GATE_STEPS=4 bash tools/release-gate.sh ) >"$work/out4" 2>&1 || rc=$?
	fi
	return $rc
}

c4_green() { run4 "$1" clean && grep -qF 'release-gate: partial ok (steps 4 only) - NOT the release gate' "$work/out4"; }
c4_red() { # <kind>
	local rc=0
	run4 "$1" "$2" || rc=$?
	[ "$rc" = 1 ] && grep -qF 'shellcheck found something' "$work/out4" && grep -qF 'release-gate: NOT ok' "$work/out4"
}
c4_unquoted() { c4_red "$1" unquoted; }
c4_ifelse() { c4_red "$1" ifelse; }
c4_unused() { c4_red "$1" unused; }
c4_missing() {
	local rc=0
	run4 "$1" clean no-shellcheck || rc=$?
	[ "$rc" = 1 ] && grep -qF 'MISSING TOOL shellcheck' "$work/out4" && grep -qF 'release-gate: NOT ok' "$work/out4"
}

case " $asked " in
*" 4 "*)
	echo "== step 4"
	for c in c4_green c4_unquoted c4_ifelse c4_unused c4_missing; do
		if "$c" "$gate"; then printf '  ok   %s\n' "$c"; else printf '  BAD  %s\n' "$c"; sed 's/^/       /' "$work/out4"; fails=$((fails + 1)); fi
	done

	# mut4 <name> <sed program> <claim that has to notice>: the gate is changed on a
	# copy, and a claim that still holds on the changed copy is a claim nothing keeps.
	mut4() {
		local m=$work/gate-$1.sh
		cp "$gate" "$m"
		sed -i "$2" "$m"
		# A sed that bit nothing leaves the original, and the claim would pass on it.
		if cmp -s "$gate" "$m"; then echo "release-gate-test: mutant $1 changed nothing" >&2; exit 1; fi
		bash -n "$m" || { echo "release-gate-test: mutant $1 does not parse" >&2; exit 1; }
		if "$3" "$m"; then
			printf '  BAD  mutant %s SURVIVED %s\n' "$1" "$3"
			fails=$((fails + 1))
		else
			printf '  ok   mutant %s died on %s\n' "$1" "$3"
		fi
	}
	# A finding is ignored.
	mut4 findings-ignored 's/ || bad "shellcheck found something"/ || :/' c4_unquoted
	mut4 findings-ignored-info 's/ || bad "shellcheck found something"/ || :/' c4_ifelse
	# A missing shellcheck counts as a pass.
	mut4 missing-is-ok 's/^\t\tmissing "shellcheck"/\t\tsay "shellcheck"/' c4_missing
	# The step is not run at all, but the run still says "partial ok".
	mut4 step-off 's/^if want 4; then/if false; then/' c4_unused
	;;
esac

[ "$fails" = 0 ] || { echo "release-gate-test: $fails case(s) BAD"; exit 1; }
echo "release-gate-test: ok"
