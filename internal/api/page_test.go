package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var pageRoutes = []struct{ path, file, contentType string }{
	{"/", "index.html", "text/html; charset=utf-8"},
	{"/app.js", "app.js", "text/javascript; charset=utf-8"},
	{"/style.css", "style.css", "text/css; charset=utf-8"},
}

func readWebFile(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("web", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func TestPage(t *testing.T) {
	for _, route := range pageRoutes {
		t.Run(route.path, func(t *testing.T) {
			h, queue, dir := newTestAPI(t)
			rec := get(h, route.path)
			if rec.Code != http.StatusOK || rec.Body.String() != readWebFile(t, route.file) {
				t.Errorf("code = %d with %d bytes, want 200 with the content of %s", rec.Code, rec.Body.Len(), route.file)
			}
			for name, want := range map[string]string{
				"Content-Type": route.contentType,
				"Content-Security-Policy": "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; " +
					"base-uri 'none'; form-action 'none'; frame-ancestors 'none'",
				"X-Content-Type-Options": "nosniff",
				"Cache-Control":          "no-cache",
			} {
				if got := rec.Header().Values(name); len(got) != 1 || got[0] != want {
					t.Errorf("%s = %q, want only %q", name, got, want)
				}
			}
			assertEmptyDir(t, dir)
			if len(queue.ids) != 0 {
				t.Errorf("queued %v, want nothing", queue.ids)
			}
		})
	}
}

func TestPageRejectsForeignHost(t *testing.T) {
	for _, route := range pageRoutes {
		t.Run(route.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, route.path, nil)
			req.Host = "evil.example"
			assertRejected(t, "127.0.0.1", req, hostError)
		})
	}
}

func TestPostToThePage(t *testing.T) {
	h, _, _ := newTestAPI(t)
	assertError(t, do(h, httptest.NewRequest(http.MethodPost, "/", nil)), http.StatusNotFound, "not found")
}

// TestWebFilesAreSafe keeps external addresses, inline code and unsafe ways to
// insert text out of the page.
func TestWebFilesAreSafe(t *testing.T) {
	forbidden := regexp.MustCompile(`(?i)https?://|innerHTML|outerHTML|insertAdjacentHTML|document\.write|eval`)
	inline := regexp.MustCompile(`(?i)<style|\sstyle\s*=|\son\w+\s*=|javascript:|<script[^>]*>[^<]`)
	externalScript := regexp.MustCompile(`(?i)<script\s[^>]*src="/[^/]`)

	files, err := os.ReadDir("web")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(pageRoutes) {
		t.Errorf("%d files in web, want one for each of the %d routes", len(files), len(pageRoutes))
	}
	for _, file := range files {
		content := readWebFile(t, file.Name())
		if file.Name() == "app.js" {
			content = strings.Replace(content, `startsWith("https://")`, "", 1) // the check of the CRM link
		}
		if found := forbidden.FindAllString(content, -1); found != nil {
			t.Errorf("%s contains %q", file.Name(), found)
		}
	}

	html := readWebFile(t, "index.html")
	if found := inline.FindAllString(html, -1); found != nil {
		t.Errorf("index.html contains inline code: %q", found)
	}
	if all, external := strings.Count(strings.ToLower(html), "<script"), len(externalScript.FindAllString(html, -1)); all != external {
		t.Errorf("%d of %d scripts are loaded from the program", external, all)
	}
}

// TestPageScript is only a text check, the script is not run.
func TestPageScript(t *testing.T) {
	script := readWebFile(t, "app.js")
	withTimeout := regexp.MustCompile(`\bfetch\([^;]*signal: AbortSignal\.timeout\(`)
	all, limited := strings.Count(script, "fetch("), len(withTimeout.FindAllString(script, -1))
	if all == 0 || all != limited {
		t.Errorf("%d of %d fetch calls have a timeout", limited, all)
	}
	if !strings.Contains(script, `addEventListener("beforeunload"`) {
		t.Error("no beforeunload listener")
	}
}

func TestUploadsFromThePage(t *testing.T) {
	h, _, _ := newTestAPI(t)
	for _, name := range []string{"memo.webm", "memo.mp4", "memo.ogg"} {
		t.Run(name, func(t *testing.T) {
			req := uploadRequest(t, "audio", name, []byte("x"))
			req.Header.Set("Sec-Fetch-Site", "same-origin")
			uploadedID(t, do(h, req))
		})
	}
}
