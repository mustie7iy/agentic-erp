package web

import (
	"cmp"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The purchasing catalog (lane scrpur; ADR-0071 §2, ADR-0052 §2,
// ADR-0085): a company's catalog items as a list searched by text
// (listCatalogItems), an item with its prices over time (getCatalogItem),
// a new price from a day on (addCatalogItemPrice) and its retirement
// (retireCatalogItem), both at the item's version; the form that loads a
// new item (createCatalogItem) and the mapping of a company's item keys
// onto the material master (mapCatalogItemMaterials) are in
// catalog_form.go. Every price shown is the API's; the workspace
// computes none.

// catalogRoutes routes the catalog's pages; scrpur.go lists it.
func (s *Server) catalogRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.CatalogPath, s.signedIn(s.catalogList))
	route("GET "+ui.NewCatalogItemPath, s.signedIn(s.newCatalogItem))
	route("POST "+ui.NewCatalogItemPath, s.signedIn(s.csrf(s.createCatalogItem)))
	route("POST "+ui.CatalogMapPath, s.signedIn(s.csrf(s.mapCatalog)))
	route("GET "+ui.CatalogPath+"/{id}", s.signedIn(s.catalogItem))
	route("POST "+ui.CatalogPath+"/{id}/"+ui.CatalogPrices, s.signedIn(s.csrf(s.addCatalogPrice)))
	route("POST "+ui.CatalogPath+"/{id}/"+ui.CatalogRetire, s.signedIn(s.csrf(s.retireCatalogItem)))
}

// The catalog's permissions, each an operation's x-permission.
const (
	permReadCatalog   = "procurement.catalog.read"
	permManageCatalog = "procurement.catalog.manage"
)

// The catalog's reads, a page's at most six (ADR-0052 §10).
var (
	opCatalogList = []Operation{opMe, opCompanies, {ID: "listCatalogItems", HiddenBy: permReadCatalog}}
	opCatalogItem = []Operation{opMe, opCompanies, {ID: "getCatalogItem", HiddenBy: permReadCatalog}}
	opCatalogForm = []Operation{opMe, opCompanies, opPickList} // the units and the currencies listed, the supplier picked
)

// catalogScreens are the operations each of the catalog's routes calls.
var catalogScreens = map[string][]Operation{
	"GET /purchasing/catalog":      opCatalogList,
	"GET /purchasing/catalog/new":  opCatalogForm,
	"GET /purchasing/catalog/{id}": opCatalogItem,
	"POST /purchasing/catalog/new": append([]Operation{{ID: "createCatalogItem", HiddenBy: permManageCatalog}, {ID: "listBusinessPartners", Lookup: true}},
		opCatalogForm...),
	"POST /purchasing/catalog/map-materials": append([]Operation{{ID: "mapCatalogItemMaterials", HiddenBy: permManageCatalog}}, opCatalogList...),
	"POST /purchasing/catalog/{id}/prices":   append([]Operation{{ID: "addCatalogItemPrice", HiddenBy: permManageCatalog}}, opCatalogItem...),
	"POST /purchasing/catalog/{id}/retire":   append([]Operation{{ID: "retireCatalogItem", HiddenBy: permManageCatalog}}, opCatalogItem...),
}

// The catalog's statuses the contract names, its list's tabs (the active
// items first, as the API lists them when no status is asked), a page's
// size, the most characters of a search and what a page says was done.
var (
	catalogStatuses = map[string]i18n.Key{"active": i18n.CatalogStatusActive, "retired": i18n.CatalogStatusRetired}
	catalogTabs     = []string{"", "retired"}
	catalogDone     = map[string]i18n.Key{"created": i18n.CatalogDoneCreated, ui.CatalogPrices: i18n.CatalogDonePriced, ui.CatalogRetire: i18n.CatalogDoneRetired}
)

const (
	catalogPageSize = 25
	maxCatalogText  = 100
)

// catalogItemPath is a catalog item's page.
func catalogItemPath(id uuid.UUID) string { return ui.CatalogItemPath(id.String()) }

// catalogList is a company's catalog: the company the address names,
// else the default (defaultCompanyIn), since the API lists one company's
// items; its active or its retired items, searched by a text.
func (s *Server) catalogList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showCatalogList(w, r, p, m, http.StatusOK, nil)
}

// showCatalogList renders the list with status and, after a mapping the
// API refused, why.
func (s *Server) showCatalogList(w http.ResponseWriter, r *http.Request, p *person, m me, status int, refused *ui.Refusal) {
	ctx, q := r.Context(), r.URL.Query()
	l := ui.CatalogList{Status: q.Get(ui.FieldStatus), Text: strings.TrimSpace(q.Get(ui.FieldCatalogText)),
		Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany)), MapRefusal: refused}
	l.Company = defaultCompanyIn(q, recentCompany(r), l.Companies)
	for _, st := range catalogTabs {
		l.Tabs = append(l.Tabs, ui.StatusTab{Label: catalogStatuses[cmp.Or(st, "active")], Path: ui.CatalogFor(with(q, ui.FieldStatus, st)), Current: l.Status == st})
	}
	company, err := uuid.Parse(l.Company)
	switch {
	case l.Company == "":
		l.NoCompany = true
	case err != nil || len([]rune(l.Text)) > maxCatalogText:
		l.Invalid, status = true, http.StatusBadRequest
	default:
		if m.may(permManageCatalog) {
			l.New = ui.NewCatalogItemPath + "?" + ui.FieldCompany + "=" + l.Company
			l.Map = &ui.CatalogMapForm{Action: ui.CatalogMapPath, CSRF: p.CSRF, Key: uuid.NewString(), Company: l.Company}
		}
		params := gen.ListCatalogItemsParams{LegalEntityID: company, PageSize: gen.NewOptInt32(catalogPageSize)}
		params.Status, params.Text, params.PageToken = optional(l.Status), optional(l.Text), optional(q.Get(ui.FieldPage))
		res, err := s.API.ListCatalogItems(ctx, params)
		page, ok := readList[gen.CatalogItemPage](s, w, r, p, m, "listCatalogItems", res, err, i18n.CatalogRefusedTitle, &l.Refusal, &status)
		if !ok {
			return
		}
		if page != nil {
			l.Rows, l.More = catalogRows(page.Items), nextList(ui.CatalogFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.Catalog(s.page(i18n.CatalogTitle, ui.CatalogPath, p, m), l))
}

// catalogRows are a page of catalog items as the API answers them.
func catalogRows(items []gen.CatalogItem) []ui.CatalogRow {
	out := make([]ui.CatalogRow, 0, len(items))
	for _, it := range items {
		out = append(out, ui.CatalogRow{Path: catalogItemPath(it.ID), Key: it.ItemKey, Description: it.Description,
			Supplier: joined(it.SupplierNumber, it.SupplierName), Unit: it.Unit, Price: moneyOf(it.UnitPrice), Per: it.PriceUnit,
			Contract: it.ContractNumber.Or(""), Material: it.MaterialID.Set, Status: labelOf(catalogStatuses, it.Status)})
	}
	return out
}

// priceTyped is a new price as typed, with what is wrong with it.
type priceTyped struct {
	from, amount       string
	fromErr, amountErr i18n.Key
}

// catalogItem is a catalog item's page.
func (s *Server) catalogItem(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showCatalogItem(w, r, p, m, id, http.StatusOK, priceTyped{}, nil)
}

// showCatalogItem reads the item and renders its page with status: its
// prices over time as the API holds them and, on an active item for a
// person who may manage the catalog, the form of a new price (holding
// what was typed) and its retirement, both at the version read.
func (s *Server) showCatalogItem(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t priceTyped, refused *ui.Refusal) {
	ctx := r.Context()
	res, err := s.API.GetCatalogItem(ctx, gen.GetCatalogItemParams{ID: id})
	got, ok := res.(*gen.GetCatalogItemOKHeaders)
	if !ok {
		s.unreadIn(w, r, p, m, i18n.CatalogProblems, docRead{op: "getCatalogItem", list: ui.CatalogPath, title: i18n.CatalogItemTitle,
			heading: i18n.CatalogItemRefusedTitle, back: i18n.CatalogBack}, res, err)
		return
	}
	it, tag := got.Response, got.ETag.Or(etag.Format(got.Response.Version))
	ip := ui.CatalogItemPage{Key: it.ItemKey, Description: it.Description, Status: labelOf(catalogStatuses, it.Status),
		Company: s.companies(ctx, m)[it.LegalEntityID], Supplier: joined(it.SupplierNumber, it.SupplierName), Unit: it.Unit, Price: moneyOf(it.UnitPrice),
		Per: it.PriceUnit, PriceDate: it.PriceDate, Contract: it.ContractNumber.Or(""), ContractItem: it.ContractItemNo.Or(0), Material: it.MaterialID.Set,
		Back: ui.CatalogPath + "?" + ui.FieldCompany + "=" + it.LegalEntityID.String(), Done: catalogDone[r.URL.Query().Get("done")], Refusal: refused}
	if m.may(permReadSuppliers) {
		ip.SupplierPath = ui.SuppliersPath + "/" + it.SupplierID.String()
	}
	if c, ok := it.ContractID.Get(); ok && m.may(permReadContracts) {
		ip.ContractPath = contractPath(c)
	}
	for _, pr := range it.Prices {
		ip.Prices = append(ip.Prices, ui.CatalogPriceRow{From: optionalDay(pr.ValidFrom), To: optionalDay(pr.ValidTo), Price: moneyOf(pr.UnitPrice)})
	}
	if it.Status == "active" && m.may(permManageCatalog) {
		ip.AddPrice = &ui.CatalogPriceForm{Action: catalogItemPath(id) + "/" + ui.CatalogPrices, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString(),
			From: t.from, Amount: t.amount, Currency: it.UnitPrice.Currency, FromError: t.fromErr, AmountError: t.amountErr}
		ip.Retire = &ui.CatalogAction{Action: catalogItemPath(id) + "/" + ui.CatalogRetire, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	}
	s.render(w, r, status, ui.CatalogItem(s.page(i18n.CatalogItemTitle, ui.CatalogPath, p, m), ip))
}

// catalogWrite opens a write on an item's page: the item's id, the
// version and key the form carries and who is asking. ok is false when
// the answer is already written.
func (s *Server) catalogWrite(w http.ResponseWriter, r *http.Request, p *person) (id uuid.UUID, ifMatch, key string, m me, ok bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return id, "", "", m, false
	}
	if ifMatch, key, ok = s.formFields(w, r, catalogItemPath(id), i18n.CatalogBackItem); !ok {
		return id, "", "", m, false
	}
	m, ok = s.whoami(w, r, p)
	return id, ifMatch, key, m, ok
}

// addCatalogPrice gives the item the price typed from the day typed on
// (addCatalogItemPrice), in the item's currency, which the form carries
// from the item's read: done, the item's page says so and shows it among
// its prices; a day or an amount that is none is said beside its field,
// sending nothing; refused, the page says why and keeps what was typed.
func (s *Server) addCatalogPrice(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.catalogWrite(w, r, p)
	if !ok {
		return
	}
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	t := priceTyped{from: strings.TrimSpace(r.PostForm.Get(ui.FieldValidFrom)), amount: strings.TrimSpace(r.PostForm.Get(ui.FieldItemPrice))}
	body := gen.CatalogItemPriceCreate{UnitPrice: gen.Money{Currency: r.PostForm.Get(ui.FieldCurrency)}}
	body.ValidFrom, t.fromErr = requiredDate(t.from)
	body.UnitPrice.Amount, t.amountErr = amountTyped(loc, t.amount)
	if t.fromErr != "" || t.amountErr != "" {
		s.showCatalogItem(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.AddCatalogItemPrice(r.Context(), &body, gen.AddCatalogItemPriceParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.AddCatalogItemPriceCreatedHeaders); ok {
		http.Redirect(w, r, catalogItemPath(id)+"?done="+ui.CatalogPrices, http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "addCatalogItemPrice", res, err); show {
		s.showCatalogItem(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.CatalogProblems, i18n.CatalogPriceRefusedTitle, prob, m))
	}
}

// retireCatalogItem takes the item out of the catalog
// (retireCatalogItem) at the version read: done, its page says so;
// refused, it says why.
func (s *Server) retireCatalogItem(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.catalogWrite(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.RetireCatalogItem(r.Context(), gen.RetireCatalogItemParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.AddCatalogItemPriceCreatedHeaders); ok {
		http.Redirect(w, r, catalogItemPath(id)+"?done="+ui.CatalogRetire, http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "retireCatalogItem", res, err); show {
		s.showCatalogItem(w, r, p, m, id, int(prob.Status), priceTyped{}, explainIn(i18n.CatalogProblems, i18n.CatalogRetireRefusedTitle, prob, m))
	}
}
