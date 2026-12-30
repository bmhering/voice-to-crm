// Package queue passes memo IDs from the API to the workers.
package queue

const bufferSize = 100

// Queue is a buffered channel of memo IDs. It lives in memory only; after a
// restart it is filled again from the memos on disk.
type Queue struct {
	ids chan string
}

// New returns an empty queue.
func New() *Queue {
	return &Queue{ids: make(chan string, bufferSize)}
}

// Enqueue adds an ID and never blocks. If the buffer is full, a goroutine
// holding only the ID waits for space.
func (q *Queue) Enqueue(id string) {
	select {
	case q.ids <- id:
	default:
		go func() { q.ids <- id }()
	}
}

// IDs returns the channel the workers read from. It is never closed.
func (q *Queue) IDs() <-chan string {
	return q.ids
}
