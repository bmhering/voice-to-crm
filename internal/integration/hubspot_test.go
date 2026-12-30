package integration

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
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"voice-to-crm/internal/aigateway"
	"voice-to-crm/internal/worker"
)

const (
	testKey  = "test-key-123"
	acmeLink = "https://app.hubspot.com/contacts/1/record/0-2/7"
	taskLink = "https://app-eu1.hubspot.com/contacts/1/record/0-27/9"

	acmeOnly = `{"results":[
		{"id":"6","properties":{"name":"Other Ltd"},"url":"https://app.hubspot.com/other"},
		{"id":"7","properties":{"name":" Acme "},"url":"` + acmeLink + `"}]}`
	created = `{"id":"9","url":"` + taskLink + `"}`
)

var (
	_ worker.CRM          = (*HubSpot)(nil)
	_ aigateway.Companies = (*HubSpot)(nil)
)

// testNow is still the day before in UTC.
var testNow = time.Date(2027, 3, 2, 0, 30, 0, 0, time.FixedZone("", 2*3600))

// post is a received write.
type post struct {
	path string
	object
}

// fakeHubSpot answers the company list and the writes, and keeps the requests.
type fakeHubSpot struct {
	list  http.HandlerFunc
	write func(number int) http.HandlerFunc // starts at 1

	mu      sync.Mutex
	queries []string
	posts   []post
	auth    []string
}

func (f *fakeHubSpot) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	answer := f.list
	switch {
	case r.Method == http.MethodGet && r.URL.Path == companiesPath:
		f.queries = append(f.queries, r.URL.Query().Encode())
	case r.Method == http.MethodPost && r.Header.Get("Content-Type") == "application/json":
		p := post{path: r.URL.Path}
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&p.object) != nil {
			p.path = "invalid body"
		}
		f.posts = append(f.posts, p)
		answer = f.write(len(f.posts))
	default:
		answer = reply(http.StatusNotFound, "")
	}
	f.mu.Unlock()
	answer(w, r)
}

func (f *fakeHubSpot) received() []post {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.posts)
}

func reply(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		io.WriteString(w, body)
	}
}

func dropConnection(w http.ResponseWriter, _ *http.Request) {
	if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
		conn.Close()
	}
}

func silent(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }

// newTest returns a client that talks to a fake with the company "Acme".
func newTest(t *testing.T) (*HubSpot, *fakeHubSpot) {
	t.Helper()
	fake := &fakeHubSpot{
		list:  reply(http.StatusOK, acmeOnly),
		write: func(int) http.HandlerFunc { return reply(http.StatusCreated, created) },
	}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	h := New(testKey)
	h.baseURL = server.URL
	h.now = func() time.Time { return testNow }
	return h, fake
}

func encodeReport(t *testing.T, report aigateway.Report) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func testReport(customer string) aigateway.Report {
	return aigateway.Report{
		Customer: customer,
		Contact:  "Ms <Example>",
		Summary:  "R&D visit.\r\nAll \"good\".\n<script>",
		Tasks: []aigateway.Task{
			{Title: "Send\n<offer>", DueDate: "2027-03-05"},
			{Title: "Call back"},
			{Title: "Visit", DueDate: "2027-12-31"},
		},
	}
}

func companyList(t *testing.T, after string, names ...string) string {
	t.Helper()
	results := []any{}
	for i, name := range names {
		results = append(results, map[string]any{"id": fmt.Sprint(i + 1), "properties": map[string]any{"name": name}})
	}
	list := map[string]any{"results": results}
	if after != "" {
		list["paging"] = map[string]any{"next": map[string]any{"after": after}}
	}
	data, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestNames(t *testing.T) {
	h, fake := newTest(t)
	pages := map[string]string{
		"":     companyList(t, "a&b=", "Acme ", "", " ", "Unclear"),
		"a&b=": companyList(t, "c", "ACME", "Ärzte GmbH", "unclear"),
		"c":    `{"results":[{"id":"9","properties":{"name":null}},{"id":"10","properties":{"name":"ärzte gmbh"}},{"id":"11","properties":{"name":"Zeta"}}]}`,
	}
	fake.list = func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, pages[r.URL.Query().Get("after")])
	}
	names, err := h.Names(t.Context())
	if want := []string{"Acme", "Ärzte GmbH", "Zeta"}; err != nil || !slices.Equal(names, want) {
		t.Errorf("got %q, %v, want %q", names, err, want)
	}
	wantQueries := []string{"limit=100&properties=name", "after=a%26b%3D&limit=100&properties=name", "after=c&limit=100&properties=name"}
	if !slices.Equal(fake.queries, wantQueries) {
		t.Errorf("queries = %q, want %q", fake.queries, wantQueries)
	}
	if want := "Bearer " + testKey; fake.auth[0] != want {
		t.Errorf("authorization = %q, want %q", fake.auth[0], want)
	}
}

func TestNamesLimit(t *testing.T) {
	for _, total := range []int{500, 501} {
		h, fake := newTest(t)
		fake.list = func(w http.ResponseWriter, r *http.Request) {
			start := 0
			fmt.Sscan(r.URL.Query().Get("after"), &start)
			end, after := start+100, fmt.Sprint(start+100)
			if end >= total {
				end, after = total, ""
			}
			var names []string
			for i := start; i < end; i++ {
				names = append(names, fmt.Sprint("Company ", i))
			}
			io.WriteString(w, companyList(t, after, names...))
		}
		names, err := h.Names(t.Context())
		if total == 500 && (err != nil || len(names) != 500) {
			t.Errorf("500 companies: got %d, %v", len(names), err)
		}
		if total == 501 && (err == nil || errors.Is(err, worker.ErrTemporary) || names != nil) {
			t.Errorf("501 companies: got %d, %v, want a permanent error", len(names), err)
		}
	}
}

func TestNamesErrors(t *testing.T) {
	tests := []struct {
		name      string
		answer    http.HandlerFunc
		temporary bool
	}{
		{"connection dropped", dropConnection, true},
		{"timeout", silent, true},
		{"408", reply(408, ""), true},
		{"429", reply(429, ""), true},
		{"500", reply(500, ""), true},
		{"400", reply(400, ""), false},
		{"401", reply(401, ""), false},
		{"403", reply(403, ""), false},
		{"redirect", http.RedirectHandler("/elsewhere", http.StatusFound).ServeHTTP, false},
		{"not JSON", reply(200, "<html>"), false},
		{"no results", reply(200, "{}"), false},
		{"no company ID", reply(200, `{"results":[{"properties":{"name":"Acme"}}]}`), false},
		{"endless empty pages", reply(200, `{"results":[],"paging":{"next":{"after":"x"}}}`), false},
		{"above 1 MB", reply(200, strings.Repeat(" ", maxAnswerBytes)+acmeOnly), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, fake := newTest(t)
			fake.list = tt.answer
			if tt.name == "timeout" {
				h.timeout = 50 * time.Millisecond
			}
			if _, err := h.Names(t.Context()); err == nil || errors.Is(err, worker.ErrTemporary) != tt.temporary {
				t.Errorf("err = %v, want temporary = %v", err, tt.temporary)
			}
		})
	}
}

func TestSubmitToCompany(t *testing.T) {
	h, fake := newTest(t)
	link, err := h.Submit(t.Context(), encodeReport(t, testReport("acme")))
	if err != nil || link != acmeLink {
		t.Errorf("got %q, %v, want %q", link, err, acmeLink)
	}

	associated := func(typeID int) []association {
		return []association{{To: target{"7"}, Types: []associationType{{"HUBSPOT_DEFINED", typeID}}}}
	}
	want := []post{
		{"/crm/v3/objects/notes", object{map[string]string{
			"hs_timestamp": "2027-03-01T22:30:00Z",
			"hs_note_body": "Contact: Ms &lt;Example&gt;<br><br>R&amp;D visit.<br>All &#34;good&#34;.<br>&lt;script&gt;",
		}, associated(190)}},
		{"/crm/v3/objects/tasks", object{map[string]string{
			"hs_timestamp":    "2027-03-05T10:00:00Z", // 12:00 at UTC+2
			"hs_task_subject": "Send <offer>",
			"hs_task_status":  "NOT_STARTED",
		}, associated(192)}},
		{"/crm/v3/objects/tasks", object{map[string]string{
			"hs_timestamp":    "2027-03-01T22:30:00Z",
			"hs_task_subject": "Call back",
			"hs_task_status":  "NOT_STARTED",
			"hs_task_body":    "No due date was mentioned.",
		}, associated(192)}},
		{"/crm/v3/objects/tasks", object{map[string]string{
			"hs_timestamp":    "2027-12-31T10:00:00Z",
			"hs_task_subject": "Visit",
			"hs_task_status":  "NOT_STARTED",
		}, associated(192)}},
	}
	if got := fake.received(); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	for _, auth := range fake.auth {
		if auth != "Bearer "+testKey {
			t.Errorf("authorization = %q", auth)
		}
	}
}

func TestSubmitWithoutOneCompany(t *testing.T) {
	const rest = " Please assign this report to the right company.<br><br>" +
		"Contact: Ms &lt;Example&gt;<br><br>R&amp;D visit.<br>All &#34;good&#34;.<br>&lt;script&gt;<br><br>" +
		"Tasks:<br>1. Send<br>&lt;offer&gt; (due 2027-03-05)<br>2. Call back (No due date was mentioned)<br>3. Visit (due 2027-12-31)"
	tests := []struct{ name, customer, list, body string }{
		{"unclear", "unclear", companyList(t, "", "Acme", "unclear"), "The customer is unclear."},
		{"no match", "A&B", companyList(t, "", "Acme"), "HubSpot has no company named &#34;A&amp;B&#34;."},
		{"several matches", "Acme", companyList(t, "", "Acme", "ACME "), "HubSpot has several companies named &#34;Acme&#34;."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, fake := newTest(t)
			fake.list = reply(200, tt.list)
			link, err := h.Submit(t.Context(), encodeReport(t, testReport(tt.customer)))
			if err != nil || link != taskLink {
				t.Errorf("got %q, %v, want %q", link, err, taskLink)
			}
			want := []post{{"/crm/v3/objects/tasks", object{Properties: map[string]string{
				"hs_timestamp":    "2027-03-01T22:30:00Z",
				"hs_task_subject": "Assign customer",
				"hs_task_status":  "NOT_STARTED",
				"hs_task_body":    tt.body + rest,
			}}}}
			if got := fake.received(); !reflect.DeepEqual(got, want) {
				t.Errorf("got  %+v\nwant %+v", got, want)
			}
		})
	}
}

func TestFailedWriteStopsAndIsReported(t *testing.T) {
	failures := []struct {
		name    string
		answer  http.HandlerFunc
		outcome string
		cause   string
	}{
		{"400", reply(400, ""), "rejected", "HubSpot answered with HTTP 400"},
		{"408", reply(408, ""), "unknown, may exist", "HubSpot answered with HTTP 408"},
		{"429", reply(429, ""), "rejected", "HubSpot answered with HTTP 429"},
		{"500", reply(500, ""), "unknown, may exist", "HubSpot answered with HTTP 500"},
		{"redirect", http.RedirectHandler(tasksPath, http.StatusTemporaryRedirect).ServeHTTP, "unknown, may exist", "HubSpot answered with HTTP 307"},
		{"timeout", silent, "unknown, may exist", "HubSpot did not answer in time"},
		{"connection dropped", dropConnection, "unknown, may exist", "the connection to HubSpot failed"},
		{"no ID", reply(201, `{}`), "unknown, may exist", errBrokenAnswer.Error()},
	}
	positions := []struct {
		name, customer string
		failAt         int
		link           string
		format         string // of the error, with outcome and cause
	}{
		{"note", "Acme", 1, acmeLink, "written: nothing; %s: note (%s); not sent: task 1 of 3, task 2 of 3, task 3 of 3"},
		{"middle task", "Acme", 3, acmeLink, "written: note, task 1 of 3; %s: task 2 of 3 (%s); not sent: task 3 of 3"},
		{"assignment task", "unclear", 1, "", "written: nothing; %s: assignment task (%s); not sent: nothing"},
	}
	for _, failure := range failures {
		for _, position := range positions {
			t.Run(failure.name+", "+position.name, func(t *testing.T) {
				h, fake := newTest(t)
				if failure.name == "timeout" {
					h.timeout = 500 * time.Millisecond // enough for the good calls before
				}
				fake.write = func(number int) http.HandlerFunc {
					if number == position.failAt {
						return failure.answer
					}
					return reply(201, created)
				}
				link, err := h.Submit(t.Context(), encodeReport(t, testReport(position.customer)))
				want := fmt.Sprintf(position.format, failure.outcome, failure.cause)
				if err == nil || err.Error() != want {
					t.Errorf("err = %v\nwant  %s", err, want)
				}
				if errors.Is(err, worker.ErrTemporary) {
					t.Error("a failed write must not look temporary")
				}
				if link != position.link {
					t.Errorf("link = %q, want %q", link, position.link)
				}
				if n := len(fake.received()); n != position.failAt {
					t.Errorf("%d writes, want %d", n, position.failAt)
				}
			})
		}
	}
}

func TestNothingIsWrittenWithoutListOrReport(t *testing.T) {
	badDate := testReport("Acme")
	badDate.Tasks[2].DueDate = "Friday"
	tests := []struct {
		name   string
		list   http.HandlerFunc
		report json.RawMessage
	}{
		{"list fails", reply(503, ""), encodeReport(t, testReport("Acme"))},
		{"unreadable report", reply(200, acmeOnly), json.RawMessage(`[]`)},
		{"invalid due date", reply(200, acmeOnly), encodeReport(t, badDate)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, fake := newTest(t)
			fake.list = tt.list
			link, err := h.Submit(t.Context(), tt.report)
			if link != "" || err == nil || !strings.HasPrefix(err.Error(), "nothing was written: ") {
				t.Errorf("got %q, %v", link, err)
			}
			if n := len(fake.received()); n != 0 {
				t.Errorf("%d writes, want none", n)
			}
		})
	}
}

func TestLinks(t *testing.T) {
	tests := map[string]string{ // JSON value of url and the wanted link
		`"https://hubspot.com/x?a=b&c=d"`:         "https://hubspot.com/x?a=b&c=d",
		`"https://APP.HubSpot.com/x"`:             "https://APP.HubSpot.com/x",
		`null`:                                    "",
		`""`:                                      "",
		`7`:                                       "",
		`"http://app.hubspot.com/x"`:              "",
		`"javascript:alert(1)//hubspot.com"`:      "",
		`"//app.hubspot.com/x"`:                   "",
		`"https://evilhubspot.com/x"`:             "",
		`"https://hubspot.com.evil.example/x"`:    "",
		`"https://app.hubspot.com@evil.example"`:  "",
		`"https://evil.example\\@hubspot.com/x"`:  "",
		`"https://evil.example\\.hubspot.com/x"`:  "",
		`"https://evil.example/app.hubspot.com/"`: "",
	}
	check := func(field, want string) {
		t.Helper()
		h, fake := newTest(t)
		fake.list = reply(200, `{"results":[{"id":"7","properties":{"name":"Acme"}`+field+`}]}`)
		fake.write = func(int) http.HandlerFunc { return reply(201, `{"id":"9"`+field+`}`) }
		for customer, writes := range map[string]int{"Acme": 4, "unclear": 1} {
			before := len(fake.received())
			link, err := h.Submit(t.Context(), encodeReport(t, testReport(customer)))
			if err != nil || link != want {
				t.Errorf("%s, customer %s: got %q, %v, want %q", field, customer, link, err, want)
			}
			if n := len(fake.received()) - before; n != writes {
				t.Errorf("%s, customer %s: %d writes, want %d", field, customer, n, writes)
			}
		}
	}
	check("", "")
	for value, want := range tests {
		check(`,"url":`+value, want)
	}
}

func TestLongestBodies(t *testing.T) {
	for _, character := range []string{"&", `"`, "'", "<", "\n"} {
		report := aigateway.Report{
			Contact: strings.Repeat(character, aigateway.MaxContactLength),
			Summary: strings.Repeat(character, aigateway.MaxSummaryLength),
		}
		for range aigateway.MaxTasks {
			report.Tasks = append(report.Tasks, aigateway.Task{Title: strings.Repeat(character, aigateway.MaxTitleLength)})
		}
		h, fake := newTest(t)
		for _, customer := range []string{"Acme", "unclear"} {
			report.Customer = customer
			if _, err := h.Submit(t.Context(), encodeReport(t, report)); err != nil {
				t.Fatal(err)
			}
		}
		for _, p := range fake.received() {
			for name, value := range p.Properties {
				if len(value) >= 65_536 {
					t.Errorf("%q: %s has %d bytes", character, name, len(value))
				}
			}
		}
	}
}

func TestErrorsRevealNothing(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)

	report := aigateway.Report{Customer: "Acme", Contact: "secret-contact", Summary: "secret-summary",
		Tasks: []aigateway.Task{{Title: "secret-title"}}}
	data := encodeReport(t, report)
	body := testKey + string(data)
	for _, answer := range []http.HandlerFunc{reply(400, body), reply(401, body), reply(500, body), reply(200, body)} {
		for _, listFails := range []bool{true, false} {
			h, fake := newTest(t)
			if listFails {
				fake.list = answer
			}
			fake.write = func(int) http.HandlerFunc { return answer }
			_, err := h.Submit(t.Context(), data)
			if err == nil {
				t.Fatal("want an error")
			}
			for _, secret := range []string{testKey, "Acme", "secret-"} {
				if strings.Contains(err.Error()+logged.String(), secret) {
					t.Errorf("error or log contains %q: %v", secret, err)
				}
			}
		}
	}
}

func TestCancel(t *testing.T) {
	h, fake := newTest(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	fake.write = func(int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			cancel()
			silent(w, r)
		}
	}
	start := time.Now()
	if _, err := h.Submit(ctx, encodeReport(t, testReport("Acme"))); err == nil {
		t.Error("want an error")
	}
	if n := len(fake.received()); n != 1 {
		t.Errorf("%d writes, want 1", n)
	}
	if d := time.Since(start); d > 10*time.Second { // the timeout is 30 s
		t.Errorf("returned after %v", d)
	}
}
