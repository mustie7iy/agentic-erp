package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// captureComponents are the capture by upload's components (PO 2026-11-01)
// for TestComponentsRender, each rendered on its own, so the write and
// context error paths of the generated code run (batch 38: the upload
// lane's components were rendered only inside its pages, so their error paths never ran).
func captureComponents() map[string]templ.Component {
	companies := []Option{{Value: "1", Text: "Acme"}, {Value: "2", Text: "Beta", Selected: true}}
	form := CaptureForm{CSRF: "c", Key: "k", Companies: companies, CompanyError: i18n.CaptureCompanyNeeded, FileError: i18n.CaptureCompanyNeeded,
		Again: true, Refusal: &Refusal{Title: i18n.CaptureRefusedTitle, Code: "payables.unreadable_document"}, SentBefore: "/invoices/1"}
	running := CaptureWait{Self: CaptureWaitPath("op-1"), Status: Label{Key: i18n.CaptureWaitTitle}, Running: true, Shown: "d"}
	stopped := CaptureWait{Self: CaptureWaitPath("op-1"), Status: Label{Key: i18n.CaptureWaitTitle}, Error: &Refusal{Title: i18n.CaptureRefusedTitle, Code: "x.y"}}
	return map[string]templ.Component{
		"Capture":              Capture(signedIn(), form),
		"queue with capture":   invoicesContent(InvoiceList{Capture: true}),
		"capture sent before":  capturePage(CaptureForm{Companies: companies[:1], SentBefore: CapturePath}),
		"capture no companies": capturePage(CaptureForm{}),
		"capture form":         captureForm(form),
		"CaptureWaitPage":      CaptureWaitPage(signedIn(), running),
		"capture stopped":      captureWaitPage(stopped),
		"capture wait refused": captureWaitPage(CaptureWait{Refusal: &Refusal{Title: i18n.CaptureRefusedTitle, Code: "x.y"}}),
		"CaptureWaitPoll":      CaptureWaitPoll(running),
		"CaptureWaitStatus":    CaptureWaitStatus(stopped),
	}
}

// TestCaptureForm: the capture's form is a multipart POST whose fields
// are, in this order, the CSRF token, the idempotency key, the company
// and the document last, so the token is checked before a byte of the
// document arrives; with several companies none is chosen.
func TestCaptureForm(t *testing.T) {
	f := CaptureForm{CSRF: "c", Key: "k", Companies: []Option{{Value: "1", Text: "Acme"}, {Value: "2", Text: "Beta"}}, FileError: i18n.CaptureFileNeeded}
	form := find(parse(t, locale(t), captureForm(f)), "form")
	for key, want := range map[string]string{"action": CapturePath, "method": "post", "enctype": "multipart/form-data"} {
		if got, _ := attr(form, key); got != want {
			t.Errorf("form %s: got %q, want %q", key, got, want)
		}
	}
	names, values := formFields(form)
	if got, want := strings.Join(names, " "), "csrf_token idempotency_key legal_entity_id file"; got != want {
		t.Errorf("fields: got %q, want %q", got, want)
	}
	if values[CSRFField] != "c" || values[FieldIdempotency] != "k" {
		t.Errorf("hidden fields: got %v, want the token and the key", values)
	}
	var options []string
	walkAll(form, func(n *html.Node) {
		if n.Data == "option" {
			v, _ := attr(n, "value")
			_, chosen := attr(n, "selected")
			options = append(options, fmt.Sprint(v, chosen))
		}
		if id, _ := attr(n, "id"); id == "upload-file" {
			kind, _ := attr(n, "type")
			invalid, _ := attr(n, "aria-invalid")
			by, _ := attr(n, "aria-describedby")
			if kind != "file" || invalid != "true" || by != "upload-file-help upload-file-error" {
				t.Errorf("the document: type %q, aria-invalid %q, described by %q", kind, invalid, by)
			}
		}
	})
	if want := []string{"false", "1false", "2false"}; !slices.Equal(options, want) {
		t.Errorf("companies: got %v, want %v (none chosen)", options, want)
	}
}

// TestCaptureWait: while a capture runs its state asks for itself again
// every two seconds, with the digest of what is shown, inside an element
// that announces it and stays; once it stopped nothing asks again.
func TestCaptureWait(t *testing.T) {
	running := CaptureWait{Self: CaptureWaitPath("op-1"), Status: Label{Key: i18n.OperationRunning}, Running: true, Shown: "d"}
	page := markup(t, captureWaitPage(running))
	poll := `hx-get="/invoices/capture?operation=op-1&amp;part=status&amp;shown=d"`
	for _, want := range []string{`<div class="erp-live" role="status"><div class="erp-live"`, poll, `hx-trigger="every 2s"`, `hx-swap="outerHTML"`,
		`href="/invoices/capture?operation=op-1"`} {
		if !strings.Contains(page, want) {
			t.Errorf("running: got %q, want %q in it", page, want)
		}
	}
	if got := markup(t, CaptureWaitPoll(running)); !strings.HasPrefix(got, `<div class="erp-live" hx-get=`) || !strings.Contains(got, poll) {
		t.Errorf("the poll's answer: got %q, want the part asking again", got)
	}
	stopped := CaptureWait{Self: CaptureWaitPath("op-1"), Status: Label{Key: i18n.OperationFailed}, Error: &Refusal{Title: i18n.CaptureWaitStopped, Code: "x.y"}}
	for name, got := range map[string]string{"page": markup(t, captureWaitPage(stopped)), "status": markup(t, CaptureWaitStatus(stopped))} {
		if strings.Contains(got, "hx-get") || !strings.Contains(got, "x.y") {
			t.Errorf("stopped, %s: got %q, want why it stopped and no further ask", name, got)
		}
	}
	for k, want := range map[i18n.Key]string{i18n.OperationSucceeded: ds.Success, i18n.OperationQueued: ds.Info, i18n.OperationRunning: ds.Info,
		i18n.OperationFailed: ds.Danger, i18n.OperationCancelled: ds.Neutral, "": ds.Neutral} {
		if got := operationTone(Label{Key: k}); got != want {
			t.Errorf("tone of %s: got %q, want %q", k, got, want)
		}
	}
}
