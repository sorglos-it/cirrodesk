package appstore

import (
	"errors"
	"testing"

	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/dbapi"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

const keptApp = "org.sorglos.calculator"

// kept leaves af with the row Uninstall with KeepData writes: no version, the
// node and store kept. The sents of the setup are cleared, so a case counts
// only what DeleteData sends.
func kept(t *testing.T, af actFixture) {
	t.Helper()
	af.activated(t, "long file name", keptApp, 0x90)
	p := &core.UninstallParams{App: keptApp, KeepData: true}
	if code, err := af.St.Uninstall(ctx, UninstallRequest{
		Carried: af.carried(t, ctlNode, core.ActUninstall, p, 0x91), Params: p}); code != "" || err != nil {
		t.Fatalf("Uninstall: code %q, err %v", code, err)
	}
	af.Send.sents = nil
}

func deleteData(t *testing.T, af actFixture, node string, id byte) (wire.Code, error) {
	t.Helper()
	p := &core.AppParams{App: keptApp}
	return af.St.DeleteData(ctx, DeleteDataRequest{
		Carried: af.carried(t, node, core.ActDeleteData, p, id), Params: p})
}

// deletes counts the delete-data calls the controller got.
func deletes(af actFixture) int {
	n := 0
	for _, s := range af.Send.sents {
		if s.action == core.ActDeleteData {
			n++
		}
	}
	return n
}

// notes counts the log lines DeleteData writes.
func notes(t *testing.T, af actFixture) int {
	t.Helper()
	entries, err := af.St.Log.Query(ctx, core.LogQuery{Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		if e.Kind == core.LogApp && e.App == keptApp && e.Detail == "aufgehobene Daten gelöscht" {
			n++
		}
	}
	return n
}

// TestDeleteDataTakesTheKeptRow: the controller deletes, then the row that
// recorded the data goes, one log line says so -- and a repeat answers ok
// without asking the controller again or writing a second line.
func TestDeleteDataTakesTheKeptRow(t *testing.T) {
	af := newActFixture(t)
	kept(t, af)
	if code, err := deleteData(t, af, ctlNode, 0x92); code != "" || err != nil {
		t.Fatalf("DeleteData: code %q, err %v", code, err)
	}
	if n := deletes(af); n != 1 || af.Send.sents[0].node != ctlNode {
		t.Fatalf("the controller got %d delete-data calls: %+v", n, af.Send.sents)
	}
	if _, err := af.S.DB.AppGet(ctx, keptApp); !errors.Is(err, dbapi.ErrNotFound) {
		t.Fatalf("the row of kept data outlived its deletion: %v", err)
	}
	if n := notes(t, af); n != 1 {
		t.Fatalf("%d log lines, want 1", n)
	}
	if code, err := deleteData(t, af, ctlNode, 0x93); code != "" || err != nil {
		t.Fatalf("the repeat: code %q, err %v", code, err)
	}
	if n := deletes(af); n != 1 {
		t.Fatalf("the repeat asked the controller again: %d calls", n)
	}
	if n := notes(t, af); n != 1 {
		t.Fatalf("the repeat wrote a log line: %d lines", n)
	}
}

// TestDeleteDataLeavesAnInstalledApp: the data of an installed app is the data
// it runs on. E_FORBIDDEN, and neither the controller nor the row is touched.
func TestDeleteDataLeavesAnInstalledApp(t *testing.T) {
	af := newActFixture(t)
	af.activated(t, "long file name", keptApp, 0x94)
	af.Send.sents = nil
	before, err := af.S.DB.AppGet(ctx, keptApp)
	if err != nil {
		t.Fatal(err)
	}
	if code, err := deleteData(t, af, ctlNode, 0x95); code != wire.CodeForbidden || err != nil {
		t.Fatalf("code %q, err %v, want E_FORBIDDEN", code, err)
	}
	if n := deletes(af); n != 0 {
		t.Fatalf("the controller was asked to delete the data of an installed app")
	}
	after, err := af.S.DB.AppGet(ctx, keptApp)
	if err != nil || after.Version != before.Version {
		t.Fatalf("the row changed: %+v (%v)", after, err)
	}
}

// TestDeleteDataOnAnotherNode: a task for another node than the row's would
// delete nothing where the data lies and then drop the only record of it.
func TestDeleteDataOnAnotherNode(t *testing.T) {
	af := newActFixture(t)
	kept(t, af)
	if code, err := deleteData(t, af, plainNode, 0x96); code != wire.CodeForbidden || err != nil {
		t.Fatalf("code %q, err %v, want E_FORBIDDEN", code, err)
	}
	if n := deletes(af); n != 0 {
		t.Fatalf("the controller was asked")
	}
	if _, err := af.S.DB.AppGet(ctx, keptApp); err != nil {
		t.Fatalf("the row went: %v", err)
	}
}

// TestDeleteDataTheControllerRefuses: its code goes back and the row stays,
// so the data stays on record as long as it lies on the node.
func TestDeleteDataTheControllerRefuses(t *testing.T) {
	af := newActFixture(t)
	kept(t, af)
	af.Send.code = wire.CodeUnreachable
	if code, err := deleteData(t, af, ctlNode, 0x97); code != wire.CodeUnreachable || err != nil {
		t.Fatalf("code %q, err %v, want E_UNREACHABLE", code, err)
	}
	if _, err := af.S.DB.AppGet(ctx, keptApp); err != nil {
		t.Fatalf("the row went although the controller said no: %v", err)
	}
	if n := notes(t, af); n != 0 {
		t.Fatalf("%d log lines for a deletion that did not happen", n)
	}
}

// TestDeleteDataBrokenOffAfterTheController: the controller deleted and the
// row could not be removed. The row stays, and a repeat with the database
// whole again deletes on the controller once more and then takes the row.
func TestDeleteDataBrokenOffAfterTheController(t *testing.T) {
	af := newActFixture(t)
	kept(t, af)
	af.S.DB = &failDB{Store: af.S.DB, fail: "appdelete"}
	if code, err := deleteData(t, af, ctlNode, 0x98); code != wire.CodeInternal || !errors.Is(err, errBroken) {
		t.Fatalf("code %q, err %v", code, err)
	}
	if _, err := af.S.DB.AppGet(ctx, keptApp); err != nil {
		t.Fatalf("the row went: %v", err)
	}
	af.S.DB = af.S.DB.(*failDB).Store
	if code, err := deleteData(t, af, ctlNode, 0x99); code != "" || err != nil {
		t.Fatalf("the repeat: code %q, err %v", code, err)
	}
	if n := deletes(af); n != 2 {
		t.Fatalf("the controller got %d delete-data calls, want 2", n)
	}
	if _, err := af.S.DB.AppGet(ctx, keptApp); !errors.Is(err, dbapi.ErrNotFound) {
		t.Fatalf("the row outlived the repeat: %v", err)
	}
}
