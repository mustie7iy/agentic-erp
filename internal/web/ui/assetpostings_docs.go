package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// An acquisition's and an impairment's pages: what was posted, its
// amounts as the API wrote them, its journal entries per ledger and, for
// a posted acquisition, the form that reverses it.

// assetPostAssetLink is the asset by its number and description, linked
// to its page.
func assetPostAssetLink(a AssetPostAsset) templ.Component {
	return ds.Group(ds.Link{Label: ds.Raw(a.Number), Href: a.Path, Code: true}, ds.Data(" "+a.Description))
}

// assetPostDone is the notice of what was just done; nil for nothing.
func assetPostDone(done i18n.Key) templ.Component {
	if done == "" {
		return nil
	}
	return ds.Message{Tone: ds.Success, ID: "assetpost-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(done)}
}

// assetPostEntries are a posting's entries, one per ledger, with their
// reversals.
func assetPostEntries(entries []AssetPostEntry) ds.Card {
	t := ds.Table{
		Caption: ds.M(i18n.AssetPostEntries),
		Columns: columns([]i18n.Key{i18n.AssetPostLedger, i18n.AssetPostEntry, i18n.AssetPostReversalEntry}),
		Empty:   ds.Empty{Icon: "document-table", Title: ds.M(i18n.AssetPostNoEntries)},
	}
	for _, e := range entries {
		entry := e.Entry
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(e.Ledger), assetPostDoc(&entry), assetPostDoc(e.Reversal)}})
	}
	return ds.Card{Title: ds.M(i18n.AssetPostEntries), Body: t}
}

// AssetPostAcquisition is an acquisition on the document template: what
// was just done or refused, the form that reverses it, its amounts, where
// it came from and its entries.
func AssetPostAcquisition(s Shell, d AssetPostAcqDoc) templ.Component {
	return Screen(s, assetPostAcqDocument(d))
}

// assetPostHeader is a posting's header: its title under its list, the
// asset as its code, its status, and the asset and company before the
// facts given.
func assetPostHeader(title, list i18n.Key, listPath string, asset AssetPostAsset, status templ.Component, facts ...ds.Fact) ds.PageHeader {
	t := ds.M(title)
	return ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(list), Href: listPath}, {Label: t}}, Title: t, Code: asset.Number,
		Sub: ds.Raw(asset.Description), Status: status, Facts: ds.Facts{Items: append([]ds.Fact{
			{Label: ds.M(i18n.AssetPostAsset), Value: assetPostAssetLink(asset)}, {Label: ds.M(i18n.InvoiceCompany), Value: ds.Code(asset.Company)}}, facts...)}}
}

// assetPostAcqDocument fills the document.
func assetPostAcqDocument(d AssetPostAcqDoc) ds.DocumentPage {
	header := assetPostHeader(i18n.AssetPostAcqTitle, i18n.AssetPostNav, AcquisitionsPath, d.Asset, assetPostTag(d.Status),
		ds.Fact{Label: ds.M(i18n.AssetPostPosted), Value: ds.Date(d.Posted)}, ds.Fact{Label: ds.M(i18n.AssetPostValued), Value: ds.Date(d.Valued)},
		ds.Fact{Label: ds.M(i18n.AssetPostAmount), Value: money(d.Amount)})
	var notices []templ.Component
	if done := assetPostDone(d.Done); done != nil {
		notices = append(notices, done)
	}
	if d.Refusal != nil {
		notices = append(notices, RefusalMessage(*d.Refusal))
	}
	var body []templ.Component
	if d.Reverse != nil {
		body = append(body, ds.Decisions{Label: ds.M(i18n.AssetPostActionsTitle), Forms: []ds.ActionForm{assetPostReverseForm(*d.Reverse)}})
	}
	body = append(body, ds.Card{Title: ds.M(i18n.AssetPostDetails), Body: ds.Facts{Items: assetPostAcqFacts(d)}}, assetPostEntries(d.Entries))
	return ds.DocumentPage{Header: header, Notice: ds.Group(notices...), Body: ds.Group(body...)}
}

// assetPostAcqFacts are the acquisition's amounts in the line's, local
// and group currency, where it came from, its text, its reversal and who
// posted it.
func assetPostAcqFacts(d AssetPostAcqDoc) []ds.Fact {
	facts := []ds.Fact{{Label: ds.M(i18n.AssetPostAmountLC), Value: money(d.AmountLC)}, {Label: ds.M(i18n.AssetPostAmountGC), Value: money(d.AmountGC)},
		{Label: ds.M(i18n.AssetPostYear), Value: ds.Data(yearText(d.Year))}}
	if src := d.Source; src != nil {
		entry := src.Entry
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AssetPostSourceLine), Value: ds.Group(assetPostDoc(&entry), ds.Data(" "), ds.M(i18n.AssetPostLineNo, src.Line))},
			ds.Fact{Label: ds.M(i18n.AssetPostOrigin), Value: labelMsg(src.Context)})
		if src.Invoice != "" {
			facts = append(facts, ds.Fact{Label: ds.M(i18n.AssetPostInvoice), Value: ds.Group(ds.Code(src.Invoice), ds.Data(" "+src.Reference))},
				ds.Fact{Label: ds.M(i18n.AssetPostSupplier), Value: party(src.Supplier)})
		}
	}
	if d.Offset != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AssetPostOffsetAccount), Value: ds.Code(d.Offset)})
	}
	if d.Text != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AssetPostText), Value: ds.Excerpt(d.Text)})
	}
	if d.ReversedOn != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AssetPostReversedOn), Value: ds.Date(*d.ReversedOn)},
			ds.Fact{Label: ds.M(i18n.AssetPostReason), Value: ds.Excerpt(d.ReversalReason)})
	}
	return append(facts, ds.Fact{Label: ds.M(i18n.AssetPostBy), Value: principal(d.By)}, ds.Fact{Label: ds.M(i18n.AssetPostAt), Value: ds.DateTime(d.At)})
}

// assetPostReverseForm reverses the acquisition: a danger, its help
// saying what it posts back, a reason and an optional posting date.
func assetPostReverseForm(f AssetPostReverseForm) ds.ActionForm {
	reason := msgError(ds.Field{Kind: ds.TextAreaField, ID: "assetpost-reverse-reason", Name: FieldAssetPostReason, Label: ds.M(i18n.AssetPostReason),
		Help: ds.M(i18n.AssetPostReasonHint), Value: f.Reason, Required: true}, f.ReasonErr)
	date := msgError(ds.Field{Kind: ds.DateField, ID: "assetpost-reverse-date", Name: FieldPostingDate, Label: ds.M(i18n.AssetPostPostingDate),
		Help: ds.M(i18n.AssetPostReverseDateHint), Value: f.Date, Optional: true}, f.DateErr)
	return ds.ActionForm{ID: "assetpost-reverse", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key), Title: ds.M(i18n.AssetPostReverseTitle),
		Help: ds.M(i18n.AssetPostReverseHint), Fields: []ds.Field{reason, date},
		Submit: ds.Button{Label: ds.M(i18n.AssetPostReverseButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "assetpost-reverse-button"}}}
}

// AssetPostImpairment is an impairment on the document template: the
// loss or reversal, the carrying amounts it was measured against, and
// its entry. An impairment is never changed.
func AssetPostImpairment(s Shell, d AssetPostImpDoc) templ.Component {
	header := assetPostHeader(i18n.AssetPostImpTitle, i18n.AssetPostImpNav, ImpairmentsPath, d.Asset, assetPostTag(d.Kind),
		ds.Fact{Label: ds.M(i18n.AssetPostLedger), Value: ds.Code(d.Ledger)}, ds.Fact{Label: ds.M(i18n.AssetPostPosted), Value: ds.Date(d.Posted)},
		ds.Fact{Label: ds.M(i18n.AssetPostAmount), Value: money(d.Amount)})
	facts := []ds.Fact{{Label: ds.M(i18n.AssetPostValued), Value: ds.Date(d.Valued)},
		{Label: ds.M(i18n.AssetPostPeriod), Value: ds.M(i18n.PeriodHeading, d.Period, yearText(d.Year))},
		{Label: ds.M(i18n.AssetPostAmountGC), Value: money(d.AmountGC)}, {Label: ds.M(i18n.AssetPostBefore), Value: money(d.Before)},
		{Label: ds.M(i18n.AssetPostAfter), Value: money(d.After)}, {Label: ds.M(i18n.AssetPostUnimpaired), Value: money(d.Unimpaired)}}
	if d.Text != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AssetPostText), Value: ds.Excerpt(d.Text)})
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.AssetPostBy), Value: principal(d.By)}, ds.Fact{Label: ds.M(i18n.AssetPostAt), Value: ds.DateTime(d.At)})
	return Screen(s, ds.DocumentPage{Header: header, Notice: assetPostDone(d.Done),
		Body: ds.Group(ds.Card{Title: ds.M(i18n.AssetPostDetails), Body: ds.Facts{Items: facts}}, assetPostEntries(d.Entries))})
}
