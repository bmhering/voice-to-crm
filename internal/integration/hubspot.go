// Package integration writes visit reports to HubSpot.
//
// Its error texts are fixed and contain at most the HTTP status. Response
// bodies, keys and report content are neither passed on nor logged.
package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"voice-to-crm/internal/aigateway"
	"voice-to-crm/internal/worker"
)

const (
	companiesPath = "/crm/v3/objects/companies"
	notesPath     = "/crm/v3/objects/notes"
	tasksPath     = "/crm/v3/objects/tasks"
)

const (
	maxCompanies   = 500
	pageSize       = 100
	maxAnswerBytes = 1 << 20
)

var errBrokenAnswer = errors.New("HubSpot sent an answer that is broken or incomplete")

// HubSpot implements aigateway.Companies and worker.CRM.
type HubSpot struct {
	serviceKey string
	client     *http.Client

	// Changed only by tests.
	baseURL string
	now     func() time.Time // its time zone is used for due dates
	timeout time.Duration    // per call, including the answer
}

// New returns a client that uses the given HubSpot service key.
func New(serviceKey string) *HubSpot {
	return &HubSpot{
		serviceKey: serviceKey,
		client: &http.Client{
			// A redirect is an unexpected status, the report is not sent elsewhere.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		baseURL: "https://api.hubapi.com",
		now:     time.Now,
		timeout: 30 * time.Second,
	}
}

// record is an object as HubSpot returns it.
type record struct {
	ID         string  `json:"id"`
	URL        webLink `json:"url"`
	Properties struct {
		Name string `json:"name"`
	} `json:"properties"`
}

// webLink is an https link to HubSpot. Anything else is decoded as empty and
// never as an error, because the link is only an extra.
type webLink string

func (l *webLink) UnmarshalJSON(data []byte) error {
	*l = ""
	var text string
	if json.Unmarshal(data, &text) != nil {
		return nil
	}
	u, err := url.Parse(text)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return nil
	}
	host := strings.ToLower(u.Hostname())
	if host == "hubspot.com" || strings.HasSuffix(host, ".hubspot.com") {
		*l = webLink(text)
	}
	return nil
}

// Names returns the company names without duplicates. Names that differ only in
// case count as the same. Errors that are worth another attempt wrap
// worker.ErrTemporary.
func (h *HubSpot) Names(ctx context.Context) ([]string, error) {
	companies, err := h.companies(ctx)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, company := range companies {
		name := company.Properties.Name
		isSame := func(other string) bool { return strings.EqualFold(name, other) }
		if name == "" || isSame(aigateway.Unclear) || slices.ContainsFunc(names, isSame) {
			continue
		}
		names = append(names, name)
	}
	return names, nil
}

// companies loads all pages of the company list. The names are trimmed.
func (h *HubSpot) companies(ctx context.Context) ([]record, error) {
	var companies []record
	query := url.Values{"properties": {"name"}, "limit": {strconv.Itoa(pageSize)}}
	for {
		var page struct {
			Results []record `json:"results"`
			Paging  struct {
				Next struct {
					After string `json:"after"`
				} `json:"next"`
			} `json:"paging"`
		}
		if err := h.call(ctx, http.MethodGet, companiesPath+"?"+query.Encode(), nil, &page); err != nil {
			return nil, err
		}
		after := page.Paging.Next.After
		// An empty list is [] and not missing; empty pages could go on forever.
		if page.Results == nil || len(page.Results) == 0 && after != "" {
			return nil, errBrokenAnswer
		}
		for _, company := range page.Results {
			if company.ID == "" {
				return nil, errBrokenAnswer
			}
			company.Properties.Name = strings.TrimSpace(company.Properties.Name)
			companies = append(companies, company)
		}
		if len(companies) > maxCompanies {
			return nil, fmt.Errorf("HubSpot has more than %d companies", maxCompanies)
		}
		if after == "" {
			return companies, nil
		}
		query.Set("after", after)
	}
}

// statusError is an answer with an HTTP status other than 2xx.
type statusError int

func (e statusError) Error() string {
	if e == http.StatusUnauthorized {
		return "HubSpot rejected the service key (HTTP 401)"
	}
	return fmt.Sprintf("HubSpot answered with HTTP %d", int(e))
}

func (e statusError) Is(target error) bool {
	return target == worker.ErrTemporary &&
		(e == http.StatusRequestTimeout || e == http.StatusTooManyRequests || e >= 500)
}

// rejected reports whether HubSpot certainly did not carry out the request.
func (e statusError) rejected() bool {
	return e >= 400 && e < 500 && e != http.StatusRequestTimeout
}

// connectionError means that no complete answer arrived.
type connectionError string

func (e connectionError) Error() string        { return string(e) }
func (e connectionError) Is(target error) bool { return target == worker.ErrTemporary }

// call sends one request and decodes the JSON answer into answer. It never
// repeats a request. A nil body sends none.
func (h *HubSpot) call(ctx context.Context, method, path string, body, answer any) error {
	callCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()

	var content io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return errors.New("the request to HubSpot could not be built")
		}
		content = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(callCtx, method, h.baseURL+path, content)
	if err != nil {
		return errors.New("the request to HubSpot could not be built")
	}
	req.Header.Set("Authorization", "Bearer "+h.serviceKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	// noAnswer hides the original error, which can contain details of the request.
	noAnswer := func() error {
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case callCtx.Err() != nil:
			return connectionError("HubSpot did not answer in time")
		default:
			return connectionError("the connection to HubSpot failed")
		}
	}

	resp, err := h.client.Do(req)
	if err != nil {
		return noAnswer()
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return statusError(resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswerBytes+1))
	if err != nil {
		return noAnswer()
	}
	if len(data) > maxAnswerBytes || json.Unmarshal(data, answer) != nil {
		return errBrokenAnswer
	}
	return nil
}
