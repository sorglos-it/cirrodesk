// Package backup is the format of a CirroDesk backup (A22): one file per part
// of a machine (".cdb"), and the index of a run ("inhalt.json"). Controller and
// API write it, and the same programs read it back - on this machine after a
// restart, or on a new one after a loss, possibly in a later release. That is
// why it is a contract and lives here, with vectors in shared/testdata/backup.json.
//
// A .cdb file is
//
//	"CDBACKUP" | header length (2 bytes, big endian) | header (JSON) |
//	ciphertext (AES-256-CTR, IV from the header) | tag (HMAC-SHA256, 32 bytes)
//
// and the tag covers everything in front of it: encrypt-then-MAC, both from the
// standard library, so nothing of the construction is ours but the order of
// the fields. Encryption and tag have keys of their own, both derived with
// HKDF-SHA256 from the secret of the machine (Derive).
//
// A file is read in two passes (Open): first the tag over the whole file, then
// decryption while the tag is computed again. The second computation matters
// because the file may lie on a share that someone else can write: a file that
// changed between the passes ends with ErrChanged, and the caller throws away
// what the second pass produced. Nothing of a file whose tag never matched is
// decrypted at all.
//
// The header binds a file to its place: the node that wrote it, the part, the
// run and, for an app, the version of the app. A restore compares every field
// with what it was asked for, so files cannot be swapped between apps, nodes or
// runs without the swap being refused.
package backup

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"strings"
	"time"

	"github.com/sorglos-it/cirrodesk/shared/enc"
	"github.com/sorglos-it/cirrodesk/shared/store"

	"github.com/sorglos-it/cirrodesk/shared/wire"
)

const (
	// Magic opens every .cdb file.
	Magic = "CDBACKUP"
	// Version is the version of the format this package writes and the only
	// one it reads. A later format gets a new number and this one stays
	// readable beside it.
	Version = 1
	// IVSize is the size of the IV of AES-CTR; it is drawn from crypto/rand
	// for every file.
	IVSize = aes.BlockSize
	// TagSize is the size of the tag at the end of a file.
	TagSize = sha256.Size
	// MaxHeader bounds the header of a file.
	MaxHeader = 1024
	// MinSecret is the shortest secret Derive stretches: HKDF makes keys out
	// of anything, and a key derived from a few bytes protects nothing.
	MinSecret = 32
	// RunLayout names a run: the time it started, UTC, to the second.
	RunLayout = "2006-01-02T150405Z"
	// IndexFile is the name of the index in the folder of a run. It is written
	// last; a run without a valid index is not complete.
	IndexFile = "inhalt.json"
	// MaxIndex bounds the index file.
	MaxIndex = 1 << 20
	// MaxParts is the most parts one run has: every app of a controller plus
	// state, mariadb and api.
	MaxParts = store.MaxApps + 3
	// Ext is the extension of a part's file.
	Ext = ".cdb"
)

// The parts of a run besides the apps.
const (
	PartState   = "state"   // the controller's own state.db
	PartMariaDB = "mariadb" // the MariaDB node of a database server
	PartAPI     = "api"     // the SQLite database of an API
	appPrefix   = "app:"
)

// HKDF infos. They carry the version because the day they change, every file
// already written stays readable only under the old ones.
const (
	infoEnc = "cd/backup/v1/enc"
	infoMAC = "cd/backup/v1/mac"
	infoID  = "cd/backup/v1/id"
	// indexDomain separates the tag of an index from the tag of a file, which
	// share the key.
	indexDomain = "CDINDEX\x00"
)

var (
	ErrKey     = errors.New("backup: the secret is too short to derive keys from")
	ErrFormat  = errors.New("backup: not a backup file of this format")
	ErrTag     = errors.New("backup: the tag does not match - wrong key, or the file was changed")
	ErrChanged = errors.New("backup: the file changed while it was read")
	ErrHeader  = errors.New("backup: the file belongs to another node, part, run or version")
	ErrIndex   = errors.New("backup: the index is invalid")
)

// Keys are the keys of one machine. Only Derive makes them.
type Keys struct {
	enc, mac []byte
	id       string
}

// Derive derives the keys from the secret of the machine: the dbKey of a
// controller, the key of an API's SQLite database.
func Derive(secret []byte) (Keys, error) {
	if len(secret) < MinSecret {
		return Keys{}, ErrKey
	}
	e, err := hkdf.Key(sha256.New, secret, nil, infoEnc, 32)
	if err != nil {
		return Keys{}, errors.Join(ErrKey, err)
	}
	m, err := hkdf.Key(sha256.New, secret, nil, infoMAC, 32)
	if err != nil {
		return Keys{}, errors.Join(ErrKey, err)
	}
	id, err := hkdf.Key(sha256.New, secret, nil, infoID, 8)
	if err != nil {
		return Keys{}, errors.Join(ErrKey, err)
	}
	return Keys{enc: e, mac: m, id: hex.EncodeToString(id)}, nil
}

// ID is the key ID: 16 hex digits an admin can hold against the key kept in a
// password manager. It says nothing about the key itself.
func (k Keys) ID() string { return k.id }

func (k Keys) valid() bool { return len(k.enc) == 32 && len(k.mac) == 32 }

// RunName is the name of a run that starts at t.
func RunName(t time.Time) string { return t.UTC().Format(RunLayout) }

// ValidRun reports whether s is the name of a run: a real point in time in
// RunLayout and nothing else, so it can be a folder name without any path in it.
func ValidRun(s string) bool {
	t, err := time.Parse(RunLayout, s)
	return err == nil && t.Format(RunLayout) == s
}

// AppPart is the part of an app.
func AppPart(app string) string { return appPrefix + app }

// AppOf answers the app of an app part.
func AppOf(part string) (string, bool) {
	app, ok := strings.CutPrefix(part, appPrefix)
	return app, ok && wire.ValidAppID(app)
}

// ValidPart reports whether p is a part.
func ValidPart(p string) bool {
	if p == PartState || p == PartMariaDB || p == PartAPI {
		return true
	}
	_, ok := AppOf(p)
	return ok
}

// FileOf is the file name of a part in the folder of a run.
func FileOf(part string) string {
	if app, ok := AppOf(part); ok {
		return "app-" + app + Ext
	}
	return part + Ext
}

// Header is the header of a .cdb file.
type Header struct {
	Version int    `json:"version"`
	Node    string `json:"node"` // node ID in the trust list (wire.ValidName)
	Part    string `json:"part"`
	Run     string `json:"run"`
	// AppVersion is the version of the app, only on an app part.
	AppVersion string    `json:"appVersion,omitempty"`
	IV         enc.Bytes `json:"iv"`
}

// Validate checks the form of h.
func (h Header) Validate() error {
	_, isApp := AppOf(h.Part)
	if h.Version != Version || !wire.ValidName(h.Node) || !ValidPart(h.Part) || !ValidRun(h.Run) ||
		len(h.IV) != IVSize || isApp != (h.AppVersion != "") ||
		(isApp && !store.ValidVersion(h.AppVersion)) {
		return ErrFormat
	}
	return nil
}

// Same reports whether h names the same file as want: every field but the IV.
func (h Header) Same(want Header) bool {
	return h.Version == want.Version && h.Node == want.Node && h.Part == want.Part &&
		h.Run == want.Run && h.AppVersion == want.AppVersion
}

var headerBudget = enc.Budget{Size: MaxHeader}

// Writer encrypts one part. Close writes the tag; a file without it is not a
// backup and Open refuses it.
type Writer struct {
	w      io.Writer
	mac    hash.Hash
	stream cipher.Stream
	buf    []byte
	closed bool
}

// NewWriter writes the start of a file for h (its IV is drawn here) and
// answers the writer of the content.
func NewWriter(w io.Writer, k Keys, h Header) (*Writer, error) {
	iv := make([]byte, IVSize)
	if _, err := rand.Read(iv); err != nil {
		return nil, err
	}
	return newWriter(w, k, h, iv)
}

// newWriter is NewWriter with the IV given, for the vectors.
func newWriter(w io.Writer, k Keys, h Header, iv []byte) (*Writer, error) {
	if !k.valid() {
		return nil, ErrKey
	}
	h.Version, h.IV = Version, iv
	if err := h.Validate(); err != nil {
		return nil, err
	}
	hdr, err := json.Marshal(h)
	if err != nil {
		return nil, err
	}
	if len(hdr) > MaxHeader {
		return nil, ErrFormat
	}
	block, err := aes.NewCipher(k.enc)
	if err != nil {
		return nil, err
	}
	head := make([]byte, 0, len(Magic)+2+len(hdr))
	head = append(head, Magic...)
	head = binary.BigEndian.AppendUint16(head, uint16(len(hdr)))
	head = append(head, hdr...)
	m := hmac.New(sha256.New, k.mac)
	m.Write(head)
	if _, err := w.Write(head); err != nil {
		return nil, err
	}
	return &Writer{w: w, mac: m, stream: cipher.NewCTR(block, iv)}, nil
}

// Write encrypts p.
func (w *Writer) Write(p []byte) (int, error) {
	if w.closed {
		return 0, errors.New("backup: write after close")
	}
	n := 0
	for len(p) > 0 {
		c := min(len(p), 64<<10)
		if cap(w.buf) < c {
			w.buf = make([]byte, 64<<10)
		}
		ct := w.buf[:c]
		w.stream.XORKeyStream(ct, p[:c])
		w.mac.Write(ct)
		if _, err := w.w.Write(ct); err != nil {
			return n, err
		}
		n += c
		p = p[c:]
	}
	return n, nil
}

// Close writes the tag.
func (w *Writer) Close() error {
	if w.closed {
		return nil
	}
	w.closed = true
	_, err := w.w.Write(w.mac.Sum(nil))
	return err
}

// readHeader reads the header of the file of size bytes in r.
func readHeader(r io.ReaderAt, size int64) (raw []byte, h Header, err error) {
	if size < int64(len(Magic))+2+TagSize {
		return nil, h, ErrFormat
	}
	start := make([]byte, len(Magic)+2)
	if _, err := r.ReadAt(start, 0); err != nil {
		return nil, h, ErrFormat
	}
	if string(start[:len(Magic)]) != Magic {
		return nil, h, ErrFormat
	}
	n := int64(binary.BigEndian.Uint16(start[len(Magic):]))
	if n > MaxHeader || int64(len(start))+n+TagSize > size {
		return nil, h, ErrFormat
	}
	raw = make([]byte, len(start)+int(n))
	if _, err := r.ReadAt(raw, 0); err != nil {
		return nil, h, ErrFormat
	}
	if err := headerBudget.Decode(raw[len(start):], &h); err != nil {
		return nil, h, ErrFormat
	}
	if err := h.Validate(); err != nil {
		return nil, h, err
	}
	return raw, h, nil
}

// Verify is the first pass: it checks the tag over the whole file and answers
// the header. It decrypts nothing.
func Verify(r io.ReaderAt, size int64, k Keys) (Header, error) {
	_, h, err := verify(r, size, k)
	return h, err
}

func verify(r io.ReaderAt, size int64, k Keys) ([]byte, Header, error) {
	if !k.valid() {
		return nil, Header{}, ErrKey
	}
	raw, h, err := readHeader(r, size)
	if err != nil {
		return nil, Header{}, err
	}
	m := hmac.New(sha256.New, k.mac)
	if _, err := io.Copy(m, io.NewSectionReader(r, 0, size-TagSize)); err != nil {
		return nil, Header{}, err
	}
	tag := make([]byte, TagSize)
	if _, err := r.ReadAt(tag, size-TagSize); err != nil {
		return nil, Header{}, ErrFormat
	}
	if !hmac.Equal(tag, m.Sum(nil)) {
		return nil, Header{}, ErrTag
	}
	return raw, h, nil
}

// Open reads a whole file in two passes. The first checks the tag; check then
// gets the header and refuses what was not asked for (Same); the second pass
// decrypts into w and computes the tag again. Any error - ErrChanged above all,
// which arrives only after w got everything - means the caller throws away what
// w got.
func Open(r io.ReaderAt, size int64, k Keys, check func(Header) error, w io.Writer) (Header, error) {
	raw, h, err := verify(r, size, k)
	if err != nil {
		return Header{}, err
	}
	if err := check(h); err != nil {
		return Header{}, err
	}
	again, _, err := readHeader(r, size)
	if err != nil || !bytes.Equal(again, raw) {
		return Header{}, ErrChanged
	}
	block, err := aes.NewCipher(k.enc)
	if err != nil {
		return Header{}, err
	}
	stream := cipher.NewCTR(block, h.IV)
	m := hmac.New(sha256.New, k.mac)
	m.Write(again)
	ct := io.NewSectionReader(r, int64(len(raw)), size-TagSize-int64(len(raw)))
	buf := make([]byte, 64<<10)
	for {
		n, rerr := ct.Read(buf)
		if n > 0 {
			m.Write(buf[:n])
			stream.XORKeyStream(buf[:n], buf[:n])
			if _, err := w.Write(buf[:n]); err != nil {
				return Header{}, err
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return Header{}, rerr
		}
	}
	tag := make([]byte, TagSize)
	if _, err := r.ReadAt(tag, size-TagSize); err != nil || !hmac.Equal(tag, m.Sum(nil)) {
		return Header{}, ErrChanged
	}
	return h, nil
}
