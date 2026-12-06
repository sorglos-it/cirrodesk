package login

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/state"
	"github.com/sorglos-it/cirrodesk/shared/config"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/session"
	"github.com/sorglos-it/cirrodesk/shared/trust"
	"github.com/sorglos-it/cirrodesk/shared/trust/trusttest"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// TestAnOlderDatabaseIsAWallUntilRootResetsTheAnchor is the reason A29 orders
// the way back (E) before the anchor on every API server (B to D). A backup of
// the database put back under a pin that has moved on since: the pin names a
// version the rows no longer carry, so the API reads no list at all and every
// login answers E_NOT_SET_UP -- for a name that exists as for one that does
// not, and the setup it points to fails on the row that is still there. Then
// root runs the step (state.ResetAnchor, cd-api anchor), and the same API
// signs in again on the version the database holds.
func TestAnOlderDatabaseIsAWallUntilRootResetsTheAnchor(t *testing.T) {
	h, fx := newFixture(t)
	// The pin as the setup or a pairing leaves it, then two versions that
	// move it on to 3 by themselves.
	if err := config.SaveAnchor(h.S.AnchorFile, trust.Anchor{Seq: 1, Hash: trust.Hash(fx.Signed)}); err != nil {
		t.Fatalf("SaveAnchor: %v", err)
	}
	prev := fx.Signed
	var second trust.Version
	for seq := 2; seq <= 3; seq++ {
		prev = fx.Passkey.Sign(t, trusttest.Next(t, prev))
		v, err := h.S.AddVersion(ctx, prev)
		if err != nil {
			t.Fatalf("version %d: %v", seq, err)
		}
		if seq == 2 {
			second = v
		}
	}
	if a, err := config.LoadAnchor(h.S.AnchorFile); err != nil || a.Seq != 3 {
		t.Fatalf("the pin did not move on to 3: %v %v", a.Seq, err)
	}
	// The backup put back was taken at version 2.
	if err := h.S.DB.BlobDelete(ctx, dbapi.BlobTrust, "3"); err != nil {
		t.Fatalf("drop row 3: %v", err)
	}
	// A server that starts on that database, under the file of this machine.
	cold := New(state.New(h.S.Cfg, h.S.DB, h.S.Box, h.S.Pin))
	cold.S.AnchorFile = h.S.AnchorFile
	cold.S.Now = h.S.Now
	body := `{"name":"` + fx.PasswordName + `"}`

	w := httptest.NewRecorder()
	cold.Start(w, jsonPost(session.PathLoginStart, body))
	if w.Code != session.HTTPStatus(wire.CodeNotSetUp) || !bytes.Contains(w.Body.Bytes(), []byte(wire.CodeNotSetUp)) {
		t.Fatalf("before the step: %d %s, want the wall (%s)", w.Code, w.Body, wire.CodeNotSetUp)
	}

	a, err := cold.S.ResetAnchor(ctx)
	if err != nil {
		t.Fatalf("ResetAnchor: %v", err)
	}
	if a.Seq != 2 || !bytes.Equal(a.Hash, second.Hash) {
		t.Fatalf("the step pinned version %d, want 2 as the database holds it", a.Seq)
	}

	w = httptest.NewRecorder()
	cold.Start(w, jsonPost(session.PathLoginStart, body))
	if w.Code != http.StatusOK {
		t.Fatalf("after the step: %d %s, want 200", w.Code, w.Body)
	}
	if v, err := cold.S.Trust(ctx); err != nil || v.List.Seq != 2 {
		t.Fatalf("after the step the API runs on %v: %v", v.List, err)
	}
}
