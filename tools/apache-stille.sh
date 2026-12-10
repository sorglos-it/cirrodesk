#!/bin/bash
# U50: how long does a silent WebSocket live behind Apache, as CirroDesk installs it?
# The numbers of the run of 07.12.2026 are in docs/messung-apache-stille.md.
#
# Run it from the root of the repo on a CLEAN Ubuntu or Debian machine that you
# can throw away (a CI runner): it installs nothing itself but it writes /etc,
# /etc/hosts and the sites of Apache, stops and restarts apache2, and runs for
# about 6 minutes. It needs go, apache2 (from the distribution), openssl and sudo.
#
#   CD_THROWAWAY=1 OUT=/tmp/apache-stille bash tools/apache-stille.sh
#
# WITHOUT CD_THROWAWAY=1 IT STOPS AT ONCE (exit 2) and touches nothing: on a real
# CirroDesk server it would stop apache2 and replace its site, and the web
# interface would be gone.
#
# The web side is the shipped apps/web/templates/apache-vhost.conf with the steps
# of its head, the balancer file is what apache.Render writes from
# apps/server-controller/templates/apache-apis.conf.tmpl, and TLS to the back end
# is TLS 1.3 against the certificate in api-trust.pem, as installed.
#
# What is simplified, and why it does not matter here: php-fpm is not installed
# (no .php is requested); the web certificate is RSA 2048 and not 4096 (the key
# size does not touch an idle timer); the ServerTokens step is left out (a
# header, no timer).
#
# The three helpers (render, backend, probe) are Go programs; they are part of
# this file so that the script is one file. They are written to a folder under
# the repo root (the module and its vendor/ must be above them) and removed
# again when the script ends.
set -euo pipefail

# The lock comes before anything is written. The script appends to /etc/hosts,
# overwrites /etc/apache2/sites-available/cd-web.conf and /etc/cd/, enables
# modules and stops and restarts apache2: on a real CirroDesk server that ends
# the web interface. Only whoever says the machine is a throwaway gets past.
if [ "${CD_THROWAWAY:-}" != 1 ]; then
  echo "apache-stille.sh: refused. This script rewrites /etc/hosts, /etc/cd/ and the Apache sites and stops apache2;" >&2
  echo "on a real CirroDesk server the web interface would be gone. Run it only on a machine you can throw away" >&2
  echo "(a CI runner) and say so with CD_THROWAWAY=1." >&2
  exit 2
fi

ROOT=$(cd "$(dirname "$0")/.." && pwd)
OUT=${OUT:-/tmp/apache-stille}
SRC=$ROOT/.apache-stille-tmp
BIN=$(mktemp -d)
trap 'rm -rf "$SRC" "$BIN"; kill "${BACKEND_PID:-0}" 2>/dev/null || true' EXIT
mkdir -p "$OUT" "$SRC/render" "$SRC/backend" "$SRC/probe"
: >"$OUT/log.txt"; : >"$OUT/results.jsonl"
say() { echo "== $*" | tee -a "$OUT/log.txt"; }

# ---- helper 1: the balancer file, written by the code that ships ---------------
cat >"$SRC/render/main.go" <<'EOF'
// Command render writes the balancer file exactly as cd-controller would: it
// calls apache.Render, so the measurement runs against the template that ships.
package main

import (
	"fmt"
	"os"

	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/apache"
	"github.com/sorglos-it/cirrodesk/shared/config"
	"github.com/sorglos-it/cirrodesk/shared/enc"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: render https://host:port")
		os.Exit(2)
	}
	out := apache.Render([]config.WebAPI{{URL: os.Args[1], TLS: enc.Bytes(make([]byte, 32))}})
	if out == nil {
		fmt.Fprintln(os.Stderr, "render: apache.Render refused the address")
		os.Exit(1)
	}
	os.Stdout.Write(out)
}
EOF

# ---- helper 2: a stand-in for an API: TLS 1.3, one echoing WebSocket -----------
cat >"$SRC/backend/main.go" <<'EOF'
// Command backend stands in for an API: a TLS 1.3 server with one WebSocket
// that echoes every message. ?ping=<duration> makes it ping the peer at that
// interval with WebSocket control frames; no ping means silence, which is the
// case the measurement is about.
package main

import (
	"context"
	"crypto/tls"
	"flag"
	"log"
	"net/http"
	"time"

	"github.com/coder/websocket"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:7443", "listen address")
	cert := flag.String("cert", "", "certificate file")
	key := flag.String("key", "", "key file")
	flag.Parse()

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/echo", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		ping, _ := time.ParseDuration(r.URL.Query().Get("ping"))
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			log.Printf("%s accept: %v", id, err)
			return
		}
		start := time.Now()
		ctx, stop := context.WithCancel(context.Background())
		defer stop()
		if ping > 0 {
			go func() {
				t := time.NewTicker(ping)
				defer t.Stop()
				for {
					select {
					case <-ctx.Done():
						return
					case <-t.C:
						pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
						err := c.Ping(pctx)
						cancel()
						if err != nil {
							log.Printf("%s ping after %.1fs: %v", id, time.Since(start).Seconds(), err)
							return
						}
					}
				}
			}()
		}
		// Ping needs a reader running at the same time; this loop is it.
		for {
			typ, data, err := c.Read(ctx)
			if err != nil {
				log.Printf("%s closed after %.1fs: %v", id, time.Since(start).Seconds(), err)
				return
			}
			if err := c.Write(ctx, typ, data); err != nil {
				log.Printf("%s write after %.1fs: %v", id, time.Since(start).Seconds(), err)
				return
			}
		}
	})
	srv := &http.Server{Addr: *addr, Handler: mux, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13}}
	log.Fatal(srv.ListenAndServeTLS(*cert, *key))
}
EOF

# ---- helper 3: one WebSocket through Apache, silent for a while ----------------
cat >"$SRC/probe/main.go" <<'EOF'
// Command probe opens one WebSocket through Apache, stays silent for -silence,
// then sends one message and waits for the echo. A reader runs the whole time
// (it answers pings), and when it fails the moment is the answer: that is how
// long the connection lived without a byte of ours. One JSON line is printed.
package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/coder/websocket"
)

type result struct {
	Label   string  `json:"label"`
	Silence float64 `json:"silenceSeconds"`
	Outcome string  `json:"outcome"` // "dropped", "echo", "no-echo" or "dial-failed"
	Elapsed float64 `json:"elapsedSeconds"`
	Error   string  `json:"error,omitempty"`
}

func main() {
	url := flag.String("url", "", "wss URL")
	label := flag.String("label", "", "name of the case")
	silence := flag.Duration("silence", 0, "stay silent this long, then send")
	flag.Parse()

	r := result{Label: *label, Silence: silence.Seconds()}
	defer func() { json.NewEncoder(os.Stdout).Encode(r) }()

	ctx := context.Background()
	// The web certificate is self-signed on purpose and is not what is measured.
	hc := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	c, _, err := websocket.Dial(ctx, *url, &websocket.DialOptions{HTTPClient: hc})
	if err != nil {
		r.Outcome, r.Error = "dial-failed", err.Error()
		return
	}
	defer c.CloseNow()
	start := time.Now()
	dropped := make(chan error, 1)
	echoed := make(chan struct{}, 1)
	go func() {
		for {
			_, _, err := c.Read(ctx)
			if err != nil {
				dropped <- err
				return
			}
			select {
			case echoed <- struct{}{}:
			default:
			}
		}
	}()
	select {
	case err := <-dropped:
		r.Outcome, r.Elapsed, r.Error = "dropped", time.Since(start).Seconds(), err.Error()
		return
	case <-time.After(*silence):
	}
	wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := c.Write(wctx, websocket.MessageText, []byte("x")); err != nil {
		r.Outcome, r.Elapsed, r.Error = "dropped", time.Since(start).Seconds(), fmt.Sprintf("write: %v", err)
		return
	}
	select {
	case <-echoed:
		r.Outcome, r.Elapsed = "echo", time.Since(start).Seconds()
	case err := <-dropped:
		r.Outcome, r.Elapsed, r.Error = "dropped", time.Since(start).Seconds(), err.Error()
	case <-time.After(5 * time.Second):
		r.Outcome, r.Elapsed = "no-echo", time.Since(start).Seconds()
	}
}
EOF

say "build the helpers"
(cd "$ROOT" && for p in render backend probe; do CGO_ENABLED=0 go build -buildvcs=false -o "$BIN/$p" "./.apache-stille-tmp/$p"; done)

say "apache"
apache2 -v | tee -a "$OUT/log.txt"
lsb_release -ds | tee -a "$OUT/log.txt" || true
grep -nE '^(Timeout|KeepAlive|KeepAliveTimeout)\b' /etc/apache2/apache2.conf | tee -a "$OUT/log.txt"

say "install the way the head of apache-vhost.conf says"
sudo systemctl stop apache2 || true
echo "127.0.0.1 cd.test api-1.cd.test" | sudo tee -a /etc/hosts >/dev/null
sudo mkdir -p /var/www/cd/public /etc/cd/tls
sudo openssl req -x509 -newkey rsa:2048 -sha256 -days 730 -nodes \
  -keyout /etc/cd/tls/web.key -out /etc/cd/tls/web.crt \
  -subj "/CN=cd.test" -addext "subjectAltName=DNS:cd.test" 2>/dev/null
sudo chmod 600 /etc/cd/tls/web.key
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -sha256 -days 36500 -nodes \
  -keyout "$OUT/api.key" -out "$OUT/api.crt" \
  -subj "/CN=api-1.cd.test" -addext "subjectAltName=DNS:api-1.cd.test" 2>/dev/null
sudo cp "$OUT/api.crt" /etc/cd/tls/api-trust.pem
sudo cp "$ROOT/apps/web/templates/apache-vhost.conf" /etc/apache2/sites-available/cd-web.conf
sudo sed -i 's/CD-HOSTNAME/cd.test/g' /etc/apache2/sites-available/cd-web.conf
sudo a2enmod ssl headers rewrite proxy proxy_http proxy_balancer proxy_wstunnel lbmethod_byrequests proxy_fcgi >/dev/null
sudo a2ensite cd-web >/dev/null

# configure <Timeout> <member timeout>: the balancer from the real template, with
# the numbers of the case where the case wants others than the shipped 65.
configure() {
  local t=$1 m=$2
  "$BIN/render" https://api-1.cd.test:7443 | sed "s/timeout=65 /timeout=$m /" | sudo tee /etc/cd/apache-apis.conf >/dev/null
  if [ "$t" = default ]; then sudo rm -f /etc/apache2/conf-enabled/u50-timeout.conf
  else echo "Timeout $t" | sudo tee /etc/apache2/conf-enabled/u50-timeout.conf >/dev/null; fi
  sudo apachectl configtest 2>&1 | tee -a "$OUT/log.txt"
  sudo systemctl restart apache2
  grep -h BalancerMember /etc/cd/apache-apis.conf | tee -a "$OUT/log.txt"
}

say "back end"
"$BIN/backend" -addr 127.0.0.1:7443 -cert "$OUT/api.crt" -key "$OUT/api.key" >"$OUT/backend.log" 2>&1 &
BACKEND_PID=$!
sleep 1

# run <label> <silence> <ping or 0>: one probe, one JSON line in results.jsonl
run() {
  local label=$1 silence=$2 ping=${3:-0}
  "$BIN/probe" -label "$label" -silence "$silence" \
    -url "wss://cd.test/api/v1/echo?id=$label&ping=$ping" >>"$OUT/results.jsonl"
}

PIDS=()
bg() { "$@" & PIDS+=($!); }
# wait for the probes only: a bare wait would also wait for the back end, which never ends
waitall() { wait "${PIDS[@]}"; PIDS=(); }

say "smoke: a silence of 0 s must be echoed"
configure default 65
run smoke 0s 0
tee -a "$OUT/log.txt" <"$OUT/results.jsonl"

say "phase 1: Timeout as the distribution sets it, member timeout=65 as shipped"
bg run "a-silent-70s"          70s  0
bg run "b-silent-310s"         310s 0
bg run "c-silent-310s-ping30s" 310s 30s
waitall

say "phase 2: small numbers, to see which timer decides"
# Timeout 3, member 10, and the other way round: which of the two decides.
configure 3 10
bg run "p2-T3-M10-silent-20s" 20s 0
waitall
configure 10 3
bg run "p2-T10-M3-silent-20s" 20s 0
waitall
# Both 3: a drop near 3 s without a ping, and none at all with a ping every second.
configure 3 3
bg run "p2-T3-M3-silent-20s"    20s 0
bg run "p2-T3-M3-ping1s-8s"     8s  1s
bg run "p2-T3-M3-ping2500ms-8s" 8s  2500ms
waitall

say "results"
tee -a "$OUT/log.txt" <"$OUT/results.jsonl"
say "backend log"
tee -a "$OUT/log.txt" <"$OUT/backend.log"
say "apache error log (proxy lines)"
sudo grep -E "proxy|tunnel|timeout" /var/log/apache2/error.log | tail -40 | tee -a "$OUT/log.txt" || true
