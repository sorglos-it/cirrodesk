#!/usr/bin/env bash
# Proves tools/check-html-senken.sh against what it is there to catch, and then
# proves the claims themselves by breaking the checker.
#
# WHY: a check that is green on the real tree says nothing - an empty pattern
# list is green too. So every claim runs on a copy of the tree that was made red
# (or green) on purpose, and then the checker script itself is mutated: each
# mutant must make at least one claim fail, or the claims do not hold the part
# that was broken.
#
# Everything happens in a mktemp directory, a git repository built from the
# tracked files of apps/web (the checker lists files with git ls-files). The
# real tree is never touched. Run by the check job in .github/workflows/linux.yml;
# tools/check.sh runs the check itself, not this proof.
#
# The claims hold single-quoted shell with $ in it on purpose: they run in a
# child shell inside the copy, not here.
# shellcheck disable=SC2016
set -euo pipefail
cd "$(dirname "$0")/.."
real=$PWD
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

git() { command git -c safe.directory="$PWD" "$@"; }

for f in tools/check-html-senken.sh tools/html-senken-erlaubt.txt; do
	[ -r "$f" ] || { echo "html-senken-test: $f is missing" >&2; exit 1; }
done

# One base tree, copied for every claim. tests/ is left out here and put back
# by the one claim that needs it.
base=$work/base
mkdir -p "$base/tools"
git ls-files -z apps/web | grep -zv '^apps/web/tests/' | tar --null -T - -cf - | tar -xf - -C "$base"
cp tools/html-senken-erlaubt.txt "$base/tools/"
(cd "$base" && git init -q && git config core.autocrlf false && cp "$real/tools/check-html-senken.sh" tools/ && git add -A)

script=$real/tools/check-html-senken.sh # the one under test; a mutant swaps it
quick=0                                 # 1: a mutant run stops at its first failure
quiet=0                                 # 1: no line per claim, no output of a failing one
bad=0
n=0                                     # claims run in this suite
seq=0                                   # copies made in all suites, so no two share a directory

D=apps/web/public/assets/js/shell
# A <file> <line>: a line of its own, whatever the file ended with
A() { printf '\n%s\n' "$2" >>"$1"; }
export -f A
export D

# claim <name> <exit code> <extended regex the output must match> <setup>
# The setup is shell run inside a fresh copy of the tree, before the checker.
claim() {
	local name=$1 want=$2 pat=$3 setup=$4 t out line rc=0
	if [ "$quick" = 1 ] && [ "$bad" -gt 0 ]; then return 0; fi
	n=$((n + 1))
	seq=$((seq + 1))
	t=$work/c$seq
	cp -a "$base" "$t"
	cp "$script" "$t/tools/check-html-senken.sh"
	if ! (cd "$t" && bash -ec "$setup") >/dev/null 2>&1; then
		[ "$quiet" = 1 ] || echo "FAIL $name: the setup itself failed" >&2
		bad=$((bad + 1))
		return 0
	fi
	out=$(bash "$t/tools/check-html-senken.sh" 2>&1) || rc=$?
	rm -rf "$t"
	if [ "$rc" != "$want" ] || ! grep -Eq -e "$pat" <<<"$out"; then
		if [ "$quiet" != 1 ]; then
			echo "FAIL $name: exit $rc (wanted $want), output:" >&2
			while IFS= read -r line; do echo "    $line"; done <<<"$out" >&2
		fi
		bad=$((bad + 1))
		return 0
	fi
	[ "$quiet" = 1 ] || echo "ok   $name"
}

# What each pattern is for, in the order of $patterns in the checker: one line
# of code that must be red. setInterval shares its pattern with setTimeout and
# has its own claim below.
samples=(
	'innerHTML|el.innerHTML = x;'
	'outerHTML|el.outerHTML = x;'
	'insertAdjacentHTML|el.insertAdjacentHTML("beforeend", x);'
	'document.write|document.writeln(x);'
	'document.open|document.open ();'
	'createContextualFragment|range.createContextualFragment(x);'
	'DOMParser|new DOMParser();'
	'srcdoc|frame.srcdoc = x;'
	'setHTML|el.setHTMLUnsafe(x);'
	'parseHTMLUnsafe|Document.parseHTMLUnsafe(x);'
	'insertHTML|document.execCommand("insertHTML", false, x);'
	'eval|eval (x);'
	'new Function|const f = new Function("a", x);'
	'setTimeout with a string|setTimeout("go()", 5);'
	"setAttribute on...|el.setAttribute('onclick', x);"
	'javascript:|a.href = "javascript:go()";'
)
# These look close and are fine: other names that contain the letters, and the
# function forms of setTimeout and setAttribute.
fine=(
	'const r = retrieval(x);'
	'const e = evaluate(x);'
	'const f = new Functional(x);'
	'setTimeout(go, 5);'
	'setInterval(() => go(), 5);'
	'el.setAttribute("class", x);'
	'el.setAttribute("data-on", x);'
	'document.opened(x);'
	'el.textContent = x;'
)

suite() {
	local s name line

	# The real tree is green, with the four lines of the list.
	claim 'real tree is green' 0 'ok \(63 files, 4 hits, all 4 in the list' ':'

	# A hit anywhere is red, in every kind of file, vendored code included.
	claim 'innerHTML in a js file' 1 'NOT ALLOWED' 'A $D/main.js "el.innerHTML = x;"'
	claim 'innerHTML in a php file' 1 'NOT ALLOWED' 'A apps/web/classes/Page.php "\$e->innerHTML = 1;"'
	claim 'srcdoc in an html file' 1 'NOT ALLOWED' 'A apps/web/assets/apps/terminal/index.html "<iframe srcdoc=x></iframe>"'
	claim 'hit in vendored code' 1 'NOT ALLOWED' 'A apps/web/public/assets/vendor/noble-hashes/utils.js "eval(x);"'
	claim 'a new vendored file' 1 'NOT ALLOWED' 'echo "el.innerHTML = x;" >apps/web/public/assets/vendor/new.js; git add -A'
	claim 'innerHTML in place of a textContent' 1 'NOT ALLOWED' 'sed -i "s/e\.textContent = String(txt)/e.innerHTML = String(txt)/" $D/dom.js; grep -q "e.innerHTML = String(txt)" $D/dom.js'
	claim 'a hit with a comment after it' 1 'NOT ALLOWED' 'A $D/main.js "el.innerHTML = a * b; // note"'
	claim 'a hit with a block comment after it' 1 'NOT ALLOWED' 'A $D/main.js "el.innerHTML = a; /* note */"'
	SAMPLE='setInterval( `go()`, 5);' claim 'pattern: setInterval with a template string' 1 'NOT ALLOWED' 'A $D/main.js "$SAMPLE"'

	# Every pattern bites, every near miss stays green.
	for s in "${samples[@]}"; do
		name=${s%%|*}
		line=${s#*|}
		SAMPLE=$line claim "pattern: $name" 1 'NOT ALLOWED' 'A $D/main.js "$SAMPLE"'
	done
	for line in "${fine[@]}"; do
		SAMPLE=$line claim "near miss: $line" 0 'ok \(' 'A $D/main.js "$SAMPLE"'
	done

	# The list: exact counts, no line numbers, no regular expressions.
	claim 'a second identical document.write' 1 'COUNT DIFFERS, 2 found, 1 listed' 'A $D/frame-boot.js "    document.write(m.html);"'
	claim 'a second different document.write' 1 'NOT ALLOWED' 'A $D/frame-boot.js "document.write(other);"'
	claim 'a second document.open' 1 'COUNT DIFFERS, 2 found, 1 listed' 'A $D/frame-boot.js "document.open();"'
	claim 'a DOMParser in a third file' 1 'NOT ALLOWED' 'A $D/main.js "const d = new DOMParser();"'
	claim 'the same line as an exception, in another file' 1 'NOT ALLOWED' 'A $D/main.js "document.write(m.html);"'
	claim 'a line moved is still green' 0 'ok \(63 files, 4 hits, all 4' '{ printf "\n\n\n"; cat $D/frame-boot.js; } >x && mv x $D/frame-boot.js'
	claim 'an exception removed from the list' 1 'NOT ALLOWED' 'grep -v "document.open();" tools/html-senken-erlaubt.txt >x && mv x tools/html-senken-erlaubt.txt'
	claim 'a listed line that is gone is stale' 1 'STALE exception, the line is gone' 'grep -v "^[[:space:]]*document.open();" $D/frame-boot.js >x && mv x $D/frame-boot.js'
	claim 'a changed line, its entry kept: stale' 1 'STALE exception' 'sed -i "s/document.open();/document.open( );/" $D/frame-boot.js'
	claim 'a changed line, its entry kept: not allowed' 1 'NOT ALLOWED' 'sed -i "s/document.open();/document.open( );/" $D/frame-boot.js'
	claim 'a count of 2 listed for one line' 1 'COUNT DIFFERS, 1 found, 2 listed' 'sed -i "s/^\(.*document.open();\t\)1\$/\12/" tools/html-senken-erlaubt.txt; grep -q "document.open();.2" tools/html-senken-erlaubt.txt'

	# Comments do not count, a code line does.
	claim 'a // comment' 0 'ok \(' 'A $D/main.js "// the rule: no innerHTML here"'
	claim 'an indented // comment' 0 'ok \(' 'A $D/main.js "    // eval(x) is out"'
	claim 'a /* comment' 0 'ok \(' 'A $D/main.js "/* document.write is out */"'
	claim 'a * comment line' 0 'ok \(' 'printf "\n/*\n * innerHTML is out\n */\n" >>$D/main.js'
	claim 'a commented-out exception stays one' 0 'ok \(63 files, 4 hits, all 4' 'A $D/frame-boot.js "// document.write(m.html);"'

	# tests/ is outside the rule.
	claim 'tests/ is not looked at' 0 'ok \(63 files' 'mkdir -p apps/web/tests && echo "el.innerHTML = x;" >apps/web/tests/a.js; git add -A'

	# Windows checkouts: CR at the end of a line, in the sources and in the list.
	claim 'sources and list with CRLF' 0 'ok \(63 files, 4 hits, all 4' 'for f in $(git ls-files apps/web) tools/html-senken-erlaubt.txt; do sed -i "s/\$/\r/" "$f"; done'
	claim 'list lines without a count, CRLF' 0 'ok \(63 files, 4 hits, all 4' 'grep -v "^#" tools/html-senken-erlaubt.txt | sed "s/\t1\$//; s/\$/\r/" >x && { echo "# list"; cat x; } >tools/html-senken-erlaubt.txt'
	claim 'a hit in a CRLF file is still red' 1 'NOT ALLOWED' 'sed -i "s/\$/\r/" $D/main.js; printf "el.innerHTML = x;\r\n" >>$D/main.js'

	# A broken check is exit 2, never green and never a plain red.
	claim 'the list is missing' 2 'cannot be read' 'rm tools/html-senken-erlaubt.txt'
	claim 'the list is a directory' 2 'tools/html-senken-erlaubt.txt' 'rm tools/html-senken-erlaubt.txt; mkdir tools/html-senken-erlaubt.txt'
	claim 'the list holds only comments' 2 'lists no line' 'echo "# nothing" >tools/html-senken-erlaubt.txt'
	claim 'a list line with four fields' 1 'is not "file TAB line TAB count"' 'printf "a\tb\t1\textra\n" >>tools/html-senken-erlaubt.txt'
	claim 'a failed listing: too few files' 2 'a failed listing' 'git rm -q -r --cached apps/web/public/assets/js/contracts apps/web/public/assets/js/net apps/web/public/assets/js/apps apps/web/public/assets/js/auth apps/web/public/assets/vendor'
	claim 'a listed file that cannot be read' 2 'grep failed' 'rm apps/web/classes/Page.php'
}

echo "== claims on the real script"
suite
[ "$bad" = 0 ] || { echo "html-senken-test: $bad of $n claims failed on the real script" >&2; exit 1; }
echo "html-senken-test: $n claims hold on the real script"

# --- the mutants -----------------------------------------------------------
# A mutant is the checker with one thing broken. Each must lose a claim. A sed
# that changed nothing proves nothing, so the copy is compared first.
quiet=1
quick=1
mutants=0
mutate() { # <name> <sed -E expression>
	local name=$1 expr=$2 m=$work/mutant.sh
	sed -E "$expr" "$real/tools/check-html-senken.sh" >"$m"
	if cmp -s "$m" "$real/tools/check-html-senken.sh"; then
		echo "FAIL mutant $name: the sed did not change the script" >&2
		exit 1
	fi
	script=$m
	bad=0
	n=0
	suite
	mutants=$((mutants + 1))
	if [ "$bad" = 0 ]; then
		echo "FAIL mutant $name: lives, no claim noticed it" >&2
		exit 1
	fi
	echo "dead mutant: $name"
}

mutate 'comment filter removed' '/c ~ \/\^\(/d'
mutate 'comment filter too wide' 's/c ~ \/\^\(/c ~ \/(/'
mutate 'count not compared' '/seen\[k\] != want\[k\]/d'
mutate 'vendored code left out' "s#grep -v '\\^apps/web/tests/'#grep -vE '^apps/web/(tests|public/assets/vendor)/'#"
mutate 'file floor removed' 's/-ge 40/-ge 0/'
mutate 'stale exceptions not checked' '/if \(!\(k in seen\)\)/d'
# Git for Windows' bash drops a CR inside $( ) and its awk reads a CRLF file as
# text, so there no CR reaches the checker and these two mutants cannot be told
# from the script. They are skipped there, on purpose and said so; Linux (CI)
# and WSL run them.
case $(uname -s) in
MINGW* | MSYS* | CYGWIN*) echo "skipped mutants: CR in the sources kept, CR in the list kept (CR is dropped by this bash and awk; they run on Linux)" ;;
*)
	mutate 'CR in the sources kept' 's#s/[\]r[$]//; ##'
	mutate 'CR in the list kept' '/sub\(\/[\]r[$]\/, "", line\)/d'
	;;
esac
mutate 'unlisted hit allowed' 's/if \(!\(k in want\)\) \{ printf [^}]*\}/if (!(k in want)) { allowed += seen[k] }/'
mutate 'empty list accepted' '/lists no line/d'
mutate 'grep failure ignored' '/grep failed/d'
mutate 'bad list line ignored' 's/bad = 1; continue \}/continue }/'
mutate 'red result ignored' 's/if \[ "\$bad" != 0 \]/if false/'

# A mutant per pattern: with its pattern gone the one claim for it must fail.
# This is what keeps the list from being shortened by a "tidy-up".
first=$(grep -n '^patterns=(' "$real/tools/check-html-senken.sh" | cut -d: -f1)
last=$(awk -v f="$first" 'NR > f && /^\)/ { print NR; exit }' "$real/tools/check-html-senken.sh")
[ $((last - first - 1)) -eq "${#samples[@]}" ] || { echo "html-senken-test: $((last - first - 1)) patterns but ${#samples[@]} samples - every pattern needs one" >&2; exit 1; }

echo "html-senken-test: $mutants mutants of the script died; ${#samples[@]} pattern mutants follow"
quick=0
i=0
for s in "${samples[@]}"; do
	name=${s%%|*}
	line=${s#*|}
	i=$((i + 1))
	m=$work/pmutant.sh
	# By line number, so no pattern text has to be quoted for sed.
	sed "$((first + i))d" "$real/tools/check-html-senken.sh" >"$m"
	if cmp -s "$m" "$real/tools/check-html-senken.sh"; then echo "FAIL pattern mutant $name: nothing removed" >&2; exit 1; fi
	script=$m
	bad=0
	n=0
	SAMPLE=$line claim "pattern: $name" 1 'NOT ALLOWED' 'A $D/main.js "$SAMPLE"'
	[ "$bad" -gt 0 ] || { echo "FAIL pattern mutant $name: lives, the pattern can go and no claim notices" >&2; exit 1; }
done
echo "html-senken-test: all ${#samples[@]} pattern mutants died"

# A control: a change that must not matter (a word in the header comment) leaves
# every claim green, so the dead mutants above died of their damage and not of
# this harness.
script=$work/control.sh
sed 's/^# tools\/check-html-senken-test.sh proves it against mutants\./# the proof lives in the test script./' "$real/tools/check-html-senken.sh" >"$script"
if cmp -s "$script" "$real/tools/check-html-senken.sh"; then echo "FAIL control: the sed did not change the script" >&2; exit 1; fi
bad=0
n=0
quick=0
suite
[ "$bad" = 0 ] || { echo "FAIL control mutant: a comment change broke $bad claims" >&2; exit 1; }
echo "html-senken-test: ok ($n claims, $mutants script mutants, ${#samples[@]} pattern mutants, control green)"
