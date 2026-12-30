// Package api serves the HTTP routes for voice memos.
package api

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"

	"voice-to-crm/internal/memo"
)

const (
	// maxAudioBytes is OpenAI's upload limit for speech-to-text.
	maxAudioBytes = 25_000_000
	// maxRequestBytes also leaves room for the multipart overhead.
	maxRequestBytes = maxAudioBytes + 1<<20
	// maxFormMemory is the part of an upload kept in memory while it is
	// received; the rest goes to a temporary file.
	maxFormMemory = 1 << 20
)

// allowedTypes are the file extensions OpenAI's speech-to-text accepts.
var allowedTypes = []string{"flac", "mp3", "mp4", "mpeg", "mpga", "m4a", "ogg", "wav", "webm"}

// Store is what the API needs from the memo store.
type Store interface {
	Create(ext string, audio io.Reader) (memo.Memo, error)
	Get(id string) (memo.Memo, error)
	List() ([]memo.Memo, error)
}

// Queue takes the IDs of stored memos for processing. Enqueue must not block.
type Queue interface {
	Enqueue(id string)
}

type handler struct {
	store Store
	queue Queue
}

// New returns the HTTP handler with all routes. host is the configured HOST; a
// name set there is accepted in the Host header.
func New(store Store, queue Queue, host string) http.Handler {
	h := &handler{store: store, queue: queue}

	r := gin.New()
	r.MaxMultipartMemory = maxFormMemory
	r.RedirectTrailingSlash = false // the redirect would skip the guard
	_ = r.SetTrustedProxies(nil)    // log the real peer address; nil cannot fail
	r.Use(gin.Logger(), gin.CustomRecovery(func(c *gin.Context, _ any) {
		abortInternal(c)
	}), guard(host))
	r.NoRoute(func(c *gin.Context) {
		abort(c, http.StatusNotFound, "not found")
	})

	addPage(r)
	r.POST("/memos", h.create)
	r.GET("/memos", h.list)
	r.GET("/memos/:id", h.get)
	return r
}

func (h *handler) create(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxRequestBytes)
	header, err := c.FormFile("audio")
	if form := c.Request.MultipartForm; form != nil {
		defer form.RemoveAll()
	}
	if err != nil {
		abortUpload(c, err)
		return
	}

	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(header.Filename), "."))
	switch {
	case !slices.Contains(allowedTypes, ext):
		abort(c, http.StatusUnsupportedMediaType,
			"unsupported file type, allowed types: "+strings.Join(allowedTypes, ", "))
		return
	case header.Size == 0:
		abort(c, http.StatusBadRequest, "the audio file is empty")
		return
	case header.Size > maxAudioBytes:
		abortTooLarge(c)
		return
	}

	audio, err := header.Open()
	if err != nil {
		log.Printf("open upload: %v", err)
		abortInternal(c)
		return
	}
	defer audio.Close()

	m, err := h.store.Create(ext, audio)
	if err != nil {
		log.Printf("create memo: %v", err)
		abortInternal(c)
		return
	}
	h.queue.Enqueue(m.ID)
	c.JSON(http.StatusAccepted, gin.H{"id": m.ID})
}

func (h *handler) get(c *gin.Context) {
	m, err := h.store.Get(c.Param("id"))
	if errors.Is(err, memo.ErrNotFound) {
		abort(c, http.StatusNotFound, "memo not found")
		return
	}
	if err != nil {
		log.Printf("get memo: %v", err)
		abortInternal(c)
		return
	}
	c.PureJSON(http.StatusOK, m) // PureJSON does not escape characters in the report
}

func (h *handler) list(c *gin.Context) {
	memos, err := h.store.List()
	if err != nil {
		log.Printf("list memos: %v", err)
		abortInternal(c)
		return
	}
	c.PureJSON(http.StatusOK, memos)
}

// abortUpload answers a request whose multipart form could not be read.
func abortUpload(c *gin.Context, err error) {
	var tooLarge *http.MaxBytesError
	var diskErr *fs.PathError
	switch {
	case errors.As(err, &tooLarge), errors.Is(err, multipart.ErrMessageTooLarge):
		abortTooLarge(c)
	case errors.As(err, &diskErr): // the temporary file could not be written
		log.Printf("receive upload: %v", err)
		abortInternal(c)
	case errors.Is(err, http.ErrMissingFile):
		abort(c, http.StatusBadRequest, `missing file in form field "audio"`)
	default:
		log.Printf("invalid upload: %v", err)
		abort(c, http.StatusBadRequest, `invalid upload, send multipart/form-data with a file in field "audio"`)
	}
}

func abortTooLarge(c *gin.Context) {
	abort(c, http.StatusRequestEntityTooLarge,
		fmt.Sprintf("file too large, the limit is %d bytes (25 MB)", maxAudioBytes))
}

func abortInternal(c *gin.Context) {
	abort(c, http.StatusInternalServerError, "internal server error")
}

func abort(c *gin.Context, code int, message string) {
	c.AbortWithStatusJSON(code, gin.H{"error": message})
}
