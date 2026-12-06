package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/sorglos-it/cirrodesk/shared/backup"
	"github.com/sorglos-it/cirrodesk/shared/enc"
	"github.com/sorglos-it/cirrodesk/shared/internal/golden"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

func backupExamples() map[string]any {
	list := BackupList{KeyID: "b23e9df0d7bf7b72", SameDevice: true, Free: 21474836480,
		Job: &BackupJob{Kind: JobBackup, Run: "2026-12-06T121000Z", State: JobOK, Started: 1796558600, Ended: 1796558700},
		Runs: []BackupRun{{Run: "2026-12-06T121000Z", Program: "cd-controller 1.2.3", Parts: []BackupPart{
			{Part: backup.PartState, Size: 4096},
			{Part: backup.AppPart("org.sorglos.terminal"), Size: 1048576, AppVersion: "1.0.0"},
		}}}}
	return map[string]any{
		"cd.backup/controller/backup":      BackupStarted{Run: "2026-12-06T121000Z"},
		"cd.backup/controller/list":        list,
		"cd.backup/controller/restore-app": RestoreAppParams{Run: "2026-12-06T121000Z", App: "org.sorglos.terminal"},
		"cd.backup/api/list": BackupList{KeyID: "0123456789abcdef", Free: 1 << 30, Runs: []BackupRun{
			{Run: "2026-12-06T121000Z", Program: "cd-api 1.2.3", Parts: []BackupPart{{Part: backup.PartAPI, Size: 8192}}}}},
	}
}

// TestBackupExamples: the examples of cd.backup are shared/testdata/core-backup.json,
// for the shell's tests, and read back as the shell reads a result.
func TestBackupExamples(t *testing.T) {
	ex := backupExamples()
	budget := enc.Budget{Size: wire.MaxCallResult, Items: map[string]int{"runs": 64, "runs/*/parts": backup.MaxParts}}
	for name, v := range ex {
		b, err := EncodeResult(v)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		back := reflect.New(reflect.TypeOf(v))
		if err := budget.Decode(b, back.Interface()); err != nil {
			t.Fatalf("%s does not read back: %v", name, err)
		}
		if again, _ := json.Marshal(back.Elem().Interface()); !bytes.Equal(again, b) {
			t.Errorf("%s reads back as %s", name, again)
		}
	}
	if b, _ := EncodeResult(BackupList{KeyID: "0123456789abcdef"}); !bytes.Contains(b, []byte(`"runs":[]`)) {
		t.Errorf("an empty list of runs is %s", b)
	}
	golden.Check(t, *update, "core-backup.json", ex)
}

func TestRestoreAppParams(t *testing.T) {
	a := action(t, AppBackup, ServiceController, ActRestoreApp)
	good := `{"run":"2026-12-06T121000Z","app":"org.sorglos.terminal"}`
	if _, err := ParseParams(a, json.RawMessage(good)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`{"run":"../2026-12-06T121000Z","app":"org.sorglos.terminal"}`,
		`{"run":"2026-12-06T121000Z","app":"cd.users"}`,
		`{"run":"2026-12-06T121000Z"}`,
		`{"run":"2026-12-06T121000Z","app":"org.sorglos.terminal","path":"/etc"}`,
	} {
		if _, err := ParseParams(a, json.RawMessage(bad)); !errors.Is(err, ErrParams) {
			t.Errorf("%s: %v", bad, err)
		}
	}
	// Without a task the rule answers as for any params: critical.
	if c, err := RuleFor(a).Critical(nil); err != nil || !c {
		t.Errorf("restore-app without params: %v %v", c, err)
	}
}
