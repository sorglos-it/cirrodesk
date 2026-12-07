#!/usr/bin/env bash
# The sed programs of the mutants are single-quoted on purpose: the $ in them is
# for sed, not for this shell.
# shellcheck disable=SC2016
# Proves that a fuzz target that goes red leaves behind what a finding needs.
#
# WHY THIS EXISTS: measured 06.12.2026 on main (job 146304312972, FuzzUnpack in
# classes/backup): tools/ci-fuzz.sh printed the LAST FIVE lines of a target's
# output, so the log held "To re-run: go test -run=FuzzUnpack/9a8f...", "FAIL"
# and the package line - and neither the message of the failure nor the input,
# which Go had written into the checkout of a runner that was thrown away. The
# same script looked for the input under "testdata/corpus", where Go never
# writes, and said nothing about it, ever. A finding the second time it appears
# and still cannot be read is the cost of a script nobody ran against a target
# that fails.
#
# So it is run against one: a throwaway module with a target that panics with a
# message of its own, one that panics after a very long output, and one that is
# fine. The claims are about what the job log and the folder fuzz-funde/ hold,
# and each is mutation-tested on a copy of the script.
#
# Run: bash tools/ci-fuzz-test.sh      (needs go and git; nothing else)
set -euo pipefail
cd "$(dirname "$0")/.."
repo=$PWD
script=$repo/tools/ci-fuzz.sh

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

fails=0
ok() { printf '  ok   %s\n' "$1"; }
bad() { printf '  BAD  %s\n' "$1"; fails=$((fails + 1)); }

# ---------------------------------------------------------------- the module
mod=$work/mod
mkdir -p "$mod/tools" "$mod/bad" "$mod/loud" "$mod/good"
printf 'module fuzztest\n\ngo 1.21\n' >"$mod/go.mod"
cat >"$mod/bad/a_test.go" <<'GOEOF'
package bad

import "testing"

// Any byte but 'a' in front breaks it, so the fuzzer finds an input at once.
func FuzzBreaks(f *testing.F) {
	f.Add([]byte("a"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 0 && b[0] != 'a' {
			panic("the reason this target is red")
		}
	})
}
GOEOF
cat >"$mod/loud/a_test.go" <<'GOEOF'
package loud

import (
	"strings"
	"testing"
)

// Fails with a message of about 200 KiB, the size of a dump of goroutines. What
// a fuzz worker prints on its own is not passed on, only what it reports.
func FuzzLoud(f *testing.F) {
	f.Add([]byte("a"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 0 && b[0] != 'a' {
			t.Fatal(strings.Repeat("0123456789abcdef\n", 12000) + "the end of the loud one")
		}
	})
}
GOEOF
cat >"$mod/good/a_test.go" <<'GOEOF'
package good

import "testing"

func FuzzFine(f *testing.F) {
	f.Add([]byte("a"))
	f.Fuzz(func(t *testing.T, b []byte) {})
}
GOEOF
printf 'bad FuzzBreaks\nloud FuzzLoud\ngood FuzzFine\n' >"$work/list-red.txt"
printf 'good FuzzFine\n' >"$work/list-green.txt"
(
	cd "$mod"
	git init -q .
	git add -A
	git -c user.name=t -c user.email=t@t commit -qm seed
)

# run_script <script> <list> -> $work/out; returns the exit code of the script.
# The module is put back as it was first, so that a run cannot be fed by the
# input an earlier one found.
run_script() {
	local rc=0
	rm -rf "$mod/fuzz-funde" "$mod/bad/testdata" "$mod/loud/testdata" "$mod/good/testdata"
	cp "$1" "$mod/tools/ci-fuzz.sh"
	( cd "$mod" && CD_FUZZ_LIST=$2 FUZZTIME=3 SHARD=0 SHARDS=1 bash tools/ci-fuzz.sh ) >"$work/out" 2>&1 || rc=$?
	return $rc
}

# ---------------------------------------------------------------- the claims
claim_red() { # a red target makes the run red
	if run_script "$1" "$work/list-red.txt"; then return 1; fi
	grep -q 'is RED' "$work/out" || return 1
	grep -q ', 2 red' "$work/out" || return 1
	return 0
}

claim_message() { # the message of the failure stands in the job log, before the hint to re-run
	run_script "$1" "$work/list-red.txt" || true
	local m r
	m=$(grep -n 'the reason this target is red' "$work/out" | head -1 | cut -d: -f1)
	r=$(grep -n 'To re-run' "$work/out" | head -1 | cut -d: -f1)
	[ -n "$m" ] && [ -n "$r" ] && [ "$m" -lt "$r" ]
}

claim_artifact() { # the whole output and the input are in fuzz-funde/
	run_script "$1" "$work/list-red.txt" || true
	local f
	f=$mod/fuzz-funde/bad__FuzzBreaks.log
	[ -s "$f" ] || return 1
	grep -q 'the reason this target is red' "$f" || return 1
	# The input Go wrote: same relative path, and the log names it.
	set -- "$mod"/fuzz-funde/bad/testdata/fuzz/FuzzBreaks/*
	[ -f "$1" ] || return 1
	grep -q 'new input bad/testdata/fuzz/FuzzBreaks/' "$work/out" || return 1
	return 0
}

claim_cut() { # a very long output is cut in the job log and whole in the artifact
	run_script "$1" "$work/list-red.txt" || true
	local f
	f=$mod/fuzz-funde/loud__FuzzLoud.log
	[ "$(wc -c <"$f")" -gt 150000 ] || return 1
	grep -q 'gekuerzt / truncated' "$work/out" || return 1
	# The tail is kept, so the message at the end is still in the job log, and
	# the job log as a whole stays far under the size of the output.
	grep -q 'the end of the loud one' "$work/out" || return 1
	[ "$(wc -c <"$work/out")" -lt 120000 ] || return 1
	return 0
}

claim_green() { # a green target leaves nothing behind and the run is green
	run_script "$1" "$work/list-green.txt" || return 1
	grep -q 'ci-fuzz: ok' "$work/out" || return 1
	[ ! -e "$mod/fuzz-funde" ] || return 1
	return 0
}

claim_banner() { # the test list is announced
	run_script "$1" "$work/list-green.txt" || return 1
	grep -q 'SELBSTTEST: Liste aus CD_FUZZ_LIST' "$work/out" || return 1
	return 0
}

echo "== the claims, against the script in the tree =="
for c in claim_red claim_message claim_artifact claim_cut claim_green claim_banner; do
	if $c "$script"; then ok "$c"; else bad "$c"; sed 's/^/       | /' "$work/out" | head -40; fi
done

echo
echo "== the workflow =="
if grep -q 'CD_FUZZ_LIST' "$repo/.github/workflows/linux.yml"; then
	bad "linux.yml sets CD_FUZZ_LIST - the bounds on files and targets are off there"
else
	ok "linux.yml does not mention CD_FUZZ_LIST"
fi
if grep -q 'ci-fuzz-test.sh' "$repo/.github/workflows/linux.yml"; then ok "linux.yml runs this test"; else bad "linux.yml does not run tools/ci-fuzz-test.sh"; fi
if grep -q 'fuzz-funde' "$repo/.github/workflows/linux.yml"; then ok "linux.yml uploads fuzz-funde/"; else bad "linux.yml does not upload fuzz-funde/"; fi

# ---------------------------------------------------------------- mutants
# Each must die, on a copy of the script, never on the file in the tree.
echo
echo "== mutants (each must die) =="

mutate() { # <name> <sed program> -> prints the path of the mutated copy
	local m=$work/mut-$1.sh
	cp "$script" "$m"
	sed -i "$2" "$m"
	# A sed that did not bite leaves the original behind, and a measurement
	# against the original goes green and looks like a result.
	if cmp -s "$script" "$m"; then
		echo "mutant $1: the edit changed nothing - the measurement would be worthless" >&2
		exit 1
	fi
	bash -n "$m" || { echo "mutant $1: does not parse" >&2; exit 1; }
	echo "$m"
}

dies() { # <name> <claim fn> <sed program>
	local m
	m=$(mutate "$1" "$3")
	if "$2" "$m"; then bad "mutant $1 SURVIVED $2 - the claim is not held by the code"; else ok "mutant $1 died on $2"; fi
}

# M1 - back to the last five lines of the output of a red target: the state in
# which the message of FuzzUnpack was lost.
dies tail-only claim_message 's/^\t\tprintf .%s\\n. "\$out"$/\t\tprintf "%s\\n" "$out" | tail -5/'
# M2 - the input looked up where Go never writes it.
dies corpus-path claim_artifact 's|testdata/fuzz/\$name/|testdata/corpus/$name/|'
# M3 - a red target does not count as red.
dies not-counted claim_red 's/bad=\$((bad + 1))/:/'
# M4 - no cut: a dump of goroutines goes into the log whole.
dies no-cut claim_cut 's/if \[ "\$size" -le "\$logmax" \]; then/if true; then/'
# M5 - nothing is copied for the artifact.
dies no-copy claim_artifact 's|^\t\tcp -- "\$input" "\$funde/\$input"$|\t\t:|'
# M6 - the test list is not announced.
dies silent-list claim_banner 's/^\techo "SELBSTTEST: .*$/\t:/'

echo
if [ "$fails" != 0 ]; then
	echo "ci-fuzz-test: $fails failed - see the lines marked BAD above"
	exit 1
fi
# The proof is this printed line, never the exit code alone.
echo "ci-fuzz-test: ok (6 claims, 3 workflow lines, 6 mutants dead)"
