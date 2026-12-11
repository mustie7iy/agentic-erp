package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A customer's account statement (getCustomerAccountStatement, T75p): its
// balances per document currency over a period and the period's lines, a
// page at a time; with getCurrentPrincipal, listLegalEntities, the
// company's day and the customer looked up by the number typed
// (listBusinessPartners; a link names the customer by its id, and is not
// looked up), five calls.

// statementQuery is what the statement is of: the company, the customer
// and the period.
type statementQuery struct {
	company, customer uuid.UUID
	from, to          gen.OptDate
}

// values are the query as the statement's address names it, the customer by
// its id: its next page is of the same customer and period.
func (sq statementQuery) values() url.Values {
	return url.Values{ui.FieldCompany: {sq.company.String()}, ui.ReceivablesCustomer: {sq.customer.String()},
		ui.FieldFrom: {sq.from.Value.Format(time.DateOnly)}, ui.FieldTo: {sq.to.Value.Format(time.DateOnly)}}
}

// The kinds of a statement's line the catalog names.
var statementKinds = map[string]i18n.Key{"item": i18n.ReceivableKindItem, "clearing": i18n.ReceivableKindClearing}

// customerStatement is the statement of the customer the address names in
// the company (the first until chosen) over the period (the year to the
// company's today until chosen), a page of its lines.
func (s *Server) customerStatement(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	sp := ui.ReceivableStatementPage{}
	sq, valid := s.receivableStatementQuery(ctx, m, q, &sp.Filters)
	f := &sp.Filters
	status := http.StatusOK
	switch {
	case !valid:
		sp.Invalid, status = true, http.StatusBadRequest
	case sq.company == uuid.Nil:
		sp.NoCompany = true
	case f.Customer == "":
		sp.NoCustomer = true
	case f.CustomerError != "" || f.FromError != "" || f.ToError != "":
		status = http.StatusUnprocessableEntity
	default:
		params := gen.GetCustomerAccountStatementParams{LegalEntityID: sq.company, CustomerID: sq.customer, From: sq.from.Value, To: sq.to.Value,
			PageSize: gen.NewOptInt32(receivablePageSize)}
		if token := q.Get(ui.FieldPage); token != "" {
			params.PageToken = gen.NewOptString(token)
		}
		res, err := s.API.GetCustomerAccountStatement(ctx, params)
		st, isStatement := res.(*gen.CustomerAccountStatement)
		if !isStatement {
			refused, code, show := s.receivableRefusal(w, r, p, m, "getCustomerAccountStatement", i18n.ReceivableStatementRefused, res, err)
			if !show {
				return
			}
			sp.Refusal, status = refused, code
			break
		}
		sp.Statement = receivableStatementOf(*st, m)
		if m.may(permReadSuppliers) {
			f.Customer = st.CustomerNumber // the box shows the number, which the person may look up again
		}
		sp.More = nextList(ui.ReceivablesStatementWith, sq.values(), st.NextPageToken)
	}
	s.render(w, r, status, ui.ReceivablesStatement(s.page(i18n.ReceivableStatementTitle, ui.ReceivablesStatementPath, p, m), sp))
}

// receivableStatementQuery reads the statement's query into the page's
// filters: the companies to choose from, the customer by its id or looked
// up by the number typed, and the period, to the company's today and from
// the first of that year until chosen. valid is false when the company is
// no id; a customer or a date that is wrong is its field's error. Without a
// company to show, the query's company is uuid.Nil.
func (s *Server) receivableStatementQuery(ctx context.Context, m me, q url.Values, f *ui.ReceivableStatementFilters) (statementQuery, bool) {
	*f = ui.ReceivableStatementFilters{Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany)),
		Customer: strings.TrimSpace(q.Get(ui.ReceivablesCustomer)), From: q.Get(ui.FieldFrom), To: q.Get(ui.FieldTo)}
	var sq statementQuery
	asked := askedOrFirst(q.Get(ui.FieldCompany), f.Companies)
	if asked == "" {
		return sq, true
	}
	id, err := uuid.Parse(asked)
	if err != nil {
		return sq, false
	}
	sq.company = id
	if f.To == "" {
		f.To = s.today(ctx, m, asked)
	}
	sq.to, f.ToError = requiredDay(f.To)
	if f.From == "" && f.ToError == "" {
		f.From = time.Date(sq.to.Value.Year(), time.January, 1, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
	}
	sq.from, f.FromError = requiredDay(f.From)
	switch customer, err := uuid.Parse(f.Customer); {
	case f.Customer == "":
	case err == nil:
		sq.customer = customer
	case m.may(permReadSuppliers):
		sq.customer, f.CustomerError = s.customerOf(ctx, f.Customer)
	default:
		// A number typed by a person who may not look customers up: said,
		// rather than looked up with a permission they lack.
		f.CustomerError = i18n.EntryLookupRefused
	}
	return sq, true
}

// customerOf is the customer a number names (listBusinessPartners), or why
// there is none: not known, the lookup refused (a permission the person
// lacks) or failed (logged by operation, status and code).
func (s *Server) customerOf(ctx context.Context, number string) (uuid.UUID, i18n.Key) {
	res, err := s.API.ListBusinessPartners(ctx, gen.ListBusinessPartnersParams{Number: gen.NewOptString(number), Role: gen.NewOptString("customer")})
	page, ok := res.(*gen.BusinessPartnerPage)
	switch {
	case ok && len(page.Items) > 0:
		return page.Items[0].ID, ""
	case ok:
		return uuid.Nil, i18n.ReceivableCustomerUnknown
	}
	prob, isProblem := problemOf(res)
	if isProblem && prob.Status == http.StatusForbidden {
		return uuid.Nil, i18n.EntryLookupRefused
	}
	// The operation, the status and the code alone: neither the answer nor
	// the error, whose address holds the number looked up.
	s.Log.WarnContext(ctx, "web: a statement's customer could not be looked up", "operation", "listBusinessPartners", "status", prob.Status,
		"code", prob.Code, "reached", err == nil)
	return uuid.Nil, i18n.ReceivableCustomerUnread
}

// receivableStatementOf is the statement as the page shows it: the customer
// linked to its page and each line to its entry when the person may read
// them.
func receivableStatementOf(st gen.CustomerAccountStatement, m me) *ui.ReceivableStatement {
	out := &ui.ReceivableStatement{CompanyCode: st.CompanyCode, CompanyName: st.CompanyName, Currency: st.Currency, CustomerNumber: st.CustomerNumber,
		CustomerName: st.CustomerName, From: st.From, To: st.To}
	if m.may(permReadSuppliers) {
		out.CustomerPage = ui.CustomerPath(st.CustomerID.String())
	}
	for _, b := range st.Balances {
		out.Balances = append(out.Balances, ui.ReceivableBalance{Currency: b.Currency, Opening: moneyOf(b.Opening), OpeningLC: moneyOf(b.OpeningLc),
			Debits: moneyOf(b.Debits), DebitsLC: moneyOf(b.DebitsLc), Credits: moneyOf(b.Credits), CreditsLC: moneyOf(b.CreditsLc),
			Closing: moneyOf(b.Closing), ClosingLC: moneyOf(b.ClosingLc), Lines: b.LineCount})
	}
	entries := m.may(permReadEntries)
	for _, l := range st.Items {
		line := ui.ReceivableLine{Kind: labelOf(statementKinds, l.Kind), Item: l.Kind == "item", Posting: l.PostingDate, Type: l.DocumentType,
			Number: l.JournalEntryNumber, Reference: l.Reference.Or(""), SpecialGL: l.SpecialGl.Or(""), Amount: moneyOf(l.Amount),
			AmountLC: moneyOf(l.AmountLc), Open: l.Open, ClearingNumber: l.ClearingJournalEntryNumber.Or("")}
		if d, ok := l.NetDueDate.Get(); ok {
			line.Due = &d
		}
		if d, ok := l.ClearedOn.Get(); ok {
			line.ClearedOn = &d
		}
		if entries {
			line.Entry = entryPath(l.JournalEntryID)
			if id, ok := l.ClearingJournalEntryID.Get(); ok {
				line.ClearingEntry = entryPath(id)
			}
		}
		out.Lines = append(out.Lines, line)
	}
	return out
}
