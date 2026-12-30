package web

import (
	"net/url"
	"slices"

	"github.com/go-faster/jx"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// What an agent read, as a person finds it: a session's page names the
// reads the workspace has a page for in its words and links that page with
// what the call asked for, so a person checks an answer against its
// sources (ADR-0086 As built, the try-out's journey 3). The page shows the
// records as they are now, which the session's page says.

// agentAdminRead is a read as a session's page gives it: its words, the
// permission its page asks for, and the page for the call's input, ""
// when the input names nothing the page could show.
type agentAdminRead struct {
	label i18n.Key
	needs string
	page  func(in agentAdminAsked) string
}

// agentAdminAsked is a tool call's input, with the customers the session
// recommended on.
type agentAdminAsked struct {
	input     gen.AgentToolCallInput
	customers []uuid.UUID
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
		return ui.CollectionsFor(url.Values{ui.FieldCompany: {in.id("legal_entity_id")}, ui.FieldKeyDate: {in.text("key_date")}})
	}},
	"getReceivablesAging": {i18n.ReceivableAgingTitle, permReadReceivables, func(in agentAdminAsked) string {
		return ui.ReceivablesAgingFor(url.Values{ui.FieldCompany: {in.id("legal_entity_id")}, ui.FieldKeyDate: {in.text("key_date")}})
	}},
	"listOpenItems": {i18n.ReceivableStatementTitle, permReadReceivables, func(in agentAdminAsked) string {
		if c := in.customer("partner_id"); c != "" {
			return ui.ReceivablesStatementFor(c, in.id("legal_entity_id"))
		}
		return ""
	}},
	"listDunningRuns": {i18n.CollectionDunningTitle, permReadDunning, func(in agentAdminAsked) string {
		return ui.DunningFor(url.Values{ui.FieldCompany: {in.id("legal_entity_id")}})
	}},
	"listDunningNotices": {i18n.CollectionRunTitle, permReadDunning, func(in agentAdminAsked) string {
		return agentAdminPageOf(ui.DunningRunPath, in.id("id"))
	}},
	"listIncomingPayments": {i18n.ArReceiptTitle, permReadReceivables, func(in agentAdminAsked) string {
		return ui.ArReceiptsFor(url.Values{ui.FieldCompany: {in.id("legal_entity_id")}})
	}},
	"listCustomerInvoices": {i18n.ArInvoiceNav, permReadReceivables, func(in agentAdminAsked) string {
		return ui.ArInvoicesFor(url.Values{ui.FieldCompany: {in.id("legal_entity_id")}, ui.FieldArInvoiceCustomer: {in.id("customer_id")}})
	}},
	"listDisputeCases": {i18n.CollectionDisputesTitle, permReadDisputes, func(in agentAdminAsked) string {
		return ui.DisputesFor(url.Values{ui.FieldCompany: {in.id("legal_entity_id")}})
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
	path := read.page(agentAdminAsked{input: c.Input, customers: customers})
	if path == "" {
		return nil
	}
	return &ui.AgentAdminSource{Label: read.label, Path: path}
}
