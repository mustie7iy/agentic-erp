package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ValuationDocument is a material's valuation at a plant on the document
// template (ADR-0085; SAP MM03's accounting view, MR21): the material,
// plant and company, the class and price control, the price per price
// unit, and the stock's quantity and value as the API wrote them; what
// was just done or refused; its two actions (a new price, which revalues
// the stock and posts the difference, and another class); its latest
// price change; the revaluations no goods movement made; and the
// material's documents at the plant. The page computes nothing.
func ValuationDocument(s Shell, vp ValuationPage) templ.Component {
	return Screen(s, valuationDocumentPage(vp))
}

// valuationDocumentPage fills the document.
func valuationDocumentPage(vp ValuationPage) ds.DocumentPage {
	p := ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ValuationTitle), Href: ValuationsPath}, {Label: ds.Raw(vp.Material)}},
			Title:      ds.M(i18n.ValuationOne), Code: vp.Material, Sub: ds.Raw(vp.Description),
			Facts: ds.Facts{Items: []ds.Fact{
				{Label: ds.M(i18n.ValuationPlant), Value: ds.Data(vp.Plant)},
				{Label: ds.M(i18n.ValuationCompany), Value: code(vp.Company)},
				{Label: ds.M(i18n.ValuationControl), Value: labelMsg(vp.Control)},
				{Label: ds.M(i18n.ValuationValue), Value: ds.Amount{Value: vp.Value.Amount, Currency: vp.Value.Currency, Large: true}},
			}},
		},
		Notice: doneOrRefused("valuation-done", vp.Done, vp.Refusal),
		Body:   ds.Group(valuationCards(vp)...),
	}
	if vp.Links.Audit != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.AuditLink), Href: vp.Links.Audit, Icon: "history"}
	}
	return p
}

// valuationCards are the page's sections: its decisions first (polish 2),
// the valuation's facts, its latest price change, its revaluations, the
// material's documents and the pages it leads to.
func valuationCards(vp ValuationPage) []templ.Component {
	cards := []templ.Component{valuationActions(vp), ds.Card{Title: ds.M(i18n.ValuationFactsTitle), Body: valuationFacts(vp)}}
	if vp.Last != nil {
		cards = append(cards, ds.Card{Title: ds.M(i18n.ValuationLastTitle), Body: valuationLast(*vp.Last)})
	}
	cards = append(cards, ds.Card{Title: ds.M(i18n.ValuationRevaluationsTitle), Body: valuationRevaluations(vp)})
	if vp.DocumentsShown {
		cards = append(cards, ds.Card{Title: ds.M(i18n.ValuationDocumentsTitle), Body: valuationDocuments(vp)})
	}
	l := vp.Links
	return append(cards, journalLinks(journalLink{l.Material, i18n.ValuationMaterialLink}, journalLink{l.Stock, i18n.ValuationStockLink},
		journalLink{l.Movements, i18n.ValuationMovementsLink}, journalLink{l.NRV, i18n.NRVLink})...)
}

// valuationFacts are what the valuation holds: its class, its price per
// its price unit, and its stock's quantity and value.
func valuationFacts(vp ValuationPage) ds.Facts {
	return ds.Facts{Rows: true, Items: []ds.Fact{
		{Label: ds.M(i18n.ValuationClassLabel), Value: code(vp.Class)},
		{Label: ds.M(i18n.ValuationPriceLabel), Value: money(vp.Price)},
		{Label: ds.M(i18n.ValuationPer), Value: ds.Group(number(vp.PriceUnit), ds.Value(" "), code(vp.Unit))},
		{Label: ds.M(i18n.ValuationQuantity), Value: ds.Money(vp.Quantity, vp.Unit)},
		{Label: ds.M(i18n.ValuationValue), Value: money(vp.Value)},
	}}
}

// valuationActions are the valuation's decisions, or why there are none.
func valuationActions(vp ValuationPage) ds.Decisions {
	d := ds.Decisions{Label: ds.M(i18n.ValuationActionsTitle)}
	if vp.Why != "" {
		d.Note = ds.Note{Body: ds.M(vp.Why)}
	}
	if vp.PriceForm != nil {
		d.Forms = append(d.Forms, valuationPriceForm(*vp.PriceForm))
	}
	if vp.ClassForm != nil {
		d.Forms = append(d.Forms, valuationClassForm(*vp.ClassForm))
	}
	return d
}

// valuationPriceForm changes the price: its help says that the stock on
// hand is revalued at the new price and the difference posted on the
// company's day today, so its button is the dangerous kind.
func valuationPriceForm(a ValuationAction) ds.ActionForm {
	price := msgError(ds.Field{Kind: ds.AmountField, ID: "valuation-price-value", Name: FieldValuationPrice, Label: ds.M(i18n.ValuationNewPrice),
		Help: ds.M(i18n.ValuationNewPriceHint), Unit: a.Currency, Value: a.Value, Required: true}, a.Error)
	return ds.ActionForm{ID: "valuation-price", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key), Help: ds.M(i18n.ValuationPriceHint),
		Fields: []ds.Field{price},
		Submit: ds.Button{Label: ds.M(i18n.ValuationPriceButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "valuation-price-button"}}}
}

// valuationClassForm changes the class, which the API allows only while
// the material has no stock at the plant.
func valuationClassForm(a ValuationAction) ds.ActionForm {
	class := msgError(ds.Field{ID: "valuation-class-value", Name: FieldValuationClass, Label: ds.M(i18n.ValuationClassLabel),
		Help: ds.M(i18n.ValuationClassHint), Value: a.Value, Code: true, Required: true, Attrs: templ.Attributes{"autocomplete": "off"},
		Pick: a.Classes.Choose(a.Value, false, "")}, a.Error)
	return ds.ActionForm{ID: "valuation-class", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key), Help: ds.M(i18n.ValuationClassChangeHint),
		Fields: []ds.Field{class},
		Submit: ds.Button{Label: ds.M(i18n.ValuationClassButton), Attrs: templ.Attributes{"id": "valuation-class-button"}}}
}

// valuationLast is the latest price change: the prices before and after,
// what it revalued, the day and its journal entry, and who made it.
func valuationLast(c ValuationChange) ds.Facts {
	return ds.Facts{Rows: true, Items: []ds.Fact{
		{Label: ds.M(i18n.ValuationOldPrice), Value: money(c.Old)},
		{Label: ds.M(i18n.ValuationNewPrice), Value: money(c.New)},
		{Label: ds.M(i18n.ValuationRevalued), Value: money(c.Revalued)},
		{Label: ds.M(i18n.ValuationPosting), Value: ds.Date(c.Posting)},
		{Label: ds.M(i18n.ValuationEntry), Value: valuationEntry(c.Entry, c.EntryPath, c.EntryYear)},
		{Label: ds.M(i18n.ValuationBy), Value: principal(c.By)},
		{Label: ds.M(i18n.ValuationAt), Value: ds.DateTime(c.At)},
	}}
}

// valuationEntry is a journal entry's number in its year, linked to its
// page where the person may open it; the dash for none.
func valuationEntry(number, path string, year int32) templ.Component {
	if number == "" {
		return codeOrNone("")
	}
	return ds.Group(codeLink(number, path), ds.Value(" "), ds.M(i18n.ValuationEntryYear, strconv.FormatInt(int64(year), 10)))
}

// valuationRevaluations are the revaluations a page at a time, the newest
// first; the API's refusal in their place.
func valuationRevaluations(vp ValuationPage) templ.Component {
	if vp.RevaluationsError != nil {
		return RefusalMessage(*vp.RevaluationsError)
	}
	t := ds.Table{Caption: ds.M(i18n.ValuationRevaluationsTitle),
		Columns: columns([]i18n.Key{i18n.ValuationPosting, i18n.ValuationKind, i18n.ValuationAmount, i18n.ValuationEntry, i18n.ValuationInvoice,
			i18n.ValuationBy}, i18n.ValuationAmount),
		Empty:      ds.Empty{Icon: "history", Title: ds.M(i18n.ValuationRevaluationsNone)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: vp.RevaluationsMore}}
	for _, r := range vp.Revaluations {
		invoice := templ.Component(none)
		if r.Invoice != "" {
			invoice = ds.Link{Label: ds.M(i18n.ValuationInvoiceOpen), Href: r.Invoice}
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Date(r.Posting), labelMsg(r.Kind), money(r.Amount),
			valuationEntry(r.Entry, r.EntryPath, r.EntryYear), invoice, principal(r.By)}})
	}
	return t
}

// valuationDocuments are the lines of the material's documents at the
// plant, the latest first, a page of documents at a time; the API's
// refusal in their place.
func valuationDocuments(vp ValuationPage) templ.Component {
	if vp.DocumentsError != nil {
		return RefusalMessage(*vp.DocumentsError)
	}
	t := ds.Table{Caption: ds.M(i18n.ValuationDocumentsTitle),
		Columns: columns([]i18n.Key{i18n.ValuationDocument, i18n.ValuationLine, i18n.ValuationMovementType, i18n.ValuationPosting, i18n.ValuationQuantity,
			i18n.ValuationAmount}, i18n.ValuationLine, i18n.ValuationQuantity, i18n.ValuationAmount),
		Empty:      ds.Empty{Icon: "document-search", Title: ds.M(i18n.ValuationDocumentsNone)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: vp.DocumentsMore}}
	for _, d := range vp.Documents {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{codeLink(d.Number, d.Path), number(d.Line),
			ds.Group(code(d.Type), ds.Value(" "), ds.Data(d.TypeName)), ds.Date(d.Posting), ds.Money(d.Quantity, d.Unit), optionalMoney(d.Amount)}})
	}
	return t
}
