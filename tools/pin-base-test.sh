#!/usr/bin/env bash
# Checks tools/pin-base.sh without a network: CD_PIN_FILE moves the tool to
# another Containerfile, and without it the tool works on the terminal app's
# Containerfile exactly as before. A stub curl plays the registry: a token, a
# manifest naming both architectures and the digest header of that very body.
#
# Run: bash tools/pin-base-test.sh
set -euo pipefail

here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
script=$here/pin-base.sh
real=$here/../apps/server-controller/templates/terminal/Containerfile
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT

fail=0
ok() { echo "  ok    $1"; }
bad() { echo "  FAIL  $1"; fail=1; }

# The stub registry. -D <file> -o <file> is the manifest call, anything else the
# token call, exactly as pin-base.sh makes them.
mkdir -p "$work/bin"
cat >"$work/bin/curl" <<'EOF'
#!/usr/bin/env bash
head= out=
while [ $# -gt 0 ]; do
	case $1 in
	-D) head=$2; shift ;;
	-o) out=$2; shift ;;
	esac
	shift
done
if [ -z "$head" ]; then
	printf '{"token":"stub"}'
	exit 0
fi
printf '{"manifests":[{"platform":{"architecture":"amd64"}},{"platform":{"architecture":"arm64"}}],"tag":"%s"}' "${CD_STUB_TAG:-a}" >"$out"
printf 'HTTP/2 200\r\nDocker-Content-Digest: sha256:%s\r\n' "$(sha256sum "$out" | cut -d' ' -f1)" >"$head"
EOF
chmod +x "$work/bin/curl"
export PATH="$work/bin:$PATH"

# The digest the stub serves, so a file can be made to hold exactly it or not.
printf 'FROM docker.io/library/x:y@sha256:%064d\n' 0 >"$work/prime"
CD_STUB_TAG=a CD_PIN_FILE="$work/prime" bash "$script" >"$work/measure.txt" 2>&1 || true
cur=$(sed -n 's/^pin-base: measured \(sha256:[0-9a-f]*\) .*/\1/p' "$work/measure.txt")
[ -n "$cur" ] || { echo "the stub registry gave no digest"; cat "$work/measure.txt"; exit 1; }
old=sha256:$(printf 'old' | sha256sum | cut -d' ' -f1)

# run <name> <want rc> <env...> -- <args...>: runs the script, keeps the output.
run() {
	local name=$1 want=$2 got=0
	shift 2
	local envs=()
	while [ "$1" != -- ]; do envs+=("$1"); shift; done
	shift
	env "${envs[@]}" bash "$script" "$@" >"$work/out" 2>&1 || got=$?
	if [ "$got" = "$want" ]; then ok "$name (exit $got)"; else bad "$name: exit $got, want $want"; sed 's/^/        /' "$work/out"; fi
}

before=$(sha256sum "$real" | cut -d' ' -f1)

# 1. Without CD_PIN_FILE the tool reads the terminal's Containerfile.
run "default: reads the terminal Containerfile" 0 CD_STUB_TAG=a --
if grep -q "^pin-base: in the file: $(sed -n 's/^FROM //p' "$real" | sed 's/[][\.*^$/]/\\&/g' | sed 's/^/FROM /')\$" "$work/out"; then
	ok "default: the line shown is the terminal's FROM line"
else
	bad "default: the line shown is not the terminal's FROM line"
	sed 's/^/        /' "$work/out"
fi

# 2. With CD_PIN_FILE it reads that file.
printf 'FROM docker.io/library/mariadb:11.8@%s\n' "$old" >"$work/other"
run "CD_PIN_FILE: reads the other file" 0 CD_STUB_TAG=a CD_PIN_FILE="$work/other" CD_BASE_REPO=library/mariadb CD_BASE_TAG=11.8 --
if grep -q "in the file: FROM docker.io/library/mariadb:11.8@$old\$" "$work/out"; then
	ok "CD_PIN_FILE: the line shown is that file's"
else
	bad "CD_PIN_FILE: the line shown is not that file's"
	sed 's/^/        /' "$work/out"
fi

# 3. --verify: a moved tag is 2, a current pin is 0, both on the other file.
run "CD_PIN_FILE --verify: a stale pin is 2" 2 CD_STUB_TAG=a CD_PIN_FILE="$work/other" CD_BASE_REPO=library/mariadb CD_BASE_TAG=11.8 -- --verify
printf 'FROM docker.io/library/mariadb:11.8@%s\n' "$cur" >"$work/other"
run "CD_PIN_FILE --verify: a current pin is 0" 0 CD_STUB_TAG=a CD_PIN_FILE="$work/other" CD_BASE_REPO=library/mariadb CD_BASE_TAG=11.8 -- --verify

# 4. --write rewrites the other file and nothing else.
printf 'FROM docker.io/library/mariadb:11.8@%s\n' "$old" >"$work/other"
run "CD_PIN_FILE --write: succeeds" 0 CD_STUB_TAG=a CD_PIN_FILE="$work/other" CD_BASE_REPO=library/mariadb CD_BASE_TAG=11.8 -- --write
if [ "$(cat "$work/other")" = "FROM docker.io/library/mariadb:11.8@$cur" ]; then
	ok "CD_PIN_FILE --write: the other file holds the measured digest"
else
	bad "CD_PIN_FILE --write: the other file is $(cat "$work/other")"
fi
if [ "$(sha256sum "$real" | cut -d' ' -f1)" = "$before" ]; then
	ok "CD_PIN_FILE --write: the terminal's Containerfile is untouched"
else
	bad "CD_PIN_FILE --write: the terminal's Containerfile CHANGED"
fi

# 5. A file that is not there is a failure to measure, not a stale pin.
run "CD_PIN_FILE: a missing file is 1" 1 CD_STUB_TAG=a CD_PIN_FILE="$work/nothing" --
if grep -q "cannot read $work/nothing" "$work/out"; then
	ok "CD_PIN_FILE: and it names the file"
else
	bad "CD_PIN_FILE: it does not name the file"
	sed 's/^/        /' "$work/out"
fi

[ "$fail" = 0 ] || { echo "pin-base-test: red"; exit 1; }
echo "pin-base-test: ok"
