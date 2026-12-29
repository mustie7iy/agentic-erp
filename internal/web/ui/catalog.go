package ui

import (
	"cmp"
	"net/url"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The purchasing catalog (lane scrpur; ADR-0071 §2, ADR-0085): a
// company's catalog items as a list, an item with its prices over time,
// the form that loads a new item and the report of a mapping of item
// keys onto materials.

// The catalog's paths, the verbs under an item's and the search field.
const (
	CatalogPath        = "/purchasing/catalog"
	NewCatalogItemPath = CatalogPath + "/new"
	CatalogMapPath     = CatalogPath + "/map-materials"
	CatalogPrices      = "prices"
	CatalogRetire      = "retire"
	FieldCatalogText   = "text"
)

// CatalogItemPath is a catalog item's page.
func CatalogItemPath(id string) string { return CatalogPath + "/" + id }

// CatalogFor is the list with the query.
func CatalogFor(q url.Values) string { return listPath(CatalogPath, q) }

// CatalogRow is a catalog item in the list: its price is the API's, the
// one valid today. Its key and description are what a person typed:
// data.
type CatalogRow struct {
	Path, Key, Description, Supplier, Unit, Contract string
	Price                                            Money
	Per                                              int32
	Material                                         bool
	Status                                           Label
}

// CatalogMapForm is the button that maps the company's item keys onto
// the material master.
type CatalogMapForm struct{ Action, CSRF, Key, Company string }

// CatalogList is a company's catalog (listCatalogItems): its active or
// its retired items as tabs, the companies to choose from and the one
// shown, the text searched, a page of items, the next page's path, the
// ways to a new item and to the mapping for a person who may manage the
// catalog, and the API's refusal of the list or of a mapping.
type CatalogList struct {
	Tabs                  []StatusTab
	Status, Text, Company string
	Companies             []Option
	Rows                  []CatalogRow
	More, New             string
	Map                   *CatalogMapForm
	Refusal, MapRefusal   *Refusal
	Invalid, NoCompany    bool
}

// Catalog is the list, on the list template.
func Catalog(s Shell, l CatalogList) templ.Component { return Screen(s, catalogPage(l)) }

// catalogPage fills the list. A new item is the page's primary action;
// the mapping is a button beside it.
func catalogPage(l CatalogList) ds.ListPage {
	header := ds.PageHeader{Title: ds.M(i18n.CatalogTitle), Sub: ds.M(i18n.CatalogLead), Tabs: statusTabs(i18n.CatalogStatusNav, l.Tabs)}
	var actions []templ.Component
	if m := l.Map; m != nil {
		actions = append(actions, ds.Decisions{Label: ds.M(i18n.CatalogMapTitle), Forms: []ds.ActionForm{{ID: "catalog-map", Action: m.Action, CSRF: m.CSRF,
			Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: m.Key}, {Name: FieldCompany, Value: m.Company}}, Help: ds.M(i18n.CatalogMapHint),
			Submit: ds.Button{Label: ds.M(i18n.CatalogMapButton), Attrs: templ.Attributes{"id": "catalog-map-button"}}}}})
	}
	if l.New != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.CatalogNew), Kind: ds.Primary, Icon: "add", Href: l.New})
	}
	if actions != nil {
		header.Actions = ds.Group(actions...)
	}
	bar := ds.FilterBar{Action: CatalogPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: l.Status}}}
	if l.Companies != nil {
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "catalog-company", Name: FieldCompany, Label: ds.M(i18n.FilterCompany),
			Options: options(l.Companies)})
	}
	bar.Fields = append(bar.Fields, ds.Field{ID: "catalog-text", Name: FieldCatalogText, Label: ds.M(i18n.CatalogSearch), Help: ds.M(i18n.CatalogSearchHint),
		Value: l.Text, Attrs: templ.Attributes{"translate": "no", "maxlength": "100"}})
	p := ds.ListPage{Header: header, Filters: bar}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.CatalogRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case l.NoCompany:
		p.Notice = ds.Message{Title: ds.M(i18n.CatalogNoCompanyTitle), Body: ds.M(i18n.CatalogNoCompany)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Notice, p.Table = journalNotice("", "", l.MapRefusal), catalogTable(l)
	}
	return p
}

// catalogTable is a page of catalog items.
func catalogTable(l CatalogList) ds.Table {
	rows := make([]ds.Row, 0, len(l.Rows))
	for _, r := range l.Rows {
		rows = append(rows, ds.Row{Href: r.Path, Cells: catalogCells(r)})
	}
	return ds.Table{Caption: ds.M(i18n.CatalogTitle), Rows: rows, Pagination: ds.Pagination{Next: l.More},
		Columns: columns([]i18n.Key{i18n.CatalogKey, i18n.CatalogDescription, i18n.ContractSupplier, i18n.CatalogPrice, i18n.CatalogPer, i18n.CatalogUnit,
			i18n.CatalogContract, i18n.CatalogMaterial, i18n.CatalogStatus}, i18n.CatalogPrice, i18n.CatalogPer),
		Empty: ds.Empty{Icon: "book-open", Title: ds.M(i18n.CatalogEmpty), Body: ds.M(i18n.CatalogEmptyBody)}}
}

// catalogMapTones are the tones of a mapping's outcomes: mapped done,
// not mappable to look at; any other neutral.
var catalogMapTones = map[i18n.Key]string{i18n.CatalogMapMapped: ds.Success, i18n.CatalogMapNotMappable: ds.Warning}

// catalogCells are an item's cells in the list, in its columns' order.
func catalogCells(r CatalogRow) []templ.Component {
	return []templ.Component{ds.Code(r.Key), ds.Data(r.Description), party(r.Supplier), money(r.Price), number(r.Per), ds.Code(r.Unit),
		codeOrNone(r.Contract), catalogMaterial(r.Material), labelTag(r.Status, catalogTone(r.Status))}
}

// catalogMaterial says whether an item names a material of the master.
func catalogMaterial(named bool) templ.Component {
	if named {
		return ds.M(i18n.CatalogMaterialYes)
	}
	return ds.M(i18n.CatalogMaterialNo)
}

// catalogTone is the tone of an item's status.
func catalogTone(l Label) string {
	if l.Key == i18n.CatalogStatusActive {
		return ds.Success
	}
	return ds.Neutral
}

// CatalogPriceRow is a price of an item over time: From nil from the
// start, To nil without an end.
type CatalogPriceRow struct {
	From, To *time.Time
	Price    Money
}

// CatalogPriceForm is the form of a new price from a day on, in the
// item's currency, at the item's version.
type CatalogPriceForm struct {
	Action, CSRF, ETag, Key string
	From, Amount, Currency  string
	FromError, AmountError  i18n.Key
}

// CatalogAction is an item's retirement at its version.
type CatalogAction struct{ Action, CSRF, ETag, Key string }

// CatalogItemPage is a catalog item (getCatalogItem): what it is, its
// price valid today and the day the API read it for, its prices over
// time, the contract item it is priced by, and for a person who may
// manage the catalog the new price's form and its retirement.
type CatalogItemPage struct {
	Key, Description, Company, Supplier, SupplierPath, Unit string
	Contract, ContractPath, Back                            string
	ContractItem, Per                                       int32
	Status                                                  Label
	Price                                                   Money
	PriceDate                                               time.Time
	Material                                                bool
	Prices                                                  []CatalogPriceRow
	AddPrice                                                *CatalogPriceForm
	Retire                                                  *CatalogAction
	Done                                                    i18n.Key
	Refusal                                                 *Refusal
}

// CatalogItem is the item's page, on the document template.
func CatalogItem(s Shell, ip CatalogItemPage) templ.Component { return Screen(s, catalogItemPage(ip)) }

// catalogItemPage fills the document: the item's facts in the header,
// its decisions, then its prices.
func catalogItemPage(ip CatalogItemPage) ds.DocumentPage {
	contract := codeOrNone(ip.Contract)
	if ip.Contract != "" {
		contract = ds.Group(codeLink(ip.Contract, ip.ContractPath), ds.M(i18n.CatalogContractItem, ip.ContractItem))
	}
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CatalogTitle), Href: ip.Back}, {Label: ds.Raw(ip.Key)}},
		Title:      ds.M(i18n.CatalogItemTitle), Code: ip.Key, Status: labelTag(ip.Status, catalogTone(ip.Status)),
		Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.CatalogDescription), Value: ds.Data(ip.Description)},
			{Label: ds.M(i18n.InvoiceCompany), Value: party(ip.Company)}, {Label: ds.M(i18n.ContractSupplier), Value: codeLink(ip.Supplier, ip.SupplierPath)},
			{Label: ds.M(i18n.CatalogPriceToday), Value: money(ip.Price)}, {Label: ds.M(i18n.CatalogPer), Value: ds.Group(number(ip.Per), ds.Code(ip.Unit))},
			{Label: ds.M(i18n.CatalogPriceDate), Value: ds.Date(ip.PriceDate)}, {Label: ds.M(i18n.CatalogContract), Value: contract},
			{Label: ds.M(i18n.CatalogMaterial), Value: catalogMaterial(ip.Material)}}}}
	var body []templ.Component
	if d := catalogDecisions(ip); d != nil {
		body = append(body, d)
	}
	prices := ds.Table{Caption: ds.M(i18n.CatalogPricesTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.CatalogPriceFrom, i18n.CatalogPriceTo, i18n.CatalogPrice}, i18n.CatalogPrice),
		Empty:   ds.Empty{Title: ds.M(i18n.CatalogPricesNone)}}
	for _, pr := range ip.Prices {
		prices.Rows = append(prices.Rows, ds.Row{Cells: []templ.Component{until(pr.From), until(pr.To), money(pr.Price)}})
	}
	body = append(body, ds.Card{Title: ds.M(i18n.CatalogPricesTitle), Body: prices})
	return ds.DocumentPage{Header: header, Notice: journalNotice("catalog-done", ip.Done, ip.Refusal), Body: ds.Group(body...)}
}

// catalogDecisions are the new price's form and the retirement; nil
// when neither is offered.
func catalogDecisions(ip CatalogItemPage) templ.Component {
	var out []templ.Component
	if f := ip.AddPrice; f != nil {
		out = append(out, ds.Card{Body: ds.ActionForm{ID: "catalog-price", Action: f.Action, CSRF: f.CSRF,
			Hidden: append(sentHidden(f.ETag, f.Key), ds.Hidden{Name: FieldCurrency, Value: f.Currency}),
			Title:  ds.M(i18n.CatalogPriceNewTitle), Help: ds.M(i18n.CatalogPriceNewHint),
			Fields: []ds.Field{
				msgError(ds.Field{Kind: ds.DateField, ID: "catalog-price-from", Name: FieldValidFrom, Label: ds.M(i18n.CatalogPriceFrom), Value: f.From,
					Required: true}, f.FromError),
				msgError(ds.Field{Kind: ds.AmountField, ID: "catalog-price-amount", Name: FieldItemPrice, Label: ds.M(i18n.CatalogPrice), Value: f.Amount,
					Unit: f.Currency, Required: true, Attrs: typed("")}, f.AmountError)},
			Submit: ds.Button{Label: ds.M(i18n.CatalogPriceButton), Kind: ds.Primary, Attrs: templ.Attributes{"id": "catalog-price-button"}}}})
	}
	if a := ip.Retire; a != nil {
		out = append(out, ds.ActionForm{ID: "catalog-retire", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Help:   ds.M(i18n.CatalogRetireHint),
			Submit: ds.Button{Label: ds.M(i18n.CatalogRetireButton), Kind: ds.Danger, Attrs: templ.Attributes{"id": "catalog-retire-button"}}})
	}
	if out == nil {
		return nil
	}
	return ds.Group(out...)
}

// CatalogForm is the form of a new catalog item (createCatalogItem): the
// companies, the pick lists of its fields (lookups.go, ADR-0087: the
// suppliers of the company searched, the units and the currencies
// listed), what was typed by its fields' names and what is wrong with
// each, and the API's refusal. Barred: the person may not manage the
// catalog and gets no form.
type CatalogForm struct {
	Barred                    bool
	Companies                 []Option
	Supplier, Units, Currency Lookup
	Values                    map[string]string
	Errors                    map[string]i18n.Key
	CSRF, Key                 string
	Refusal                   *Refusal
}

// catalogCompany is the selector of the form's company, which the
// suppliers' search is asked with.
const catalogCompany = "#catalog-form-company"

// NewCatalogItem is the form, on the form template.
func NewCatalogItem(s Shell, f CatalogForm) templ.Component { return Screen(s, catalogFormPage(f)) }

// catalogFormPage fills the form's page.
func catalogFormPage(f CatalogForm) templ.Component {
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CatalogTitle), Href: CatalogPath}, {Label: ds.M(i18n.CatalogNewTitle)}},
		Title: ds.M(i18n.CatalogNewTitle), Sub: ds.M(i18n.CatalogNewLead)}
	if f.Barred {
		return barredPage(header, i18n.CatalogBarredTitle, i18n.CatalogBarred)
	}
	field := func(fd ds.Field, pick *ds.Pick) ds.Field {
		fd.Value, fd.Attrs = f.Values[fd.Name], typed("")
		return msgError(picked(fd, pick), f.Errors[fd.Name])
	}
	fields := []ds.Field{
		msgError(ds.Field{Kind: ds.SelectField, ID: "catalog-form-company", Name: FieldCompany, Label: ds.M(i18n.InvoiceCompany), Options: options(f.Companies)},
			f.Errors[FieldCompany]),
		field(ds.Field{ID: "catalog-supplier", Name: FieldSupplier, Label: ds.M(i18n.ContractSupplier), Help: ds.M(i18n.ContractSupplierHint), Code: true,
			Required: true}, f.Supplier.Search(catalogCompany)),
		field(ds.Field{ID: "catalog-key", Name: FieldItemKey, Label: ds.M(i18n.CatalogKey), Help: ds.M(i18n.CatalogKeyHint), Code: true, Required: true}, nil),
		field(ds.Field{ID: "catalog-description", Name: FieldItemDescription, Label: ds.M(i18n.CatalogDescription), Required: true}, nil),
		field(ds.Field{ID: "catalog-unit", Name: FieldItemUnit, Label: ds.M(i18n.CatalogUnit), Help: ds.M(i18n.CatalogUnitHint), Code: true, Required: true},
			f.Units.Choose(f.Values[FieldItemUnit], false, "")),
		field(ds.Field{Kind: ds.AmountField, ID: "catalog-price", Name: FieldItemPrice, Label: ds.M(i18n.CatalogPrice), Required: true}, nil),
		field(ds.Field{ID: "catalog-currency", Name: FieldCurrency, Label: ds.M(i18n.EntryCurrency), Help: ds.M(i18n.ContractCurrencyHint), Code: true,
			Required: true}, f.Currency.Choose(f.Values[FieldCurrency], false, "")),
		field(ds.Field{ID: "catalog-per", Name: FieldItemPer, Label: ds.M(i18n.CatalogPer), Help: ds.M(i18n.CatalogPerHint), Optional: true}, nil),
	}
	form := ds.Form{ID: "catalog-form", Action: NewCatalogItemPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.CatalogNewSection), Fields: fields}},
		Actions: ds.Group(ds.Button{Label: ds.M(i18n.CatalogCreateButton), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "catalog-send-button"}},
			ds.Button{Label: ds.M(i18n.CatalogBack), Href: CatalogPath})}
	return ds.FormPage{Header: header, Notice: journalNotice("", "", f.Refusal), Form: form}
}

// CatalogKeyRow is an item key of a mapping's report: its outcome, the
// material of that number, why it could not be mapped and how many items
// have the key, each the API's.
type CatalogKeyRow struct {
	Key, Material, Reason string
	Outcome               Label
	Items                 int32
}

// CatalogMapping is the report of a mapping of a company's item keys
// onto the material master (mapCatalogItemMaterials): the API's counts
// of items and its keys.
type CatalogMapping struct {
	Company, Back                   string
	Mapped, NoMaterial, NotMappable int32
	Keys                            []CatalogKeyRow
}

// CatalogMapped is the report's page, on the document template.
func CatalogMapped(s Shell, mp CatalogMapping) templ.Component {
	return Screen(s, catalogMappedPage(mp))
}

// catalogMappedPage fills the report.
func catalogMappedPage(mp CatalogMapping) ds.DocumentPage {
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CatalogTitle), Href: mp.Back}, {Label: ds.M(i18n.CatalogMapTitle)}},
		Title: ds.M(i18n.CatalogMapTitle), Sub: ds.M(i18n.CatalogMapLead),
		Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.InvoiceCompany), Value: party(mp.Company)},
			{Label: ds.M(i18n.CatalogMapMappedItems), Value: number(mp.Mapped)}, {Label: ds.M(i18n.CatalogMapNoMaterialItems), Value: number(mp.NoMaterial)},
			{Label: ds.M(i18n.CatalogMapNotMappableItems), Value: number(mp.NotMappable)}}},
		Actions: ds.Button{Label: ds.M(i18n.CatalogBack), Href: mp.Back}}
	t := ds.Table{Caption: ds.M(i18n.CatalogMapKeys), Density: "compact",
		Columns: columns([]i18n.Key{i18n.CatalogKey, i18n.CatalogMapOutcome, i18n.CatalogMaterial, i18n.CatalogMapReason, i18n.CatalogMapItems}, i18n.CatalogMapItems),
		Empty:   ds.Empty{Title: ds.M(i18n.CatalogMapNone)}}
	for _, k := range mp.Keys {
		tone := cmp.Or(catalogMapTones[k.Outcome.Key], ds.Neutral)
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(k.Key), labelTag(k.Outcome, tone), codeOrNone(k.Material), ds.Excerpt(k.Reason),
			number(k.Items)}})
	}
	return ds.DocumentPage{Header: header, Notice: ds.Message{ID: "catalog-mapped", Tone: ds.Success, Title: ds.M(i18n.CatalogMapDone)},
		Body: ds.Card{Title: ds.M(i18n.CatalogMapKeys), Body: t}}
}
