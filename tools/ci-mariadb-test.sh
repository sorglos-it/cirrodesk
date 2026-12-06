#!/usr/bin/env bash
# Checks tools/ci-mariadb.sh without a container engine: a fake docker writes
# down every call, a fake openssl answers the readiness probe and does the rest
# for real. What is measured is what the script puts on the command line of the
# engine, in files and in the certificate, not MariaDB (the job does that).
#
# Run: bash tools/ci-mariadb-test.sh   (Linux; needs openssl)
set -euo pipefail

here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
script=$here/ci-mariadb.sh
real_openssl=$(command -v openssl)
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT

fail=0
ok() { echo "  ok    $1"; }
bad() { echo "  FAIL  $1"; fail=1; }
# check <name> <command...>: a case that holds when the command succeeds.
check() {
	local name=$1
	shift
	if "$@" >/dev/null 2>&1; then ok "$name"; else bad "$name"; fi
}
not() { ! "$@"; }

mkdir -p "$work/bin"
log=$work/docker.log
cat >"$work/bin/docker" <<EOF
#!/usr/bin/env bash
printf '%s\n' "\$*" >>"$log"
if [ "\${1:-}" = exec ]; then cat >"$work/exec.stdin"; fi
if [ "\${1:-}" = logs ]; then echo "fake log line"; fi
exit 0
EOF
# The readiness probe is the one openssl call that needs a server.
cat >"$work/bin/openssl" <<EOF
#!/usr/bin/env bash
if [ "\${1:-}" = s_client ]; then exit \${FAKE_NOT_READY:-0}; fi
exec "$real_openssl" "\$@"
EOF
chmod +x "$work/bin/docker" "$work/bin/openssl"
export PATH="$work/bin:$PATH"

run_dir=$work/run
export CD_MARIADB_DIR=$run_dir CD_MARIADB_PORT=13306
containerfile=$here/ci-mariadb/Containerfile
unset CD_MARIADB_FILE

up() { bash "$script" up; }
down() { bash "$script" down; }

# 1. A normal run.
: >"$log"
check "up works with the pinned Containerfile" up
check "dbtest.env is mode 0600" test "$(stat -c %a "$run_dir/dbtest.env")" = 600
check "container.env is mode 0600" test "$(stat -c %a "$run_dir/container.env")" = 600
check "the CA key is mode 0600" test "$(stat -c %a "$run_dir/ca.key")" = 600
check "dbtest.env names the node and the CA file" \
	grep -q "^CD_DB_NODES=localhost:13306\$" "$run_dir/dbtest.env"
check "dbtest.env names the CA file" grep -q "^CD_DB_CA=$run_dir/tls/ca.crt\$" "$run_dir/dbtest.env"

# 2. The certificate is the one the client of the test needs.
tls=$run_dir/tls
check "the node certificate chains to the CA" openssl verify -CAfile "$tls/ca.crt" "$tls/node.crt"
check "the node certificate is for the host, as a DNS name" \
	bash -c "openssl x509 -in '$tls/node.crt' -noout -ext subjectAltName | grep -q 'DNS:localhost'"
named() { openssl x509 -in "$tls/node.crt" -noout -checkhost "$1" 2>/dev/null; }
check "and it says it matches localhost" bash -c "$(declare -f named); tls='$tls'; named localhost | grep -q 'does match certificate'"
check "and it says it does NOT match another name" \
	bash -c "$(declare -f named); tls='$tls'; named db-2.example.org | grep -q 'does NOT match certificate'"
check "the CA is a CA and the node is not" \
	bash -c "openssl x509 -in '$tls/ca.crt' -noout -ext basicConstraints | grep -q 'CA:TRUE' &&
		openssl x509 -in '$tls/node.crt' -noout -ext basicConstraints | grep -q 'CA:FALSE'"

# 3. No secret on any command line of the engine.
cd_pass=$(sed -n 's/^CD_DB_PASSWORD=//p' "$run_dir/dbtest.env")
mig_pass=$(sed -n 's/^CD_DB_MIGRATE_PASSWORD=//p' "$run_dir/dbtest.env")
root_pass=$(sed -n 's/^MARIADB_ROOT_PASSWORD=//p' "$run_dir/container.env")
check "three different random passwords exist" \
	bash -c "[ -n '$cd_pass' ] && [ '$cd_pass' != '$mig_pass' ] && [ '$mig_pass' != '$root_pass' ] && [ -n '$root_pass' ]"
for secret in "$cd_pass" "$mig_pass" "$root_pass"; do
	check "a password is not in a call of the engine" not grep -qF -- "$secret" "$log"
done
check "the node starts from --env-file" grep -q '^run .*--env-file '"$run_dir"'/container.env' "$log"
check "the node starts from the digest in the Containerfile" \
	grep -q "^run .*$(sed -n 's/^FROM //p' "$containerfile" | sed 's/[][\.*^$/]/\\&/g')" "$log"
check "the node listens on the loopback address only" grep -q -- '--publish 127.0.0.1:13306:3306' "$log"

# 4. What the server is told and what the accounts are.
check "the server takes TLS 1.3 only" grep -q '^tls_version=TLSv1.3$' "$run_dir/conf/cd.cnf"
check "the server refuses a connection without TLS" grep -q '^require_secure_transport=ON$' "$run_dir/conf/cd.cnf"
check "the account cd has the grants of cd-db.sh and REQUIRE SSL" \
	grep -qF "GRANT SELECT, INSERT, UPDATE, DELETE ON cd.* TO 'cd'@'%';" "$work/exec.stdin"
check "the account cd_migrate has the grants of cd-db.sh" \
	grep -qF "GRANT SELECT, INSERT, UPDATE, DELETE, CREATE, ALTER, INDEX, DROP, REFERENCES ON cd.* TO 'cd_migrate'@'%';" "$work/exec.stdin"
check "both accounts require SSL" bash -c "[ \"\$(grep -c \"REQUIRE SSL;\" '$work/exec.stdin')\" = 4 ]"
check "the passwords reach the client on its standard input" \
	bash -c "grep -qF -- '$cd_pass' '$work/exec.stdin' && grep -qF -- '$mig_pass' '$work/exec.stdin'"

# 5. A second run does not mix with the first; down takes it away.
check "a second up is refused while the directory is there" not up
check "down removes the directory" bash -c "bash '$script' down && [ ! -e '$run_dir' ]"
check "and the engine was asked to remove the node" grep -q '^rm --force cd-mariadb-ci' "$log"
mkdir -p "$run_dir"
: >"$run_dir/precious"
check "down leaves a directory alone that is not its own" not down
check "and it is still there" test -e "$run_dir/precious"
rm -rf -- "$run_dir"

# 6. The image has to be pinned by digest.
: >"$log"
printf 'FROM docker.io/library/mariadb:11.8\n' >"$work/tag-only"
check "a Containerfile without a digest is refused" not env CD_MARIADB_FILE="$work/tag-only" bash "$script" up
printf 'FROM docker.io/library/mariadb:11.8@sha256:%064d\nFROM docker.io/library/mariadb:11.8@sha256:%064d\n' 0 0 >"$work/two"
check "two FROM lines are refused" not env CD_MARIADB_FILE="$work/two" bash "$script" up
printf 'FROM docker.io/library/mariadb:11.8@sha256:%064d --privileged\n' 0 >"$work/option"
check "an option smuggled into the FROM line is refused" not env CD_MARIADB_FILE="$work/option" bash "$script" up
check "an IPv4 address as the host is refused" not env CD_MARIADB_HOST=127.0.0.1 bash "$script" up
check "and no call reached the engine for any of them" test ! -s "$log"
check "and no directory was made" test ! -e "$run_dir"

# 7. A node that never answers makes up fail (the job is red then).
check "a node that does not answer fails the run" not env FAKE_NOT_READY=1 CD_MARIADB_WAIT=2 bash "$script" up
rm -rf -- "$run_dir"

[ "$fail" = 0 ] || { echo "ci-mariadb-test: red"; exit 1; }
echo "ci-mariadb-test: ok"
