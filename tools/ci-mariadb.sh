#!/usr/bin/env bash
# One MariaDB node for the conformance test of apps/server-db (CI and by hand).
#
#   tools/ci-mariadb.sh up     start the node, write the access to <dir>/dbtest.env
#   tools/ci-mariadb.sh down   remove the node and <dir>
#
# WHY IT EXISTS: TestConformance and TestAccountRights skip themselves without
# CD_DB_NODES and CD_DB_CA, and no workflow set them, so the contract every
# store has to keep ran against MariaDB nowhere. A mutant in the SQL of the
# MariaDB store (#298: an UPDATE without "AND totp = ?") stayed green.
#
# WHAT IT MAKES IS WHAT cd-db.sh MAKES, as far as one node can: TLS 1.3 only,
# require_secure_transport, a CA and a node certificate from
# apps/server-db/templates/db-ca.cnf (Ed25519 like the installation), the two
# accounts with REQUIRE SSL and the grants. The client side is the real one:
# the test dials with config.DB.TLSConfig, so the certificate has to chain to
# the CA AND name the host.
#
# THE LINES BELOW THAT COPY cd-db.sh are copied, not read at run time: the CI
# must not depend on the main branch of another repository. Source:
# sorglos-it/unknown-helper, apps/cli-ulh/assets/scripts/cd-db.sh at commit
# 0af9c33 (branch cd-umbenennung): the server options of the configuration
# (lines 534 to 541 and the sql_mode and max_allowed_packet lines after them),
# the accounts in ensure_database (lines 1129 to 1137). The two can drift apart,
# and nothing here notices; whoever changes one of them looks at the other.
#
# SECRETS: the passwords are random per run. They stand in two files of mode
# 0600 (container.env, dbtest.env) and nowhere else: not in the arguments of
# docker or podman (--env-file only), not in the SQL (it goes in on the standard
# input of the client inside the container), not in the log.
#
# NOT COVERED, said out loud: this is ONE node, no Galera. Certification
# conflicts, the failover of the balancer and wsrep_dirty_reads are not
# measured here. The image is the maker's, not the Debian package cd-db.sh
# installs, and the encryption at rest (file_key_management) is not switched on.
#
# CD_CONTAINER=podman works too (the default is docker).
set -euo pipefail

here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
root=$here/..
ctr=${CD_CONTAINER:-docker}
name=${CD_MARIADB_NAME:-cd-mariadb-ci}
# "localhost" is a name trust.ValidHost accepts, and it needs no entry in
# /etc/hosts and no sudo on a runner. The certificate names exactly this host,
# as a DNS name (DNS.1 of db-ca.cnf); cd-db.sh writes an IP address as IP.1
# instead, which this script does not, so up refuses an IPv4 address here.
host=${CD_MARIADB_HOST:-localhost}
port=${CD_MARIADB_PORT:-3306}
wait=${CD_MARIADB_WAIT:-90}   # seconds the node may take to answer
dir=${CD_MARIADB_DIR:-${RUNNER_TEMP:-${TMPDIR:-/tmp}}/cd-mariadb}
containerfile=${CD_MARIADB_FILE:-$here/ci-mariadb/Containerfile}
cnf=${CD_MARIADB_CA_CNF:-$root/apps/server-db/templates/db-ca.cnf}
marker=$dir/.cd-mariadb-ci

die() { echo "ci-mariadb: $*" >&2; exit 1; }

# image reads the pinned image out of the Containerfile and refuses anything
# but one FROM line that carries a sha256 digest: a tag alone is what a pin
# exists to forbid (tools/pin-base.sh).
image() {
	[ -r "$containerfile" ] || die "cannot read $containerfile"
	[ "$(grep -c '^FROM ' "$containerfile" || true)" = 1 ] ||
		die "$containerfile must have exactly one FROM line"
	local ref
	ref=$(sed -n 's/^FROM //p' "$containerfile")
	case $ref in
	*@sha256:????????????????????????????????????????????????????????????????) ;;
	*) die "the image in $containerfile has no sha256 digest: $ref" ;;
	esac
	case $ref in
	*[!A-Za-z0-9./:@_-]*) die "the image reference holds a character it should not: $ref" ;;
	esac
	printf '%s' "$ref"
}

# secret makes 32 random hex digits; never printed.
secret() { openssl rand -hex 16; }

# mask tells the GitHub log to blank a value; outside Actions it prints nothing.
mask() {
	if [ "${GITHUB_ACTIONS:-}" = true ]; then
		printf '::add-mask::%s\n' "$1"
	fi
	return 0
}

# certs makes the CA and the certificate of the node, with the very template
# cd-db.sh uses. The private key of the node is readable by everybody: the
# server inside the container runs as another user than the runner, and this
# key belongs to a node that lives for one test run on the loopback address.
certs() {
	local tls=$dir/tls
	mkdir -p "$tls"
	sed "s/@HOST@/$host/g" "$cnf" >"$dir/ca.cnf"
	openssl genpkey -algorithm ed25519 -out "$dir/ca.key" 2>/dev/null
	openssl req -new -x509 -key "$dir/ca.key" -out "$tls/ca.crt" -days 2 \
		-config "$dir/ca.cnf" -section ca_dn -extensions ca_ext </dev/null
	openssl genpkey -algorithm ed25519 -out "$tls/node.key" 2>/dev/null
	openssl req -new -key "$tls/node.key" -out "$dir/node.csr" \
		-config "$dir/ca.cnf" -section node_dn </dev/null
	openssl x509 -req -in "$dir/node.csr" -CA "$tls/ca.crt" -CAkey "$dir/ca.key" \
		-CAcreateserial -out "$tls/node.crt" -days 2 \
		-extfile "$dir/ca.cnf" -extensions node_ext 2>/dev/null
	chmod 0755 "$tls"
	chmod 0644 "$tls"/ca.crt "$tls"/node.crt "$tls"/node.key
}

# options are the server options of cd-db.sh that decide what a client sees.
options() {
	cat <<'EOF'
[mariadbd]
require_secure_transport=ON
tls_version=TLSv1.3
ssl_ca=/etc/cd-tls/ca.crt
ssl_cert=/etc/cd-tls/node.crt
ssl_key=/etc/cd-tls/node.key
max_allowed_packet=128M
sql_mode=STRICT_ALL_TABLES,NO_ENGINE_SUBSTITUTION
EOF
}

# accounts is the SQL of ensure_database in cd-db.sh without the account of the
# state transfer. It is read on the standard input of the client inside the
# container.
accounts() {
	cat <<EOF
CREATE DATABASE IF NOT EXISTS cd CHARACTER SET utf8mb4 COLLATE utf8mb4_bin;

CREATE USER IF NOT EXISTS 'cd'@'%' IDENTIFIED BY '${1}' REQUIRE SSL;
ALTER USER 'cd'@'%' IDENTIFIED BY '${1}' REQUIRE SSL;
GRANT SELECT, INSERT, UPDATE, DELETE ON cd.* TO 'cd'@'%';

CREATE USER IF NOT EXISTS 'cd_migrate'@'%' IDENTIFIED BY '${2}' REQUIRE SSL;
ALTER USER 'cd_migrate'@'%' IDENTIFIED BY '${2}' REQUIRE SSL;
GRANT SELECT, INSERT, UPDATE, DELETE, CREATE, ALTER, INDEX, DROP, REFERENCES ON cd.* TO 'cd_migrate'@'%';

DELETE FROM mysql.global_priv WHERE User = '';
DROP DATABASE IF EXISTS test;
FLUSH PRIVILEGES;
EOF
}

# ready waits until the node answers WITH TLS 1.3 and a certificate that chains
# to the CA and names the host: the entrypoint of the image starts a first,
# network-less server to initialise and restarts it, and only the second one
# listens on the port. That is the same check the client of the test makes.
ready() {
	local _
	for _ in $(seq 1 "$wait"); do
		if openssl s_client -connect "127.0.0.1:$port" -starttls mysql -tls1_3 \
			-CAfile "$dir/tls/ca.crt" -verify_hostname "$host" -verify_return_error \
			</dev/null >/dev/null 2>&1; then
			return 0
		fi
		sleep 1
	done
	return 1
}

up() {
	local ref cd_pass mig_pass root_pass
	ref=$(image)
	case $host in
	*[!0-9.]*) ;;
	*) die "CD_MARIADB_HOST=$host is an IP address and the certificate would carry it as a DNS name: use a host name" ;;
	esac
	command -v openssl >/dev/null || die "openssl is missing"
	command -v "$ctr" >/dev/null || die "$ctr is missing"
	# A directory that is already there is a run that was not taken down: say so
	# instead of mixing two runs.
	[ ! -e "$dir" ] || die "$dir exists: run 'tools/ci-mariadb.sh down' first"
	umask 077
	mkdir -p "$dir"
	# The server in the container runs as another user and has to walk through
	# this directory to the two it is given; the files with secrets in it stay
	# 0600 under the umask above.
	chmod 0755 "$dir"
	: >"$marker"
	certs
	mkdir -p "$dir/conf"
	options >"$dir/conf/cd.cnf"
	chmod 0755 "$dir/conf"
	chmod 0644 "$dir/conf/cd.cnf"

	cd_pass=$(secret) mig_pass=$(secret) root_pass=$(secret)
	mask "$cd_pass"
	mask "$mig_pass"
	mask "$root_pass"
	printf 'MARIADB_ROOT_PASSWORD=%s\n' "$root_pass" >"$dir/container.env"
	{
		printf 'CD_DB_NODES=%s:%s\n' "$host" "$port"
		printf 'CD_DB_NAME=cd\nCD_DB_USER=cd\nCD_DB_PASSWORD=%s\n' "$cd_pass"
		printf 'CD_DB_MIGRATE_USER=cd_migrate\nCD_DB_MIGRATE_PASSWORD=%s\n' "$mig_pass"
		printf 'CD_DB_CA=%s\n' "$dir/tls/ca.crt"
	} >"$dir/dbtest.env"

	"$ctr" pull --quiet "$ref" >/dev/null || die "cannot pull $ref"
	"$ctr" run --detach --name "$name" --env-file "$dir/container.env" \
		--publish "127.0.0.1:$port:3306" \
		--volume "$dir/tls:/etc/cd-tls:ro" \
		--volume "$dir/conf/cd.cnf:/etc/mysql/conf.d/cd.cnf:ro" \
		"$ref" >/dev/null || die "cannot start the node"

	if ! ready; then
		"$ctr" logs "$name" 2>&1 | tail -n 40 >&2 || true
		die "the node did not answer with TLS 1.3 and a certificate for $host within $wait seconds"
	fi
	# The accounts go in on the standard input of the client inside the
	# container; its root password comes from the environment of that
	# container, never from an argument.
	# shellcheck disable=SC2016 # MARIADB_ROOT_PASSWORD is read INSIDE the container
	accounts "$cd_pass" "$mig_pass" |
		"$ctr" exec -i "$name" sh -c 'MYSQL_PWD=$MARIADB_ROOT_PASSWORD exec mariadb -uroot' ||
		die "the accounts could not be made"
	echo "ci-mariadb: node up at $host:$port, access in $dir/dbtest.env"
}

down() {
	"$ctr" rm --force "$name" >/dev/null 2>&1 || true
	# Only a directory this script made is removed.
	if [ -e "$dir" ]; then
		[ -f "$marker" ] || die "$dir is not a directory of this script: left alone"
		rm -rf -- "$dir"
	fi
}

case ${1:-} in
up) up ;;
down) down ;;
*) die "usage: ci-mariadb.sh up|down" ;;
esac
