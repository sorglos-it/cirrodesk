package appstore

import (
	"strings"
	"testing"

	"github.com/sorglos-it/cirrodesk/shared/store"
	"github.com/sorglos-it/cirrodesk/shared/trust"
)

// FuzzPackageURL feeds whatever a catalog may carry as a package address into
// PackageURL and pins what the fetcher guarantees: an accepted address is
// https, carries no "#", is at most 512 bytes, has a host trust accepts and
// passes the contract's grammar for a download address
// (store.ValidDownloadURL), path and query included; and a relative address
// only ever grows into its base.
//
// The base is fixed to a valid store address, so every failure is about u.
func FuzzPackageURL(f *testing.F) {
	const base = "https://store.cd.test:8443"

	// Something valid, and something a hair off.
	f.Add("apps/mail/1.2.3.cd")
	f.Add("apps/mail/1.2.3.cd\x00")
	f.Add("https://store.cd.test:8443/apps/mail/1.2.3.cd?token=x")
	f.Add("https://127.0.0.1:1/x.cd")
	f.Add("https://a/x<y")

	f.Fuzz(func(t *testing.T, u string) {
		full, ok := PackageURL(base, u)
		if !ok {
			if full != "" {
				t.Fatalf("refused %q but returned %q", u, full)
			}
			return
		}
		if !strings.HasPrefix(full, "https://") {
			t.Fatalf("accepted %q -> %q: not https", u, full)
		}
		if strings.Contains(full, "#") {
			t.Fatalf("accepted %q -> %q: carries a fragment", u, full)
		}
		// 512 and not a constant: the number shared/README.md names for a
		// download address, so a changed bound shows here.
		if len(full) > 512 {
			t.Fatalf("accepted %q -> %q: %d bytes", u, full, len(full))
		}
		rest, _ := strings.CutPrefix(full, "https://")
		authority, _, _ := strings.Cut(rest, "/")
		if !trust.ValidHost(authority) && !trust.ValidHostPort(authority) {
			t.Fatalf("accepted %q -> %q: host %q", u, full, authority)
		}
		if !store.ValidDownloadURL(full) {
			t.Fatalf("accepted %q -> %q: the contract refuses it", u, full)
		}
		if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(full, base+"/") {
			t.Fatalf("relative %q left the base: %q", u, full)
		}
	})
}

// TestPackageURLRefusesWhatTheContractRefuses holds that the gap of point 25
// and point 45 is closed. Until 02.12.2026 this case was
// TestPackageURLAcceptsWhatTheContractRefuses and measured the gap: the
// fetcher's own grammar cut the address at the first "/" and never looked at
// path or query, so every address below got through. The fetcher now asks
// store.ValidDownloadURL, which walks every byte of path and query.
func TestPackageURLRefusesWhatTheContractRefuses(t *testing.T) {
	const base = "https://store.cd.test:8443"
	// Every one of these carries a byte store.ValidDownloadURL refuses in a path.
	for _, u := range []string{
		"https://a/ ",
		"https://a/\x00",
		"https://a/\x7f",
		"https://a/x\"y",
		"https://a/x'y",
		"https://a/x<y",
		"https://a/x>y",
		"https://a/x\\y",
		"https://a/x\ny",
	} {
		if full, ok := PackageURL(base, u); ok {
			t.Fatalf("%q: the fetcher takes it as %q -- the gap of point 25 is back", u, full)
		}
	}
	// The same for the relative branch, which goes through store.ValidPath.
	for _, u := range []string{"a/ ", "a/\x00", "a/x<y"} {
		if store.ValidPath(u) {
			t.Fatalf("store.ValidPath accepts %q", u)
		}
		if _, ok := PackageURL(base, u); ok {
			t.Fatalf("relative %q got through", u)
		}
	}
}
