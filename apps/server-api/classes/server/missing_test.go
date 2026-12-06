package server

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/dbopen"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/dbapi/memstore"
	"github.com/sorglos-it/cirrodesk/shared/trust"
)

func TestAbsenceSaysOnceGoneAndOnceBack(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(old)

	// api-1 is this API: it is never checked, so it is never named.
	nodes := []trust.Node{{ID: "ctl-1", Kind: trust.NodeController}, {ID: "api-1", Kind: trust.NodeAPI}}
	up := false
	var a absence
	round := func() { a.check(nodes, "api-1", 100, func(trust.Node) (bool, int64) { return up, 0 }) }

	round()
	if buf.Len() != 0 {
		t.Fatalf("one round without a tunnel is a restart, not a loss: %q", buf.String())
	}
	round()
	round()
	round()
	if n := strings.Count(buf.String(), "is missing"); n != 1 {
		t.Fatalf("missing said %d times, want 1: %q", n, buf.String())
	}
	if !strings.Contains(buf.String(), "node=ctl-1") || strings.Contains(buf.String(), "api-1") {
		t.Fatalf("wrong node named: %q", buf.String())
	}
	up = true
	round()
	round()
	if n := strings.Count(buf.String(), "is back"); n != 1 {
		t.Fatalf("back said %d times, want 1: %q", n, buf.String())
	}

	// Gone for one round and back: nothing to say either way.
	buf.Reset()
	up = false
	round()
	up = true
	round()
	if buf.Len() != 0 {
		t.Fatalf("a short gap was reported: %q", buf.String())
	}

	// Taken out of the list while missing: forgotten, not reported back.
	up = false
	round()
	round()
	buf.Reset()
	nodes = nodes[1:]
	round()
	if buf.Len() != 0 || len(a.rounds) != 0 || len(a.last) != 0 {
		t.Fatalf("an unlisted node is still tracked: %q %v %v", buf.String(), a.rounds, a.last)
	}
}

// TestAbsenceTellsSinceWhen holds what the shell shows (A8a): no since while a
// part is up or away for one round only, and once it counts as missing the
// last round that saw it - or, for a part never seen, the first round that
// looked, which is all this API can know.
func TestAbsenceTellsSinceWhen(t *testing.T) {
	nodes := []trust.Node{{ID: "ctl-1", Kind: trust.NodeController}, {ID: "ctl-2", Kind: trust.NodeController}}
	var a absence
	if up, since := a.Part("ctl-1"); up || since != 0 {
		t.Fatalf("a node no round looked at: up %v since %d", up, since)
	}
	up := map[string]bool{"ctl-1": true}
	round := func(now int64) {
		a.check(nodes, "api-1", now, func(n trust.Node) (bool, int64) { return up[n.ID], 0 })
	}
	round(60)
	if ok, since := a.Part("ctl-1"); !ok || since != 0 {
		t.Fatalf("ctl-1 up: %v %d", ok, since)
	}
	up["ctl-1"] = false
	round(120)
	if ok, since := a.Part("ctl-1"); ok || since != 0 {
		t.Fatalf("one round away is not missing: %v %d", ok, since)
	}
	round(180)
	if ok, since := a.Part("ctl-1"); ok || since != 60 {
		t.Fatalf("ctl-1 missing since %d (up %v), want 60", since, ok)
	}
	if _, since := a.Part("ctl-2"); since != 60 {
		t.Fatalf("ctl-2 never seen: since %d, want the first round 60", since)
	}
	up["ctl-1"] = true
	round(240)
	if ok, since := a.Part("ctl-1"); !ok || since != 0 {
		t.Fatalf("ctl-1 back: %v %d", ok, since)
	}
}

// TestHeartbeatsTellAPIsApart runs two APIs on one database: each sees the
// other while its heartbeat changes, sees it down once it stood still for
// beatFresh and missing two rounds later, and names when IT last saw the
// heartbeat change -- by its own clock, never the writer's.
func TestHeartbeatsTellAPIsApart(t *testing.T) {
	ctx := context.Background()
	db := memstore.New()
	nodes := []trust.Node{{ID: "api-1", Kind: trust.NodeAPI}, {ID: "api-2", Kind: trust.NodeAPI}}
	no := func(string) bool { return false }
	base := time.Unix(1790000000, 0)
	var one, two absence
	beat := func(a *absence, self string, sec int64) {
		at := base.Add(time.Duration(sec) * time.Second)
		a.check(nodes, self, at.Unix(), a.beats(ctx, db, nodes, self, at, no))
	}
	for _, sec := range []int64{60, 120, 180} {
		// api-1's clock runs an hour ahead: nothing below may depend on it.
		beat(&one, "api-1", sec+3600)
		beat(&two, "api-2", sec+1)
	}
	if up, since := two.Part("api-1"); !up || since != 0 {
		t.Fatalf("api-1 beats and is not up: %v %d", up, since)
	}
	// api-1 stops after api-2 saw its last change at 181.
	for _, sec := range []int64{241, 301, 361} {
		beat(&two, "api-2", sec)
		if up, _ := two.Part("api-1"); !up {
			t.Fatalf("at %d, %ds after the last change, api-1 is down already", sec, sec-181)
		}
	}
	beat(&two, "api-2", 421)
	if up, since := two.Part("api-1"); up || since != 0 {
		t.Fatalf("one round down is not missing: %v %d", up, since)
	}
	beat(&two, "api-2", 481)
	if up, since := two.Part("api-1"); up || since != base.Unix()+181 {
		t.Fatalf("api-1 missing since %d (up %v), want %d", since, up, base.Unix()+181)
	}
	// A reader that starts afresh cannot know more than its own first look.
	var three absence
	for _, sec := range []int64{600, 660, 720, 780, 840, 900} {
		beat(&three, "api-2", sec)
	}
	if up, since := three.Part("api-1"); up || since != base.Unix()+600 {
		t.Fatalf("after a restart api-1: up %v since %d, want the first look %d", up, since, base.Unix()+600)
	}
	// Only a node of the trust list writes: a self the list does not hold
	// as an API leaves no row.
	var stray absence
	at := base.Add(time.Hour)
	stray.check(nodes, "api-9", at.Unix(), stray.beats(ctx, db, nodes, "api-9", at, no))
	if _, err := db.BlobGet(ctx, dbapi.BlobSetting, SettingSeen+"api-9"); err == nil {
		t.Fatal("an API outside the trust list wrote a heartbeat")
	}
}

// TestDatabaseNodesAreWatchedBesideTheTrustList: the probe's nodes go missing
// and come back like the trust list's, a round of the trust list does not
// forget them, and a cluster smaller than cfg is said once and once again
// when it is whole.
func TestDatabaseNodesAreWatchedBesideTheTrustList(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(old)

	const db1, db2 = "db-1.cd.test:3306", "db-2.cd.test:3306"
	var a absence
	nodes := []trust.Node{{ID: "api-1", Kind: trust.NodeAPI}}
	round := func(now int64, up2 bool) {
		a.checkDB([]dbopen.NodeState{{Node: db1, Up: true, Size: map[bool]int{true: 2, false: 1}[up2]}, {Node: db2, Up: up2}}, now)
		a.check(nodes, "api-1", now, func(trust.Node) (bool, int64) { return true, 0 })
	}
	round(100, true)
	round(160, false)
	if up, since := a.Part(db2); up || since != 0 {
		t.Fatalf("one round away is no loss: %v %d", up, since)
	}
	if n := strings.Count(buf.String(), "smaller than configured"); n != 1 {
		t.Fatalf("short cluster said %d times: %q", n, buf.String())
	}
	round(220, false)
	if up, since := a.Part(db2); up || since != 100 {
		t.Fatalf("missing db node: %v %d", up, since)
	}
	if up, _ := a.Part(db1); !up {
		t.Fatal("the synced node is not up")
	}
	if strings.Count(buf.String(), "is missing") != 1 || !strings.Contains(buf.String(), "node="+db2) ||
		!strings.Contains(buf.String(), "kind=db") || strings.Count(buf.String(), "smaller than configured") != 1 {
		t.Fatalf("log %q", buf.String())
	}
	round(280, true)
	if up, _ := a.Part(db2); !up {
		t.Fatal("db node not back")
	}
	if !strings.Contains(buf.String(), "is back") || !strings.Contains(buf.String(), "whole again") {
		t.Fatalf("log %q", buf.String())
	}
	// A probe without nodes (SQLite, or cfg changed) forgets them.
	a.checkDB(nil, 340)
	if up, since := a.Part(db1); up || since != 0 {
		t.Fatalf("forgotten node still answers: %v %d", up, since)
	}
}
