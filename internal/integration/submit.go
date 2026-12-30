package integration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"strings"
	"time"

	"voice-to-crm/internal/aigateway"
)

// Association types defined by HubSpot.
const (
	noteToCompany = 190
	taskToCompany = 192
)

const noDueDate = "No due date was mentioned"

// write is one object to create. Its name is used in errors.
type write struct {
	name   string
	path   string
	object object
}

type object struct {
	Properties   map[string]string `json:"properties"`
	Associations []association     `json:"associations,omitempty"`
}

type association struct {
	To    target            `json:"to"`
	Types []associationType `json:"types"`
}

type target struct {
	ID string `json:"id"`
}

type associationType struct {
	Category string `json:"associationCategory"`
	TypeID   int    `json:"associationTypeId"`
}

func companyAssociation(companyID string, typeID int) []association {
	return []association{{To: target{companyID}, Types: []associationType{{"HUBSPOT_DEFINED", typeID}}}}
}

// Submit writes the report to the company with the customer's name. Without
// exactly one such company, it creates one task to assign the customer. It must
// not be repeated after an error, because a part may have been written; the
// error says which. The link can be set even if there is an error.
func (h *HubSpot) Submit(ctx context.Context, data json.RawMessage) (link string, err error) {
	var report aigateway.Report
	if json.Unmarshal(data, &report) != nil { // the error can quote the report
		return "", errors.New("nothing was written: the report could not be read")
	}
	companies, err := h.companies(ctx)
	if err != nil {
		return "", fmt.Errorf("nothing was written: the company list could not be loaded: %w", err)
	}

	var matches []record
	if report.Customer != aigateway.Unclear && report.Customer != "" {
		for _, company := range companies {
			if strings.EqualFold(company.Properties.Name, report.Customer) {
				matches = append(matches, company)
			}
		}
	}
	if len(matches) != 1 {
		return h.create(ctx, []write{h.assignmentTask(report, len(matches))})
	}

	writes, err := h.companyWrites(report, matches[0].ID)
	if err != nil {
		return "", err
	}
	_, err = h.create(ctx, writes)
	return string(matches[0].URL), err
}

// create sends the writes one after the other and stops at the first error. It
// returns the link of the last object.
func (h *HubSpot) create(ctx context.Context, writes []write) (link string, err error) {
	for i, w := range writes {
		var created record
		err := h.call(ctx, http.MethodPost, w.path, w.object, &created)
		if err == nil && created.ID == "" {
			err = errBrokenAnswer
		}
		if err != nil {
			outcome := "unknown, may exist"
			var status statusError
			if errors.As(err, &status) && status.rejected() {
				outcome = "rejected"
			}
			// %v and not %w: a write must never look like it can be repeated.
			return "", fmt.Errorf("written: %s; %s: %s (%v); not sent: %s",
				joinNames(writes[:i]), outcome, w.name, err, joinNames(writes[i+1:]))
		}
		link = string(created.URL)
	}
	return link, nil
}

func joinNames(writes []write) string {
	if len(writes) == 0 {
		return "nothing"
	}
	var names []string
	for _, w := range writes {
		names = append(names, w.name)
	}
	return strings.Join(names, ", ")
}

// companyWrites returns the note and then one task per task of the report.
func (h *HubSpot) companyWrites(report aigateway.Report, companyID string) ([]write, error) {
	now := h.now()
	writes := []write{{"note", notesPath, object{
		Properties: map[string]string{
			"hs_timestamp": timestamp(now),
			"hs_note_body": toHTML(contactLine(report) + report.Summary),
		},
		Associations: companyAssociation(companyID, noteToCompany),
	}}}
	for i, task := range report.Tasks {
		due, body := now, noDueDate+"."
		if task.DueDate != "" {
			day, err := time.Parse(time.DateOnly, task.DueDate)
			if err != nil {
				return nil, errors.New("nothing was written: the report contains an invalid due date")
			}
			due = time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, now.Location())
			body = ""
		}
		writes = append(writes, write{
			fmt.Sprintf("task %d of %d", i+1, len(report.Tasks)),
			tasksPath,
			object{taskProperties(due, task.Title, body), companyAssociation(companyID, taskToCompany)},
		})
	}
	return writes, nil
}

// assignmentTask holds the whole report, for a customer with no or several
// matching companies.
func (h *HubSpot) assignmentTask(report aigateway.Report, matches int) write {
	var body strings.Builder
	switch {
	case report.Customer == aigateway.Unclear || report.Customer == "":
		body.WriteString("The customer is unclear.")
	case matches == 0:
		fmt.Fprintf(&body, `HubSpot has no company named "%s".`, report.Customer)
	default:
		fmt.Fprintf(&body, `HubSpot has several companies named "%s".`, report.Customer)
	}
	fmt.Fprintf(&body, " Please assign this report to the right company.\n\n%s%s\n\n", contactLine(report), report.Summary)
	if len(report.Tasks) == 0 {
		body.WriteString("Tasks: none")
	} else {
		body.WriteString("Tasks:")
	}
	for i, task := range report.Tasks {
		due := noDueDate
		if task.DueDate != "" {
			due = "due " + task.DueDate
		}
		fmt.Fprintf(&body, "\n%d. %s (%s)", i+1, task.Title, due)
	}
	return write{"assignment task", tasksPath, object{Properties: taskProperties(h.now(), "Assign customer", body.String())}}
}

// taskProperties takes plain text. An empty body is left out.
func taskProperties(due time.Time, subject, body string) map[string]string {
	properties := map[string]string{
		"hs_timestamp":    timestamp(due),
		"hs_task_subject": strings.Join(strings.Fields(subject), " "), // one line
		"hs_task_status":  "NOT_STARTED",
	}
	if body != "" {
		properties["hs_task_body"] = toHTML(body)
	}
	return properties
}

func contactLine(report aigateway.Report) string {
	if report.Contact == "" {
		return ""
	}
	return "Contact: " + report.Contact + "\n\n"
}

func timestamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

var lineBreaks = strings.NewReplacer("\r\n", "<br>", "\n", "<br>", "\r", "<br>")

// toHTML turns plain text into HTML that shows the same text.
func toHTML(text string) string { return lineBreaks.Replace(html.EscapeString(text)) }
