package queue

import (
	"strconv"
	"testing"
	"testing/synctest"
)

func TestEnqueueNeverBlocksAndLosesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := New()
		const total = 3 * bufferSize
		for i := range total { // nobody reads yet; a blocking Enqueue would be a deadlock
			q.Enqueue(strconv.Itoa(i))
		}

		seen := map[string]bool{}
		for range total {
			seen[<-q.IDs()] = true
		}
		if len(seen) != total {
			t.Errorf("got %d different IDs, want %d", len(seen), total)
		}
		synctest.Wait()
		if n := len(q.IDs()); n != 0 {
			t.Errorf("%d IDs left over", n)
		}
	})
}
