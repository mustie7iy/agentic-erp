package ui

import (
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The FTA VAT Audit Files of a registration (ADR-0061 §10; lane
// scrclose, PO 2026-12-22): their list with the generation of a new one
// (listTaxAuditFiles, generateTaxAuditFile), one file's page
// (getTaxAuditFile) and its download (getTaxAuditFileContent), reached
// from the registration's page.

// The audit files' paths and form.
const (
	AuditFilesSuffix  = "/audit-files"
	TaxAuditFilesPath = TaxPath + "/audit-files"
	FieldAuditFrom    = "from"
	FieldAuditTo      = "to"
	// ContentSuffix is a file's download under its page.
	ContentSuffix = "/content"
)

// AuditFileRow is an audit file of the list.
type AuditFileRow struct {
	Path        string
	From, To    time.Time
	Status      Label
	RequestedBy string
	Requested   time.Time
	Size        *int64
}

// AuditGenerateForm generates a file of the registration and a period:
// the form's own key (a file has no version yet) and what was typed.
type AuditGenerateForm struct {
	Action, CSRF, Key  string
	From, To           string
	FromError, ToError i18n.Key
}

// AuditFileList is a registration's audit files, newest first, with the
// generation of a new one for a person who may generate one.
type AuditFileList struct {
	Registration, RegistrationCode string // the registration's page and code
	Rows                           []AuditFileRow
	More                           string
	Generate                       *AuditGenerateForm
	Done                           i18n.Key
	Refusal                        *Refusal // of the list
	GenerateRefusal                *Refusal // of the file asked for
}

// AuditFilePage is one audit file: what it covers, where it stands, its
// tables' row counts and fingerprint once ready, the problem that
// stopped it, and its download.
type AuditFilePage struct {
	Registration, RegistrationCode string
	Companies                      []string
	From, To                       time.Time
	Format                         string
	Status                         Label
	RequestedBy                    string
	Requested                      time.Time
	Ready                          *time.Time
	SHA256                         string
	Size                           *int64
	Purchases, Supplies, Ledger    *int32
	Failure                        string
	Download                       string // "" until ready
	Done                           i18n.Key
}

// auditTone is a file's status' tone: ready is done, failed is wrong,
// queued waits.
func auditTone(l Label) string {
	switch l.Key {
	case i18n.TaxAuditReady:
		return ds.Success
	case i18n.TaxAuditFailed:
		return ds.Danger
	case i18n.TaxAuditQueued:
		return ds.Info
	default:
		return ds.Neutral
	}
}

// auditCrumbs are the way back to the registration, named by its code
// or, while no file names it, as a registration.
func auditCrumbs(registration, code string, page ds.Msg) ds.Breadcrumb {
	label := ds.Raw(code)
	if code == "" {
		label = ds.M(i18n.TaxRegistrationTitle)
	}
	return ds.Breadcrumb{{Label: ds.M(i18n.TaxNav), Href: TaxPath}, {Label: label, Href: registration}, {Label: page}}
}

// AuditFiles is a registration's audit files on the list template.
func AuditFiles(s Shell, l AuditFileList) templ.Component {
	return Screen(s, auditFilesPage(l))
}

// auditFilesPage fills the list: the new file's form and the refusals
// are its notices.
func auditFilesPage(l AuditFileList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Breadcrumb: auditCrumbs(l.Registration, l.RegistrationCode, ds.M(i18n.TaxAuditTitle)),
		Title: ds.M(i18n.TaxAuditTitle), Sub: ds.M(i18n.TaxAuditLead)}}
	var notices []templ.Component
	if l.Done != "" || l.GenerateRefusal != nil {
		notices = append(notices, doneOrRefused("audit-done", l.Done, l.GenerateRefusal))
	}
	if l.Generate != nil {
		notices = append(notices, auditGenerateForm(*l.Generate))
	}
	if l.Refusal != nil {
		notices = append(notices, RefusalMessage(*l.Refusal))
	} else {
		p.Table = auditFilesTable(l)
	}
	if len(notices) > 0 {
		p.Notice = ds.Group(notices...)
	}
	return p
}

// auditGenerateForm asks for a file of the period typed.
func auditGenerateForm(f AuditGenerateForm) ds.Card {
	return ds.Card{Title: ds.M(i18n.TaxAuditGenerateTitle), Body: ds.ActionForm{ID: "audit-generate", Action: f.Action, CSRF: f.CSRF,
		Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}, Help: ds.M(i18n.TaxAuditGenerateHelp),
		Fields: []ds.Field{
			msgError(ds.Field{Kind: ds.DateField, ID: "audit-from", Name: FieldAuditFrom, Label: ds.M(i18n.TaxAuditFrom), Value: f.From, Required: true}, f.FromError),
			msgError(ds.Field{Kind: ds.DateField, ID: "audit-to", Name: FieldAuditTo, Label: ds.M(i18n.TaxAuditTo), Value: f.To, Required: true}, f.ToError)},
		Submit: ds.Button{Label: ds.M(i18n.TaxAuditGenerateButton), Kind: ds.Primary, Attrs: templ.Attributes{"id": "audit-generate-button"}}}}
}

// auditFilesTable are the files, newest first, each linked to its page.
func auditFilesTable(l AuditFileList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.TaxAuditTitle), Density: "compact", Pagination: ds.Pagination{Next: l.More},
		Columns: columns([]i18n.Key{i18n.TaxAuditFrom, i18n.TaxAuditTo, i18n.PeriodStatus, i18n.TaxAuditRequestedBy, i18n.TaxAuditRequested,
			i18n.TaxAuditSize}, i18n.TaxAuditSize),
		Empty: ds.Empty{Title: ds.M(i18n.TaxAuditEmpty), Body: ds.M(i18n.TaxAuditEmptyBody)}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Date(r.From), ds.Date(r.To), labelTag(r.Status, auditTone(r.Status)),
			party(r.RequestedBy), ds.Date(r.Requested.UTC()), optionalCount64(r.Size)}})
	}
	return t
}

// optionalCount64 is a count the API may leave out.
func optionalCount64(n *int64) templ.Component {
	if n == nil {
		return none
	}
	return ds.Number(strconv.FormatInt(*n, 10))
}

// optionalCount32 is a count the API may leave out.
func optionalCount32(n *int32) templ.Component {
	if n == nil {
		return none
	}
	return ds.Count(*n)
}

// AuditFile is one audit file on the document template.
func AuditFile(s Shell, fp AuditFilePage) templ.Component {
	return Screen(s, auditFileDocument(fp))
}

// auditFileDocument fills the document: its download the page's main
// action once the file is ready.
func auditFileDocument(fp AuditFilePage) ds.DocumentPage {
	h := ds.PageHeader{Breadcrumb: auditCrumbs(fp.Registration, fp.RegistrationCode, ds.M(i18n.TaxAuditFileTitle)), Title: ds.M(i18n.TaxAuditFileTitle),
		Status: labelTag(fp.Status, auditTone(fp.Status)),
		Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.TaxAuditFrom), Value: ds.Date(fp.From)}, {Label: ds.M(i18n.TaxAuditTo), Value: ds.Date(fp.To)},
			{Label: ds.M(i18n.TaxAuditCompanies), Value: ds.Data(strings.Join(fp.Companies, ", "))}, {Label: ds.M(i18n.TaxAuditFormat), Value: ds.Code(fp.Format)}}}}
	if fp.Download != "" {
		h.Actions = ds.Button{Label: ds.M(i18n.TaxAuditDownload), Kind: ds.Primary, Icon: "arrow-download", Href: fp.Download,
			Attrs: templ.Attributes{"id": "audit-download"}}
	}
	items := []ds.Fact{{Label: ds.M(i18n.TaxAuditRequestedBy), Value: party(fp.RequestedBy)},
		{Label: ds.M(i18n.TaxAuditRequested), Value: ds.Date(fp.Requested.UTC())}}
	if fp.Ready != nil {
		items = append(items, ds.Fact{Label: ds.M(i18n.TaxAuditReadyAt), Value: ds.Date(fp.Ready.UTC())})
	}
	if fp.Failure != "" {
		items = append(items, ds.Fact{Label: ds.M(i18n.TaxAuditFailure), Value: ds.Code(fp.Failure)})
	}
	body := []templ.Component{ds.Card{Title: ds.M(i18n.TaxAuditFileTitle), Body: ds.Facts{Rows: true, Items: items}}}
	if fp.Size != nil {
		body = append(body, ds.Card{Title: ds.M(i18n.TaxAuditContents), Body: ds.Facts{Rows: true, Items: []ds.Fact{
			{Label: ds.M(i18n.TaxAuditPurchases), Value: optionalCount32(fp.Purchases)},
			{Label: ds.M(i18n.TaxAuditSupplies), Value: optionalCount32(fp.Supplies)},
			{Label: ds.M(i18n.TaxAuditLedger), Value: optionalCount32(fp.Ledger)},
			{Label: ds.M(i18n.TaxAuditSize), Value: optionalCount64(fp.Size)},
			{Label: ds.M(i18n.TaxAuditSHA256), Value: ds.Code(fp.SHA256)}}}})
	}
	body = append(body, journalLinks(journalLink{fp.Registration, i18n.TaxAuditBack})...)
	return ds.DocumentPage{Header: h, Notice: doneOrRefused("audit-done", fp.Done, nil), Body: ds.Group(body...)}
}
