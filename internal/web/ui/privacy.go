package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// A business partner's personal data (ADR-0079 §11, T100b; lane
// scrsales): whether it is blocked or blanked by a deletion run, and the
// block or its lifting, each with a reason. The supplier's and the
// customer's pages lead here for a person who may block it.

// PersonalDataSub is the page under a partner's address, and the verbs
// of its two forms.
const (
	PersonalDataSub     = "personal-data"
	PersonalDataBlock   = "block"
	PersonalDataUnblock = "unblock"
)

// PersonalDataPath is the partner's personal data page, under the
// customers' or the suppliers' list (base).
func PersonalDataPath(base, partner string) string {
	return base + "/" + partner + "/" + PersonalDataSub
}

// PersonalDataPage is the page: the partner, where its personal data
// stands, the form offered (nil: none), why none is, a notice of what was
// just done and the API's refusal.
type PersonalDataPage struct {
	Number, Name, Back string
	Base               string
	Status             Label
	Blocked, Deleted   *time.Time
	Action             *SupplierAction
	Why                i18n.Key
	Done               i18n.Key
	Refusal            *Refusal
}

// PersonalData is the page on the document template.
func PersonalData(s Shell, p PersonalDataPage) templ.Component { return Screen(s, personalDataPage(p)) }

// personalDataPage fills it.
func personalDataPage(p PersonalDataPage) ds.DocumentPage {
	title := i18n.CustomerTitle
	if p.Base == SuppliersPath {
		title = i18n.SupplierTitle
	}
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(title), Href: p.Base}, {Label: ds.Raw(p.Number), Href: p.Back},
		{Label: ds.M(i18n.PrivacyTitle)}}, Title: ds.M(i18n.PrivacyTitle), Code: p.Number, Sub: ds.Raw(p.Name),
		Status: labelTag(p.Status, supplierTone(p.Status))}
	var notice templ.Component
	switch {
	case p.Refusal != nil:
		notice = RefusalMessage(*p.Refusal)
	case p.Done != "":
		notice = ds.Message{Tone: ds.Success, Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(p.Done)}
	}
	standing := i18n.PrivacyOpen
	facts := []ds.Fact{}
	if p.Blocked != nil {
		standing = i18n.PrivacyBlocked
		facts = append(facts, ds.Fact{Label: ds.M(i18n.PrivacyBlockedAt), Value: ds.DateTime(*p.Blocked)})
	}
	if p.Deleted != nil {
		standing = i18n.PrivacyDeleted
		facts = append(facts, ds.Fact{Label: ds.M(i18n.PrivacyDeletedAt), Value: ds.DateTime(*p.Deleted)})
	}
	body := []templ.Component{ds.Card{Title: ds.M(i18n.PrivacyStanding), Body: ds.Group(Paragraph(standing), ds.Facts{Items: facts, Rows: true})}}
	d := ds.Decisions{Label: ds.M(i18n.SupplierActionsTitle)}
	if p.Why != "" {
		d.Note = ds.Note{Body: ds.M(p.Why)}
	}
	if a := p.Action; a != nil {
		d.Forms = []ds.ActionForm{privacyForm(*a)}
	}
	return ds.DocumentPage{Header: header, Notice: notice, Body: ds.Group(append(body, d, ds.Link{Href: p.Back, Label: ds.M(i18n.SalesDataBack)})...)}
}

// privacyForm blocks the personal data (danger) or lifts its block, each
// with a reason.
func privacyForm(a SupplierAction) ds.ActionForm {
	hint, button := i18n.PrivacyBlockHint, ds.Button{Label: ds.M(i18n.PrivacyBlockButton), Kind: ds.DangerKind}
	if a.Verb == PersonalDataUnblock {
		hint, button = i18n.PrivacyUnblockHint, ds.Button{Label: ds.M(i18n.PrivacyUnblockButton)}
	}
	button.Submit, button.Attrs = true, templ.Attributes{"id": "privacy-" + a.Verb + "-button"}
	field := commentField("privacy-"+a.Verb+"-text", i18n.PrivacyReason, i18n.SupplierReasonHint, a.Text, a.TextError)
	field.Required = true
	return ds.ActionForm{ID: "privacy-" + a.Verb, Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key), Help: ds.M(hint),
		Fields: []ds.Field{field}, Submit: button}
}
