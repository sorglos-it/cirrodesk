package journal

import (
	"errors"
	"net"
	"path/filepath"
	"testing"
	"time"
)

// TestNoticeWritesOneEntry reads what Notice sends, on a socket of this run in
// the place of journald's, and holds it to the bytes of the native protocol.
// Windows has no datagram socket of this kind, so the case says so and stops
// there; it runs on the linux runner.
func TestNoticeWritesOneEntry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "journal.sock")
	l, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: path, Net: "unixgram"})
	if err != nil {
		t.Skipf("no unixgram socket on this system, the case runs on linux: %v", err)
	}
	defer l.Close()
	old := Socket
	Socket = path
	defer func() { Socket = old }()

	if err := Notice("Der Vertrauensanker steht jetzt auf Fassung 2."); err != nil {
		t.Fatalf("Notice: %v", err)
	}
	if err := l.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4096)
	n, _, err := l.ReadFrom(buf)
	if err != nil {
		t.Fatalf("nothing arrived: %v", err)
	}
	want := "PRIORITY=5\nSYSLOG_IDENTIFIER=cd-api\nMESSAGE=Der Vertrauensanker steht jetzt auf Fassung 2.\n"
	if got := string(buf[:n]); got != want {
		t.Fatalf("entry\n%q\nwant\n%q", got, want)
	}
}

// TestNoticeRefusesALineBreak: a line break would let the text after it pose
// as a field of its own, so the line is refused before anything is sent.
func TestNoticeRefusesALineBreak(t *testing.T) {
	old := Socket
	// A socket that cannot exist: if the refusal came after the dial, the
	// case would see a dial error and not ErrLine.
	Socket = filepath.Join(t.TempDir(), "none")
	defer func() { Socket = old }()
	if err := Notice("eins\nPRIORITY=0"); !errors.Is(err, ErrLine) {
		t.Fatalf("a line with a line break answered %v", err)
	}
}
