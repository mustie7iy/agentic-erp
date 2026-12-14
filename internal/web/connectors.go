package web

import (
	"net/http"
	"regexp"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Connectors (list by kind, new by kind, page, edit, enable, disable) and
// their WMS, TMS and GTS messages (batch 123, lane connectors; ADR-0017,
// ADR-0082, ADR-0085). A connector takes a secret_ref, a reference to the
// tenant's secret store, never a secret's value: no page asks for, shows
// or keeps a credential, and the reference the API refuses is not drawn
// again. Its names begin with Conn: connectorJSON and ui.Connector (the
// e-invoice form's) exist. This file is the lane's routes, its inventory
// and the connectors' list; a connector's page and its actions are in
// connectors_page.go, its forms in connectors_form.go, its settings as
// the forms type them in connectors_settings.go and the messages in
// connectors_messages.go. routes.go and operations.go already call both
// and need no further change.

// connectorRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) connectorRoutes(route func(string, http.HandlerFunc)) {
	connector := ui.ConnectorsPath + "/{id}"
	route("GET "+ui.ConnectorsPath, s.signedIn(s.connList))
	route("GET "+ui.NewConnectorPath, s.signedIn(s.connNew))
	route("POST "+ui.NewConnectorPath, s.signedIn(s.csrf(s.connCreate)))
	route("GET "+connector, s.signedIn(s.connDoc))
	route("GET "+connector+"/"+ui.ConnEdit, s.signedIn(s.connEdit))
	route("POST "+connector+"/"+ui.ConnEdit, s.signedIn(s.csrf(s.connUpdate)))
	route("POST "+connector+"/"+ui.ConnEnable, s.signedIn(s.csrf(s.connEnable)))
	route("POST "+connector+"/"+ui.ConnDisable, s.signedIn(s.csrf(s.connDisable)))
	route("GET "+ui.IntegrationMessagesPath, s.signedIn(s.connMessages))
}

// permConnManage is the x-permission of every connector's write: create,
// change, enable and disable (permReadConnectors, arinvoices.go, reads).
// The forms are refused and the actions hidden without it (advisory,
// ADR-0052 §7; the API decides). No write is x-agent: false.
const permConnManage = "integration.connector.manage"

// connScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. A connector's
// page and form read the connector; its actions draw the page again when
// refused, its form's send draws the form with the connector read. The
// messages' page reads the tab's kind's messages and that kind's
// connectors to filter by.
var connScreens = func() map[string][]Operation {
	write := func(id string) Operation { return Operation{ID: id, HiddenBy: permConnManage} }
	page := []Operation{opMe, {ID: "getConnector", HiddenBy: permReadConnectors}}
	connector := ui.ConnectorsPath + "/{id}/"
	return map[string][]Operation{
		"GET " + ui.ConnectorsPath:           {opMe, {ID: "listConnectors", HiddenBy: permReadConnectors}},
		"GET " + ui.NewConnectorPath:         {opMe},
		"POST " + ui.NewConnectorPath:        {write("createConnector"), opMe},
		"GET " + ui.ConnectorsPath + "/{id}": page,
		"GET " + connector + ui.ConnEdit:     page,
		"POST " + connector + ui.ConnEdit:    append([]Operation{write("updateConnector")}, page...),
		"POST " + connector + ui.ConnEnable:  append([]Operation{write("enableConnector")}, page...),
		"POST " + connector + ui.ConnDisable: append([]Operation{write("disableConnector")}, page...),
		"GET " + ui.IntegrationMessagesPath: {opMe, {ID: "listWMSMessages", HiddenBy: permReadConnectors},
			{ID: "listTMSMessages", HiddenBy: permReadConnectors}, {ID: "listGTSMessages", HiddenBy: permReadConnectors},
			{ID: "listConnectors", HiddenBy: permReadConnectors}},
	}
}()

// connPageSize is how many connectors or messages a list page shows.
const connPageSize = 25

// connKindOrder are the connector kinds the contract names (an open
// enumeration), in its order, and connKinds their words.
var (
	connKindOrder = []string{"sap_odata", "sap_file", "bank_sftp", "bank_ebics", "edi_as2", "email", "tax_engine", "ticketing", "treasury_export",
		"einvoice_provider", ui.ConnKindWMS, ui.ConnKindTMS, ui.ConnKindGTS}
	connKinds = map[string]i18n.Key{"sap_odata": i18n.ConnKindSapOData, "sap_file": i18n.ConnKindSapFile, "bank_sftp": i18n.ConnKindBankSftp,
		"bank_ebics": i18n.ConnKindBankEbics, "edi_as2": i18n.ConnKindEdiAs2, "email": i18n.ConnKindEmail, "tax_engine": i18n.ConnKindTaxEngine,
		"ticketing": i18n.ConnKindTicketing, "treasury_export": i18n.ConnKindTreasury, "einvoice_provider": i18n.ConnKindEInvoice,
		ui.ConnKindWMS: i18n.ConnKindWMS, ui.ConnKindTMS: i18n.ConnKindTMS, ui.ConnKindGTS: i18n.ConnKindGTS}
	connStatuses = map[string]i18n.Key{"active": i18n.ConnStatusActive, "disabled": i18n.ConnStatusDisabled}
)

// connKindWord is what a kind may be in an address: the contract's
// kinds' form, so a kind added later is asked for as it is.
var connKindWord = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

// connKindOptions are the kinds to choose from, in the contract's order,
// the chosen one also when the contract does not name it.
func connKindOptions(chosen string) []ui.LabelOption {
	out := make([]ui.LabelOption, 0, len(connKindOrder)+1)
	for _, k := range connKindOrder {
		out = append(out, ui.LabelOption{Value: k, Label: labelOf(connKinds, k), Selected: k == chosen})
	}
	if _, known := connKinds[chosen]; chosen != "" && !known {
		out = append(out, ui.LabelOption{Value: chosen, Label: labelOf(connKinds, chosen), Selected: true})
	}
	return out
}

// connPath is a connector's page.
func connPath(id uuid.UUID) string { return ui.ConnectorPath(id.String()) }

// connList is the connectors' list: those of a kind, every one when the
// address names none, by name.
func (s *Server) connList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	kind := q.Get(ui.FieldConnKind)
	l := ui.ConnList{Kind: kind, Kinds: connKindOptions(kind)}
	if m.may(permConnManage) {
		l.New = ui.NewConnectorPath
	}
	status := http.StatusOK
	res, err := s.API.ListConnectors(r.Context(), gen.ListConnectorsParams{Kind: optional(kind), PageSize: gen.NewOptInt32(connPageSize),
		PageToken: optional(q.Get(ui.FieldPage)), OrderBy: gen.NewOptString("name")})
	if page, ok := res.(*gen.ConnectorPage); ok {
		for _, c := range page.Items {
			l.Rows = append(l.Rows, ui.ConnRow{Path: connPath(c.ID), Name: c.Name, Kind: labelOf(connKinds, c.Kind), Status: labelOf(connStatuses, c.Status),
				State: c.Status, Updated: c.UpdatedAt})
		}
		l.More = nextList(ui.ConnectorsFor, q, page.NextPageToken)
	} else {
		prob, show := s.refusal(w, r, p, "listConnectors", res, err)
		if !show {
			return
		}
		l.Refusal, status = explainIn(i18n.ConnProblems, i18n.ConnRefused, prob, m), int(prob.Status)
	}
	s.render(w, r, status, ui.ConnectorList(s.page(i18n.ConnTitle, ui.ConnectorsPath, p, m), l))
}
