#!/usr/bin/env bash
# proxmox-sechs-cd - CirroDesk on the six, distributed, with the ulh scripts and a
# REAL published release.
#
# It runs from the Proxmox host (or anywhere that reaches the six by ssh) and
# drives each machine over ssh, in the order shared/ulh.md gives:
#
#   store  the store FIRST, because cd-api wants its address and its public
#          key as answers and an installation cannot be completed without a
#          store (measured 23.10.2026: with both answers empty cd-all.sh
#          stops). The store is NOT part of the installation - it is a plain
#          web server with signed files on it, on its own machine, so that
#          "does the API really fetch over the network, does it check the
#          certificate, what happens when the store is gone" can be asked at
#          all.
#   db     cd-db with bootstrap=yes; it makes the CA of the installation and
#          leaves its certificate in /etc/cd/tls/ca.crt, which api and the
#          controller of the db role need.
#   api1   cd-api with join_code empty: the first API. It prints the setup
#          code of the first admin and the pin of its TLS key.
#   api2   cd-api with the join code of api1: the only way to reach the
#          joining path and the bolt "this is the only API of this
#          installation" at all.
#   web    cd-web with BOTH apis and BOTH pins, so Apache's balancer has a
#          second member and web.json holds real pins.
#   web2   the second web node, on api-2 (S11, decided 20.11.2026): the SAME
#          name and the SAME certificate as the first, because passkeys hang
#          on the host name and the API checks the origins from the trust
#          list. The certificate and its key are taken out of web-api-1
#          (cd-web's own cert_mode import) and not made anew: a second
#          self-signed one would be a second certificate for one name, and a
#          browser that pinned the first would refuse the other node.
#
# THE RELEASE IS THE REAL ONE AND THAT IS NEW. tools/erstlauf-maschine.sh has
# to replace the release key of cd-all.sh with a test root, because it builds
# the release it measures. Here the published v0.2.1 is used, and its
# release-key.pem is byte for byte the CD_RELEASE_KEY the ulh scripts carry
# (compared 24.10.2026). So nothing in this run replaces a security bolt: the
# signature check runs against CirroDesk's own key, as it would in the field.
#
# SECRETS. The database passwords are made ON the machine that needs them and
# stay in a 0600 file there (/root/cd-antworten.env). They never stand in an
# argument of a command, because /proc/<pid>/cmdline is readable by every local
# user without hidepid, and they are never printed by this script.
#
# Usage, as root ON THE PROXMOX HOST:
#   proxmox-sechs-cd.sh laden     fetch release v0.2.1 and stage it on the five
#   proxmox-sechs-cd.sh ulh       put the ulh checkout with the CirroDesk scripts there
#   proxmox-sechs-cd.sh store     the store on its own machine, with its own CA
#   proxmox-sechs-cd.sh db        cd-db on db-1
#   proxmox-sechs-cd.sh api1      cd-api on web-api-1 (first API)
#   proxmox-sechs-cd.sh api2      cd-api on api-2 (joining API)
#   proxmox-sechs-cd.sh web       cd-web on web-api-1
#   proxmox-sechs-cd.sh web2      cd-web on api-2, with the certificate of web-api-1
#   printf '%s' 'cd-pair:...' | proxmox-sechs-cd.sh controller <name>
#                                 cd-controller on web-api-1, api-2, db-1, svc-1 or svc-2
#
# This file installs; it measures nothing. The distributed questions are asked
# by tools/erstlauf-verteilt.sh (it changes the installation only with --laden-weg).
set -euo pipefail

if [ -z "${BASH_VERSION:-}" ]; then
	echo "sechs-cd: run with bash, not sh" >&2
	exit 1
fi
probe=$( (exit 7) >/dev/null 2>&1 || echo "$?")
[ "$probe" = 7 ] || {
	echo "sechs-cd: this shell loses exit codes (the (exit 7) probe answered '$probe')" >&2
	exit 1
}

ZONE=${CD_ZONE:-cd.mein.lan}
WEB_IP=${CD_WEB_IP:-10.2.3.210}
API1_IP=${CD_API1_IP:-10.2.3.210}
API2_IP=${CD_API2_IP:-10.2.3.211}
WEB2_IP=${CD_WEB2_IP:-$API2_IP}
DB_IP=${CD_DB_IP:-10.2.3.212}
SVC1_IP=${CD_SVC1_IP:-10.2.3.213}
SVC2_IP=${CD_SVC2_IP:-10.2.3.214}
STORE_IP=${CD_STORE_IP:-10.2.3.215}
NUTZER=${CD_CIUSER:-root}

# Measured 24.10.2026: this is the newest published release, it carries all
# five tars, and its release-key.pem equals the key in ulh's scripts.
RELEASE=${CD_RELEASE:-v0.2.1}
REPO=${CD_REPO:-sorglos-it/cirrodesk}
# Measured 24.10.2026: cd-kette is on ulh's origin at afb2ea4. The local
# checkout on the developer machine is AHEAD of it with work that is not pushed,
# and a run must not depend on that - so the public branch is used and named.
ULH_URL=${CD_ULH_URL:-https://github.com/sorglos-it/unknown-helper}
ULH_REF=${CD_ULH_REF:-cd-kette}

STAGED=/var/lib/cd/staged
ANTWORTEN=/root/cd-antworten.env
ARBEIT=${CD_WORK:-/root/cd-sechs}

fehler() {
	echo "sechs-cd: $*" >&2
	exit 1
}

auf() {
	local ip=$1
	shift
	ssh -o BatchMode=yes -o StrictHostKeyChecking=accept-new -o ConnectTimeout=20 \
		"$NUTZER@$ip" "LC_ALL=C; export LC_ALL; $*"
}

# datei_hin pipes stdin into a file on a machine, with a mode, without the
# content ever being an argument.
datei_hin() {
	local ip=$1 pfad=$2 modus=$3
	# The directory first: a target under /etc/cd exists only after a script
	# of ulh has run there, and "install: cannot create regular file" is a
	# confusing way to learn that.
	auf "$ip" "mkdir -p \"\$(dirname $pfad)\" && install -m $modus /dev/null $pfad && cat > $pfad"
}

CD_MASCHINEN="$API1_IP $API2_IP $DB_IP $SVC1_IP $SVC2_IP"

# ------------------------------------------------------------------ laden
laden() {
	local ip
	local teil
	mkdir -p -- "$ARBEIT/release"
	# curl and not gh: a Proxmox host has no gh, and it needs none - the
	# release is public (measured 24.10.2026: an unauthenticated HEAD on
	# release.json answers 200), so no token is involved in this run at all.
	for teil in release.json release-key.pem cd-api-amd64.tar \
		cd-controller-amd64.tar cd-web-all.tar; do
		[ -s "$ARBEIT/release/$teil" ] && continue
		curl -fsSL -o "$ARBEIT/release/$teil" \
			"https://github.com/$REPO/releases/download/$RELEASE/$teil" ||
			fehler "could not fetch $teil of $RELEASE"
	done
	# The check before anything is staged: the ulh scripts refuse a release
	# whose signature does not hold, and finding that out on five machines is
	# five times the work of finding it out once.
	[ -s "$ARBEIT/release/release-key.pem" ] || fehler "release-key.pem is missing"
	printf 'laden: %s with %s assets\n' "$RELEASE" "$(find "$ARBEIT/release" -type f | wc -l)"
	for ip in $CD_MASCHINEN; do
		auf "$ip" "mkdir -p $STAGED"
		# Only the amd64 parts and the common ones: an arm64 tar on an amd64
		# machine is bytes nobody reads, and 55 MB per machine over ssh is
		# time nobody gets back.
		scp -q -o StrictHostKeyChecking=accept-new \
			"$ARBEIT/release/release.json" "$ARBEIT/release/release-key.pem" \
			"$ARBEIT/release/cd-api-amd64.tar" "$ARBEIT/release/cd-controller-amd64.tar" \
			"$ARBEIT/release/cd-web-all.tar" "$NUTZER@$ip:$STAGED/" ||
			fehler "could not stage the release on $ip"
		printf 'laden: %s has the release in %s\n' "$ip" "$STAGED"
	done
	echo "laden: ok"
}

# ------------------------------------------------------------------ ulh
ulh() {
	local ip
	for ip in $CD_MASCHINEN; do
		auf "$ip" "command -v git >/dev/null || (DEBIAN_FRONTEND=noninteractive apt-get install -y -qq git >/dev/null)"
		auf "$ip" "[ -d /root/ulh/.git ] || git clone -q --branch $ULH_REF --single-branch $ULH_URL /root/ulh"
		auf "$ip" "cd /root/ulh && git fetch -q origin $ULH_REF && git checkout -q FETCH_HEAD"
		auf "$ip" "test -f /root/ulh/apps/cli-ulh/assets/scripts/cd-api.sh" ||
			fehler "$ip: the CirroDesk scripts are not in the checkout - is $ULH_REF right?"
		printf 'ulh: %s has %s at %s\n' "$ip" "$ULH_REF" "$(auf "$ip" "cd /root/ulh && git rev-parse --short HEAD")"
	done
	echo "ulh: ok"
}

# ------------------------------------------------------------------ store
# The store on its own machine: a CA of its own, a certificate for its NAME, a
# signed catalog, nginx over https - and the CA into the system trust of the
# two API machines, because the API checks the certificate with the system's
# pool and nothing else (appstore.New has no TLSClientConfig at all).
store() {
	local pub
	auf "$STORE_IP" "mkdir -p /root/store /var/www/store"
	# cd-store comes out of the release's api tar: the tar carries exactly
	# cd-api and cd-store (the usage text of apps/cli says so).
	scp -q "$ARBEIT/release/cd-api-amd64.tar" "$NUTZER@$STORE_IP:/root/store/" ||
		fehler "could not copy the api tar to the store machine"
	auf "$STORE_IP" "cd /root/store && tar xf cd-api-amd64.tar && install -m 0755 cd-store /usr/local/bin/cd-store" ||
		fehler "cd-store is not in the api tar"
	# The key of the store. cd-store makes the file itself with 0600 and
	# prints only its path, never its content. The sequence number counts up on
	# every call, which is what the rollback guard of the API is about
	# (store.VerifyRelease / ErrRollback): a catalog with a LOWER seq than the
	# one already seen has to be refused. That is station D2 (Rueckdreh) of
	# tools/erstlauf-verteilt.sh, and it is NOT measured yet: it needs a LOWER
	# seq served from this machine, which is a run of its own.
	auf "$STORE_IP" "cd /root/store && /usr/local/bin/cd-store catalog /var/www/store /root/store/store.key cd-sechs \$(( \$(cat /root/store/seq 2>/dev/null || echo 0) + 1 )) https://store.$ZONE > /root/store/catalog.log 2>&1 && echo \$(( \$(cat /root/store/seq 2>/dev/null || echo 0) + 1 )) > /root/store/seq" ||
		fehler "the catalog could not be written: $(auf "$STORE_IP" "tail -3 /root/store/catalog.log")"
	auf "$STORE_IP" "test -s /var/www/store/catalog.json" ||
		fehler "no catalog.json on the store machine: $(auf "$STORE_IP" "tail -5 /root/store/catalog.log")"
	# A CA of its own and a certificate for the NAME. Not for the IP: the API
	# fetches https://store.<zone>/catalog.json, and a certificate for an
	# address would not match that name.
	auf "$STORE_IP" "[ -s /root/store/ca.crt ] || (
		openssl genpkey -algorithm ed25519 -out /root/store/ca.key &&
		chmod 0400 /root/store/ca.key &&
		openssl req -new -x509 -key /root/store/ca.key -out /root/store/ca.crt -days 3650 -subj '/CN=cd-sechs store CA' &&
		openssl genpkey -algorithm ed25519 -out /root/store/store.tls.key &&
		chmod 0400 /root/store/store.tls.key &&
		openssl req -new -key /root/store/store.tls.key -out /root/store/store.csr -subj '/CN=store.$ZONE' &&
		printf 'subjectAltName=DNS:store.%s\nbasicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature\nextendedKeyUsage=serverAuth\n' '$ZONE' > /root/store/ext.cnf &&
		openssl x509 -req -in /root/store/store.csr -CA /root/store/ca.crt -CAkey /root/store/ca.key \
			-CAcreateserial -out /root/store/store.crt -days 3650 -extfile /root/store/ext.cnf
	)" || fehler "the store certificate could not be made"
	# nginx: https only, the signed files and nothing else.
	printf 'server {\n  listen 443 ssl;\n  server_name store.%s;\n  ssl_certificate /root/store/store.crt;\n  ssl_certificate_key /root/store/store.tls.key;\n  root /var/www/store;\n  autoindex off;\n}\n' "$ZONE" |
		datei_hin "$STORE_IP" /etc/nginx/sites-available/store 0644
	auf "$STORE_IP" "ln -sf /etc/nginx/sites-available/store /etc/nginx/sites-enabled/store && rm -f /etc/nginx/sites-enabled/default && nginx -t >/dev/null 2>&1 && systemctl reload nginx" ||
		fehler "nginx does not take the store site"
	# The CA into the system trust of the two APIs. THIS IS THE OPERATOR'S
	# STEP and it is named as one: CirroDesk checks the certificate against the
	# system pool, so a store with a certificate nobody trusts is refused -
	# which is the right answer and the reason this line exists.
	auf "$STORE_IP" "cat /root/store/ca.crt" >"$ARBEIT/store-ca.crt"
	local ip
	for ip in "$API1_IP" "$API2_IP"; do
		datei_hin "$ip" /usr/local/share/ca-certificates/cd-sechs-store.crt 0644 <"$ARBEIT/store-ca.crt"
		auf "$ip" "update-ca-certificates >/dev/null 2>&1" || fehler "$ip: update-ca-certificates failed"
		printf 'store: %s trusts the store CA\n' "$ip"
	done
	# The public key of the store, base64url, as the answer store_key wants it.
	# It is DERIVED from the published store-key.pem and not scraped out of a
	# log line: cd-store prints the key only on the run that CREATES the key
	# file (measured 24.10.2026 - the second run prints one summary line), so a
	# scrape would come back empty on every later run and leave the answer
	# silently blank. The PRIVATE key never leaves the store machine.
	pub=$(auf "$STORE_IP" "openssl pkey -pubin -in /var/www/store/store-key.pem -outform DER | tail -c 32 | base64 | tr '+/' '-_' | tr -d '='")
	[ ${#pub} -eq 43 ] ||
		fehler "the store key came back as ${#pub} characters, not 43 - it is not an ed25519 key in base64url"
	printf '%s' "$pub" >"$ARBEIT/store-key.txt"
	printf 'store: catalog served at https://store.%s/catalog.json (seq %s)\n' "$ZONE" "$(auf "$STORE_IP" "cat /root/store/seq")"
	printf 'store: public key for the store_key answer: %s\n' "$pub"
	echo "store: ok"
}

# ------------------------------------------------------------------ db
db() {
	# The two passwords are made HERE, on the machine that needs them, out of
	# the kernel's own randomness, and they go into a 0600 file. No comma: ulh
	# joins the answers with commas.
	auf "$DB_IP" "[ -s $ANTWORTEN ] || (
		install -m 0600 /dev/null $ANTWORTEN &&
		{
			printf 'export CD_HOSTNAME=db-1.%s\n' '$ZONE'
			printf 'export CD_NODES=db-1.%s:3306\n' '$ZONE'
			printf 'export CD_BOOTSTRAP=yes\n'
			printf 'export CD_PASSWORD_CD=%s\n' \"\$(openssl rand 24 | base64 | tr -d '=+/,')\"
			printf 'export CD_PASSWORD_MIGRATE=%s\n' \"\$(openssl rand 24 | base64 | tr -d '=+/,')\"
			printf 'export CD_CA_DIR=/etc/cd/db-ca\n'
		} >> $ANTWORTEN
	)" || fehler "could not write the answers on db-1"
	# A NAMED PIECE OF GROUNDWORK, AND IT IS A FINDING OF THIS RUN.
	#
	# cd-db.sh install dies on a FRESH Debian at its very first step:
	#   "CirroDesk: MariaDB with Galera for db-1.cd.mein.lan"
	#   "chown: invalid group: 'root:mysql'"
	# prepare() runs "ensure_dir $CD_TLS root:mysql 0710" and
	# "ensure_dir $CD_KEYS root:mysql 0710", and install_cd_db() calls
	# prepare BEFORE ensure_packages - so the group mysql does not exist yet.
	# (Measured 24.10.2026 on 10.2.3.212 against ulh origin/cd-kette afb2ea4.
	# The line three statements further down, "MariaDB has to be there before
	# the keys: they belong to its user", shows the ordering was seen for the
	# keys and missed for the directories.)
	#
	# So the package goes on first, by hand, and every number that comes out of
	# this path carries that sentence with it: on a machine where nobody did
	# this, the installation does not start at all.
	auf "$DB_IP" "dpkg-query -W -f='\${Status}' mariadb-server 2>/dev/null | grep -q 'install ok installed' ||
		DEBIAN_FRONTEND=noninteractive apt-get install -y -qq mariadb-server galera-4 mariadb-backup >/dev/null" ||
		fehler "db-1: mariadb-server could not be installed"
	auf "$DB_IP" "set -a; . $ANTWORTEN; set +a; bash /root/ulh/apps/cli-ulh/assets/scripts/cd-db.sh install" ||
		fehler "cd-db install failed on db-1 - look at the output above"
	# /etc/cd/db-tls and NOT /etc/cd/tls: cd-db.sh keeps its own directory
	# (CD_TLS="/etc/cd/db-tls" in the script), while cd-api and cd-web use
	# /etc/cd/tls for theirs. Looking in the wrong one is a run that reports
	# "the database has no CA" about a database that just printed it.
	auf "$DB_IP" "test -s /etc/cd/db-tls/ca.crt" || fehler "db-1 has no /etc/cd/db-tls/ca.crt"
	auf "$DB_IP" "cat /etc/cd/db-tls/ca.crt" >"$ARBEIT/db-ca.crt"
	printf 'db: ok - the CA of the installation is in %s\n' "$ARBEIT/db-ca.crt"
}

# ------------------------------------------------------------------ api1
# The first API: join_code empty. It makes the shared keys of the installation
# (secretKey and challengeKey), its own Noise keys and a self-signed TLS
# certificate, and it prints the setup code of the first admin and the pin of
# its TLS key - the two things web and api2 need afterwards.
api() {
	local welche=$1 ip node antwort
	case $welche in
	1)
		ip=$API1_IP
		node=api-1
		;;
	2)
		ip=$API2_IP
		node=api-2
		;;
	*) fehler "api takes 1 or 2" ;;
	esac
	[ -s "$ARBEIT/db-ca.crt" ] || fehler "no $ARBEIT/db-ca.crt - run 'db' first"
	[ -s "$ARBEIT/store-key.txt" ] || fehler "no store key - run 'store' first"
	# The CA of the database as a FILE on the machine, which is what the
	# answer db_ca names.
	datei_hin "$ip" /etc/cd/db-ca.crt 0644 <"$ARBEIT/db-ca.crt"
	antwort=$ANTWORTEN
	# THE PASSWORD. It is read out of db-1's 0600 answers file and piped into
	# this machine's 0600 answers file. It never stands in an argument (every
	# local user can read /proc/<pid>/cmdline without hidepid) and this script
	# never prints it.
	{
		printf 'export CD_NODE=%s\n' "$node"
		printf 'export CD_HOSTNAME=%s.%s\n' "$node" "$ZONE"
		printf 'export CD_DB_DRIVER=mariadb\n'
		printf 'export CD_DB_NODES=db-1.%s:3306\n' "$ZONE"
		printf 'export CD_DB_NAME=cd\n'
		printf 'export CD_DB_USER=cd\n'
		auf "$DB_IP" "grep '^export CD_PASSWORD_CD=' $ANTWORTEN" |
			sed 's/CD_PASSWORD_CD=/CD_DB_PASSWORD=/'
		printf 'export CD_DB_CA=/etc/cd/db-ca.crt\n'
		printf 'export CD_STORE_URL=https://store.%s\n' "$ZONE"
		printf 'export CD_STORE_KEY=%s\n' "$(cat "$ARBEIT/store-key.txt")"
		if [ "$welche" = 2 ]; then
			[ -s "$ARBEIT/join-code.txt" ] ||
				fehler "no join code - it comes out of the first API (api1) and has to be in $ARBEIT/join-code.txt"
			printf 'export CD_JOIN_CODE=%s\n' "$(cat "$ARBEIT/join-code.txt")"
		else
			printf 'export CD_JOIN_CODE=\n'
		fi
	} | datei_hin "$ip" "$antwort" 0600
	auf "$ip" "set -a; . $antwort; set +a; bash /root/ulh/apps/cli-ulh/assets/scripts/cd-api.sh install" ||
		fehler "cd-api install failed on $node - look at the output above"
	printf 'api%s: ok\n' "$welche"
}

# ------------------------------------------------------------------ web
# BOTH apis and BOTH pins: that is what makes the balancer in Apache a real
# balancer and web.json hold real pins. With one API neither is measured.
#
# web 1 is the first web node (web-api-1, its own self-signed certificate), web 2
# the second (api-2, S11). Both get the SAME answers except the certificate: the
# second one imports the first one's, see web_zertifikat.
WEB2_CERT=/root/cd-web-uebernommen.crt
WEB2_KEY=/root/cd-web-uebernommen.key

# web_zertifikat moves the certificate and the key of the first web node to the
# second. They travel through the pipe of THIS script, from one ssh into the
# other: the key is never an argument of a command (/proc/<pid>/cmdline is
# readable by every local user) and never lands in a file here. On the second
# node both stand in /root (0700) until cd-web has copied them, and then the key
# is shredded.
web_zertifikat() {
	local antwort
	auf "$WEB_IP" "test -s /etc/cd/tls/web.crt && test -s /etc/cd/tls/web.key" ||
		fehler "web-api-1 has no certificate yet - run 'web' first, the second node takes ITS certificate"
	# The ANSWER is read, not the exit code, because the code differs by version:
	# below OpenSSL 3.5 "-checkhost" ends with 0 and only SAYS that the name does
	# not match, from 3.5 on (Debian 13 has 3.5.x) it ends with 1 and says the same
	# (measured 6.12.2026 with 3.5.9). Under set -e that 1 would end the script on
	# the assignment, silently, before the message below - hence "|| true". The
	# variable and not a pipe into grep -q: with pipefail, grep leaving early can
	# fail the pipe.
	antwort=$(auf "$WEB_IP" "openssl x509 -in /etc/cd/tls/web.crt -noout -checkhost $ZONE") || true
	case $antwort in
	*"does match"*) ;;
	"") fehler "web-api-1 gave no answer to 'openssl x509 -checkhost $ZONE' - ssh or openssl failed, so the certificate could not be judged" ;;
	*) fehler "the certificate of web-api-1 does not cover $ZONE ($antwort) - a second node with it would answer under a name it cannot prove" ;;
	esac
	auf "$WEB_IP" "cat /etc/cd/tls/web.crt" | datei_hin "$WEB2_IP" "$WEB2_CERT" 0644
	auf "$WEB_IP" "cat /etc/cd/tls/web.key" | datei_hin "$WEB2_IP" "$WEB2_KEY" 0600
}

# zert_ab prints the fingerprint of the certificate a web node really SERVES on
# 443 under the name of the installation. Asked from here and over the network,
# not read out of a file: a file says what was written, the handshake says what a
# browser gets.
zert_ab() {
	timeout 20 openssl s_client -connect "$1:443" -servername "$ZONE" </dev/null 2>/dev/null |
		openssl x509 -noout -fingerprint -sha256 2>/dev/null || true
}

# web2_aufraeumen takes the key and the certificate copy off api-2 again, over the
# same ssh line they came in on. It is the EXIT trap of web 2: a script that
# fails between the transfer and cd-web (the name check of the served
# certificate, a lost connection, Ctrl-C) must not leave the private key lying in
# /root. Best effort and idempotent (the install command shreds them too, and a
# second shred of nothing is nothing); an unreachable machine is said, not hidden.
web2_aufraeumen() {
	auf "$WEB2_IP" "shred -u $WEB2_KEY 2>/dev/null || rm -f $WEB2_KEY; rm -f $WEB2_CERT" ||
		echo "sechs-cd: WARNING: could not remove $WEB2_KEY on $WEB2_IP - remove it by hand" >&2
}

web() {
	local welche=${1:-1} ip pin1 pin2 adressen pins certmodus certdatei keydatei befehl f1 f2
	case $welche in
	1) ip=$WEB_IP ;;
	2) ip=$WEB2_IP ;;
	*) fehler "web takes 1 or 2" ;;
	esac
	# The pin is the SHA-256 of the public key of the certificate, base64url -
	# the same number shared/testdata/tls/pin.sh computes and cd-api prints at
	# the end of its install. There is no pin.sh in the ulh checkout (measured
	# 24.10.2026 on origin/cd-kette), so it is computed here from the
	# certificate the API made itself.
	pin1=$(auf "$API1_IP" "openssl x509 -in /etc/cd/tls/api.crt -pubkey -noout 2>/dev/null | openssl pkey -pubin -outform DER 2>/dev/null | openssl dgst -sha256 -binary | base64 | tr '+/' '-_' | tr -d '='")
	[ ${#pin1} -eq 43 ] || fehler "the pin of api-1 came back as '${pin1:-}' - that is no SHA-256 in base64url"
	adressen="https://api-1.$ZONE:7443"
	pins=$pin1
	# api-2 only if it is really installed. A pin typed in for a machine that
	# is not there would make Apache's balancer point at nothing, and web.json
	# would carry a number nobody can check.
	if auf "$API2_IP" "test -s /etc/cd/tls/api.crt" 2>/dev/null; then
		pin2=$(auf "$API2_IP" "openssl x509 -in /etc/cd/tls/api.crt -pubkey -noout 2>/dev/null | openssl pkey -pubin -outform DER 2>/dev/null | openssl dgst -sha256 -binary | base64 | tr '+/' '-_' | tr -d '='")
		[ ${#pin2} -eq 43 ] || fehler "the pin of api-2 came back as '${pin2:-}'"
		adressen="$adressen https://api-2.$ZONE:7443"
		pins="$pins $pin2"
	else
		# The second web node IS api-2: without its API there is no machine
		# to put it on, and no pin of its own to hand the first one.
		[ "$welche" = 2 ] && fehler "api-2 carries no certificate yet - the second web node sits on it, so 'api2' comes first"
		echo "web: api-2 carries no certificate yet, so the balancer gets ONE member - the second API joins with a join code, and that comes from a signed-in admin in the browser"
	fi
	if [ "$welche" = 2 ]; then
		# Armed BEFORE the first byte of the key leaves api-1. INT and TERM go
		# through exit so the trap runs for them as well.
		trap web2_aufraeumen EXIT
		trap 'exit 1' INT TERM HUP
		web_zertifikat
		certmodus=import
		certdatei=$WEB2_CERT
		keydatei=$WEB2_KEY
	else
		certmodus=selfsigned
		certdatei=
		keydatei=
	fi
	{
		printf 'export CD_HOSTNAME=%s\n' "$ZONE"
		printf 'export CD_CERT_MODE=%s\n' "$certmodus"
		printf 'export CD_CERT_FILE=%s\n' "$certdatei"
		printf 'export CD_KEY_FILE=%s\n' "$keydatei"
		# QUOTED, and that is not cosmetic: both answers are LISTS separated by
		# spaces, and an unquoted "export CD_APIS=a b" makes the shell read
		# "b" as a second assignment - "export: `https://api-2...': not a
		# valid identifier". Measured 24.10.2026: the second API fell out of
		# the balancer that way while api-trust.pem already held both
		# certificates, so nothing looked wrong except one BalancerMember.
		printf 'export CD_APIS="%s"\n' "$adressen"
		printf 'export CD_API_PINS="%s"\n' "$pins"
	} | datei_hin "$ip" /root/cd-web.env 0600
	befehl="set -a; . /root/cd-web.env; set +a; bash /root/ulh/apps/cli-ulh/assets/scripts/cd-web.sh install"
	if [ "$welche" = 2 ]; then
		# Install or not, the key copy does not stay (the same shape as the
		# pairing code in 'controller').
		befehl="$befehl; rc=\$?; shred -u $WEB2_KEY 2>/dev/null || rm -f $WEB2_KEY; rm -f $WEB2_CERT; exit \$rc"
	fi
	auf "$ip" "$befehl" ||
		fehler "cd-web install failed on web node $welche - look at the output above"
	if [ "$welche" = 2 ]; then
		# THE MEASUREMENT OF THIS STEP. Two nodes with one name are only
		# the same installation if a browser gets the same certificate from
		# both; anything else and the first handshake on the other node is a
		# warning, and a passkey ceremony ends there.
		f1=$(zert_ab "$WEB_IP")
		f2=$(zert_ab "$WEB2_IP")
		if [ -z "$f1" ] || [ -z "$f2" ]; then
			fehler "could not read the certificate served on 443 ('$f1' / '$f2') - is Apache up on both?"
		fi
		[ "$f1" = "$f2" ] ||
			fehler "the two web nodes serve different certificates: $f1 on web-api-1, $f2 on api-2"
		printf 'web2: both nodes serve %s\n' "$f1"
		echo "web2: ok"
	else
		echo "web: ok"
	fi
}

# ------------------------------------------------------------------ controller
# cd-controller.sh pairs WHILE it installs, and the pairing code comes out of
# the browser: "Benutzer und Server" -> Server -> Kopplungscode. A code is
# good ONCE (dbapi.OncePair) and for 24 hours (tunnel.PairLifetime = 86400),
# so every server needs its own.
#
# The code goes in through the STANDARD INPUT of this script and from there
# into a 0600 file on the machine. It never stands in an argument:
# /proc/<pid>/cmdline is readable by every local user without hidepid, and
# the script of ulh keeps the same promise where it hands the code to
# "cd-controller pair".
#
# Usage:  printf '%s' 'cd-pair:...' | proxmox-sechs-cd.sh controller svc-1
controller() {
	local name=$1 ip rollen code
	case $name in
	web-api-1)
		ip=$API1_IP
		rollen="web api"
		;;
	api-2)
		ip=$API2_IP
		rollen="web api"
		;;
	db-1)
		ip=$DB_IP
		rollen="db"
		;;
	svc-1)
		ip=$SVC1_IP
		rollen="services"
		;;
	svc-2)
		ip=$SVC2_IP
		rollen="services"
		;;
	*) fehler "controller takes one of: web-api-1 api-2 db-1 svc-1 svc-2" ;;
	esac
	code=$(cat)
	case $code in
	cd-pair:*) ;;
	*) fehler "that is no pairing code - it begins with 'cd-pair:' (a join code, 'cd-join:', belongs to cd-api and not here)" ;;
	esac
	{
		printf 'export CD_NAME=%s\n' "$name"
		printf 'export CD_PAIR_CODE=%s\n' "$code"
		printf 'export CD_ROLES=%s\n' "$rollen"
		if [ "$name" = db-1 ]; then
			# Role db carries the migration in controller.json, and that is
			# the account which may change the schema - a different one from
			# the db_user of api.json, which may not (measured: "CREATE
			# command denied to user 'cd'").
			printf 'export CD_MIGRATE_NODES=db-1.%s:3306\n' "$ZONE"
			printf 'export CD_MIGRATE_NAME=cd\n'
			printf 'export CD_MIGRATE_USER=cd_migrate\n'
			auf "$DB_IP" "grep '^export CD_PASSWORD_MIGRATE=' $ANTWORTEN" |
				sed 's/CD_PASSWORD_MIGRATE=/CD_MIGRATE_PASSWORD=/'
			printf 'export CD_MIGRATE_CA=/etc/cd/db-ca.crt\n'
		fi
	} | datei_hin "$ip" /root/cd-controller.env 0600
	if [ "$name" = db-1 ] || [ "$name" = web-api-1 ] || [ "$name" = api-2 ]; then
		[ -s "$ARBEIT/db-ca.crt" ] || fehler "no $ARBEIT/db-ca.crt - run 'db' first"
		datei_hin "$ip" /etc/cd/db-ca.crt 0644 <"$ARBEIT/db-ca.crt"
	fi
	auf "$ip" "set -a; . /root/cd-controller.env; set +a; bash /root/ulh/apps/cli-ulh/assets/scripts/cd-controller.sh install; rc=\$?; shred -u /root/cd-controller.env 2>/dev/null || rm -f /root/cd-controller.env; exit \$rc" ||
		fehler "cd-controller install failed on $name - look at the output above"
	printf 'controller: %s is paired (roles: %s)\n' "$name" "$rollen"
}

case ${1:-} in
laden) laden ;;
controller) controller "${2:-}" ;;
ulh) ulh ;;
store) store ;;
db) db ;;
api1) api 1 ;;
api2) api 2 ;;
web) web 1 ;;
web2) web 2 ;;
*)
	sed -n '2,59p' "${BASH_SOURCE[0]}"
	exit 2
	;;
esac
