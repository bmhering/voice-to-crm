package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"voice-to-crm/internal/memo"
)

func TestMain(m *testing.M) {
	gin.SetMode(gin.TestMode)
	gin.DefaultWriter = io.Discard
	os.Exit(m.Run())
}

// fakeQueue records the enqueued IDs.
type fakeQueue struct{ ids []string }

func (q *fakeQueue) Enqueue(id string) { q.ids = append(q.ids, id) }

func newTestAPI(t *testing.T) (http.Handler, *fakeQueue, string) {
	t.Helper()
	return newTestAPIWithHost(t, "example.com") // the Host of httptest.NewRequest
}

func do(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func get(h http.Handler, path string) *httptest.ResponseRecorder {
	return do(h, httptest.NewRequest(http.MethodGet, path, nil))
}

func uploadRequest(t *testing.T, field, filename string, content []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile(field, filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/memos", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	return req
}

func uploadedID(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	if rec.Code != http.StatusAccepted {
		t.Fatalf("code = %d, want 202, body %s", rec.Code, rec.Body)
	}
	var res struct{ ID string }
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.ID == "" {
		t.Fatal("no id in response")
	}
	return res.ID
}

// assertError checks the status code and that the body is only an error message.
func assertError(t *testing.T, rec *httptest.ResponseRecorder, code int, contains string) {
	t.Helper()
	if rec.Code != code {
		t.Errorf("code = %d, want %d", rec.Code, code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q: %v", rec.Body, err)
	}
	if len(body) != 1 || body["error"] == "" || !strings.Contains(body["error"], contains) {
		t.Errorf("body = %v, want only an error containing %q", body, contains)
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

func TestUploadAndGet(t *testing.T) {
	h, queue, dir := newTestAPI(t)
	audio := []byte("audio \x00\r\n--bytes\xff")
	id := uploadedID(t, do(h, uploadRequest(t, "audio", "visit.m4a", audio)))

	if !slices.Equal(queue.ids, []string{id}) {
		t.Errorf("queued %v, want only %s", queue.ids, id)
	}
	stored, err := os.ReadFile(filepath.Join(dir, id+".m4a"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stored, audio) {
		t.Errorf("stored audio = %q, want %q", stored, audio)
	}
	if _, err := os.Stat(filepath.Join(dir, id+".json")); err != nil {
		t.Error(err)
	}

	rec := get(h, "/memos/"+id)
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d, want 200", rec.Code)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["id"]) != `"`+id+`"` || string(fields["status"]) != `"open"` || string(fields["report"]) != "null" {
		t.Errorf("memo = %s", rec.Body)
	}
	if !strings.HasSuffix(string(fields["createdAt"]), `Z"`) {
		t.Errorf("createdAt = %s, want UTC", fields["createdAt"])
	}
}

func TestStoredReportIsReturnedUnchanged(t *testing.T) {
	h, _, dir := newTestAPI(t)
	id := strings.Repeat("a", 32)
	report := `{"summary":"R&D <visit>","tasks":[1.50,null]}`
	stored := `{"id":"` + id + `","status":"open","createdAt":"2026-01-01T10:00:00Z","report":` + report + `}`
	if err := os.WriteFile(filepath.Join(dir, id+".json"), []byte(stored), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/memos/" + id, "/memos"} {
		if body := get(h, path).Body.String(); !strings.Contains(body, `"report":`+report) {
			t.Errorf("GET %s = %s, want report %s", path, body, report)
		}
	}
}

func TestAllowedTypes(t *testing.T) {
	h, _, _ := newTestAPI(t)
	for _, ext := range []string{"flac", "mp3", "mp4", "mpeg", "mpga", "m4a", "ogg", "wav", "webm"} {
		for _, name := range []string{"a." + ext, "a." + strings.ToUpper(ext)} {
			t.Run(name, func(t *testing.T) {
				uploadedID(t, do(h, uploadRequest(t, "audio", name, []byte("x"))))
			})
		}
	}
}

func TestRejectedUploads(t *testing.T) {
	notMultipart := func(t *testing.T) *http.Request {
		return httptest.NewRequest(http.MethodPost, "/memos", strings.NewReader("x"))
	}
	truncated := func(t *testing.T) *http.Request {
		req := uploadRequest(t, "audio", "a.mp3", []byte("some audio"))
		body, err := io.ReadAll(req.Body)
		if err != nil {
			t.Fatal(err)
		}
		req.Body = io.NopCloser(bytes.NewReader(body[:len(body)-20]))
		return req
	}
	file := func(field, name string, size int) func(*testing.T) *http.Request {
		return func(t *testing.T) *http.Request {
			return uploadRequest(t, field, name, make([]byte, size))
		}
	}

	tests := []struct {
		name     string
		request  func(*testing.T) *http.Request
		code     int
		contains string
	}{
		{"wrong type", file("audio", "a.txt", 1), 415, "flac, mp3, mp4, mpeg, mpga, m4a, ogg, wav, webm"},
		{"no extension", file("audio", "mp3", 1), 415, "allowed types"},
		{"empty file", file("audio", "a.mp3", 0), 400, "empty"},
		{"missing field", file("other", "a.mp3", 1), 400, "audio"},
		{"not multipart", notMultipart, 400, "multipart"},
		{"truncated multipart", truncated, 400, "multipart"},
		{"one byte over the limit", file("audio", "a.mp3", maxAudioBytes+1), 413, "25000000"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, queue, dir := newTestAPI(t)
			assertError(t, do(h, tt.request(t)), tt.code, tt.contains)
			assertEmptyDir(t, dir)
			if len(queue.ids) != 0 {
				t.Errorf("queued %v, want nothing", queue.ids)
			}
		})
	}
}

func TestFileOfExactlyTheLimit(t *testing.T) {
	h, _, dir := newTestAPI(t)
	id := uploadedID(t, do(h, uploadRequest(t, "audio", "a.wav", make([]byte, 25_000_000))))
	info, err := os.Stat(filepath.Join(dir, id+".wav"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != 25_000_000 {
		t.Errorf("stored %d bytes, want 25000000", info.Size())
	}
}

func TestBodyAboveRequestCapIsNotReadToTheEnd(t *testing.T) {
	h, _, dir := newTestAPI(t)
	req := uploadRequest(t, "audio", "a.mp3", make([]byte, 2*maxRequestBytes))
	body := &countingReader{r: req.Body}
	req.Body = io.NopCloser(body)

	assertError(t, do(h, req), http.StatusRequestEntityTooLarge, "25000000")
	if body.n > maxRequestBytes+1 {
		t.Errorf("read %d bytes, want at most the cap of %d (plus one to detect it)", body.n, maxRequestBytes)
	}
	assertEmptyDir(t, dir)
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func TestUnknownPathsAndIDs(t *testing.T) {
	h, _, _ := newTestAPI(t)
	for _, path := range []string{
		"/memos/" + strings.Repeat("a", 32),
		"/memos/abc",
		"/memos/..",
		"/memos/../../etc/passwd",
		"/memos/..%2F..%2Fetc%2Fpasswd",
		"/memos/..%5C..%5Csecret",
		"/other",
	} {
		t.Run(path, func(t *testing.T) {
			assertError(t, get(h, path), http.StatusNotFound, "not found")
		})
	}
}

func TestListEmpty(t *testing.T) {
	h, _, _ := newTestAPI(t)
	rec := get(h, "/memos")
	if body := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusOK || body != "[]" {
		t.Errorf("got %d %s, want 200 []", rec.Code, body)
	}
}

func TestListSkipsCorruptMemo(t *testing.T) {
	h, _, dir := newTestAPI(t)
	id := uploadedID(t, do(h, uploadRequest(t, "audio", "a.mp3", []byte("x"))))
	corrupt := map[string]string{
		strings.Repeat("a", 32): `{"id":`,
		strings.Repeat("b", 32): `{}`,
	}
	for name, content := range corrupt {
		if err := os.WriteFile(filepath.Join(dir, name+".json"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	rec := get(h, "/memos")
	var memos []memo.Memo
	if err := json.Unmarshal(rec.Body.Bytes(), &memos); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || len(memos) != 1 || memos[0].ID != id {
		t.Errorf("got %d %s, want only memo %s", rec.Code, rec.Body, id)
	}
}

type failingStore struct{}

var errStore = errors.New("disk full at /secret/path")

func (failingStore) Create(string, io.Reader) (memo.Memo, error) { return memo.Memo{}, errStore }
func (failingStore) Get(string) (memo.Memo, error)               { return memo.Memo{}, errStore }
func (failingStore) List() ([]memo.Memo, error)                  { return nil, errStore }

func TestStoreFailure(t *testing.T) {
	queue := &fakeQueue{}
	h := New(failingStore{}, queue, "example.com")
	for name, req := range map[string]*http.Request{
		"create": uploadRequest(t, "audio", "a.mp3", []byte("x")),
		"get":    httptest.NewRequest(http.MethodGet, "/memos/"+strings.Repeat("a", 32), nil),
		"list":   httptest.NewRequest(http.MethodGet, "/memos", nil),
	} {
		t.Run(name, func(t *testing.T) {
			rec := do(h, req)
			assertError(t, rec, http.StatusInternalServerError, "internal server error")
			if strings.Contains(rec.Body.String(), "secret") {
				t.Errorf("internal details in response: %s", rec.Body)
			}
			if len(queue.ids) != 0 {
				t.Errorf("queued %v, want nothing", queue.ids)
			}
		})
	}
}
