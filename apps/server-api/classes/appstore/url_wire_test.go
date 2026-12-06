package appstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sorglos-it/cirrodesk/shared/store"
)

// recordingTransport writes down every request the client would send, and
// sends none.
type recordingTransport struct{ sent []string }

func (r *recordingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r.sent = append(r.sent, req.URL.String())
	return nil, errors.New("recorded, not sent")
}

// TestNoneOfTheNineBytesLeavesTheMachine holds the second half of point 25.
// Until 02.12.2026 this case was TestWhatReallyGetsPastTheGap and measured
// which of nine bytes the contract refuses got past the fetcher's own grammar
// and through net/http: two of nine reached the wire (18.10.2026, go1.27.2).
// Download now checks the whole address with store.ValidDownloadURL first, so
// none of them reaches the HTTP client at all. The plain path is the control:
// it has to reach the client, or the recorder sees nothing and proves nothing.
func TestNoneOfTheNineBytesLeavesTheMachine(t *testing.T) {
	const host = "https://store.cd.test:8443"
	sum := sha256.Sum256([]byte("package"))
	rec := &recordingTransport{}
	st := &Stores{Client: &http.Client{Transport: rec}}
	for _, c := range []struct{ name, path string }{
		{"space", "/p q"},
		{"NUL", "/p\x00q"},
		{"DEL", "/p\x7fq"},
		{"quote", "/p\"q"},
		{"apostrophe", "/p'q"},
		{"less", "/p<q"},
		{"greater", "/p>q"},
		{"backslash", "/p\\q"},
		{"newline", "/p\nq"},
	} {
		if err := st.Download(context.Background(), host+c.path, 7, sum[:], &bytes.Buffer{}); !errors.Is(err, ErrStore) {
			t.Fatalf("%s: download err %v, want ErrStore", c.name, err)
		}
	}
	if len(rec.sent) != 0 {
		t.Fatalf("these left the fetcher for the client: %q", rec.sent)
	}
	_ = st.Download(context.Background(), host+"/pq", 7, sum[:], &bytes.Buffer{})
	if len(rec.sent) != 1 {
		t.Fatalf("the plain path did not reach the client: %q", rec.sent)
	}
}

// TestTheSurvivingBytesAtARealServer asks a real TLS server what arrives.
// Download is the caller under test, with nothing but a client in it: the
// address is all that decides here. Until 02.12.2026 the space and the
// backslash survived net/http and arrived; now neither leaves the fetcher,
// and the plain path, the control, still downloads.
func TestTheSurvivingBytesAtARealServer(t *testing.T) {
	body := []byte("package")
	sum := sha256.Sum256(body)

	got := make(chan string, 4)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- r.RequestURI
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	st := &Stores{Client: srv.Client()}
	for _, c := range []struct {
		name, path string
		arrives    bool
	}{
		{"space", "/p q", false},
		{"backslash", "/p\\q", false},
		{"plain", "/pq", true},
	} {
		var w bytes.Buffer
		err := st.Download(context.Background(), srv.URL+c.path, int64(len(body)), sum[:], &w)
		select {
		case arrived := <-got:
			if !c.arrives {
				t.Fatalf("%s ARRIVED at the server as %q (download err=%v)", c.name, arrived, err)
			}
		default:
			if c.arrives {
				t.Fatalf("%s never reached the server (download err=%v)", c.name, err)
			}
		}
		if (err == nil) != c.arrives {
			t.Fatalf("%s: download err %v", c.name, err)
		}
	}
}

// TestWhatThePathMayDoAtTheStore asks the other half of the same gap: not
// which bytes survive, but what a path may SAY. store.ValidPath refuses dot
// segments for a relative address; an absolute one never meets it. What a
// store server then sees is measured here, not assumed.
func TestWhatThePathMayDoAtTheStore(t *testing.T) {
	body := []byte("package")
	sum := sha256.Sum256(body)

	got := make(chan string, 8)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- r.RequestURI
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	st := &Stores{Client: srv.Client()}
	for _, c := range []struct{ name, path string }{
		{"dot segments", "/apps/../../../etc/passwd"},
		{"encoded dots", "/apps/%2e%2e/%2e%2e/x"},
		{"query", "/x.cd?token=secret&a=b"},
		{"double slash", "//evil.example/x.cd"},
		{"semicolon", "/x.cd;jsessionid=1"},
	} {
		u := srv.URL + c.path
		if !store.ValidDownloadURL(u) {
			t.Logf("%-13s the fetcher refuses it", c.name)
			continue
		}
		var w bytes.Buffer
		err := st.Download(context.Background(), u, int64(len(body)), sum[:], &w)
		select {
		case arrived := <-got:
			t.Logf("%-13s ARRIVED as %q (err=%v)", c.name, arrived, err)
		default:
			t.Logf("%-13s never reached the server (err=%v)", c.name, err)
		}
	}
}

// TestTheProposedFixWouldNotCloseTheTraversal is the finding that matters most
// about point 25, and it is about the cure, not the disease.
//
// Point 25 said the fix is an exported store.ValidDownloadURL -- the same
// grammar as store.validHTTPSURL, written large. Measured on 18.10.2026: that
// grammar refuses nine BYTES and says nothing about dot segments, while
// store.ValidPath, which guards the relative branch, refuses them outright.
// The fix landed on 02.12.2026 as exactly that grammar, so
// "/apps/../../../etc/passwd" still walks through on the absolute branch and
// is still refused on the relative one -- the two halves of one contract keep
// disagreeing, only more quietly. Whether the absolute branch refuses dot
// segments too is a change of the grammar, and open.
func TestTheProposedFixWouldNotCloseTheTraversal(t *testing.T) {
	const base = "https://store.cd.test:8443"
	const traversal = "apps/../../../etc/passwd"

	if store.ValidPath(traversal) {
		t.Fatalf("store.ValidPath accepts %q -- the relative branch has changed, redo this", traversal)
	}
	abs := base + "/" + traversal
	if !store.ValidDownloadURL(abs) {
		t.Fatalf("the contract grammar refuses %q after all -- it learnt about dot segments, delete this case", abs)
	}
	if _, ok := PackageURL(base, abs); !ok {
		t.Fatalf("the fetcher refuses %q after all", abs)
	}
	t.Logf("the same path: refused as relative, accepted as absolute by BOTH the fetcher and the contract grammar")
}
