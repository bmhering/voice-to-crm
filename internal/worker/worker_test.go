package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"voice-to-crm/internal/memo"
	"voice-to-crm/internal/queue"
)

const testReport = `{"summary":"R&D <visit>","tasks":[1.50,null]}`

// fakeAI and fakeCRM count their calls; the optional functions decide the result.
type fakeAI struct {
	mu    sync.Mutex
	paths []string
	reply func(ctx context.Context, call int) (json.RawMessage, error)
}

func (f *fakeAI) CreateReport(ctx context.Context, audioPath string) (json.RawMessage, error) {
	f.mu.Lock()
	f.paths = append(f.paths, audioPath)
	call := len(f.paths)
	f.mu.Unlock()
	if f.reply == nil {
		return json.RawMessage(testReport), nil
	}
	return f.reply(ctx, call)
}

type fakeCRM struct {
	mu      sync.Mutex
	reports []string
	reply   func(ctx context.Context) error
	link    string
}

func (f *fakeCRM) Submit(ctx context.Context, report json.RawMessage) (string, error) {
	f.mu.Lock()
	f.reports = append(f.reports, string(report))
	f.mu.Unlock()
	if f.reply == nil {
		return f.link, nil
	}
	return f.link, f.reply(ctx)
}

func newStore(t *testing.T) *memo.Store {
	t.Helper()
	store, err := memo.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func create(t *testing.T, store *memo.Store) string {
	t.Helper()
	m, err := store.Create("mp3", strings.NewReader("audio"))
	if err != nil {
		t.Fatal(err)
	}
	return m.ID
}

// assertMemo checks the memo on disk. An empty reason means that none is set.
func assertMemo(t *testing.T, store *memo.Store, id string, status memo.Status, report, reason string) {
	t.Helper()
	m, err := store.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if m.Status != status || string(m.Report) != report {
		t.Errorf("got status %s, report %s; want %s, %s", m.Status, m.Report, status, report)
	}
	if (m.Reason == "") != (reason == "") || !strings.Contains(m.Reason, reason) {
		t.Errorf("reason = %q, want %q", m.Reason, reason)
	}
}

func assertCalls(t *testing.T, ai *fakeAI, aiCalls int, crm *fakeCRM, crmCalls int) {
	t.Helper()
	if len(ai.paths) != aiCalls || len(crm.reports) != crmCalls {
		t.Errorf("got %d AI and %d CRM calls, want %d and %d", len(ai.paths), len(crm.reports), aiCalls, crmCalls)
	}
}

func TestProcess(t *testing.T) {
	temporary := fmt.Errorf("model overloaded: %w", ErrTemporary)
	permanent := errors.New("audio not readable")
	failTimes := func(n int, err error) func(context.Context, int) (json.RawMessage, error) {
		return func(_ context.Context, call int) (json.RawMessage, error) {
			if call <= n {
				return nil, err
			}
			return json.RawMessage(testReport), nil
		}
	}

	tests := []struct {
		name     string
		aiReply  func(context.Context, int) (json.RawMessage, error)
		crmErr   error
		status   memo.Status
		report   string
		reason   string
		aiCalls  int
		crmCalls int
		waited   time.Duration
	}{
		{name: "success", status: memo.StatusDone, report: testReport, aiCalls: 1, crmCalls: 1},
		{name: "two temporary errors", aiReply: failTimes(2, temporary),
			status: memo.StatusDone, report: testReport, aiCalls: 3, crmCalls: 1, waited: 3 * time.Second},
		{name: "three temporary errors", aiReply: failTimes(3, temporary),
			status: memo.StatusFailed, report: "null", reason: "model overloaded", aiCalls: 3, waited: 3 * time.Second},
		{name: "permanent error", aiReply: failTimes(1, permanent),
			status: memo.StatusFailed, report: "null", reason: "audio not readable", aiCalls: 1},
		{name: "invalid report", aiReply: func(context.Context, int) (json.RawMessage, error) { return json.RawMessage("{"), nil },
			status: memo.StatusFailed, report: "null", reason: "not valid JSON", aiCalls: 1},
		{name: "CRM error", crmErr: errors.New("CRM unavailable"),
			status: memo.StatusManualCheck, report: testReport, reason: "CRM unavailable", aiCalls: 1, crmCalls: 1},
		{name: "temporary CRM error is not retried", crmErr: temporary,
			status: memo.StatusManualCheck, report: testReport, reason: "model overloaded", aiCalls: 1, crmCalls: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newStore(t)
			id := create(t, store)
			synctest.Test(t, func(t *testing.T) { // the waits use a fake clock
				ai := &fakeAI{reply: tt.aiReply}
				crm := &fakeCRM{link: "https://crm.example/1", reply: func(context.Context) error {
					assertMemo(t, store, id, memo.StatusSubmitting, testReport, "") // already on disk
					return tt.crmErr
				}}
				start := time.Now()
				if err := New(store, ai, crm).process(t.Context(), id); err != nil {
					t.Fatal(err)
				}
				if waited := time.Since(start); waited != tt.waited {
					t.Errorf("waited %v, want %v", waited, tt.waited)
				}
				assertMemo(t, store, id, tt.status, tt.report, tt.reason)
				link := ""
				if tt.crmCalls > 0 {
					link = crm.link // also after an error
				}
				if m, err := store.Get(id); err != nil || m.CRMLink != link {
					t.Errorf("link = %q, %v, want %q", m.CRMLink, err, link)
				}
				assertCalls(t, ai, tt.aiCalls, crm, tt.crmCalls)
				for _, report := range crm.reports {
					if report != testReport {
						t.Errorf("CRM received %s, want %s", report, testReport)
					}
				}
			})
		})
	}
}

func TestMissingAudioDoesNotStopTheWorker(t *testing.T) {
	store := newStore(t)
	missing, next := create(t, store), create(t, store)
	audioPath, err := store.AudioPath(missing)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(audioPath); err != nil {
		t.Fatal(err)
	}

	synctest.Test(t, func(t *testing.T) {
		ai, crm := &fakeAI{}, &fakeCRM{}
		ids := make(chan string)
		go New(store, ai, crm).Run(t.Context(), ids)
		ids <- missing
		ids <- strings.Repeat("0", 32) // unknown memo
		ids <- next
		synctest.Wait()

		assertMemo(t, store, missing, memo.StatusFailed, "null", "audio file is missing")
		assertMemo(t, store, next, memo.StatusDone, testReport, "")
		assertCalls(t, ai, 1, crm, 1)
	})
}

// failingStore fails to save one status.
type failingStore struct {
	*memo.Store
	failOn memo.Status
}

func (s failingStore) Update(m memo.Memo) error {
	if m.Status == s.failOn {
		return errors.New("disk full")
	}
	return s.Store.Update(m)
}

func TestFailedSaveStopsWorkOnTheMemo(t *testing.T) {
	tests := []struct {
		failOn, onDisk    memo.Status
		report            string
		aiCalls, crmCalls int
	}{
		{memo.StatusProcessing, memo.StatusOpen, "null", 0, 0},
		{memo.StatusSubmitting, memo.StatusProcessing, "null", 1, 0},
		{memo.StatusDone, memo.StatusSubmitting, testReport, 1, 1},
	}
	for _, tt := range tests {
		t.Run(string(tt.failOn), func(t *testing.T) {
			store := newStore(t)
			id := create(t, store)
			ai, crm := &fakeAI{}, &fakeCRM{}
			if err := New(failingStore{store, tt.failOn}, ai, crm).process(t.Context(), id); err == nil {
				t.Error("want an error")
			}
			assertMemo(t, store, id, tt.onDisk, tt.report, "")
			assertCalls(t, ai, tt.aiCalls, crm, tt.crmCalls)
		})
	}
}

func TestCancelStopsPromptly(t *testing.T) {
	waitForCancel := func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}
	tests := []struct {
		name     string
		ai       *fakeAI
		crm      *fakeCRM
		status   memo.Status
		report   string
		crmCalls int
	}{
		{"during the AI call", &fakeAI{reply: func(ctx context.Context, _ int) (json.RawMessage, error) {
			return nil, waitForCancel(ctx)
		}}, &fakeCRM{}, memo.StatusProcessing, "null", 0},
		{"during a retry wait", &fakeAI{reply: func(context.Context, int) (json.RawMessage, error) {
			return nil, ErrTemporary
		}}, &fakeCRM{}, memo.StatusProcessing, "null", 0},
		{"during the CRM call", &fakeAI{}, &fakeCRM{reply: waitForCancel}, memo.StatusSubmitting, testReport, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newStore(t)
			id := create(t, store)
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				ids := make(chan string, 1)
				ids <- id
				stopped := make(chan struct{})
				go func() {
					New(store, tt.ai, tt.crm).Run(ctx, ids)
					close(stopped)
				}()
				synctest.Wait() // the worker is now blocked in the AI, the wait or the CRM

				start := time.Now()
				cancel()
				<-stopped
				if d := time.Since(start); d != 0 {
					t.Errorf("stopped after %v, want at once", d)
				}
				assertMemo(t, store, id, tt.status, tt.report, "")
				assertCalls(t, tt.ai, 1, tt.crm, tt.crmCalls)
			})
		})
	}
}

func TestParallelWorkersProcessEachMemoOnce(t *testing.T) {
	const workers, total = 3, 120 // more than the queue buffer and the workers hold
	store := newStore(t)
	var ids []string
	for range total {
		ids = append(ids, create(t, store))
	}

	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		ai := &fakeAI{reply: func(context.Context, int) (json.RawMessage, error) {
			<-release
			return json.RawMessage(testReport), nil
		}}
		crm := &fakeCRM{}
		w := New(store, ai, crm)
		q := queue.New()
		for range workers {
			go w.Run(t.Context(), q.IDs())
		}
		for _, id := range ids { // returns although all workers are blocked
			q.Enqueue(id)
		}
		synctest.Wait()
		if n := len(ai.paths); n != workers {
			t.Errorf("%d memos in the AI at the same time, want %d", n, workers)
		}

		close(release)
		synctest.Wait()
		for _, id := range ids {
			assertMemo(t, store, id, memo.StatusDone, testReport, "")
		}
		assertCalls(t, ai, total, crm, total)
		slices.Sort(ai.paths)
		if n := len(slices.Compact(ai.paths)); n != total {
			t.Errorf("AI saw %d different recordings, want %d", n, total)
		}
	})
}

func TestOtherStatusesAreNotProcessed(t *testing.T) {
	for _, status := range []memo.Status{
		memo.StatusSubmitting, memo.StatusDone, memo.StatusFailed, memo.StatusManualCheck,
	} {
		t.Run(string(status), func(t *testing.T) {
			store := newStore(t)
			m, err := store.Get(create(t, store))
			if err != nil {
				t.Fatal(err)
			}
			m.Status, m.Report, m.Reason, m.CRMLink = status, json.RawMessage(testReport), "a reason", "a link"
			if err := store.Update(m); err != nil {
				t.Fatal(err)
			}
			ai, crm := &fakeAI{}, &fakeCRM{}
			if err := New(store, ai, crm).process(t.Context(), m.ID); err == nil {
				t.Error("want an error")
			}
			if got, err := store.Get(m.ID); err != nil || !reflect.DeepEqual(got, m) {
				t.Errorf("got %+v, %v, want %+v", got, err, m)
			}
			assertCalls(t, ai, 0, crm, 0)
		})
	}
}

type fakeQueue struct{ ids []string }

func (q *fakeQueue) Enqueue(id string) { q.ids = append(q.ids, id) }

func TestRecover(t *testing.T) {
	store := newStore(t)
	begin := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	add := func(status memo.Status, report, reason string) string {
		id := create(t, store)
		begin = begin.Add(time.Minute) // each memo is newer than the one before
		m := memo.Memo{ID: id, Status: status, CreatedAt: begin, Report: json.RawMessage(report), Reason: reason}
		if err := store.Update(m); err != nil {
			t.Fatal(err)
		}
		return id
	}
	processing := add(memo.StatusProcessing, "null", "")
	submitting := add(memo.StatusSubmitting, testReport, "")
	done := add(memo.StatusDone, testReport, "")
	failed := add(memo.StatusFailed, "null", "old reason")
	manual := add(memo.StatusManualCheck, testReport, "old reason")
	open := add(memo.StatusOpen, "null", "")

	q := &fakeQueue{}
	if err := Recover(store, q); err != nil {
		t.Fatal(err)
	}
	if want := []string{processing, open}; !slices.Equal(q.ids, want) {
		t.Errorf("queued %v, want oldest first %v", q.ids, want)
	}
	assertMemo(t, store, submitting, memo.StatusManualCheck, testReport, "the note and every task")
	assertMemo(t, store, done, memo.StatusDone, testReport, "")
	assertMemo(t, store, failed, memo.StatusFailed, "null", "old reason")
	assertMemo(t, store, manual, memo.StatusManualCheck, testReport, "old reason")
}

type brokenList struct{ *memo.Store }

func (brokenList) List() ([]memo.Memo, error) { return nil, errors.New("unreadable") }

func TestRecoverReportsListError(t *testing.T) {
	if err := Recover(brokenList{}, &fakeQueue{}); err == nil {
		t.Error("want an error")
	}
}

func TestPanicDoesNotStopTheWorker(t *testing.T) {
	const secret = "secret payload"
	tests := []struct {
		name     string
		aiPanics bool
		status   memo.Status
		report   string
		crmCalls int
	}{
		{"in the AI", true, memo.StatusFailed, "null", 1},
		{"in the CRM", false, memo.StatusManualCheck, testReport, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logged bytes.Buffer
			log.SetOutput(&logged)
			defer log.SetOutput(os.Stderr)

			store := newStore(t)
			bad, next := create(t, store), create(t, store)
			synctest.Test(t, func(t *testing.T) {
				ai := &fakeAI{reply: func(_ context.Context, call int) (json.RawMessage, error) {
					if tt.aiPanics && call == 1 {
						panic(secret)
					}
					return json.RawMessage(testReport), nil
				}}
				crmCalls := 0
				crm := &fakeCRM{reply: func(context.Context) error {
					crmCalls++
					if !tt.aiPanics && crmCalls == 1 {
						panic(secret)
					}
					return nil
				}}
				ids := make(chan string)
				go New(store, ai, crm).Run(t.Context(), ids)
				ids <- bad
				ids <- next
				synctest.Wait()

				assertMemo(t, store, bad, tt.status, tt.report, "unexpected internal error")
				assertMemo(t, store, next, memo.StatusDone, testReport, "")
				assertCalls(t, ai, 2, crm, tt.crmCalls)
			})

			if got := logged.String(); !strings.Contains(got, bad) || !strings.Contains(got, "worker_test.go") {
				t.Errorf("log has no memo ID or no stack:\n%s", got)
			}
			if m, _ := store.Get(bad); strings.Contains(logged.String()+m.Reason, secret) {
				t.Error("the panic value was logged or stored")
			}
		})
	}
}
