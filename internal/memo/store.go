package memo

import (
	"bytes"
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

var idPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Store keeps each memo as two files in one directory: <id>.<ext> (audio) and
// <id>.json (memo). A memo exists only once its JSON file exists.
type Store struct {
	dir string
	// mu separates reads from replacements of memo files: on Windows a rename
	// can fail while the target is open for reading.
	mu sync.RWMutex

	write func(path string, r io.Reader) error // changed only by tests
}

// NewStore opens the store in dir and creates the directory if needed.
func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	return &Store{dir: dir, write: writeFile}, nil
}

// Create stores the audio and then the memo. Both are on disk when it returns
// without an error; on error it leaves no files behind. The caller must have
// checked ext (without a dot) against a fixed list, as it becomes part of a path.
func (s *Store) Create(ext string, audio io.Reader) (Memo, error) {
	m := Memo{ID: newID(), Status: StatusOpen, CreatedAt: time.Now().UTC()}
	data, err := encode(m)
	if err != nil {
		return Memo{}, err
	}

	audioPath := filepath.Join(s.dir, m.ID+"."+ext)
	if err := s.write(audioPath, audio); err != nil {
		return Memo{}, errors.Join(fmt.Errorf("store audio: %w", err), removeIfExists(audioPath))
	}
	memoPath := s.memoPath(m.ID)
	if err := s.write(memoPath, bytes.NewReader(data)); err != nil {
		return Memo{}, errors.Join(fmt.Errorf("store memo: %w", err), removeIfExists(memoPath), removeIfExists(audioPath))
	}
	return m, nil
}

// Update replaces the stored memo with m. The change is on disk when it returns
// without an error. After an error, the old or the new version is stored.
func (s *Store) Update(m Memo) error {
	if !idPattern.MatchString(m.ID) {
		return ErrNotFound
	}
	data, err := encode(m)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.write(s.memoPath(m.ID), bytes.NewReader(data)); err != nil {
		return fmt.Errorf("replace memo: %w", err)
	}
	return nil
}

// AudioPath returns the path of a memo's audio file, or ErrNoAudio.
func (s *Store) AudioPath(id string) (string, error) {
	if !idPattern.MatchString(id) {
		return "", ErrNotFound
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return "", fmt.Errorf("read data directory: %w", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, id+".") && name != id+".json" {
			return filepath.Join(s.dir, name), nil
		}
	}
	return "", ErrNoAudio
}

// Get returns one memo, or ErrNotFound.
func (s *Store) Get(id string) (Memo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.read(id)
}

// read loads one memo file. The caller must hold mu.
func (s *Store) read(id string) (Memo, error) {
	if !idPattern.MatchString(id) {
		return Memo{}, ErrNotFound
	}
	data, err := os.ReadFile(s.memoPath(id))
	if errors.Is(err, fs.ErrNotExist) {
		return Memo{}, ErrNotFound
	}
	if err != nil {
		return Memo{}, fmt.Errorf("read memo: %w", err)
	}
	var m Memo
	if err := json.Unmarshal(data, &m); err != nil {
		return Memo{}, fmt.Errorf("decode memo %s: %w", id, err)
	}
	if m.ID != id {
		return Memo{}, fmt.Errorf("decode memo %s: file contains id %q", id, m.ID)
	}
	return m, nil
}

// List returns all memos, newest first. Unreadable memo files are logged and
// skipped, so one bad file does not hide the others.
func (s *Store) List() ([]Memo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("read data directory: %w", err)
	}
	memos := []Memo{} // never nil: an empty list is [] in JSON, not null
	for _, entry := range entries {
		id, isJSON := strings.CutSuffix(entry.Name(), ".json")
		if !isJSON {
			continue
		}
		m, err := s.read(id)
		if err != nil {
			log.Printf("skipping memo file %s: %v", entry.Name(), err)
			continue
		}
		memos = append(memos, m)
	}
	slices.SortFunc(memos, func(a, b Memo) int {
		return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), cmp.Compare(a.ID, b.ID))
	})
	return memos, nil
}

func (s *Store) memoPath(id string) string {
	return filepath.Join(s.dir, id+".json")
}

// encode returns the memo as JSON. Unlike json.Marshal, it does not escape HTML
// characters, so the report keeps its text.
func encode(m Memo) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(m); err != nil {
		return nil, fmt.Errorf("encode memo: %w", err)
	}
	return buf.Bytes(), nil
}

func newID() string {
	b := make([]byte, 16)
	rand.Read(b) // never returns an error (documented since Go 1.24)
	return hex.EncodeToString(b)
}

func removeIfExists(path string) error {
	if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// writeFile writes to a temporary file, syncs and renames it, so that path
// never holds partial content. The rename is on disk when it returns without an
// error. The temporary file is removed on error, but path may already be replaced.
func writeFile(path string, r io.Reader) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), "*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			f.Close() // harmless if already closed
			err = errors.Join(err, removeIfExists(f.Name()))
		}
	}()

	if _, err = io.Copy(f, r); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return replaceFile(f.Name(), path)
}
