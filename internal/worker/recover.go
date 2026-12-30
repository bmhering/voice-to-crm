package worker

import (
	"fmt"
	"log"
	"slices"

	"voice-to-crm/internal/memo"
)

// Recover continues after a restart. It queues unfinished memos, oldest first.
// A memo that was being submitted is not repeated, because the CRM may already
// have it. Recover must run before any worker and before new memos arrive.
func Recover(store interface {
	List() ([]memo.Memo, error)
	Update(m memo.Memo) error
}, queue interface{ Enqueue(id string) }) error {
	memos, err := store.List()
	if err != nil {
		return fmt.Errorf("list memos: %w", err)
	}
	for _, m := range slices.Backward(memos) { // List returns the newest first
		switch m.Status {
		case memo.StatusOpen, memo.StatusProcessing:
			queue.Enqueue(m.ID)
		case memo.StatusSubmitting:
			m.Status = memo.StatusManualCheck
			m.Reason = "The program stopped while sending the report. Check in the CRM whether the note and every task arrived."
			if err := store.Update(m); err != nil { // stays submitting until the next restart
				log.Printf("memo %s: %v", m.ID, err)
			}
		}
	}
	return nil
}
