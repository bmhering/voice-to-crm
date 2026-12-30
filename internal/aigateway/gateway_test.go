package aigateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"voice-to-crm/internal/worker"
)

const (
	testKey        = "test-key-123"
	testTranscript = "I visited Acme and met Ms Example."
	testAudio      = "audio bytes"

	transcriptionPath = "/v1/audio/transcriptions"
	reportPath        = "/v1/chat/completions"

	validReport = `{"customer":"Acme","contact":"Ms Example","summary":"We talked.","tasks":[{"title":"Send offer","dueDate":"2027-01-01"}]}`
)

var testNames = []string{"Acme", "A<B>\r\nCo"}

var _ worker.AI = (*Gateway)(nil)

type fakeCompanies struct{ err error }

func (f fakeCompanies) Names(context.Context) ([]string, error) { return testNames, f.err }

// fakeOpenAI answers both endpoints and keeps the requests.
type fakeOpenAI struct {
	transcription, report http.HandlerFunc

	mu         sync.Mutex
	calls      []string // paths
	auth       []string
	form       map[string][]string
	file       string // name and content of the uploaded file
	reportBody []byte // body of the report request
}

func (f *fakeOpenAI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	answer := f.report
	if r.URL.Path == transcriptionPath {
		answer = f.transcription
		if file, header, err := r.FormFile("file"); err == nil {
			content, _ := io.ReadAll(file)
			// The raw header: FileName() would hide a path.
			f.file = header.Header.Get("Content-Disposition") + "|" + string(content)
			f.form = r.MultipartForm.Value
		}
	} else {
		f.reportBody, _ = io.ReadAll(r.Body)
	}
	f.mu.Unlock()
	answer(w, r)
}

// countCalls returns the number of requests to one path.
func (f *fakeOpenAI) countCalls(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, call := range f.calls {
		if call == "POST "+path {
			n++
		}
	}
	return n
}

func reply(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		io.WriteString(w, body)
	}
}

func transcriptAnswer(text string) http.HandlerFunc {
	body, _ := json.Marshal(map[string]string{"text": text})
	return reply(http.StatusOK, string(body))
}

func chatAnswer(content, finishReason string, refusal any) http.HandlerFunc {
	body, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{
		"finish_reason": finishReason,
		"message":       map[string]any{"role": "assistant", "content": content, "refusal": refusal},
	}}})
	return reply(http.StatusOK, string(body))
}

// newTest returns a gateway that talks to a fake with two good answers.
func newTest(t *testing.T) (*Gateway, *fakeOpenAI) {
	t.Helper()
	fake := &fakeOpenAI{transcription: transcriptAnswer(testTranscript), report: chatAnswer(validReport, "stop", nil)}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	g := New(testKey, fakeCompanies{})
	g.baseURL = server.URL
	return g, fake
}

func audioFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "0123abc.m4a")
	if err := os.WriteFile(path, []byte(testAudio), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func assertPermanent(t *testing.T, err error) {
	t.Helper()
	if err == nil || errors.Is(err, worker.ErrTemporary) {
		t.Errorf("err = %v, want a permanent error", err)
	}
}

func TestRequests(t *testing.T) {
	g, fake := newTest(t)
	if _, err := g.CreateReport(t.Context(), audioFile(t)); err != nil {
		t.Fatal(err)
	}

	if want := []string{"POST " + transcriptionPath, "POST " + reportPath}; !slices.Equal(fake.calls, want) {
		t.Errorf("calls = %v, want %v", fake.calls, want)
	}
	if want := "Bearer " + testKey; !slices.Equal(fake.auth, []string{want, want}) {
		t.Errorf("authorization = %v, want the key twice", fake.auth)
	}
	if want := `form-data; name="file"; filename="audio.m4a"|` + testAudio; fake.file != want {
		t.Errorf("file = %q, want %q", fake.file, want)
	}
	// Exactly these fields: no language, prompt or response_format.
	wantForm := map[string][]string{"model": {"gpt-transcribe"}, "keywords[]": {"Acme", "A B   Co"}}
	if !reflect.DeepEqual(fake.form, wantForm) {
		t.Errorf("form = %q, want %q", fake.form, wantForm)
	}

	var request struct {
		Model          string
		Messages       []message
		ResponseFormat struct {
			Type       string
			JSONSchema struct {
				Strict bool
				Schema any
			} `json:"json_schema"`
		} `json:"response_format"`
	}
	if err := json.Unmarshal(fake.reportBody, &request); err != nil {
		t.Fatal(err)
	}
	if request.Model != "gpt-6-luna" || len(request.Messages) != 2 || request.Messages[1].Content != testTranscript {
		t.Fatalf("model %q, messages %v", request.Model, request.Messages)
	}
	if !strings.Contains(request.Messages[0].Content, `If customer is "unclear", the summary must name the customer as spoken.`) {
		t.Error("the instruction for unclear customers is missing")
	}
	if want := "at most 20 tasks, 200 characters per title, 200 for contact and 5000 for summary"; !strings.Contains(request.Messages[0].Content, want) {
		t.Errorf("the instructions do not contain %q", want)
	}
	var wantSchema any
	if err := json.Unmarshal([]byte(`{
		"type": "object",
		"additionalProperties": false,
		"required": ["customer", "contact", "summary", "tasks"],
		"properties": {
			"customer": {"type": "string", "enum": ["Acme", "A<B>\r\nCo", "unclear"]},
			"contact": {"type": "string"},
			"summary": {"type": "string"},
			"tasks": {"type": "array", "items": {
				"type": "object",
				"additionalProperties": false,
				"required": ["title", "dueDate"],
				"properties": {"title": {"type": "string"}, "dueDate": {"type": "string"}}
			}}
		}
	}`), &wantSchema); err != nil {
		t.Fatal(err)
	}
	format := request.ResponseFormat
	if format.Type != "json_schema" || !format.JSONSchema.Strict || !reflect.DeepEqual(format.JSONSchema.Schema, wantSchema) {
		t.Errorf("response format = %+v", format)
	}
}

func TestDateInInstructions(t *testing.T) {
	tests := []struct {
		now  time.Time
		want string
	}{
		{time.Date(2026, 12, 28, 0, 30, 0, 0, time.FixedZone("", 3600)), "Monday, 2026-12-28 (UTC+01:00)"},    // Sunday in UTC
		{time.Date(2026, 12, 31, 20, 0, 0, 0, time.FixedZone("", -9000)), "Thursday, 2026-12-31 (UTC-02:30)"}, // same day in UTC
		{time.Date(2026, 12, 31, 23, 0, 0, 0, time.FixedZone("", -9000)), "Thursday, 2026-12-31 (UTC-02:30)"}, // Friday in UTC
	}
	for _, tt := range tests {
		g, fake := newTest(t)
		g.now = func() time.Time { return tt.now }
		if _, err := g.CreateReport(t.Context(), audioFile(t)); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(fake.reportBody), "Today is "+tt.want) {
			t.Errorf("request does not contain %q", tt.want)
		}
	}
}

func TestValidAnswers(t *testing.T) {
	for _, content := range []string{
		validReport,
		`{"customer":"Acme","contact":"","summary":"We talked.","tasks":[]}`,
		`{"customer":"Acme","contact":"","summary":"We talked.","tasks":[{"title":"Call back","dueDate":""}]}`,
		`{"customer":"unclear","contact":"","summary":"Visit at Other Ltd.","tasks":[]}`,
	} {
		g, fake := newTest(t)
		fake.report = chatAnswer(content, "stop", nil)
		report, err := g.CreateReport(t.Context(), audioFile(t))
		if err != nil || string(report) != content {
			t.Errorf("got %s, %v, want %s", report, err, content)
		}
	}
}

func TestBrokenAnswers(t *testing.T) {
	content := func(s string) http.HandlerFunc { return chatAnswer(s, "stop", nil) }
	withTask := func(task string) http.HandlerFunc {
		return content(`{"customer":"Acme","contact":"","summary":"We talked.","tasks":[` + task + `]}`)
	}
	tests := map[string]http.HandlerFunc{
		"body is not JSON":    reply(http.StatusOK, "<html>"),
		"content is not JSON": content("Here is your report"),
		"two objects":         content(validReport + validReport),
		"null":                content("null"),
		"array":               content("[" + validReport + "]"),
		"missing customer":    content(`{"contact":"","summary":"We talked.","tasks":[]}`),
		"missing contact":     content(`{"customer":"Acme","summary":"We talked.","tasks":[]}`),
		"missing summary":     content(`{"customer":"Acme","contact":"","tasks":[]}`),
		"missing tasks":       content(`{"customer":"Acme","contact":"","summary":"We talked."}`),
		"tasks null":          content(`{"customer":"Acme","contact":"","summary":"We talked.","tasks":null}`),
		"missing title":       withTask(`{"dueDate":""}`),
		"missing due date":    withTask(`{"title":"Call"}`),
		"empty title":         withTask(`{"title":" ","dueDate":""}`),
		"impossible date":     withTask(`{"title":"Call","dueDate":"2027-02-30"}`),
		"date in words":       withTask(`{"title":"Call","dueDate":"Friday"}`),
		"empty summary":       content(`{"customer":"Acme","contact":"","summary":" ","tasks":[]}`),
		"unknown customer":    content(`{"customer":"Other","contact":"","summary":"We talked.","tasks":[]}`),
		"cut off":             chatAnswer(validReport, "length", nil),
		"refusal":             chatAnswer("", "stop", "I cannot help with that"),
		"no choices":          reply(http.StatusOK, `{"choices":[]}`),
		"above 1 MB": func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, strings.Repeat(" ", maxAnswerBytes)) // valid JSON, only too long
			content(validReport)(w, r)
		},
	}
	for name, answer := range tests {
		t.Run(name, func(t *testing.T) {
			g, fake := newTest(t)
			fake.report = answer
			_, err := g.CreateReport(t.Context(), audioFile(t))
			assertPermanent(t, err)
			if n, m := fake.countCalls(transcriptionPath), fake.countCalls(reportPath); n != 1 || m != 1 {
				t.Errorf("%d and %d calls, want one each", n, m)
			}
		})
	}
}

func TestNoTranscript(t *testing.T) {
	for name, answer := range map[string]http.HandlerFunc{
		"empty":      transcriptAnswer(""),
		"blank":      transcriptAnswer(" \n"),
		"no text":    reply(http.StatusOK, `{}`),
		"not JSON":   reply(http.StatusOK, "text"),
		"above 1 MB": transcriptAnswer(strings.Repeat("a", maxAnswerBytes)),
	} {
		t.Run(name, func(t *testing.T) {
			g, fake := newTest(t)
			fake.transcription = answer
			_, err := g.CreateReport(t.Context(), audioFile(t))
			assertPermanent(t, err)
			if n := fake.countCalls(reportPath); n != 0 {
				t.Errorf("%d report calls, want none", n)
			}
		})
	}
}

// forBothCalls runs a test once with a bad first and once with a bad second call.
func forBothCalls(t *testing.T, answer http.HandlerFunc, test func(t *testing.T, g *Gateway, path string)) {
	t.Run("transcription", func(t *testing.T) {
		g, fake := newTest(t)
		fake.transcription = answer
		test(t, g, audioFile(t))
	})
	t.Run("report", func(t *testing.T) {
		g, fake := newTest(t)
		fake.report = answer
		test(t, g, audioFile(t))
	})
}

func TestErrorClasses(t *testing.T) {
	dropConnection := func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			conn.Close()
		}
	}
	cutBody := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		io.WriteString(w, "{")
	}
	tests := []struct {
		name      string
		answer    http.HandlerFunc
		temporary bool
		text      string
	}{
		{"connection dropped", dropConnection, true, "connection to OpenAI failed"},
		{"answer interrupted", cutBody, true, "connection to OpenAI failed"},
		{"408", reply(408, ""), true, "408"},
		{"429", reply(429, ""), true, "429"},
		{"500", reply(500, ""), true, "500"},
		{"503", reply(503, ""), true, "503"},
		{"400", reply(400, ""), false, "400"},
		{"401", reply(401, ""), false, "rejected the API key"},
		{"404", reply(404, ""), false, "404"},
		{"redirect", http.RedirectHandler("/elsewhere", http.StatusTemporaryRedirect).ServeHTTP, false, "307"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			forBothCalls(t, tt.answer, func(t *testing.T, g *Gateway, path string) {
				_, err := g.CreateReport(t.Context(), path)
				if err == nil || errors.Is(err, worker.ErrTemporary) != tt.temporary || !strings.Contains(err.Error(), tt.text) {
					t.Errorf("err = %v, want temporary = %v and %q", err, tt.temporary, tt.text)
				}
			})
		})
	}
}

func TestServerNotReachable(t *testing.T) {
	g, _ := newTest(t)
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()
	g.baseURL = server.URL
	if _, err := g.CreateReport(t.Context(), audioFile(t)); !errors.Is(err, worker.ErrTemporary) {
		t.Errorf("err = %v, want a temporary error", err)
	}
}

func TestTimeoutAndCancel(t *testing.T) {
	silent := func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }
	silentAfterHeader := func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "{")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}
	for name, answer := range map[string]http.HandlerFunc{"no answer": silent, "no end": silentAfterHeader} {
		t.Run("timeout, "+name, func(t *testing.T) {
			forBothCalls(t, answer, func(t *testing.T, g *Gateway, path string) {
				// Only the silent call may time out, also on a slow machine.
				if strings.HasSuffix(t.Name(), "/report") {
					g.reportTimeout = 50 * time.Millisecond
				} else {
					g.transcriptionTimeout = 50 * time.Millisecond
				}
				_, err := g.CreateReport(t.Context(), path)
				if !errors.Is(err, worker.ErrTemporary) || !strings.Contains(err.Error(), "in time") {
					t.Errorf("err = %v, want a timeout", err)
				}
			})
		})
		t.Run("cancel, "+name, func(t *testing.T) {
			started := make(chan struct{}, 1)
			signalled := func(w http.ResponseWriter, r *http.Request) {
				started <- struct{}{}
				answer(w, r)
			}
			forBothCalls(t, signalled, func(t *testing.T, g *Gateway, path string) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				go func() {
					<-started
					cancel()
				}()
				start := time.Now()
				_, err := g.CreateReport(ctx, path)
				if !errors.Is(err, context.Canceled) || errors.Is(err, worker.ErrTemporary) {
					t.Errorf("err = %v, want context.Canceled only", err)
				}
				if d := time.Since(start); d > 10*time.Second { // the timeouts are minutes
					t.Errorf("returned after %v", d)
				}
			})
		})
	}
}

func TestErrorsRevealNothing(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)

	check := func(t *testing.T, err error, secrets ...string) {
		t.Helper()
		if err == nil {
			t.Fatal("want an error")
		}
		for _, secret := range secrets {
			if strings.Contains(err.Error()+logged.String(), secret) {
				t.Errorf("error or log contains %q: %v", secret, err)
			}
		}
	}
	body := testKey + " " + testTranscript
	for name, answer := range map[string]http.HandlerFunc{
		"400":     reply(400, body),
		"401":     reply(401, body),
		"500":     reply(500, body),
		"broken":  reply(200, body),
		"content": chatAnswer(body, "stop", nil),
		"refusal": chatAnswer("", "stop", body),
	} {
		t.Run(name, func(t *testing.T) {
			forBothCalls(t, answer, func(t *testing.T, g *Gateway, path string) {
				_, err := g.CreateReport(t.Context(), path)
				check(t, err, testKey, testTranscript, path)
			})
		})
	}

	t.Run("missing audio file", func(t *testing.T) {
		g, fake := newTest(t)
		dir := t.TempDir()
		_, err := g.CreateReport(t.Context(), filepath.Join(dir, "missing.m4a"))
		assertPermanent(t, err)
		check(t, err, dir, "missing.m4a")
		if len(fake.calls) != 0 {
			t.Errorf("calls = %v, want none", fake.calls)
		}
	})
}

func TestCompanyListError(t *testing.T) {
	for _, cause := range []error{
		errors.New("HTTP 401"),
		fmt.Errorf("%w: HTTP 503", worker.ErrTemporary),
	} {
		g, fake := newTest(t)
		g.companies = fakeCompanies{err: cause}
		_, err := g.CreateReport(t.Context(), audioFile(t))
		if !errors.Is(err, cause) || !strings.Contains(err.Error(), cause.Error()) {
			t.Errorf("err = %v, want the cause %v", err, cause)
		}
		if len(fake.calls) != 0 { // repeating it costs nothing
			t.Errorf("calls = %v, want none", fake.calls)
		}
	}
}

func TestReportLimits(t *testing.T) {
	tests := []struct {
		name                           string
		tasks, title, contact, summary int
		tooLong                        bool
	}{
		{"all at the limit", 20, 200, 200, 5000, false},
		{"tasks", 21, 1, 1, 1, true},
		{"title", 1, 201, 1, 1, true},
		{"contact", 1, 1, 201, 1, true},
		{"summary", 1, 1, 1, 5001, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text := func(length int) string { return strings.Repeat("\u00fc", length) } // two bytes each
			report := Report{Customer: "Acme", Contact: text(tt.contact), Summary: text(tt.summary)}
			for range tt.tasks {
				report.Tasks = append(report.Tasks, Task{Title: text(tt.title)})
			}
			content, err := json.Marshal(report)
			if err != nil {
				t.Fatal(err)
			}
			g, fake := newTest(t)
			fake.report = chatAnswer(string(content), "stop", nil)
			_, err = g.CreateReport(t.Context(), audioFile(t))
			if !tt.tooLong {
				if err != nil {
					t.Errorf("err = %v, want none", err)
				}
				return
			}
			assertPermanent(t, err)
			if err != nil && !strings.Contains(err.Error(), "the report is too long") {
				t.Errorf("err = %v, want one about the length", err)
			}
		})
	}
}
