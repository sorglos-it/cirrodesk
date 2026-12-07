#!/usr/bin/env bash
# Proves that the CI's test counting does what the CI claims it does.
#
# WHY THIS EXISTS: tools/ci-count.sh is the only thing that turns a test run
# into a number, and nothing checked IT. What that cost is measured, over all
# 182 runs of .github/workflows/linux.yml up to 23.10.2026:
#
#   82 red runs in the "check.sh + counted test run" job
#   42 of those 82 with check.sh itself GREEN - red only at the counting step,
#      on the line "test.json is empty - nothing ran"
#
# The counter was right every time; the file really was unwritten. The writer
# in tools/check.sh was written on 20.10.2026, measured, and then sat on a
# branch until it reached main on 23.10.2026 17:20. For three days the check
# that is supposed to say whether anything ran said only that it could not
# tell, and a check that is always red checks nothing.
#
# So the claims the CI makes are nailed down here, each against a stream a real
# "go test" produced, and each mutation-tested:
#
#   1. a run with red tests          -> red, and the failing test is named
#   2. a run in which nothing ran    -> red
#   3. a green run                   -> green, with the right number
#
# plus the one that actually broke: the workflow and check.sh must still agree
# on the file they pass between them, and the count must ride on the one test
# run instead of adding a second.
#
# Run: bash tools/ci-count-test.sh      (needs go; nothing else)
set -euo pipefail
cd "$(dirname "$0")/.."
repo=$PWD
count=$repo/tools/ci-count.sh

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

fails=0
ok() { printf '  ok   %s\n' "$1"; }
bad() { printf '  BAD  %s\n' "$1"; fails=$((fails + 1)); }

# ---------------------------------------------------------------- fixtures
# Real streams, not hand-written JSON: a stream typed by hand proves only that
# the script reads what the author of the test BELIEVES go test emits, which is
# the same mistake class as the drift above. These come out of go test itself,
# through the same "go tool test2json" that check.sh uses.
fixture() {
	d=$work/mod-$1
	mkdir -p "$d"
	printf 'module ccounttest/%s\n\ngo 1.21\n' "$1" >"$d/go.mod"
	echo "$d"
}

mkstream() { # <module dir> <stream out>; the run's own exit code is not asserted here
	# The file is emptied first: it is the same one for every call, and a cd that
	# fails would otherwise leave the stream of the call before in place, to be
	# converted again and taken for the stream of this module.
	: >"$work/raw.log"
	# The || true is meant for the go test run, whose exit code is not asserted
	# here. A cd that fails leaves the emptied file, and the next lines refuse that.
	# shellcheck disable=SC2015
	( cd "$1" && go test -v ./... >"$work/raw.log" 2>&1 || true )
	# test2json turns an EMPTY file into a few bytes of its own (measured: 62), so
	# the check on its output below does not catch a run that wrote nothing.
	[ -s "$work/raw.log" ] || { echo "fixture: go test wrote nothing for $1 - the directory or the fixture is broken, not the code" >&2; exit 1; }
	go tool test2json -t <"$work/raw.log" >"$2"
	[ -s "$2" ] || { echo "fixture: the stream for $1 came out empty - the fixture is broken, not the code" >&2; exit 1; }
}

# green: five passing cases
g=$(fixture green)
cat >"$g/a_test.go" <<'GOEOF'
package a

import "testing"

func TestOne(t *testing.T)   {}
func TestTwo(t *testing.T)   {}
func TestThree(t *testing.T) {}
func TestFour(t *testing.T)  {}
func TestFive(t *testing.T)  {}
GOEOF
mkstream "$g" "$work/green.json"
# The builder has to refuse when its directory is not there, and must not hand on
# the stream of the call before (measured as a gap on 7.12.2026: it did).
if ( mkstream "$work/no-such-dir" "$work/gone.json" ) >/dev/null 2>&1; then
	bad "mkstream took a directory that does not exist and handed on the stream of the call before"
else
	ok "mkstream refuses a directory that does not exist"
fi

# red: four pass, one falls with a reason of its own
r=$(fixture red)
cat >"$r/a_test.go" <<'GOEOF'
package a

import "testing"

func TestOne(t *testing.T)   {}
func TestTwo(t *testing.T)   {}
func TestThree(t *testing.T) {}
func TestFour(t *testing.T)  {}
func TestTheOneThatBreaks(t *testing.T) {
	t.Fatal("the reason this test failed")
}
GOEOF
mkstream "$r" "$work/red.json"

# nothing ran: a package without test files. This is the shape of a run that
# switched itself off, and what the floor and the "not one case" bolt exist for.
n=$(fixture none)
printf 'package a\n\nfunc Unused() int { return 1 }\n' >"$n/a.go"
mkstream "$n" "$work/none.json"

# must: two packages whose names differ only in a prefix. serve has one case
# that runs and one that skips with a reason of its own; xserve has a case that
# serve does NOT have, so a list that asks serve for it can only be answered
# "not in the stream" - unless the package match ignores the path boundary.
m=$(fixture must)
mkdir -p "$m/classes/serve" "$m/classes/xserve"
cat >"$m/classes/serve/a_test.go" <<'GOEOF'
package serve

import "testing"

func TestRuns(t *testing.T) {}
func TestQuiet(t *testing.T) {
	t.Skip("NOT MEASURED: the reason this case went quiet")
}
GOEOF
cat >"$m/classes/xserve/a_test.go" <<'GOEOF'
package xserve

import "testing"

func TestOnlyHere(t *testing.T) {}
func TestPadOne(t *testing.T)  {}
func TestPadTwo(t *testing.T)  {}
GOEOF
# go test -json itself and not test2json over -v: the stream has to carry the
# Package field, because the list names a package.
# The || true is meant for the go test run. A cd that fails leaves an empty stream, and the next line refuses that.
# shellcheck disable=SC2015
( cd "$m" && go test -count=1 -json ./... >"$work/must.json" 2>&1 || true )
[ -s "$work/must.json" ] || { echo "fixture: the stream for must came out empty" >&2; exit 1; }
printf '# the case that has to run

  classes/serve TestRuns
serve TestRuns
' >"$work/must-ok.txt"
printf 'classes/serve TestRuns
classes/serve TestQuiet
' >"$work/must-skip.txt"
printf 'classes/serve TestRuns
classes/serve TestNotThere
' >"$work/must-gone.txt"
printf 'serve TestOnlyHere
' >"$work/must-bound.txt"
printf '# nothing

' >"$work/must-empty.txt"
printf 'classes/serve
' >"$work/must-broken.txt"

# user: the REAL list of tools/ci-must-run-user.txt, as a module whose packages
# end in the very paths the list names, with one case per line. It is built
# FROM the list, so the claims below are always about the file the workflow
# hands to the counter and never about a copy that could drift from it.
# userok: every case passes. userskip: the first listed case skips itself, the
# way a case goes quiet that skips as root.
userlist=$repo/tools/ci-must-run-user.txt
rootlist=$repo/tools/ci-must-run-root.txt
mkuser() { # <fixture name> <1: the first case skips> <stream out>
	local u pkg name n=0 body
	u=$(fixture "$1")
	while read -r pkg name; do
		n=$((n + 1))
		mkdir -p "$u/$pkg"
		body=''
		if [ "$n" = 1 ] && [ "$2" = 1 ]; then body='t.Skip("NOT MEASURED: a case that skipped itself")'; fi
		printf 'package x\n\nimport "testing"\n\nfunc %s(t *testing.T) { %s }\n' "$name" "$body" >"$u/$pkg/${name}_test.go"
	done < <(grep -vE '^[[:space:]]*(#|$)' "$userlist")
	# go test -json for the same reason as in the fixture above: the list names packages.
	# The || true is meant for the go test run. A cd that fails leaves an empty stream, and the next line refuses that.
	# shellcheck disable=SC2015
	( cd "$u" && go test -count=1 -json ./... >"$3" 2>&1 || true )
	[ -s "$3" ] || { echo "fixture: the stream for $1 came out empty" >&2; exit 1; }
}
mkuser userok 0 "$work/userok.json"
mkuser userskip 1 "$work/userskip.json"
nuser=$(grep -cvE '^[[:space:]]*(#|$)' "$userlist" || true)
[ "$nuser" -ge 1 ] || { echo "fixture: $userlist lists no case" >&2; exit 1; }

# dup: the same test name in several packages: p1 passes and says something,
# p2 skips with a reason of its own, p3 fails with a message of its own. The
# ORDER in which their events come in the stream is NOT fixed: go test runs the
# packages in parallel and the events of the three are interleaved (measured
# 7.12.2026, 60 runs of this fixture: p3 fail, p2 skip, p1 pass in the first
# run and p2 skip, p1 run, p3 fail, p1 pass in the second). So no claim here may
# lean on p1 coming first. Under a key made of the NAME alone, the text of a
# case is whatever ANY package said before that case's own end event (the
# text is copied at that event and never cleared). Every output line of a
# package comes before that package's end event. So of the two end events, p2
# skip and p3 fail, the later one sees ALL the lines of the earlier one: if p3
# prints after p2 ended, p3's text holds the reason of p2 (the failure part is
# red), if p2 ends after p3, p2's text holds the failure of p3 (the skip part is
# red). Where p1 comes in does not matter. claim_dup_output asks for both.
d=$(fixture dup)
mkdir -p "$d/classes/p1" "$d/classes/p2" "$d/classes/p3"
cat >"$d/classes/p1/a_test.go" <<'GOEOF'
package p1

import "testing"

func TestSame(t *testing.T) { t.Log("the line of p1") }
func TestPad(t *testing.T)  {}
GOEOF
cat >"$d/classes/p2/a_test.go" <<'GOEOF'
package p2

import "testing"

func TestSame(t *testing.T) { t.Skip("NOT MEASURED: the reason of p2") }
GOEOF
cat >"$d/classes/p3/a_test.go" <<'GOEOF'
package p3

import "testing"

func TestSame(t *testing.T) { t.Fatal("the failure of p3") }
GOEOF
# The || true is meant for the go test run. A cd that fails leaves an empty stream, and the next line refuses that.
# shellcheck disable=SC2015
( cd "$d" && go test -count=1 -json ./... >"$work/dup.json" 2>&1 || true )
[ -s "$work/dup.json" ] || { echo "fixture: the stream for dup came out empty" >&2; exit 1; }

# dupmust: the skipped case comes FIRST, the passed one of the same name after
# it. A result kept by name alone would end on the pass, and a list that names
# the skipped one would go green on the strength of a case in another package.
e=$(fixture dupmust)
mkdir -p "$e/classes/q1" "$e/classes/q2"
cat >"$e/classes/q1/a_test.go" <<'GOEOF'
package q1

import "testing"

func TestSame(t *testing.T) { t.Skip("NOT MEASURED: q1 did not run") }
func TestPad(t *testing.T)  {}
GOEOF
cat >"$e/classes/q2/a_test.go" <<'GOEOF'
package q2

import "testing"

func TestSame(t *testing.T) {}
func TestPad(t *testing.T)  {}
GOEOF
# The || true is meant for the go test run. A cd that fails leaves an empty stream, and the next line refuses that.
# shellcheck disable=SC2015
( cd "$e" && go test -count=1 -json ./... >"$work/dupmust.json" 2>&1 || true )
[ -s "$work/dupmust.json" ] || { echo "fixture: the stream for dupmust came out empty" >&2; exit 1; }
printf 'classes/q1 TestSame\n' >"$work/dup-q1.txt"
printf 'classes/q2 TestSame\n' >"$work/dup-q2.txt"

# The floor is 200 in CI because this repo has thousands of cases; the fixtures
# have five, so it is lowered for them. It is NOT switched off: claim 2 below
# proves the floor and the empty bolt still bite.
export CD_COUNT_FLOOR=3

# ---------------------------------------------------------------- the claims
# ci-count.sh is called the way the workflow calls it, and its exit code is read
# WITHOUT a pipe: a pipe's exit code belongs to its last link, and a script in
# this repo has already once been dead behind a 0.
run_count() { # <script> <stream> -> writes $work/out, returns its exit code
	local rc=0
	bash "$1" "$2" "test" >"$work/out" 2>&1 || rc=$?
	return $rc
}

claim_green() { # a green run is green AND names the right number
	run_count "$1" "$work/green.json" || return 1
	grep -q 'ci-count: ok (5 cases ran, 0 skipped)' "$work/out" || return 1
	grep -q '5 passed, 0 FAILED, 0 SKIPPED' "$work/out" || return 1
	return 0
}

claim_red() { # a red run is red AND says which case fell
	# The name matters as much as the colour: a red run that does not say what
	# fell cannot be told from a load-sensitive wobble, and that is the one
	# question a red run has to answer.
	if run_count "$1" "$work/red.json"; then return 1; fi
	grep -q 'ci-count: red' "$work/out" || return 1
	grep -q 'TestTheOneThatBreaks' "$work/out" || return 1
	# And the REASON, not only the name. Measured 20.10.2026 in this repo: for
	# weeks a red CI run printed "--- FAIL: <name>" and not one line more, and
	# a wobble and a defect look identical that way.
	grep -q 'the reason this test failed' "$work/out" || return 1
	grep -q '4 passed, 1 FAILED' "$work/out" || return 1
	return 0
}

claim_nothing() { # a stream in which no case ran is red
	if run_count "$1" "$work/none.json"; then return 1; fi
	grep -qE 'not one case in the stream|fewer than the floor' "$work/out" || return 1
	return 0
}

claim_empty() { # an empty file is red, never a count of zero
	: >"$work/empty.json"
	if run_count "$1" "$work/empty.json"; then return 1; fi
	grep -q 'wrote no stream at all' "$work/out" || return 1
	return 0
}

claim_missing() { # a file that was never written says so, and says where to look
	rm -f "$work/gone.json"
	if run_count "$1" "$work/gone.json"; then return 1; fi
	grep -q 'does not exist' "$work/out" || return 1
	# Pointing at the step that really failed is the whole difference to the
	# message that stood for three days.
	grep -q 'check.sh' "$work/out" || return 1
	return 0
}

run_must() { # <script> <list> -> writes $work/out, returns its exit code
	local rc=0
	CD_MUST_RUN=$2 bash "$1" "$work/must.json" "test" >"$work/out" 2>&1 || rc=$?
	return $rc
}

claim_must_ok() { # a list whose cases all ran is green, and the skip of another case stays allowed
	run_must "$1" "$work/must-ok.txt" || return 1
	grep -q 'must run: 2 listed, 0 did not pass' "$work/out" || return 1
	return 0
}

claim_must_skip() { # a listed case that skipped turns the run red
	if run_must "$1" "$work/must-skip.txt"; then return 1; fi
	grep -q 'MUST RUN, but it was SKIPPED: TestQuiet' "$work/out" || return 1
	return 0
}

claim_must_gone() { # a listed case that is not in the stream is not a pass
	if run_must "$1" "$work/must-gone.txt"; then return 1; fi
	grep -q 'not in the stream at all: TestNotThere' "$work/out" || return 1
	return 0
}

claim_must_bound() { # "serve" is the package ending in /serve, not the one ending in xserve
	if run_must "$1" "$work/must-bound.txt"; then return 1; fi
	grep -q 'not in the stream at all: TestOnlyHere' "$work/out" || return 1
	return 0
}

claim_must_unusable() { # a list that is empty, broken or missing is a broken job, never "no list"
	if run_must "$1" "$work/must-empty.txt"; then return 1; fi
	if run_must "$1" "$work/must-broken.txt"; then return 1; fi
	if run_must "$1" "$work/no-such-list.txt"; then return 1; fi
	return 0
}

claim_reason() { # an allowed skip is in the log WITH its reason
	run_must "$1" "$work/must-ok.txt" || return 1
	grep -q 'TestQuiet' "$work/out" || return 1
	grep -q 'NOT MEASURED: the reason this case went quiet' "$work/out" || return 1
	return 0
}

claim_nolist() { # without the variable the run is counted as before
	bash "$1" "$work/must.json" "test" >"$work/out" 2>&1 || return 1
	grep -q 'ci-count: ok (4 cases ran, 1 skipped)' "$work/out" || return 1
	if grep -q 'must run:' "$work/out"; then return 1; fi
	return 0
}

claim_dup_output() { # two packages with one test name: each reason is printed under its own case
	local rc=0
	bash "$1" "$work/dup.json" "test" >"$work/out" 2>&1 || rc=$?
	[ "$rc" != 0 ] || return 1 # p3 fails, so the run is red
	local sk fl
	sk=$(sed -n '/^SKIPPED -/,$p' "$work/out")
	fl=$(sed -n '/^FAILED -/,/^SKIPPED -/p' "$work/out")
	# The skip says its own reason and nothing of the other two. Asking for both
	# markers makes the claim independent of the order the packages ran in: with
	# p3 ending before p2, a mutant that keeps the text by name alone shows the
	# failure of p3 here, and with p2 ending first it shows the reason of p2 below.
	grep -q 'the reason of p2' <<<"$sk" || return 1
	if grep -q 'the line of p1' <<<"$sk"; then return 1; fi
	if grep -q 'the failure of p3' <<<"$sk"; then return 1; fi
	# The failure says its own message and neither the line of p1 nor the skip of p2.
	grep -q 'the failure of p3' <<<"$fl" || return 1
	if grep -q 'the line of p1' <<<"$fl"; then return 1; fi
	if grep -q 'the reason of p2' <<<"$fl"; then return 1; fi
	return 0
}

claim_dup_must() { # a listed case that skipped is not stood in for by a pass of the same name elsewhere
	local rc=0
	CD_MUST_RUN=$work/dup-q1.txt bash "$1" "$work/dupmust.json" "test" >"$work/out" 2>&1 || rc=$?
	[ "$rc" != 0 ] || return 1
	grep -q 'MUST RUN, but it was SKIPPED: TestSame  (ccounttest/dupmust/classes/q1)' "$work/out" || return 1
	# And the other package's own case is green: the list is not red for any name.
	CD_MUST_RUN=$work/dup-q2.txt bash "$1" "$work/dupmust.json" "test" >"$work/out" 2>&1 || return 1
	grep -q 'must run: 1 listed, 0 did not pass' "$work/out" || return 1
	return 0
}

run_user() { # <script> <stream> -> writes $work/out, returns its exit code
	local rc=0
	CD_MUST_RUN=$userlist CD_COUNT_FLOOR=3 bash "$1" "$2" "test" >"$work/out" 2>&1 || rc=$?
	return $rc
}

claim_user_ok() { # every case of the real user list ran: green, and the count says how many were asked
	run_user "$1" "$work/userok.json" || return 1
	grep -q "must run: $nuser listed, 0 did not pass" "$work/out" || return 1
	return 0
}

claim_user_skip() { # the first case of the real user list skipped itself: red, and it is named
	local first
	read -r _ first < <(grep -vE '^[[:space:]]*(#|$)' "$userlist")
	if run_user "$1" "$work/userskip.json"; then return 1; fi
	grep -q "MUST RUN, but it was SKIPPED: $first" "$work/out" || return 1
	return 0
}

# A name on a list that no case of its package carries any more is a list that
# can never turn red for that case: "not in the stream" is red in the job, but
# only after the job has run; this says it here, before. The package is the end
# of the directory, at a path boundary, as in the counter.
list_cases_exist() { # <list>... -> prints each entry without a case; returns 1 if there is one
	local list pkg name f d hit rc=0
	for list in "$@"; do
		while read -r pkg name; do
			hit=0
			while IFS= read -r f; do
				d=$(dirname "$f")
				case $d in "$pkg" | */"$pkg") hit=1 ;; esac
			done < <(grep -rl --include='*_test.go' "^func $name(" "$repo/apps" "$repo/shared" 2>/dev/null || true)
			if [ "$hit" != 1 ]; then
				echo "$list: no case $name in a package ending in $pkg"
				rc=1
			fi
		done < <(grep -vE '^[[:space:]]*(#|$)' "$list")
	done
	return $rc
}

# The lists only work when the job hands them over. The cases of the user list
# get a run of their own with go test -json (the stream of check.sh carries no
# package, so on it every listed case is "not in the stream at all"): the step
# reads the user list and runs with -json into must-user.json, every count of
# that stream (the step and the report in the summary) is made with a CD_MUST_RUN,
# and the count of the root job names the root list.
lists_in_workflow() { # <workflow>
	local w=$1 n u
	grep -q 'list=tools/ci-must-run-user.txt' "$w" || return 1
	grep -q 'go test .*-json .*must-user.json' "$w" || return 1
	n=$(grep -c 'ci-count.sh.*Muss-Faelle' "$w" || true)
	u=$(grep 'ci-count.sh.*Muss-Faelle' "$w" | grep -c 'CD_MUST_RUN=' || true)
	[ "$n" -ge 2 ] && [ "$n" = "$u" ] || return 1
	grep 'ci-count.sh.*"Linux als root' "$w" | grep -q 'CD_MUST_RUN=tools/ci-must-run-root.txt' || return 1
	return 0
}

echo "== the claims, against the script in the tree =="
for c in claim_green claim_red claim_nothing claim_empty claim_missing claim_must_ok claim_must_skip claim_must_gone claim_must_bound claim_must_unusable claim_reason claim_nolist claim_dup_output claim_dup_must claim_user_ok claim_user_skip; do
	if $c "$count"; then ok "$c"; else bad "$c"; sed 's/^/       | /' "$work/out"; fi
done

# ---------------------------------------------------------------- the two halves
# The drift itself: the workflow hands check.sh a path in CD_CHECK_TEST_JSON and
# then counts that same path. Both halves have to still be there. This is the
# check that did not exist on 18.10.2026, and its absence is what let the two
# files walk apart for three days without anyone being told.
echo
echo "== the two halves still agree =="
wf=$repo/.github/workflows/linux.yml
if grep -q 'CD_CHECK_TEST_JSON' "$wf"; then ok "the workflow sets CD_CHECK_TEST_JSON"; else bad "the workflow no longer sets CD_CHECK_TEST_JSON"; fi
if grep -q 'ci-count.sh' "$wf"; then ok "the workflow counts with ci-count.sh"; else bad "the workflow no longer calls ci-count.sh"; fi
if grep -q 'CD_CHECK_TEST_JSON' "$repo/tools/check.sh"; then ok "check.sh writes the stream the workflow asks for"; else bad "check.sh does not write CD_CHECK_TEST_JSON - this is exactly the 18.10.2026 drift"; fi
if grep -q 'test2json' "$repo/tools/check.sh"; then ok "the stream comes from the ONE run, via test2json"; else bad "check.sh no longer builds the stream from its own run"; fi
# A second test run just to count would undo the whole point, so it is counted.
runs=$(grep -cE '^[[:space:]]*(if )?go test ' "$repo/tools/check.sh" || true)
if [ "$runs" = 1 ]; then ok "check.sh runs the suite exactly once"; else bad "check.sh runs 'go test' $runs times - the count rides on the one run, it does not add another"; fi
# The lists of the cases that must run (tools/ci-must-run-*.txt): handed over by
# the workflow, and every name on them still a case in the sources.
if lists_in_workflow "$wf"; then ok "the workflow hands the user list and the root list to the counter"; else bad "a count in the workflow no longer names its list of must-run cases"; fi
if names=$(list_cases_exist "$userlist"); then ok "every case of the user list is in the sources"; else bad "the user list names a case that is not there"; printf '       | %s\n' "$names"; fi
if names=$(list_cases_exist "$rootlist"); then ok "every case of the root list is in the sources"; else bad "the root list names a case that is not there"; printf '       | %s\n' "$names"; fi

# ---------------------------------------------------------------- mutants
# messen.md: every claim needs a mutant that MUST die and a control mutation
# that MUST live. If one of them behaves the other way round the run is
# worthless and says so instead of printing a number.
#
# Never the file in the worktree: every mutant is a copy.
echo
echo "== mutants (each must die) and one control (must live) =="

mutate() { # <name> <sed program> -> prints the path of the mutated copy
	local m=$work/mut-$1.sh
	cp "$count" "$m"
	sed -i "$2" "$m"
	# A sed that did not bite leaves the original behind, and a measurement
	# against the original goes green and looks like a result. So the copy has
	# to differ, and it has to still parse: a mutant that does not parse is
	# neither a mutant nor a control.
	if cmp -s "$count" "$m"; then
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

# M1 - the rule that a red case makes the run red.
#
# Measured while writing this: the WEAKER mutant, "fail > 0 || pkgbad > 0"
# turned into "pkgbad > 0", SURVIVED - the red fixture is red through the
# failing PACKAGE as well, so two independent rules hold the colour. That is
# not a defect, it is redundancy, and a mutant that one of two rules covers
# proves nothing about either. So both are taken away at once, which is what
# the claim "a red case makes the run red" actually rests on.
dies fail-not-red claim_red 's/if (fail > 0 || pkgbad > 0)/if (0)/'
# M2 - the rule that a failing case is named and quoted, not merely counted.
dies fail-silent claim_red 's/if (fail > 0) {/if (0) {/'
# M3 - the reason alone: the name stays, the test's own output goes. This is
# exactly the state this repo was in until 20.10.2026.
dies fail-reasonless claim_red 's|if (k in failtext \&\& failtext\[k\] != "") printf "%s", failtext\[k\]|;|'
# M4 - the bolt under "nothing ran". This one must never be loosened: a counter
# that goes green on an empty stream is worse than the state it replaces.
dies nothing-passes claim_nothing 's/if (ran + skip == 0)/if (0)/; s/else if (ran < floor)/if (0)/'
# M5 - the bolt under an empty file.
# The $ in the single quotes is meant for the program that receives the text, not for this shell.
# shellcheck disable=SC2016
dies empty-passes claim_empty 's|^\[ -s "\$log" \] .*|true|'
# M6 - the bolt under a file that was never written at all.
# The $ in the single quotes is meant for the program that receives the text, not for this shell.
# shellcheck disable=SC2016
dies missing-passes claim_missing 's/^if \[ ! -e "\$log" \]; then/if false; then/'
# M7 - the number itself. A green run with a wrong count is the quietest
# failure of all, so the number is asserted and not just the colour.
dies wrong-number claim_green 's/{ pass++;  if (top) toppass++ }/{ pass += 2;  if (top) toppass++ }/'

# M8 - a skipped case counted as a pass: the very thing the list is for.
dies skip-is-a-pass claim_must_skip 's/if (res\[key\] != "pass")/if (res[key] == "fail")/'
# M9 - a listed case that is not in the stream goes unnoticed.
dies missing-unseen claim_must_gone 's/if (!found) {/if (0) {/'
# M10 - the package compared without the path boundary.
dies boundary-ignored claim_must_bound 's|substr(pk, length(pk) - length(f\[1\])) == "/" f\[1\]|substr(pk, length(pk) - length(f[1]) + 1) == f[1]|'
# M11 - the reason of a skip is not printed.
dies reason-dropped claim_reason 's|print "      " ls\[i\]|;|'
# M12 - an empty list passes as "no list".
dies empty-list-passes claim_must_unusable 's/if (nmust == 0) {/if (0) {/'
# M13 - a list that cannot be read is treated as no list. Both rules are taken
# away at once: an unreadable file also reads as an empty one, so the empty-list
# rule alone would still hold the colour (the same redundancy as M1).
# The $ in the single quotes is meant for the program that receives the text, not for this shell.
# shellcheck disable=SC2016
dies unreadable-list-passes claim_must_unusable 's/if (nmust == 0) {/if (0) {/; s/^if \[ -n "\$must" \] \&\& \[ ! -r "\$must" \]; then/if false; then/'

# M14 - the output of a case kept under its NAME alone: the skip of one package
# prints the lines of a same-named case of another.
dies output-by-name claim_dup_output 's/said\[p, t\]/said[t]/g'
# M15 - the result of a case kept under its name alone, and the package no
# longer compared: a pass of the same name in another package stands in for the
# listed case that was skipped. Both edits at once, which is what "by name
# alone" means.
dies result-by-name claim_dup_must 's/res\[p "\\t" t\]/res["\\t" t]/; /if (pk != f\[1\]/d'

# M16 (d) - the same rule held against the REAL names of the user list: a listed
# case that skipped is not red when "not a pass" is read as "failed".
dies user-skip-is-a-pass claim_user_skip 's/if (res\[key\] != "pass")/if (res[key] == "fail")/'

# The next mutants do not edit the counter but the files it is fed: a copy of a
# list or of the workflow with one thing taken away must fail its check.
dies_file() { # <name> <file> <sed program> <check fn>
	local m=$work/mutf-$1
	cp "$2" "$m"
	sed -i "$3" "$m"
	if cmp -s "$2" "$m"; then
		echo "mutant $1: the edit changed nothing - the measurement would be worthless" >&2
		exit 1
	fi
	if "$4" "$m" >/dev/null 2>&1; then bad "mutant $1 SURVIVED $4 - the check does not hold the file"; else ok "mutant $1 died on $4"; fi
}
# M17, M18 (c) - a name that no case carries any more.
dies_file user-list-renamed "$userlist" 's/TestPruneLeavesWhatItCannotRead/TestPruneLeavesWhatItCannotReadX/' list_cases_exist
dies_file root-list-renamed "$rootlist" 's/TestAttackContainerEscape/TestAttackContainerEscapeX/' list_cases_exist
# M19-M23 (a) - the workflow no longer hands over the list: the counting step
# without its CD_MUST_RUN, the report in the summary without it, the count of the
# root job without its list, the step reading another list, and the run of the
# listed cases without -json (its stream would carry no package).
# The $ in the single quotes is meant for the program that receives the text, not for this shell.
# shellcheck disable=SC2016
dies_file user-step-without-list "$wf" 's/CD_MUST_RUN=\$list //' lists_in_workflow
dies_file user-report-without-list "$wf" '/ci-count.sh.*Muss-Faelle.*2>&1/s/CD_MUST_RUN=tools\/ci-must-run-user.txt //' lists_in_workflow
dies_file root-step-without-list "$wf" 's/CD_MUST_RUN=tools\/ci-must-run-root.txt //' lists_in_workflow
dies_file user-step-reads-another-list "$wf" 's/list=tools\/ci-must-run-user.txt/list=tools\/ci-must-run-root.txt/' lists_in_workflow
dies_file user-run-without-json "$wf" 's/go test -count=1 -json -run/go test -count=1 -run/' lists_in_workflow

# The control: a local name inside the awk program, renamed everywhere it
# occurs. It changes nothing the script decides, so it MUST live. If it dies,
# this harness is reacting to the act of editing rather than to the change, and
# every mutant above means nothing.
# The name is "pkgnone", and that it appears only as CODE is the whole reason
# it was picked. Measured while writing this: renaming "ran" instead KILLED the
# control, because "ran" also stands inside the printed line "(%d cases ran)",
# so the rename changed the OUTPUT and the claims grep for that output. A
# control that dies is first a question about the measurement and only then
# about the code - that one was the harness's fault, and the harness was what
# was wrong.
ctl=$(mutate control-rename 's/\bpkgnone\b/pkg_without_tests/g')
ctl_ok=1
for c in claim_green claim_red claim_nothing claim_must_ok claim_must_skip; do
	$c "$ctl" || ctl_ok=0
done
if [ "$ctl_ok" = 1 ]; then
	ok "control mutation (renamed local) lived on all its claims"
else
	bad "control mutation DIED - this run is worthless, and that is not a finding about the code"
	sed 's/^/       | /' "$work/out"
fi

# The control for the mutants of the files: a comment added to a list and to the
# workflow changes nothing they say, so both checks MUST still pass.
cp "$userlist" "$work/user-ctl.txt"
echo "# a comment" >>"$work/user-ctl.txt"
cp "$wf" "$work/wf-ctl.yml"
echo "# a comment" >>"$work/wf-ctl.yml"
if list_cases_exist "$work/user-ctl.txt" >/dev/null && lists_in_workflow "$work/wf-ctl.yml"; then
	ok "control mutation (a comment in a list and in the workflow) lived"
else
	bad "control mutation of a list or of the workflow DIED - the checks react to the act of editing"
fi

echo
if [ "$fails" != 0 ]; then
	echo "ci-count-test: $fails failed - see the lines marked BAD above"
	exit 1
fi
# The proof is this printed line, never the exit code alone.
echo "ci-count-test: ok (16 claims, 8 halves, 23 mutants dead, 2 controls alive)"
