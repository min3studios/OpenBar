package chat

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// What the store refuses for.
var (
	ErrBadID      = errors.New("chat id must be 1 to 128 letters, digits, '_' or '-', and not a reserved file name")
	ErrCorrupt    = errors.New("chat file does not hold the chat it is named for")
	ErrVersion    = errors.New("chat is of a newer format than this build reads")
	ErrEmptyTitle = errors.New("chat title is empty")
)

// Store keeps threads as chats/<id>.json under a directory the caller gives
// (beside settings.json in the app).
type Store struct{ dir string }

// NewStore is the store of the threads in dir/chats, made when the first is
// saved.
func NewStore(dir string) *Store { return &Store{dir: filepath.Join(dir, "chats")} }

// reserved are the names Windows will not make a file of, with or without an
// extension. The same rule as the lab's snapshot store.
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

// Path is where the thread id is (or would be) kept.
func (s *Store) Path(id string) (string, error) {
	if err := CheckID(id); err != nil {
		return "", err
	}
	return filepath.Join(s.dir, id+".json"), nil
}

// Save writes t. The file appears whole or not at all: it is written and
// synced beside it, then renamed over the old one.
func (s *Store) Save(t *Thread) error {
	path, err := s.Path(t.ID)
	if err != nil {
		return err
	}
	if t.Version == 0 {
		t.Version = Version
	}
	data, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir, ".tmp-*")
	if err != nil {
		return err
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
		return werr
	}
	if d, err := os.Open(s.dir); err == nil { // make the rename itself durable; not possible everywhere
		_ = d.Sync()
		d.Close()
	}
	return nil
}

// Load reads the thread id: an error wrapping fs.ErrNotExist where there is
// none. A turn the file shows as still streaming was cut short by a crash; it
// is settled as interrupted so the thread can take a new turn.
func (s *Store) Load(id string) (*Thread, error) {
	path, err := s.Path(id)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var t Thread
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, fmt.Errorf("%w: %s: %v", ErrCorrupt, id, err)
	}
	switch {
	case t.ID != id:
		return nil, fmt.Errorf("%w: %s holds %q", ErrCorrupt, id, t.ID)
	case t.Version > Version:
		return nil, fmt.Errorf("%w: %s is version %d", ErrVersion, id, t.Version)
	}
	for i := range t.Messages {
		if m := &t.Messages[i]; m.Streaming {
			m.finish(Event{Kind: EvDone, Err: "interrupted"})
		}
	}
	return &t, nil
}

// Delete removes the thread id. A thread that is not there is not an error.
func (s *Store) Delete(id string) error {
	path, err := s.Path(id)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// MaxRenameRunes bounds a title the user types.
const MaxRenameRunes = 120

// Rename gives the saved thread id a new title. For a thread a controller is
// running, set Thread.Title on the live thread instead.
func (s *Store) Rename(id, title string) error {
	title = strings.Join(strings.Fields(title), " ")
	if title == "" {
		return ErrEmptyTitle
	}
	if r := []rune(title); len(r) > MaxRenameRunes {
		title = string(r[:MaxRenameRunes])
	}
	t, err := s.Load(id)
	if err != nil {
		return err
	}
	t.Title = title
	return s.Save(t)
}

// A Summary is a thread's line in the chats list.
type Summary struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Provider string `json:"provider"`
	Updated  int64  `json:"updated"`
	Pinned   bool   `json:"pinned,omitempty"`
	Snippet  string `json:"snippet"` // the last words said, on one line
}

// List is the threads saved, most recently updated first. A file that is not
// the thread it is named for is left out and reported in the error, along
// with the summaries that are fine.
func (s *Store) List() ([]Summary, error) {
	files, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var out []Summary
	var bad []error
	for _, f := range files {
		id, ok := strings.CutSuffix(f.Name(), ".json")
		if !ok || f.IsDir() || CheckID(id) != nil {
			continue // a temporary file, or not ours
		}
		t, err := s.Load(id)
		if err != nil {
			bad = append(bad, err)
			continue
		}
		out = append(out, Summary{ID: id, Title: t.Title, Provider: t.Provider, Updated: t.Updated, Pinned: t.Pinned, Snippet: snippet(t)})
	}
	slices.SortFunc(out, func(a, b Summary) int { return cmp.Or(cmp.Compare(b.Updated, a.Updated), cmp.Compare(a.ID, b.ID)) })
	return out, errors.Join(bad...)
}

const snippetRunes = 80

// snippet is the last text in t, on one line.
func snippet(t *Thread) string {
	for i := len(t.Messages) - 1; i >= 0; i-- {
		for j := len(t.Messages[i].Parts) - 1; j >= 0; j-- {
			if p := t.Messages[i].Parts[j]; p.Kind == PartText {
				if s := strings.Join(strings.Fields(p.Text), " "); s != "" {
					if r := []rune(s); len(r) > snippetRunes {
						s = string(r[:snippetRunes-1]) + "…"
					}
					return s
				}
			}
		}
	}
	return ""
}
