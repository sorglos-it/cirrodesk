#!/usr/bin/env bash
# Runs the fuzz targets of this repo for a few seconds each - as a FALLBACK
# CHECK, not as a search.
#
# What a fuzz number is worth is measured in Z:\GitHub\claude-md\messen.md: the
# same code did between 15 and 637474 runs per 30 seconds in the same hour, so
# the number says more about the machine than about the code. That is why this
# script does not report a number of execs as a result. What it reports is: how
# many targets were fuzzed, and whether one of them fell over.
#
# WHAT A RED TARGET LEAVES BEHIND, because a finding that cannot be read again
# is lost with the runner. Measured 06.12.2026 on main (job 146304312972,
# FuzzUnpack in classes/backup): the log held "To re-run: go test
# -run=FuzzUnpack/9a8f218791c06f63", "FAIL" and the package line - the last
# five lines of the output, which is all this script printed - and neither the
# message of the failure nor the input, which Go had written into the checkout
# of a runner that was thrown away. Now, for a target that went red:
#   - its WHOLE output goes to fuzz-funde/<package>__<target>.log, and the log
#     shows at most about 64 KiB of it (head and tail, marked as cut), so a dump
#     of goroutines cannot blow up the log of the job;
#   - the input Go wrote is found with git, as an untracked file under
#     <package>/testdata/fuzz/<target>/ (never by a time stamp), named in the
#     log, printed there when it is small (4 KiB), and copied to fuzz-funde/
#     with the same relative path.
# The workflow uploads fuzz-funde/ when the job is red. Go writes the input to
# testdata/fuzz/<target>/<hash>; it never wrote to testdata/corpus, and the line
# that looked for that name (and so said nothing, ever) is gone.
#
# CD_FUZZ_LIST names a file of lines "<package dir> <FuzzName>" and replaces the
# search of the tracked files, so that tools/ci-fuzz-test.sh can run this script
# on a small module with a target that is red on purpose. Only then the lower
# bounds on the number of test files and targets are off, and the script says so
# at the top of its output. The workflow never sets it (the test holds it to
# that).
#
# -fuzzminimizetime 0: a found input otherwise spends up to 60 s being minimized
# and eats the whole budget of the shard.
set -euo pipefail
cd "$(dirname "$0")/.."

fuzztime=${FUZZTIME:-5}
shard=${SHARD:-0}
shards=${SHARDS:-4}
funde=fuzz-funde
# What of one red target goes into the log of the job, and the size up to which
# a found input is printed there as text.
logmax=65536
inputmax=4096
export GOFLAGS="${GOFLAGS:+$GOFLAGS }-buildvcs=false"

git() { command git -c safe.directory="$PWD" "$@"; }

if [ -n "${CD_FUZZ_LIST:-}" ]; then
	echo "SELBSTTEST: Liste aus CD_FUZZ_LIST ($CD_FUZZ_LIST) - the bounds on the number of files and targets are off"
	targets=$(sort -u "$CD_FUZZ_LIST")
	total=$(printf '%s\n' "$targets" | grep -c . || true)
	[ "$total" -ge 1 ] || { echo "ci-fuzz: CD_FUZZ_LIST names no target" >&2; exit 1; }
else
	# The list of targets is read from the tracked files, so a tree that lost
	# files cannot silently shrink the list.
	files=$(git ls-files '*_test.go' ':!:vendor/*')
	nfiles=$(printf '%s\n' "$files" | grep -c . || true)
	[ "$nfiles" -ge 50 ] || { echo "ci-fuzz: git ls-files named only $nfiles test files - that is a failed listing" >&2; exit 1; }

	# "<package dir> <FuzzName>", sorted so the split into shards is the same on
	# every run and every shard covers the same targets each time.
	targets=$(printf '%s\n' "$files" | while read -r f; do
		[ -n "$f" ] || continue
		sed -n 's/^func \(Fuzz[A-Za-z0-9_]*\)(.*/\1/p' "$f" | while read -r name; do
			echo "$(dirname "$f") $name"
		done
	done | sort -u)

	total=$(printf '%s\n' "$targets" | grep -c . || true)
	# Measured on main 18.10.2026: about 90 targets. A list far below that is a
	# broken list, not a repo that lost its fuzzing.
	[ "$total" -ge 40 ] || { echo "ci-fuzz: found only $total fuzz targets - the list failed" >&2; exit 1; }
fi

echo "ci-fuzz: $total targets, shard $shard of $shards, ${fuzztime}s each"

# report_red <dir> <name> <output>: keeps what a red target said and the input
# it found, and shows both in the log.
report_red() {
	local dir=$1 name=$2 out=$3 log size input
	mkdir -p "$funde"
	log="$funde/$(printf '%s' "$dir" | tr '/' '_')__$name.log"
	printf '%s\n' "$out" >"$log"
	size=$(wc -c <"$log")
	echo "ci-fuzz: $dir $name is RED; its whole output is in $log ($size bytes)"
	if [ "$size" -le "$logmax" ]; then
		printf '%s\n' "$out"
	else
		head -c $((logmax / 2)) "$log"
		printf '\n[gekuerzt / truncated: %s of %s bytes shown, ganz im Artefakt: %s]\n' "$logmax" "$size" "$log"
		tail -c $((logmax / 2)) "$log"
	fi
	# The input is a new file the tree did not have. git knows which ones those
	# are; a time stamp would also name what the build touched.
	git ls-files --others --exclude-standard -- "$dir/testdata/fuzz/$name/*" | while read -r input; do
		[ -n "$input" ] || continue
		mkdir -p "$funde/$(dirname "$input")"
		cp -- "$input" "$funde/$input"
		size=$(wc -c <"$input")
		echo "ci-fuzz: new input $input ($size bytes), copied to $funde/$input"
		if [ "$size" -le "$inputmax" ]; then
			echo "ci-fuzz: ---- $input ----"
			cat -- "$input"
			echo "ci-fuzz: ---- end of $input ----"
		fi
	done
}

i=0
ran=0
bad=0
while read -r dir name; do
	[ -n "${name:-}" ] || continue
	if [ $((i % shards)) -eq "$shard" ]; then
		echo "--- $dir $name"
		rc=0
		if [ "$fuzztime" = "0" ]; then
			# Seeds only: the corpus under testdata/fuzz plus every f.Add.
			out=$(go test -count=1 -run "^${name}\$" "./$dir" 2>&1) || rc=$?
		else
			out=$(go test -count=1 -run '^$' -fuzz "^${name}\$" \
				-fuzztime "${fuzztime}s" -fuzzminimizetime 0 "./$dir" 2>&1) || rc=$?
		fi
		if [ "$rc" -ne 0 ]; then
			bad=$((bad + 1))
			report_red "$dir" "$name" "$out"
		else
			printf '%s\n' "$out" | tail -5
		fi
		ran=$((ran + 1))
	fi
	i=$((i + 1))
done <<EOF
$targets
EOF

echo "ci-fuzz: $ran targets fuzzed in this shard, $bad red"
# A shard that fuzzed nothing is not a green shard.
[ "$ran" -gt 0 ] || { echo "ci-fuzz: not one target ran in this shard" >&2; exit 1; }
[ "$bad" -eq 0 ] || exit 1
echo "ci-fuzz: ok"
