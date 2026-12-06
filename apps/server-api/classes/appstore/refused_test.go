package appstore

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// journal catches the journal lines of the function under test.
func journal(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &buf
}

const stoppedLine = "an activation was stopped by this API"

// TestTheJournalSaysWhereThisAPIStoppedAnActivation is A1 for the API: a
// refusal of its own wrote nothing but the audit line, and that one says the
// node refused. Now each leaves one line with the step and the code, and a
// refusal of the controller none, because the controller writes its own.
func TestTheJournalSaysWhereThisAPIStoppedAnActivation(t *testing.T) {
	pkg, ui := vectorPackage(t, "long file name")
	for _, c := range []struct {
		name    string
		spoil   func(af actFixture, rq *ActivateRequest)
		code    wire.Code
		want    []string // what the one line says; nil: no line at all
		notWant string
	}{
		{"a checksum the task does not name", func(af actFixture, rq *ActivateRequest) {
			rq.Params.SHA256 = bytes.Repeat([]byte{3}, 32)
			rq.Carried = af.carried(t, ctlNode, core.ActActivate, rq.Params, 0x71)
		}, wire.CodeVerify, []string{"step=package", "code=E_VERIFY", "app=org.sorglos.calculator",
			"node=" + ctlNode}, ""},
		{"parameters that do not validate", func(af actFixture, rq *ActivateRequest) {
			rq.Params.App = "Not An ID forged=line"
		}, wire.CodeVerify, []string{"step=params", "code=E_VERIFY", `app=""`}, "forged"},
		{"the controller refuses", func(af actFixture, rq *ActivateRequest) {
			af.Send.code = wire.CodeForbidden
		}, wire.CodeForbidden, nil, ""},
		{"nothing refuses", func(af actFixture, rq *ActivateRequest) {}, "", nil, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			af := newActFixture(t)
			rq := af.uploadRequest(t, ctlNode, pkg, ui, "org.sorglos.calculator", "1.0.0", nil, 0x71)
			c.spoil(af, &rq)
			buf := journal(t)
			code, err := af.St.Activate(ctx, rq)
			if code != c.code || err != nil {
				t.Fatalf("code %q, err %v, want %q", code, err, c.code)
			}
			got := buf.String()
			if n := strings.Count(got, stoppedLine); (c.want == nil && n != 0) || (c.want != nil && n != 1) {
				t.Fatalf("%d lines about it: %q", n, got)
			}
			for _, w := range c.want {
				if !strings.Contains(got, w) {
					t.Fatalf("the line lacks %q: %q", w, got)
				}
			}
			if c.notWant != "" && strings.Contains(got, c.notWant) {
				t.Fatalf("the line carries the caller's text: %q", got)
			}
		})
	}
}
