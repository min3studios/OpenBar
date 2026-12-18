// Package store keeps the lab's snapshots as files, snapshots/<id>.json under
// a directory the caller gives (beside settings.json in the app). A snapshot
// is immutable: saving the same one again is a no-op, saving a different one
// under the same id is refused.
package store

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"candle/lab/snap"
)

// What the store refuses for.
var (
	ErrBadID   = errors.New("snapshot id must be 1 to 128 letters, digits, '_' or '-', and not a reserved file name")
	ErrExists  = errors.New("a different snapshot has this id")
	ErrCorrupt = errors.New("snapshot file does not hold the snapshot it is named for")
	ErrVersion = errors.New("snapshot is of a newer format than this build reads")
)

// Store is the snapshots under a directory.
type Store struct{ dir string }

// New is the store of the snapshots in dir/snapshots, made when the first is
// saved.
func New(dir string) *Store { return &Store{dir: filepath.Join(dir, "snapshots")} }

// reserved are the names Windows will not make a file of, with or without an extension.
var reserved = []string{"con", "prn", "aux", "nul", "com1", "com2", "com3", "com4", "com5", "com6", "com7", "com8", "com9",
	"lpt1", "lpt2", "lpt3", "lpt4", "lpt5", "lpt6", "lpt7", "lpt8", "lpt9"}

// CheckID is nil for an id that is safe as a file name on every system: it
// can name nothing outside the store's directory.
func CheckID(id string) error {
	if len(id) == 0 || len(id) > 128 || slices.Contains(reserved, strings.ToLower(id)) {
		return fmt.Errorf("%w: %q", ErrBadID, id)
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return fmt.Errorf("%w: %q", ErrBadID, id)
		}
	}
	return nil
}

// Path is where the snapshot id is (or would be) kept.
func (s *Store) Path(id string) (string, error) {
	if err := CheckID(id); err != nil {
		return "", err
	}
	return filepath.Join(s.dir, id+".json"), nil
}

// Save writes sn, and returns its path. The file appears whole or not at all:
// it is written beside it and renamed over. A snapshot already saved under
// its id, byte for byte, is left as it is; a different one is ErrExists.
func (s *Store) Save(sn snap.Snapshot) (string, error) {
	path, err := s.Path(sn.ID)
	if err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(sn, "", "  ")
	if err != nil {
		return "", err
	}
	data = append(data, '\n')
	if old, err := os.ReadFile(path); err == nil {
		if bytes.Equal(old, data) {
			return path, nil
		}
		return "", fmt.Errorf("%w: %s", ErrExists, sn.ID)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(s.dir, ".tmp-*")
	if err != nil {
		return "", err
	}
	_, werr := f.Write(data)
	if werr == nil {
		werr = f.Sync()
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(f.Name(), path)
	}
	if werr != nil {
		os.Remove(f.Name())
		return "", werr
	}
	return path, nil
}

// Load reads the snapshot id: an error wrapping fs.ErrNotExist where there is
// none.
func (s *Store) Load(id string) (sn snap.Snapshot, err error) {
	path, err := s.Path(id)
	if err != nil {
		return sn, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return sn, err
	}
	if err := json.Unmarshal(data, &sn); err != nil {
		return snap.Snapshot{}, fmt.Errorf("%w: %s: %v", ErrCorrupt, id, err)
	}
	switch {
	case sn.ID != id:
		return snap.Snapshot{}, fmt.Errorf("%w: %s holds %q", ErrCorrupt, id, sn.ID)
	case sn.Version > snap.Version:
		return snap.Snapshot{}, fmt.Errorf("%w: %s is version %d", ErrVersion, id, sn.Version)
	}
	return sn, nil
}

// An Entry is a snapshot's line in a list.
type Entry struct {
	ID     string `json:"id"`
	Symbol string `json:"symbol"`
	T0     int64  `json:"t0"`
	Side   string `json:"side"`
	Note   string `json:"note"`
}

// List is the snapshots saved, newest decision time first. A file that is not
// a snapshot it is named for is left out and reported in the error, along with
// the entries that are fine.
func (s *Store) List() ([]Entry, error) {
	files, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var out []Entry
	var bad []error
	for _, f := range files {
		id, ok := strings.CutSuffix(f.Name(), ".json")
		if !ok || f.IsDir() || CheckID(id) != nil {
			continue // a temporary file, or not ours
		}
		sn, err := s.Load(id)
		if err != nil {
			bad = append(bad, err)
			continue
		}
		out = append(out, Entry{ID: id, Symbol: sn.Market.Symbol, T0: sn.T0, Side: sn.Position.Side, Note: sn.Note})
	}
	slices.SortFunc(out, func(a, b Entry) int { return cmp.Or(cmp.Compare(b.T0, a.T0), cmp.Compare(a.ID, b.ID)) })
	return out, errors.Join(bad...)
}
