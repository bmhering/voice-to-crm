// Package aigateway turns a recording into a visit report with two OpenAI
// calls: speech to text, then text to a structured report.
//
// Its error texts are fixed and contain at most the HTTP status. Response
// bodies, keys, transcripts and paths are neither passed on nor logged.
package aigateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"voice-to-crm/internal/worker"
)

const (
	transcriptionModel = "gpt-transcribe"
	reportModel        = "gpt-6-luna"
)

const maxAnswerBytes = 1 << 20

var errBrokenAnswer = errors.New("OpenAI sent an answer that is broken or incomplete")

// Companies lists the customers a report can be assigned to. The names must be
// unique, not empty and different from Unclear. The text of its errors is shown
// to clients and must never contain keys or payloads.
type Companies interface {
	Names(ctx context.Context) ([]string, error)
}

// Gateway implements worker.AI with OpenAI.
type Gateway struct {
	apiKey    string
	companies Companies
	client    *http.Client

	// Changed only by tests.
	baseURL              string
	now                  func() time.Time
	transcriptionTimeout time.Duration
	reportTimeout        time.Duration
}

// New returns a gateway that uses the given OpenAI key.
func New(apiKey string, companies Companies) *Gateway {
	return &Gateway{
		apiKey:    apiKey,
		companies: companies,
		client: &http.Client{
			// A redirect is an unexpected status, the recording is not sent elsewhere.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		baseURL:              "https://api.openai.com",
		now:                  time.Now,
		transcriptionTimeout: 5 * time.Minute,
		reportTimeout:        2 * time.Minute,
	}
}

// CreateReport returns a Report as JSON. Errors that are worth another attempt
// wrap worker.ErrTemporary.
func (g *Gateway) CreateReport(ctx context.Context, audioPath string) (json.RawMessage, error) {
	names, err := g.companies.Names(ctx)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("the company list could not be loaded: %w", err)
	}
	transcript, err := g.transcribe(ctx, audioPath, names)
	if err != nil {
		return nil, fmt.Errorf("transcription: %w", err)
	}
	report, err := g.writeReport(ctx, transcript, names)
	if err != nil {
		return nil, fmt.Errorf("report: %w", err)
	}
	return json.Marshal(report)
}

func (g *Gateway) transcribe(ctx context.Context, audioPath string, names []string) (string, error) {
	body, contentType, err := transcriptionForm(audioPath, names)
	if err != nil {
		return "", errors.New("the audio file could not be read") // err contains the path
	}
	var answer struct {
		Text string `json:"text"`
	}
	if err := g.post(ctx, g.transcriptionTimeout, "/v1/audio/transcriptions", contentType, body, &answer); err != nil {
		return "", err
	}
	if strings.TrimSpace(answer.Text) == "" {
		return "", errors.New("no speech was recognised in the recording")
	}
	return answer.Text, nil
}

// keywordCleaner removes the characters that make OpenAI reject a request.
var keywordCleaner = strings.NewReplacer("<", " ", ">", " ", "\r", " ", "\n", " ")

// transcriptionForm builds the multipart body in memory; uploads are limited to 25 MB.
func transcriptionForm(audioPath string, names []string) (*bytes.Buffer, string, error) {
	audio, err := os.Open(audioPath)
	if err != nil {
		return nil, "", err
	}
	defer audio.Close()

	// Writing to a bytes.Buffer never fails, only reading the audio can.
	body := &bytes.Buffer{}
	form := multipart.NewWriter(body)
	form.WriteField("model", transcriptionModel)
	for _, name := range names {
		// One keywords[] field per name is an assumption, see spec 003.
		form.WriteField("keywords[]", keywordCleaner.Replace(name))
	}
	file, err := form.CreateFormFile("file", "audio"+filepath.Ext(audioPath))
	if err != nil {
		return nil, "", err
	}
	if _, err := io.Copy(file, audio); err != nil {
		return nil, "", err
	}
	form.Close()
	return body, form.FormDataContentType(), nil
}

// post sends one request and decodes the JSON answer into answer. The timeout
// includes reading the answer.
func (g *Gateway) post(ctx context.Context, timeout time.Duration, path, contentType string, body io.Reader, answer any) error {
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(callCtx, http.MethodPost, g.baseURL+path, body)
	if err != nil {
		return errors.New("the request to OpenAI could not be built")
	}
	req.Header.Set("Authorization", "Bearer "+g.apiKey)
	req.Header.Set("Content-Type", contentType)

	// connectionError hides the original error, which can contain details of the request.
	connectionError := func() error {
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case callCtx.Err() != nil:
			return fmt.Errorf("%w: OpenAI did not answer in time", worker.ErrTemporary)
		default:
			return fmt.Errorf("%w: the connection to OpenAI failed", worker.ErrTemporary)
		}
	}

	resp, err := g.client.Do(req)
	if err != nil {
		return connectionError()
	}
	defer resp.Body.Close()
	if err := checkStatus(resp.StatusCode); err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswerBytes+1))
	if err != nil {
		return connectionError()
	}
	if len(data) > maxAnswerBytes || json.Unmarshal(data, answer) != nil {
		return errBrokenAnswer
	}
	return nil
}

func checkStatus(code int) error {
	switch {
	case code >= 200 && code < 300:
		return nil
	case code == http.StatusUnauthorized:
		return errors.New("OpenAI rejected the API key (HTTP 401)")
	case code == http.StatusRequestTimeout, code == http.StatusTooManyRequests, code >= 500:
		return fmt.Errorf("%w: OpenAI answered with HTTP %d", worker.ErrTemporary, code)
	default:
		return fmt.Errorf("OpenAI answered with HTTP %d", code)
	}
}
