// Package memo holds the memo type and its file store.
package memo

import (
	"encoding/json"
	"errors"
	"time"
)

// ErrNotFound is returned for unknown and for malformed IDs.
var ErrNotFound = errors.New("memo not found")

// ErrNoAudio is returned when a memo has no audio file.
var ErrNoAudio = errors.New("audio file not found")

// Status is the processing state of a memo.
type Status string

const (
	StatusOpen        Status = "open"         // stored, waiting
	StatusProcessing  Status = "processing"   // the AI is working
	StatusSubmitting  Status = "submitting"   // report saved, the CRM write may have started
	StatusDone        Status = "done"         // final: the CRM has the report
	StatusFailed      Status = "failed"       // final: no report, the CRM was not called
	StatusManualCheck Status = "manual-check" // final: the CRM may have nothing, a part or all of the report
)

// Memo is one recording and the result of its processing.
type Memo struct {
	ID        string          `json:"id"`
	Status    Status          `json:"status"`
	CreatedAt time.Time       `json:"createdAt"`
	Report    json.RawMessage `json:"report"`            // null until the report exists
	Reason    string          `json:"reason,omitempty"`  // set for failed and manual-check
	CRMLink   string          `json:"crmLink,omitempty"` // web page in the CRM, may be empty
}
