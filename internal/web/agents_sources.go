package web

import (
	"net/url"
	"slices"
	"time"

	"github.com/go-faster/jx"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// What an agent read, as a person finds it: a session's page names the
// reads the workspace has a page for in its words and links that page with
// what the call asked for, so a person checks an answer against its
// sources (ADR-0086 As built, the try-out's journey 3). The page takes the
// company, date, customer and status of the call where it has such a filter;
// it shows the records as they are now and may show more than the agent
// read, which the session's page says.

// agentAdminRead is a read as a session's page gives it: its words, the
// permission its page asks for, and the page for the call's input, ""
// when the input names nothing the page could show.
type agentAdminRead struct {
	label i18n.Key
	needs string
	page  func(in agentAdminAsked) string
}

// agentAdminAsked is a tool call's input and when it was made, with the
// customers the session recommended on.
type agentAdminAsked struct {
	input     gen.AgentToolCallInput
	at        time.Time
	customers []uuid.UUID
}

// query is the input's company beside the filters named: per filter of the
// page, the input's field.
func (in agentAdminAsked) query(filters map[string]string) url.Values {
	q := url.Values{ui.FieldCompany: {in.id("legal_entity_id")}}
	for filter, field := range filters {
		q.Set(filter, in.text(field))
	}
	return q
}

// statement is the customer's account statement the open items read are
// on, from the start of the year before the call's: the statement's own
// year to date leaves an item of December out in January.
func (in agentAdminAsked) statement(customer string) string {
	from := time.Date(in.at.Year()-1, time.January, 1, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
	return ui.ReceivablesStatementFor(customer, in.id("legal_entity_id")) + "&" + url.Values{ui.FieldFrom: {from}}.Encode()
}

// text is a text field of the input, "" when absent or no text.
func (in agentAdminAsked) text(name string) string {
	s, err := jx.DecodeBytes(in.input[name]).Str()
	if err != nil {
		return "" // absent or no text: the page is opened without it
	}
	return s
}

// id is an id of the input, "" when it is none: the input is what a model
// wrote.
func (in agentAdminAsked) id(name string) string {
	id, err := uuid.Parse(in.text(name))
	if err != nil {
		return ""
	}
	return id.String()
}

// customer is an id of the input that is one of the session's customers;
// a partner it says nothing of may be a supplier, whom a customer's page
// does not show.
func (in agentAdminAsked) customer(name string) string {
	id := in.id(name)
	if !slices.ContainsFunc(in.customers, func(c uuid.UUID) bool { return c.String() == id }) {
		return ""
	}
	return id
}

// agentAdminReads are the reads with a page in the workspace, by their
// operation: the collections agent's, the first agent a person asks and
// follows to its sources.
var agentAdminReads = map[string]agentAdminRead{
	"getCollectionWorklist": {i18n.CollectionTitle, permReadWorklist, func(in agentAdminAsked) string {
		return ui.CollectionsFor(in.query(map[string]string{ui.FieldKeyDate: "key_date"}))
	}},
	"getReceivablesAging": {i18n.ReceivableAgingTitle, permReadReceivables, func(in agentAdminAsked) string {
		return ui.ReceivablesAgingFor(in.query(map[string]string{ui.FieldKeyDate: "key_date"}))
	}},
	"listOpenItems": {i18n.ReceivableStatementTitle, permReadReceivables, func(in agentAdminAsked) string {
		if c := in.customer("partner_id"); c != "" {
			return in.statement(c)
		}
		return ""
	}},
	"listDunningRuns": {i18n.CollectionDunningTitle, permReadDunning, func(in agentAdminAsked) string {
		return ui.DunningFor(in.query(map[string]string{ui.FieldStatus: "status"}))
	}},
	"listDunningNotices": {i18n.CollectionRunTitle, permReadDunning, func(in agentAdminAsked) string {
		return agentAdminPageOf(ui.DunningRunPath, in.id("id"))
	}},
	"listIncomingPayments": {i18n.ArReceiptTitle, permReadReceivables, func(in agentAdminAsked) string {
		return ui.ArReceiptsFor(in.query(nil))
	}},
	"listCustomerInvoices": {i18n.ArInvoiceNav, permReadReceivables, func(in agentAdminAsked) string {
		q := in.query(map[string]string{ui.FieldStatus: "status", ui.FieldArInvoiceKind: "kind"})
		q.Set(ui.FieldArInvoiceCustomer, in.id("customer_id"))
		return ui.ArInvoicesFor(q)
	}},
	"listDisputeCases": {i18n.CollectionDisputesTitle, permReadDisputes, func(in agentAdminAsked) string {
		return ui.DisputesFor(in.query(map[string]string{ui.FieldStatus: "status"}))
	}},
	"getDisputeCase": {i18n.CollectionCaseTitle, permReadDisputes, func(in agentAdminAsked) string {
		return agentAdminPageOf(ui.DisputePath, in.id("id"))
	}},
	"getBusinessPartner": {i18n.ReceivableCustomer, permReadSuppliers, func(in agentAdminAsked) string {
		return agentAdminPageOf(ui.CustomerPath, in.customer("id"))
	}},
}

// agentAdminPageOf is the page of the id, "" without one.
func agentAdminPageOf(page func(string) string, id string) string {
	if id == "" {
		return ""
	}
	return page(id)
}

// agentAdminCustomers are the customers the session recommended on.
func agentAdminCustomers(recs []gen.Recommendation) []uuid.UUID {
	var out []uuid.UUID
	for _, rc := range recs {
		if rc.ObjectType == "business_partner" && !slices.Contains(agentAdminSupplierKinds, rc.Kind) {
			out = append(out, rc.ObjectID)
		}
	}
	return out
}

// agentAdminSource is the page showing what a call read, nil for a call
// that failed or wrote, a read the workspace has no page for, and one the
// person may not open.
func agentAdminSource(m me, c gen.AgentToolCall, customers []uuid.UUID) *ui.AgentAdminSource {
	read, known := agentAdminReads[c.Tool]
	if !known || c.IsError || !m.may(read.needs) {
		return nil
	}
	path := read.page(agentAdminAsked{input: c.Input, at: c.CalledAt, customers: customers})
	if path == "" {
		return nil
	}
	return &ui.AgentAdminSource{Label: read.label, Path: path}
}
