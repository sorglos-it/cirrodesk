// Package journal writes one line into the systemd journal of this machine.
//
// It is for the steps root runs by hand. Their output goes to a terminal and
// is gone with it, while what a service prints lands in the journal by itself.
// cd-api anchor (A29, E) moves the trust anchor outside the database, and the
// decision asks for exactly that to stand in the journal.
package journal

import (
	"errors"
	"net"
	"strings"
)

// Socket is where journald takes entries in its native protocol
// (systemd.journal-fields(7), sd_journal_sendv). It is a variable so that a
// case can put a socket of its own in its place.
var Socket = "/run/systemd/journal/socket"

// ErrLine reports a line with a line break in it. In the native protocol a
// line break ends the field, so whatever follows it would be read as a field
// of its own -- a second MESSAGE or a PRIORITY the caller never meant.
var ErrLine = errors.New("journal: a line may not contain a line break")

// Notice writes msg with priority notice, under the identifier cd-api
// (journalctl -t cd-api).
func Notice(msg string) error {
	if strings.ContainsAny(msg, "\n") {
		return ErrLine
	}
	c, err := net.Dial("unixgram", Socket)
	if err != nil {
		return err
	}
	defer c.Close()
	_, err = c.Write([]byte("PRIORITY=5\nSYSLOG_IDENTIFIER=cd-api\nMESSAGE=" + msg + "\n"))
	return err
}
