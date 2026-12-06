package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/sorglos-it/cirrodesk/shared/wire"
)

func testCall() Call {
	return Call{User: "ISEhISEhISEhISEhISEhIQ", UserName: "admin", App: "org.sorglos.terminal", Service: "terminal",
		Action: "shell", Version: "1.0.0", Params: json.RawMessage(`{"cols":80}`)}
}

func TestEnv(t *testing.T) {
	got := testCall().Env()
	want := []string{
		"CD_ACTION=shell",
		"CD_APP=org.sorglos.terminal",
		"CD_DATA=/data",
		`CD_PARAMS={"cols":80}`,
		"CD_SERVICE=terminal",
		"CD_START=0",
		"CD_USER=ISEhISEhISEhISEhISEhIQ",
		"CD_USER_NAME=admin",
		"CD_VERSION=1.0.0",
		"LANG=C.UTF-8",
		"PATH=" + Path,
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q", got)
	}
	start := Call{App: "org.sorglos.firewall", Service: "rules", Action: "start", Version: "2.1.0", Start: true}
	if err := start.Validate(); err != nil || !slices.Contains(start.Env(), "CD_START=1") || !slices.Contains(start.Env(), "CD_USER=") {
		t.Errorf("start action: %v %q", err, start.Env())
	}
}

// TestEnvParamsCompact checks that a line break between JSON tokens in Params
// does not survive into the environment: it would let an app forge log lines
// once the controller logs the environment one line per entry.
func TestEnvParamsCompact(t *testing.T) {
	c := testCall()
	c.Params = json.RawMessage("{\"cols\":80,\n\"x\":\"y\"}")
	if err := c.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	want := `CD_PARAMS={"cols":80,"x":"y"}`
	if !slices.Contains(c.Env(), want) {
		t.Errorf("got %q, want %q in env", c.Env(), want)
	}
}

func TestValidate(t *testing.T) {
	for name, mutate := range map[string]func(*Call){
		"app":               func(c *Call) { c.App = "Terminal" },
		"action":            func(c *Call) { c.Action = "rm -rf" },
		"params":            func(c *Call) { c.Params = json.RawMessage(`[1]`) },
		"user":              func(c *Call) { c.User = "root" },
		"start with user":   func(c *Call) { c.Start = true },
		"name with newline": func(c *Call) { c.UserName = "admin\nCD_USER=x" },
		"name with NUL":     func(c *Call) { c.UserName = "admin\x00" },
	} {
		c := testCall()
		mutate(&c)
		if err := c.Validate(); err != ErrCall {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestResult(t *testing.T) {
	if c := Result(0, false, nil); c.Status != wire.StatusOK {
		t.Errorf("exit 0: %+v", c)
	}
	c := Result(2, false, nil)
	if c.Code != wire.CodeExit || c.ExitCode == nil || *c.ExitCode != 2 || c.Message != "Dienst mit Code 2 beendet." || c.Validate() != nil {
		t.Errorf("exit 2: %+v", c)
	}
	if c := Result(-1, true, nil); c.Code != wire.CodeTimeout {
		t.Errorf("timeout: %+v", c)
	}
	if c := Result(-1, false, errors.New("no container")); c.Code != wire.CodeUnreachable {
		t.Errorf("start error: %+v", c)
	}
	if c := Result(-1, false, nil); c.Code != wire.CodeExit || c.ExitCode != nil || c.Validate() != nil {
		t.Errorf("killed: %+v", c)
	}
	// The reserved code is an idle end and no crash; its neighbours stay
	// ordinary exits, and a limit that ran out still wins over it.
	if c := Result(ExitIdle, false, nil); c.Code != wire.CodeIdle || c.ExitCode != nil ||
		c.Message != "Nach langer Untätigkeit beendet." || c.Validate() != nil {
		t.Errorf("exit %d: %+v", ExitIdle, c)
	}
	for _, code := range []int{ExitIdle - 1, ExitIdle + 1} {
		if c := Result(code, false, nil); c.Code != wire.CodeExit || c.ExitCode == nil || *c.ExitCode != code {
			t.Errorf("exit %d: %+v", code, c)
		}
	}
	if c := Result(ExitIdle, true, nil); c.Code != wire.CodeTimeout {
		t.Errorf("exit %d after the time limit: %+v", ExitIdle, c)
	}
}

// TestEchoService runs the reference service the way the controller does,
// only without a container.
func TestEchoService(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("reference service needs a POSIX shell")
	}
	for _, exit := range []int{0, 2} {
		c := testCall()
		c.Params = json.RawMessage(`{"exit":` + string(rune('0'+exit)) + `}`)
		cmd := exec.Command("sh", filepath.Join("..", "testdata", "service", "echo.sh"))
		cmd.Env = c.Env()
		cmd.Stdin = bytes.NewReader([]byte("cp -r a b\n"))
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		var exitErr *exec.ExitError
		if err != nil && !errors.As(err, &exitErr) {
			t.Fatal(err)
		}
		got := Result(cmd.ProcessState.ExitCode(), false, nil)
		if stdout.String() != "cp -r a b\n" || (exit == 0) != (got.Status == wire.StatusOK) {
			t.Errorf("exit %d: stdout %q, close %+v, stderr %q", exit, stdout.String(), got, stderr.String())
		}
	}
}
