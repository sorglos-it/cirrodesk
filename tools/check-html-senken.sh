#!/usr/bin/env bash
# Forbids the places where text turns into HTML or code in the web interface.
#
# WHY THIS EXISTS: CLAUDE.md says "Nothing that comes from outside is inserted
# as HTML (textContent, never innerHTML)", and until now nothing held it. The
# only mention of the rule in the tree was a comment in frame-boot.js ("Everywhere
# else the rule is absolute"). Three mutants that put innerHTML into the log
# columns of the backup and store apps (KW2, PR 354) stayed green because the
# grammar of the tests made them look the same as the original.
#
# WHAT IT LOOKS AT: every tracked .js .mjs .php .html .htm .svg file under
# apps/web except apps/web/tests, the vendored code in public/assets/vendor
# included. No file is exempt as a whole.
#
# WHAT IT LOOKS FOR (one extended regular expression, the list is $patterns):
# innerHTML, outerHTML, insertAdjacentHTML, document.write (and writeln),
# document.open(, createContextualFragment, DOMParser, srcdoc, setHTML (and
# setHTMLUnsafe), parseHTMLUnsafe, execCommand insertHTML, eval(, new Function,
# setTimeout/setInterval with a string as first argument, setAttribute("on...")
# and javascript: . Each one had 0 hits in code on main fbbb6280 except the
# four lines of the list of exceptions.
#
# COMMENTS: a line whose first characters are //, /* or * does not count. A
# comment at the END of a code line does count (a false red is better than a
# hidden green), and so does a comment in PHP or HTML that names a sink. There
# is no # filter: in JavaScript # starts a private field.
#
# THE EXCEPTIONS are tools/html-senken-erlaubt.txt: "<file> TAB <the line, trimmed>
# TAB <how often>". They are compared as fixed strings, never as patterns, and
# not by line number. A hit that is not listed is red, a listed line that
# appears more or less often than listed is red (a second document.write with
# the same text is a second window to write into), and a listed line that does
# not appear at all is red too ("stale"), so the list cannot grow or rot
# without a diff in it. CR at the end of a line is dropped in the sources and in
# the list, so a Windows checkout with CRLF is judged like the Linux one.
#
# THE LIMIT, on purpose: this is a pattern over text. A name built at run time
# (el["inner" + "HTML"]) is invisible to it. It holds the rule against the
# slip, not against a determined author.
#
# tools/check-html-senken-test.sh proves it against mutants.
set -euo pipefail
cd "$(dirname "$0")/.."

git() { command git -c safe.directory="$PWD" "$@"; }

allow=tools/html-senken-erlaubt.txt
# A list that cannot be read, or lists nothing, would turn the whole check into
# "no exceptions at all" or into a pass: it is a broken check.
[ -r "$allow" ] || { echo "check-html-senken: $allow cannot be read" >&2; exit 2; }
grep -qvE '^[[:space:]]*(#|$)' "$allow" || { echo "check-html-senken: $allow lists no line" >&2; exit 2; }

patterns=(
	'innerHTML'
	'outerHTML'
	'insertAdjacentHTML'
	'document\.write'
	'document\.open[[:space:]]*\('
	'createContextualFragment'
	'DOMParser'
	'srcdoc'
	'setHTML'
	'parseHTMLUnsafe'
	'insertHTML'
	'\beval[[:space:]]*\('
	'\bnew[[:space:]]+Function\b'
	$'set(Timeout|Interval)[[:space:]]*\\([[:space:]]*["\'`]'
	$'setAttribute[[:space:]]*\\([[:space:]]*["\']on'
	'javascript:'
)
re=$(printf '%s|' "${patterns[@]}")
re=${re%|}

mapfile -t files < <(git ls-files apps/web | grep -E '\.(js|mjs|php|html|htm|svg)$' | grep -v '^apps/web/tests/' || true)
# A listing that comes back nearly empty is a failed listing, not a clean tree
# (63 on main fbbb6280).
[ "${#files[@]}" -ge 40 ] || { echo "check-html-senken: only ${#files[@]} files listed - that is a failed listing" >&2; exit 2; }

rc=0
hits=$(grep -nHE -e "$re" -- "${files[@]}") || rc=$?
[ "$rc" -le 1 ] || { echo "check-html-senken: grep failed (exit $rc)" >&2; exit 2; }

# file TAB line TAB trimmed content, comment lines removed, then compared with
# the list as fixed strings.
result=$(
	printf '%s\n' "$hits" | sed -E 's/\r$//; s/^([^:]+):([0-9]+):/\1\t\2\t/' |
		awk -F'\t' -v allow="$allow" '
		function trim(s) { sub(/^[ \t]+/, "", s); sub(/[ \t]+$/, "", s); return s }
		BEGIN {
			while ((getline line < allow) > 0) {
				sub(/\r$/, "", line)
				if (line ~ /^[ \t]*(#|$)/) continue
				n = split(line, p, "\t")
				if (n < 2 || n > 3) { printf "check-html-senken: %s: a line is not \"file TAB line TAB count\": %s\n", allow, line; bad = 1; continue }
				k = p[1] SUBSEP trim(p[2])
				want[k] = (n == 3 ? p[3] + 0 : 1)
				order[++no] = k
			}
		}
		NF >= 3 {
			c = $3
			for (i = 4; i <= NF; i++) c = c "\t" $i
			c = trim(c)
			if (c ~ /^(\/\/|\/\*|\*)/) next
			k = $1 SUBSEP c
			seen[k]++
			where[k] = where[k] "  " $1 ":" $2 ": " c "\n"
			total++
		}
		END {
			for (k in seen) {
				if (!(k in want)) { printf "NOT ALLOWED (%d x):\n%s", seen[k], where[k]; bad = 1 }
				else if (seen[k] != want[k]) { printf "COUNT DIFFERS, %d found, %d listed:\n%s", seen[k], want[k], where[k]; bad = 1 }
				else allowed += seen[k]
			}
			for (i = 1; i <= no; i++) {
				k = order[i]
				if (!(k in seen)) { split(k, q, SUBSEP); printf "STALE exception, the line is gone: %s: %s\n", q[1], q[2]; bad = 1 }
			}
			printf "SUMMARY %d %d %d\n", total + 0, allowed + 0, bad + 0
		}'
)
summary=$(printf '%s\n' "$result" | sed -n 's/^SUMMARY //p')
printf '%s\n' "$result" | grep -v '^SUMMARY ' || true
read -r total allowed bad <<<"$summary"
if [ "$bad" != 0 ]; then
	echo "check-html-senken: RED - see the lines above. The rule is textContent, never HTML (CLAUDE.md)." >&2
	exit 1
fi
# The proof is this printed line, never the exit code alone.
echo "check-html-senken: ok (${#files[@]} files, $total hits, all $allowed in the list of exceptions)"
