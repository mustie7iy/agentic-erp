package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Period is one posting period (ADR-0052 §2, T73i) on the document
// template: its summary, its pending unlock request, the person's
// decisions on it, the revaluation at its end and the pre-close checks.
func Period(s Shell, pp PeriodPage) templ.Component {
	return Screen(s, periodDocument(pp))
}

// periodDocument fills the document.
func periodDocument(pp PeriodPage) ds.DocumentPage {
	p := ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.JobClose), Href: pp.Back}, {Label: ds.M(i18n.PeriodTitle)}},
			Title:      ds.M(i18n.PeriodHeading, pp.Period, yearText(pp.Year)),
			Status:     periodState(PeriodRow{Status: pp.Header.Status, Special: pp.Header.Special, UnlockPending: pp.Unlock != ""}),
			Facts:      periodFacts(pp.Header),
		},
		Notice: doneOrRefused("period-done", pp.Done, pp.Refusal),
		Body:   ds.Group(periodCards(pp)...),
	}
	if pp.Audit != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.AuditLink), Href: pp.Audit, Icon: "history"}
	}
	return p
}

// doneOrRefused are a document's notices: what was just done, and the
// API's refusal of what was asked.
func doneOrRefused(id string, done i18n.Key, refusal *Refusal) templ.Component {
	var notices []templ.Component
	if done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: id, Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(done)})
	}
	if refusal != nil {
		notices = append(notices, RefusalMessage(*refusal))
	}
	return noticeGroup(notices)
}

// periodFacts are a period's key facts; its company's and ledger's names
// are data.
func periodFacts(h PeriodHeader) ds.Facts {
	var f ds.Facts
	if h.Company != "" {
		f.Items = append(f.Items, ds.Fact{Label: ds.M(i18n.InvoiceCompany), Value: ds.Data(h.Company)})
	}
	f.Items = append(f.Items, ds.Fact{Label: ds.M(i18n.PeriodLedger), Value: ds.Data(h.Ledger)},
		ds.Fact{Label: ds.M(i18n.PeriodStart), Value: ds.Date(h.Start)}, ds.Fact{Label: ds.M(i18n.PeriodEnd), Value: ds.Date(h.End)},
		ds.Fact{Label: ds.M(i18n.PeriodUpdatedBy), Value: principal(h.UpdatedBy)},
		ds.Fact{Label: ds.M(i18n.PeriodUpdatedAt), Value: ds.Date(h.UpdatedAt.UTC())})
	return f
}

// periodCards are the period's sections: the unlock request that waits,
// the person's decisions or why there are none, the revaluation at its
// end, and the pre-close checks.
func periodCards(pp PeriodPage) []templ.Component {
	var cards []templ.Component
	if pp.Unlock != "" {
		// It waits for the controller's approval in the approvals inbox,
		// where it is decided.
		cards = append(cards, ds.Card{Title: ds.M(i18n.PeriodUnlockTitle), Body: ds.M(i18n.PeriodUnlockWaits),
			Foot: ds.Link{Label: ds.M(i18n.MatchApprovalOpen), Href: pp.Unlock, Standalone: true}})
	}
	if pp.Why != "" || len(pp.Actions) > 0 {
		var body []templ.Component
		if pp.Why != "" {
			body = append(body, ds.Message{ID: "period-why", Body: ds.M(pp.Why)})
		}
		for _, f := range pp.Actions {
			body = append(body, periodForm(f))
		}
		cards = append(cards, ds.Card{Title: ds.M(i18n.PeriodActionsTitle), Body: ds.Group(body...)})
	}
	if pp.Revalue != "" {
		cards = append(cards, ds.Card{Title: ds.M(i18n.RevaluationTitle), Body: ds.M(i18n.PeriodRevalueLead),
			Foot: ds.Button{Label: ds.M(i18n.PeriodRevalue), Href: pp.Revalue}})
	}
	if pp.Checks != "" {
		cards = append(cards, ChecksLink(pp.Checks))
	}
	return cards
}

// periodForm is one decision on a period: a real form posting the CSRF
// token, the period's ETag as If-Match and the form's own idempotency
// key, with the unlock's reason. Its button is named by id, so focus
// stays on it across a swap.
func periodForm(f PeriodForm) ds.ActionForm {
	spec := periodSpecs[f.Verb]
	kind := ds.Primary
	if spec.Warning {
		// The lock, which only an approved unlock request undoes.
		kind = ds.DangerKind
	}
	form := ds.ActionForm{Action: f.Action, CSRF: f.CSRF, Hidden: decisionHidden(f.ETag, f.Key), Help: ds.M(spec.Hint),
		Submit: ds.Button{Label: ds.M(spec.Button), Kind: kind, Attrs: templ.Attributes{"id": "period-" + f.Verb + "-button"}}}
	if spec.Text != "" {
		form.Fields = []ds.Field{commentField("period-"+f.Verb+"-text", spec.Text, spec.TextHint, f.Text, f.TextError)}
	}
	return form
}

// ChecksLink is where the pre-close checks are shown: a link, which htmx
// replaces with the checks themselves once the page loaded.
func ChecksLink(path string) templ.Component {
	return ds.Live{Get: path, Body: ds.Card{Title: ds.M(i18n.ChecksTitle), Body: ds.M(i18n.ChecksLead),
		Foot: ds.Link{Label: ds.M(i18n.ChecksShow), Href: path, Standalone: true}}}
}

// RefusalScreen is a page of the API's refusal alone, under the list it
// leads back to.
func RefusalScreen(s Shell, heading i18n.Key, back string, backText i18n.Key, r Refusal) templ.Component {
	return Screen(s, ds.DocumentPage{
		Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(backText), Href: back}, {Label: ds.M(heading)}}, Title: ds.M(heading)},
		Notice: RefusalMessage(r),
	})
}
