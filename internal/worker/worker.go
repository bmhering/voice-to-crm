// Package worker turns stored memos into reports and submits them to the CRM.
// It knows the AI and the CRM only through two interfaces.
package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"time"

	"voice-to-crm/internal/memo"
)

// ErrTemporary is wrapped by AI errors that are worth another attempt.
var ErrTemporary = errors.New("temporary error")

// errPanic replaces a panic in an adapter. Its text is shown to clients.
var errPanic = errors.New("unexpected internal error")

// retryWaits are the pauses between attempts, so there is one attempt more
// than there are pauses.
var retryWaits = []time.Duration{time.Second, 2 * time.Second}

// AI writes a report from a recording. The text of its errors is shown to
// clients and must never contain keys, payloads or file paths.
type AI interface {
	CreateReport(ctx context.Context, audioPath string) (json.RawMessage, error)
}

// CRM receives finished reports. Submit is never repeated. The link is a web
// page for the user; it may be empty, and it may be set together with an error.
// The text of the errors is shown to clients and must never contain keys,
// payloads or file paths.
type CRM interface {
	Submit(ctx context.Context, report json.RawMessage) (link string, err error)
}

// Store is what the worker needs from the memo store.
type Store interface {
	Get(id string) (memo.Memo, error)
	Update(m memo.Memo) error
	AudioPath(id string) (string, error)
}

// Worker processes memos. Run may be called several times in parallel.
type Worker struct {
	store Store
	ai    AI
	crm   CRM
}

// New returns a worker.
func New(store Store, ai AI, crm CRM) *Worker {
	return &Worker{store: store, ai: ai, crm: crm}
}

// Run processes the memos with the received IDs until ctx is cancelled.
func (w *Worker) Run(ctx context.Context, ids <-chan string) {
	for {
		select {
		case <-ctx.Done():
			return
		case id := <-ids:
			if ctx.Err() != nil { // select picks at random if both are ready
				return
			}
			if err := w.process(ctx, id); err != nil {
				log.Printf("memo %s: stopped, status on disk is kept: %v", id, err)
			}
		}
	}
}

// process takes one memo to a final status. An error means that the work was
// stopped before that; the restart rules in Recover then apply.
func (w *Worker) process(ctx context.Context, id string) error {
	m, err := w.store.Get(id)
	if err != nil {
		return err
	}
	// Any other memo may already be in the CRM, no matter why it was queued again.
	if m.Status != memo.StatusOpen && m.Status != memo.StatusProcessing {
		return fmt.Errorf("a memo with status %q is not processed", m.Status)
	}
	m.Status = memo.StatusProcessing
	if err := w.store.Update(m); err != nil {
		return err
	}

	audioPath, err := w.store.AudioPath(id)
	if errors.Is(err, memo.ErrNoAudio) {
		return w.finish(m, memo.StatusFailed, "The audio file is missing.")
	}
	if err != nil {
		return err
	}
	report, err := w.createReport(ctx, id, audioPath)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return w.finish(m, memo.StatusFailed, fmt.Sprintf("The AI could not create a report: %v", err))
	}
	if !json.Valid(report) { // could not be stored
		return w.finish(m, memo.StatusFailed, "The AI returned a report that is not valid JSON.")
	}

	// This must be on disk before the CRM is called: it is what prevents a
	// second CRM write after a restart.
	m.Report = report
	m.Status = memo.StatusSubmitting
	if err := w.store.Update(m); err != nil {
		return err
	}
	err = catchPanic(id, func() (err error) {
		m.CRMLink, err = w.crm.Submit(ctx, report)
		return err
	})
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return w.finish(m, memo.StatusManualCheck,
			fmt.Sprintf("Check the CRM, the report may be missing or incomplete: %v", err))
	}
	return w.finish(m, memo.StatusDone, "")
}

// createReport calls the AI and repeats the call after temporary errors.
func (w *Worker) createReport(ctx context.Context, id, audioPath string) (json.RawMessage, error) {
	for attempt := 0; ; attempt++ {
		var report json.RawMessage
		err := catchPanic(id, func() (err error) {
			report, err = w.ai.CreateReport(ctx, audioPath)
			return err
		})
		if !errors.Is(err, ErrTemporary) || attempt == len(retryWaits) {
			return report, err
		}
		log.Printf("memo %s: AI attempt %d failed, trying again: %v", id, attempt+1, err)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(retryWaits[attempt]):
		}
	}
}

// catchPanic runs one adapter call and turns a panic into errPanic, so one memo
// cannot stop the program. The panic value may contain payloads: it is not logged.
func catchPanic(id string, call func() error) (err error) {
	defer func() {
		if recover() != nil {
			log.Printf("memo %s: panic in an adapter\n%s", id, debug.Stack())
			err = errPanic
		}
	}()
	return call()
}

// finish saves a final status.
func (w *Worker) finish(m memo.Memo, status memo.Status, reason string) error {
	m.Status, m.Reason = status, reason
	if err := w.store.Update(m); err != nil {
		return err
	}
	log.Printf("memo %s: %s, reason %q", m.ID, status, reason)
	return nil
}
