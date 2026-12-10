package link

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/sorglos-it/cirrodesk/apps/server-controller/classes/apache"
	"github.com/sorglos-it/cirrodesk/shared/config"
	"github.com/sorglos-it/cirrodesk/shared/noisep"
)

// TestAQuietLinkBehindApacheLivesOnlyWithAPing puts the shipped balancer
// (apache.Render, so the template itself) in front of real links of this
// package, with a real Apache: TLS 1.3 to the back end, the WebSocket carried
// as an upgrade, as it is installed. It is the one place that holds the reason
// for Options.PingEvery against the program that makes it necessary.
//
// Timeout and the member's timeout are both 3 s, so the rule of the version
// does not matter: Apache 2.4.52 takes the smaller of the two and 2.4.58 the
// larger (measured, link.PingInterval), and with equal numbers they are the
// same. Apache runs as the ordinary user with its own ServerRoot; only the
// address and the trust file of the template are swapped for those of the test,
// because the template names /etc/cd/tls.
//
// It skips only without an apache2 program, and tools/ci-must-run-user.txt
// names it, so a runner that loses the program turns red instead of green.
func TestAQuietLinkBehindApacheLivesOnlyWithAPing(t *testing.T) {
	bin, mods := findApache(t)
	dir := t.TempDir()

	server, err := noisep.Keypair(fixedReader{1})
	if err != nil {
		t.Fatalf("server keys: %v", err)
	}
	client, err := noisep.Keypair(fixedReader{2})
	if err != nil {
		t.Fatalf("client keys: %v", err)
	}

	// The back end: one route whose link pings every second, one whose link
	// does not ping at all. Each reads all the time, as the owner of a link does.
	ended := map[string]chan time.Time{"/api/pinged": make(chan time.Time, 1), "/api/quiet": make(chan time.Time, 1)}
	mux := http.NewServeMux()
	for path, every := range map[string]time.Duration{"/api/pinged": time.Second, "/api/quiet": 0} {
		done := ended[path]
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			l, err := Accept(w, r, Options{
				Subprotocol: "cd.test.v1", Prologue: noisep.PrologueSession,
				Static: server, Peer: client.Public, PingEvery: every,
			})
			if err != nil {
				return
			}
			for {
				if _, err := l.Read(ctx); err != nil {
					done <- time.Now()
					return
				}
			}
		})
	}
	cert, certPEM := selfSigned(t)
	backend := httptest.NewUnstartedServer(mux)
	backend.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13}
	backend.StartTLS()
	defer backend.Close()
	trustFile := filepath.Join(dir, "api-trust.pem")
	if err := os.WriteFile(trustFile, certPEM, 0o600); err != nil {
		t.Fatalf("trust file: %v", err)
	}
	_, backendPort, _ := net.SplitHostPort(backend.Listener.Addr().String())

	// Apache with the balancer of the template.
	const placeholder = "https://api-1.cd.test:7443"
	rendered := apache.Render([]config.WebAPI{{URL: placeholder, TLS: make([]byte, 32)}})
	if rendered == nil {
		t.Fatal("apache.Render refused the address")
	}
	text := string(rendered)
	for _, swap := range [][2]string{
		{placeholder, "https://localhost:" + backendPort},
		{config.APITrustFile, trustFile},
		{"timeout=65 ", "timeout=3 "},
	} {
		if !strings.Contains(text, swap[0]) {
			t.Fatalf("the template no longer holds %q, so this test cannot swap it", swap[0])
		}
		text = strings.ReplaceAll(text, swap[0], swap[1])
	}
	frontPort := freePort(t)
	run := filepath.Join(dir, "run")
	if err := os.MkdirAll(run, 0o700); err != nil {
		t.Fatalf("run dir: %v", err)
	}
	var conf bytes.Buffer
	fmt.Fprintf(&conf, "ServerRoot %q\nPidFile %q\nDefaultRuntimeDir %q\nMutex \"file:%s\" default\n",
		dir, filepath.Join(dir, "apache.pid"), run, run)
	fmt.Fprintf(&conf, "Listen 127.0.0.1:%s\nServerName localhost\nErrorLog %q\nTimeout 3\n",
		frontPort, filepath.Join(dir, "error.log"))
	for _, m := range []string{"mpm_event", "authz_core", "headers", "ssl", "socache_shmcb",
		"slotmem_shm", "proxy", "proxy_http", "proxy_balancer", "lbmethod_byrequests"} {
		fmt.Fprintf(&conf, "LoadModule %s_module %q\n", m, filepath.Join(mods, "mod_"+m+".so"))
	}
	conf.WriteString(text)
	confFile := filepath.Join(dir, "apache.conf")
	if err := os.WriteFile(confFile, conf.Bytes(), 0o600); err != nil {
		t.Fatalf("conf: %v", err)
	}
	if out, err := exec.Command(bin, "-f", confFile, "-t").CombinedOutput(); err != nil {
		t.Fatalf("configtest: %v\n%s", err, out)
	}
	cmd := exec.Command(bin, "-f", confFile, "-D", "FOREGROUND")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start apache: %v", err)
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	t.Cleanup(func() {
		// The whole group: the parent and the workers it started.
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-exited
		if t.Failed() {
			if log, err := os.ReadFile(filepath.Join(dir, "error.log")); err == nil {
				t.Logf("apache error log:\n%s", log)
			}
		}
	})
	waitListening(t, "127.0.0.1:"+frontPort, exited)

	type through struct {
		ws    *websocket.Conn
		start time.Time
		gone  chan time.Time
	}
	dial := func(path string) *through {
		t.Helper()
		ws, _, err := websocket.Dial(ctx, "ws://127.0.0.1:"+frontPort+path,
			&websocket.DialOptions{Subprotocols: []string{"cd.test.v1"}})
		if err != nil {
			t.Fatalf("dial %s: %v", path, err)
		}
		hs, err := noisep.Handshake(true, []byte(noisep.PrologueSession), client, server.Public, fixedReader{3})
		if err != nil {
			t.Fatalf("handshake: %v", err)
		}
		msg1, _, _, err := hs.WriteMessage(nil, nil)
		if err != nil {
			t.Fatalf("message 1: %v", err)
		}
		if err := ws.Write(ctx, websocket.MessageBinary, msg1); err != nil {
			t.Fatalf("write 1 on %s: %v", path, err)
		}
		if _, _, err := ws.Read(ctx); err != nil {
			t.Fatalf("read 2 on %s: %v", path, err)
		}
		c := &through{ws: ws, start: time.Now(), gone: make(chan time.Time, 1)}
		go func() {
			// A browser reads all the time, and that is what answers the pings.
			for {
				if _, _, err := ws.Read(ctx); err != nil {
					c.gone <- time.Now()
					return
				}
			}
		}()
		return c
	}
	pinged, quiet := dial("/api/pinged"), dial("/api/quiet")
	defer pinged.ws.CloseNow()
	defer quiet.ws.CloseNow()

	// The quiet link is cut by Apache at its 3 s: not earlier, not much later.
	select {
	case at := <-quiet.gone:
		if got := at.Sub(quiet.start); got < 2500*time.Millisecond || got > 6*time.Second {
			t.Fatalf("a link with no ping ended after %v, want about 3 s", got)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("a link with no ping outlived Apache's 3 s")
	}
	// The pinged link has by then been quiet for more than twice that, and is
	// still there at both ends.
	time.Sleep(time.Until(pinged.start.Add(8 * time.Second)))
	select {
	case at := <-pinged.gone:
		t.Fatalf("the pinged link ended after %v", at.Sub(pinged.start))
	case at := <-ended["/api/pinged"]:
		t.Fatalf("the back end of the pinged link ended after %v", at.Sub(pinged.start))
	default:
	}
}

// findApache looks for the program and its modules, and skips without them.
func findApache(t *testing.T) (bin, mods string) {
	t.Helper()
	bin, err := exec.LookPath("apache2")
	if err != nil {
		if _, serr := os.Stat("/usr/sbin/apache2"); serr != nil {
			t.Skip("no apache2 program")
		}
		bin = "/usr/sbin/apache2"
	}
	mods = "/usr/lib/apache2/modules"
	if _, err := os.Stat(filepath.Join(mods, "mod_proxy_http.so")); err != nil {
		t.Skipf("no Apache modules under %s", mods)
	}
	return bin, mods
}

// selfSigned makes a certificate for localhost that is its own trust anchor,
// which is what the trust file of the balancer holds for a real API.
func selfSigned(t *testing.T) (tls.Certificate, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "localhost"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:              []string{"localhost"},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("certificate: %v", err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key},
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("free port: %v", err)
	}
	defer l.Close()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	return port
}

func waitListening(t *testing.T, addr string, exited <-chan struct{}) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			t.Fatal("apache ended before it listened")
		default:
		}
		if c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond); err == nil {
			_ = c.Close()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("apache did not listen within 15 s")
}
