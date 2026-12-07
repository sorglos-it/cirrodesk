package backup

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/sorglos-it/cirrodesk/shared/enc"
	"github.com/sorglos-it/cirrodesk/shared/store"

	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// Index is the index of one run, inhalt.json. It holds no secret and is
// readable as text, so an admin sees what a run holds without any key; its tag
// says the run is complete and was written by the holder of these keys.
type Index struct {
	Version int    `json:"version"`
	Node    string `json:"node"`
	Run     string `json:"run"`
	// Program is the program and version that wrote the run, "cd-controller 1.2.3".
	Program string `json:"program"`
	KeyID   string `json:"keyId"`
	Parts   []Part `json:"parts"`
}

// Part is one file of a run.
type Part struct {
	Part string `json:"part"`
	File string `json:"file"`
	Size int64  `json:"size"` // of the .cdb file
	// The rest only for an app part. The ids are the owners the files of the
	// app had on the machine that wrote the run: its user, its group and the
	// first id of its ranges in /etc/subuid and /etc/subgid. A new machine
	// gives the user other numbers, so a restore maps these onto the new ones.
	AppVersion string `json:"appVersion,omitempty"`
	UID        uint32 `json:"uid,omitempty"`
	GID        uint32 `json:"gid,omitempty"`
	SubUID     uint32 `json:"subuid,omitempty"`
	SubGID     uint32 `json:"subgid,omitempty"`
}

// indexFile is inhalt.json on disk. The index stays as raw bytes because the
// tag is over exactly those bytes.
type indexFile struct {
	Index json.RawMessage `json:"index"`
	MAC   string          `json:"mac"`
}

var (
	fileBudget  = enc.Budget{Size: MaxIndex, Items: map[string]int{"index": enc.Raw}}
	indexBudget = enc.Budget{Size: MaxIndex, Items: map[string]int{"parts": MaxParts}}
)

// Validate checks the form of idx; the key ID is checked by ParseIndex.
func (idx Index) Validate() error {
	if idx.Version != Version || !wire.ValidName(idx.Node) || !ValidRun(idx.Run) ||
		!wire.ValidText(idx.Program, 100) || len(idx.KeyID) != 16 || len(idx.Parts) > MaxParts {
		return ErrIndex
	}
	if _, err := hex.DecodeString(idx.KeyID); err != nil || strings.ToLower(idx.KeyID) != idx.KeyID {
		return ErrIndex
	}
	seen := make(map[string]bool, len(idx.Parts))
	for _, p := range idx.Parts {
		_, isApp := AppOf(p.Part)
		if !ValidPart(p.Part) || seen[p.Part] || p.File != FileOf(p.Part) || p.Size < 0 ||
			isApp != (p.AppVersion != "") || (isApp && !store.ValidVersion(p.AppVersion)) ||
			(!isApp && (p.UID|p.GID|p.SubUID|p.SubGID) != 0) {
			return ErrIndex
		}
		seen[p.Part] = true
	}
	return nil
}

func indexTag(k Keys, raw []byte) []byte {
	m := hmac.New(sha256.New, k.mac)
	m.Write([]byte(indexDomain))
	m.Write(raw)
	return m.Sum(nil)
}

// EncodeIndex is the content of inhalt.json for idx. KeyID is set from k.
func EncodeIndex(k Keys, idx Index) ([]byte, error) {
	if !k.valid() {
		return nil, ErrKey
	}
	idx.Version, idx.KeyID = Version, k.id
	if err := idx.Validate(); err != nil {
		return nil, err
	}
	raw, err := json.MarshalIndent(idx, "  ", "  ")
	if err != nil {
		return nil, err
	}
	// Put together by hand: encoding the envelope would reformat the raw index,
	// and the tag is over its bytes as they stand.
	out := []byte("{\n  \"index\": ")
	out = append(out, raw...)
	out = append(out, ",\n  \"mac\": \""...)
	out = append(out, hex.EncodeToString(indexTag(k, raw))...)
	out = append(out, "\"\n}\n"...)
	return out, nil
}

// ParseIndex reads inhalt.json and checks its tag with k. An index whose tag
// does not match - another key, a change, a run cut off - is ErrIndex: the run
// counts as not complete, and nothing of it is believed.
func ParseIndex(b []byte, k Keys) (Index, error) {
	if !k.valid() {
		return Index{}, ErrKey
	}
	var f indexFile
	if err := fileBudget.Decode(b, &f); err != nil {
		return Index{}, ErrIndex
	}
	tag, err := hex.DecodeString(f.MAC)
	if err != nil || len(tag) != TagSize || !hmac.Equal(tag, indexTag(k, f.Index)) {
		return Index{}, ErrIndex
	}
	var idx Index
	if err := indexBudget.Decode(f.Index, &idx); err != nil {
		return Index{}, ErrIndex
	}
	if err := idx.Validate(); err != nil || idx.KeyID != k.id {
		return Index{}, ErrIndex
	}
	return idx, nil
}

// Find answers the entry of part in idx.
func (idx Index) Find(part string) (Part, bool) {
	for _, p := range idx.Parts {
		if p.Part == part {
			return p, true
		}
	}
	return Part{}, false
}
