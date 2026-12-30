package memo

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
)

func newTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s, dir
}

func writeMemoFile(t *testing.T, dir, id, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, id+".json"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertEmptyDir(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("data directory not empty: %v", entries)
	}
}

func TestCreateSurvivesRestart(t *testing.T) {
	s, dir := newTestStore(t)
	audio := []byte("some audio \x00\xff bytes")
	created, err := s.Create("mp3", bytes.NewReader(audio))
	if err != nil {
		t.Fatal(err)
	}
	if !idPattern.MatchString(created.ID) {
		t.Errorf("id %q is not 32 hex characters", created.ID)
	}

	stored, err := os.ReadFile(filepath.Join(dir, created.ID+".mp3"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stored, audio) {
		t.Errorf("stored audio = %q, want %q", stored, audio)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Errorf("want audio and JSON only, got %v", entries)
	}

	reopened, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reopened.Get(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != created.ID || got.Status != StatusOpen || !got.CreatedAt.Equal(created.CreatedAt) {
		t.Errorf("after restart got %+v, want %+v", got, created)
	}
	list, err := reopened.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != created.ID {
		t.Errorf("list after restart = %+v", list)
	}
}

func TestCreateBrokenStreamLeavesNoFiles(t *testing.T) {
	s, dir := newTestStore(t)
	broken := errors.New("connection lost")
	audio := io.MultiReader(strings.NewReader("first half"), iotest.ErrReader(broken))

	if _, err := s.Create("wav", audio); !errors.Is(err, broken) {
		t.Errorf("err = %v, want %v", err, broken)
	}
	assertEmptyDir(t, dir)
}

func TestWriteFileFailedRenameLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.Mkdir(target, 0o700); err != nil { // a directory blocks the rename
		t.Fatal(err)
	}
	if err := writeFile(target, strings.NewReader("x")); err == nil {
		t.Fatal("want an error")
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	assertEmptyDir(t, dir)
}

// A failed sync can be reported after the file has its final name.
func TestCreateErrorAfterRenameLeavesNoFiles(t *testing.T) {
	broken := errors.New("sync failed")
	for _, suffix := range []string{".mp3", ".json"} {
		t.Run(suffix, func(t *testing.T) {
			s, dir := newTestStore(t)
			s.write = func(path string, r io.Reader) error {
				if err := writeFile(path, r); err != nil {
					return err
				}
				if strings.HasSuffix(path, suffix) {
					return broken
				}
				return nil
			}
			if _, err := s.Create("mp3", strings.NewReader("audio")); !errors.Is(err, broken) {
				t.Errorf("err = %v, want %v", err, broken)
			}
			assertEmptyDir(t, dir)
		})
	}
}

func TestLockDir(t *testing.T) {
	dir := t.TempDir()
	lock, err := LockDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LockDir(dir); err == nil || !strings.Contains(err.Error(), "in use by another running program") {
		t.Errorf("second lock: err = %v, want one that says the directory is in use", err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	lock, err = LockDir(dir)
	if err != nil {
		t.Fatalf("after release: %v", err)
	}
	lock.Close()
}

func TestGetNotFound(t *testing.T) {
	root := t.TempDir()
	s, err := NewStore(filepath.Join(root, "data"))
	if err != nil {
		t.Fatal(err)
	}
	writeMemoFile(t, root, "secret", `{"id":"../secret"}`) // reachable without the ID check

	for _, id := range []string{
		strings.Repeat("a", 32), // well-formed but unknown
		"", "abc", strings.Repeat("A", 32), strings.Repeat("a", 32) + "\n",
		"../secret", `..\secret`,
	} {
		if _, err := s.Get(id); !errors.Is(err, ErrNotFound) {
			t.Errorf("Get(%q) err = %v, want ErrNotFound", id, err)
		}
	}
}

func TestListOrder(t *testing.T) {
	s, dir := newTestStore(t)
	oldest, tieA, tieB, newest := strings.Repeat("0", 32), strings.Repeat("a", 32), strings.Repeat("b", 32), strings.Repeat("1", 32)
	for id, created := range map[string]string{
		oldest: "2026-01-01T10:00:00Z",
		tieA:   "2026-01-02T10:00:00Z",
		tieB:   "2026-01-02T10:00:00Z",
		newest: "2026-01-03T10:00:00Z",
	} {
		writeMemoFile(t, dir, id, `{"id":"`+id+`","status":"open","createdAt":"`+created+`","report":null}`)
	}

	memos, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{newest, tieA, tieB, oldest}
	if len(memos) != len(want) {
		t.Fatalf("got %d memos, want %d", len(memos), len(want))
	}
	for i, m := range memos {
		if m.ID != want[i] {
			t.Errorf("memo %d = %s, want %s", i, m.ID, want[i])
		}
	}
}

func TestUpdate(t *testing.T) {
	s, dir := newTestStore(t)
	m, err := s.Create("mp3", strings.NewReader("audio"))
	if err != nil {
		t.Fatal(err)
	}
	m.Status, m.Reason, m.CRMLink = StatusManualCheck, "a reason", "https://app.hubspot.com/1?a=b&c=d"
	m.Report = []byte(`{"text":"R&D <visit>"}`)
	if err := s.Update(m); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reopened.Get(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, m) {
		t.Errorf("got %+v, want %+v", got, m)
	}

	if err := s.Update(Memo{ID: "../escape"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("malformed ID: err = %v, want ErrNotFound", err)
	}
}

func TestAudioPath(t *testing.T) {
	s, dir := newTestStore(t)
	m, err := s.Create("m4a", strings.NewReader("audio"))
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, m.ID+".m4a")
	if got, err := s.AudioPath(m.ID); err != nil || got != want {
		t.Errorf("got %q, %v; want %q", got, err, want)
	}

	if err := os.Remove(want); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AudioPath(m.ID); !errors.Is(err, ErrNoAudio) {
		t.Errorf("missing audio: err = %v, want ErrNoAudio", err)
	}
	if _, err := s.AudioPath("../secret"); !errors.Is(err, ErrNotFound) {
		t.Errorf("malformed ID: err = %v, want ErrNotFound", err)
	}
}

func TestMemoFileWithoutReason(t *testing.T) {
	s, dir := newTestStore(t)
	id := strings.Repeat("a", 32)
	content := `{"id":"` + id + `","status":"open","createdAt":"2026-01-01T10:00:00Z","report":null}`
	writeMemoFile(t, dir, id, content) // as written by the first version

	m, err := s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if m.Status != StatusOpen || m.Reason != "" {
		t.Errorf("got %+v", m)
	}
	encoded, err := encode(m)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(encoded)); got != content {
		t.Errorf("encoded again: %s, want %s", got, content)
	}
}

func TestParallelAccess(t *testing.T) {
	s, _ := newTestStore(t)
	m, err := s.Create("mp3", strings.NewReader("audio"))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 50 {
				if err := s.Update(m); err != nil {
					t.Errorf("Update: %v", err)
				}
			}
		})
		wg.Go(func() {
			for range 200 {
				if _, err := s.Get(m.ID); err != nil {
					t.Errorf("Get: %v", err)
				}
			}
		})
		wg.Go(func() {
			for range 200 {
				if memos, err := s.List(); err != nil || len(memos) != 1 {
					t.Errorf("List: %d memos, %v", len(memos), err)
				}
			}
		})
	}
	wg.Wait()
}
