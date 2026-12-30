package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"voice-to-crm/internal/memo"
)

const (
	testReport = `{"summary":"R&D <visit>","tasks":[1.50,null]}`
	testLink   = "https://app.hubspot.com/contacts/1/company/2?a=b&c=d"
)

type fakeAI struct{}

func (fakeAI) CreateReport(context.Context, string) (json.RawMessage, error) {
	return json.RawMessage(testReport), nil
}

type fakeCRM struct {
	mu      sync.Mutex
	reports []string
	err     error
}

func (f *fakeCRM) Submit(_ context.Context, report json.RawMessage) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reports = append(f.reports, string(report))
	return testLink, f.err
}

func (f *fakeCRM) received() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reports
}

func startTest(t *testing.T, dir string, crm *fakeCRM) http.Handler {
	t.Helper()
	return startTestWithHost(t, dir, "example.com", crm) // the Host of httptest.NewRequest
}

func startTestWithHost(t *testing.T, dir, host string, crm *fakeCRM) http.Handler {
	t.Helper()
	gin.SetMode(gin.TestMode)
	gin.DefaultWriter = io.Discard
	store, err := memo.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	h, err := start(t.Context(), store, fakeAI{}, crm, host)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// waitForStatus polls GET /memos/{id} like a client and returns the last body.
func waitForStatus(t *testing.T, h http.Handler, id string, status memo.Status) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/memos/"+id, nil))
		var m memo.Memo
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		if m.Status == status {
			return rec.Body.String()
		}
		if time.Now().After(deadline) {
			t.Fatalf("memo did not become %s: %s", status, rec.Body)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// upload sends a recording like a client and returns the ID of the memo.
func upload(t *testing.T, h http.Handler) string {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("audio", "visit.m4a")
	if err != nil {
		t.Fatal(err)
	}
	part.Write([]byte("audio")) // a bytes.Buffer never fails
	form.Close()
	req := httptest.NewRequest(http.MethodPost, "/memos", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("code = %d, body %s", rec.Code, rec.Body)
	}
	var created struct{ ID string }
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	return created.ID
}

func TestUploadedMemoReachesTheCRM(t *testing.T) {
	crm := &fakeCRM{}
	h := startTest(t, t.TempDir(), crm)
	got := waitForStatus(t, h, upload(t, h), memo.StatusDone)
	if !strings.Contains(got, `"report":`+testReport) || !strings.Contains(got, `"crmLink":"`+testLink+`"`) {
		t.Errorf("memo = %s, want report %s and link %s", got, testReport, testLink)
	}
	if got := crm.received(); len(got) != 1 || got[0] != testReport {
		t.Errorf("CRM received %v, want the report once", got)
	}
}

func TestCRMErrorKeepsTheLink(t *testing.T) {
	h := startTest(t, t.TempDir(), &fakeCRM{err: errors.New("task 2 of 3 is missing")})
	got := waitForStatus(t, h, upload(t, h), memo.StatusManualCheck)
	if !strings.Contains(got, `"crmLink":"`+testLink+`"`) || !strings.Contains(got, "task 2 of 3 is missing") {
		t.Errorf("memo = %s, want the link and the reason", got)
	}
}

func TestStartAppliesTheHost(t *testing.T) {
	h := startTestWithHost(t, t.TempDir(), "memo-pc", &fakeCRM{})
	for host, want := range map[string]int{
		"memo-pc:8080": http.StatusOK,
		"evil.example": http.StatusForbidden,
	} {
		req := httptest.NewRequest(http.MethodGet, "/memos", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("Host %s: code = %d, want %d", host, rec.Code, want)
		}
	}
}

func TestStartServesThePage(t *testing.T) {
	h := startTest(t, t.TempDir(), &fakeCRM{})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `<script src="/app.js"`) {
		t.Errorf("GET / = %d %s, want the page", rec.Code, rec.Body)
	}
}

func TestRestart(t *testing.T) {
	dir := t.TempDir()
	store, err := memo.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[memo.Status]string{}
	for _, status := range []memo.Status{memo.StatusOpen, memo.StatusProcessing, memo.StatusSubmitting} {
		m, err := store.Create("mp3", strings.NewReader("audio"))
		if err != nil {
			t.Fatal(err)
		}
		m.Status = status
		if status == memo.StatusSubmitting {
			m.Report = json.RawMessage(`{"summary":"from the last run"}`)
		}
		if err := store.Update(m); err != nil {
			t.Fatal(err)
		}
		ids[status] = m.ID
	}

	crm := &fakeCRM{}
	h := startTest(t, dir, crm)
	waitForStatus(t, h, ids[memo.StatusOpen], memo.StatusDone)
	waitForStatus(t, h, ids[memo.StatusProcessing], memo.StatusDone)
	got := waitForStatus(t, h, ids[memo.StatusSubmitting], memo.StatusManualCheck)
	if !strings.Contains(got, "from the last run") || !strings.Contains(got, `"reason":"`) {
		t.Errorf("memo = %s, want the old report and a reason", got)
	}
	if n := len(crm.received()); n != 2 {
		t.Errorf("%d CRM calls, want 2", n)
	}
}
