package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"voice-to-crm/internal/memo"
)

const (
	hostError        = "localhost, an IP address or the name set in HOST"
	crossOriginError = "other web pages"
)

func newTestAPIWithHost(t *testing.T, host string) (http.Handler, *fakeQueue, string) {
	t.Helper()
	dir := t.TempDir()
	store, err := memo.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	queue := &fakeQueue{}
	return New(store, queue, host), queue, dir
}

// assertRejected sends the request and checks that it has no effect: 403, body
// not read, nothing stored and nothing queued.
func assertRejected(t *testing.T, host string, req *http.Request, contains string) {
	t.Helper()
	h, queue, dir := newTestAPIWithHost(t, host)
	body := &countingReader{r: req.Body}
	req.Body = io.NopCloser(body)

	assertError(t, do(h, req), http.StatusForbidden, contains)
	assertEmptyDir(t, dir)
	if len(queue.ids) != 0 {
		t.Errorf("queued %v, want nothing", queue.ids)
	}
	if body.n != 0 {
		t.Errorf("read %d bytes of the body, want 0", body.n)
	}
}

func TestCrossOriginUploads(t *testing.T) {
	const host = "127.0.0.1:8080"
	tests := []struct {
		name            string
		secFetch        string
		origin          string
		wantCrossOrigin bool
	}{
		{"cross-site", "cross-site", "", true},
		{"same-site", "same-site", "", true},
		{"foreign origin", "", "https://evil.example", true},
		{"null origin", "", "null", true},
		{"other port", "", "http://127.0.0.1:3000", true},
		{"no browser headers", "", "", false},
		{"same-origin", "same-origin", "", false},
		{"matching origin", "", "http://" + host, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := uploadRequest(t, "audio", "a.mp3", []byte("x"))
			req.Host = host
			if tt.secFetch != "" {
				req.Header.Set("Sec-Fetch-Site", tt.secFetch)
			}
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			if tt.wantCrossOrigin {
				assertRejected(t, "127.0.0.1", req, crossOriginError)
				return
			}
			h, _, _ := newTestAPIWithHost(t, "127.0.0.1")
			uploadedID(t, do(h, req))
		})
	}
}

func TestHostHeader(t *testing.T) {
	tests := []struct {
		configured         string
		accepted, rejected []string
	}{
		{
			configured: "127.0.0.1",
			accepted: []string{"localhost:8080", "LOCALHOST", "localhost.", "127.0.0.1:8080", "127.0.0.1",
				"[::1]:8080", "[::1]"},
			rejected: []string{"evil.example:8080", "localhost.evil.example", "127.0.0.1.evil.example", ""},
		},
		{
			configured: "0.0.0.0",
			accepted:   []string{"192.168.1.20:8080", "localhost:8080"},
			rejected:   []string{"memo-pc:8080", "evil.example"},
		},
		{
			configured: "memo-pc",
			accepted:   []string{"memo-pc:8080", "MEMO-PC"},
			rejected:   []string{"evil.example"},
		},
		{
			configured: "", // must not allow the empty Host value
			accepted:   []string{"localhost"},
			rejected:   []string{"", ".", ":8080"},
		},
	}
	for _, tt := range tests {
		for _, host := range tt.accepted {
			t.Run(tt.configured+" accepts "+host, func(t *testing.T) {
				h, _, _ := newTestAPIWithHost(t, tt.configured)
				upload := uploadRequest(t, "audio", "a.mp3", []byte("x"))
				upload.Host = host
				uploadedID(t, do(h, upload))

				list := httptest.NewRequest(http.MethodGet, "/memos", nil)
				list.Host = host
				if rec := do(h, list); rec.Code != http.StatusOK {
					t.Errorf("GET /memos = %d, want 200", rec.Code)
				}
			})
		}
		for _, host := range tt.rejected {
			t.Run(tt.configured+" rejects "+host, func(t *testing.T) {
				requests := []*http.Request{uploadRequest(t, "audio", "a.mp3", []byte("x"))}
				// Gin would answer /memos/ with a redirect before any middleware.
				for _, path := range []string{"/memos", "/memos/" + strings.Repeat("a", 32), "/other", "/memos/"} {
					requests = append(requests, httptest.NewRequest(http.MethodGet, path, nil))
				}
				for _, req := range requests {
					req.Host = host
					// This is what a browser sends after DNS rebinding.
					req.Header.Set("Sec-Fetch-Site", "same-origin")
					assertRejected(t, tt.configured, req, hostError)
					req.Header.Del("Sec-Fetch-Site")
					assertRejected(t, tt.configured, req, hostError)
				}
			})
		}
	}
}

func TestHostErrorDoesNotRepeatTheValue(t *testing.T) {
	h, _, _ := newTestAPIWithHost(t, "127.0.0.1")
	req := httptest.NewRequest(http.MethodGet, "/memos", nil)
	req.Host = "evil.example"
	if body := do(h, req).Body.String(); strings.Contains(body, "evil") {
		t.Errorf("body = %s, want no received value", body)
	}
}
