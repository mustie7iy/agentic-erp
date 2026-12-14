package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Connectors and their integration messages (batch 123, lane connectors;
// ADR-0017, ADR-0085): the lane's views, each a Go function that fills a
// ds page template inside Screen (README.md). The texts are the i18n keys
// that begin with Conn, its names too (Connector and Connectors are the
// e-invoice form's). The messages are top level (/integration-messages):
// /connectors/messages would meet /connectors/{id}/edit. A connector
// names its credentials by a reference to the tenant's vault, never by
// their value: no page shows, asks for or keeps a secret.

// ConnectorsPath is the connectors' list, IntegrationMessagesPath the
// WMS, TMS and GTS messages'.
const (
	ConnectorsPath          = "/connectors"
	IntegrationMessagesPath = "/integration-messages"
)

// ConnectorPath is a connector's page.
func ConnectorPath(id string) string { return ConnectorsPath + "/" + id }

// NewConnectorPath is the new connector's form, which asks for the kind
// first (?kind=); a connector's page's segments: its form, and its enable
// and disable actions.
const (
	NewConnectorPath = ConnectorsPath + "/new"
	ConnEdit         = "edit"
	ConnEnable       = "enable"
	ConnDisable      = "disable"
)

// The lane's fields: the connector's kind (the list's filter and the new
// form's choice), its name, the reference to its credentials in the
// tenant's vault (the API's secret_ref, a reference and never a value;
// the field is not named after it, gosec G101), its settings as JSON
// where the form has no fields for its kind, the form's mode
// (FieldConnMode, ConnJSON), and each setting's field (FieldConnSetting
// and the API's name). The messages' filters: the connector, the
// direction, the outbound delivery and the purchase order (WMS's alone).
const (
	FieldConnKind      = "kind"
	FieldConnName      = "name"
	FieldConnVaultRef  = "vault_ref"
	FieldConnJSON      = "settings"
	FieldConnMode      = "mode"
	ConnJSON           = "json"
	FieldConnSetting   = "set_"
	FieldConnConnector = "connector"
	FieldConnDirection = "direction"
	FieldConnDelivery  = "delivery"
	FieldConnOrder     = "order"
)

// The kinds whose messages the messages' page lists, the first its own.
const (
	ConnKindWMS = "wms"
	ConnKindTMS = "tms"
	ConnKindGTS = "gts"
)

// ConnectorEditPath is a connector's form.
func ConnectorEditPath(id string) string { return ConnectorPath(id) + "/" + ConnEdit }

// ConnectorsFor is the connectors' list with the filters q names.
func ConnectorsFor(q url.Values) string { return listPath(ConnectorsPath, q) }

// ConnMessagesFor is the integration messages' list with the filters q
// names.
func ConnMessagesFor(q url.Values) string { return listPath(IntegrationMessagesPath, q) }

// ConnList is a page of connectors: the kind filtered by, the kinds to
// choose from, the new connector's form for a person who may create one,
// and the rows, or the API's refusal.
type ConnList struct {
	Kind    string
	Kinds   []LabelOption
	New     string
	Rows    []ConnRow
	More    string
	Refusal *Refusal
}

// ConnRow is one connector of the list.
type ConnRow struct {
	Path, Name string
	Kind       Label
	Status     Label
	State      string // the API's status, for its tone
	Updated    time.Time
}

// ConnPage is a connector's page: what it is, its settings as the form
// names them (or as JSON for a kind the form has no fields for), the
// reference to its credentials, the actions the person may take in its
// status, and what was just done or refused.
type ConnPage struct {
	Path, Name string
	Kind       Label
	Status     Label
	State      string
	Ref        string
	Settings   []ConnShown
	JSON       string
	Created    time.Time
	Updated    time.Time
	Edit       string
	Messages   string // its messages' list, for a wms, tms or gts connector
	Enable     *ConnAction
	Disable    *ConnAction
	Reason     string
	ReasonErr  i18n.Key
	Done       i18n.Key
	Refusal    *Refusal
}

// ConnShown is one of a connector's settings on its page: its label and
// its value as the form writes it.
type ConnShown struct {
	Label i18n.Key
	Value string
}

// ConnAction is an action's form on a connector's page: where it posts,
// the CSRF token, the connector's ETag and the form's idempotency key.
type ConnAction struct {
	Action, CSRF, ETag, Key string
}

// ConnForm is the new connector's form or a connector's: Barred for a
// person who may not manage connectors; without a kind, the choice of
// one; else the name, the vault reference and the kind's settings (a
// field each, or JSON where Settings is nil), what was typed and what is
// wrong with it.
type ConnForm struct {
	Barred   bool
	Edit     bool
	Action   string
	Back     string
	CSRF     string
	Key      string
	ETag     string
	Kind     string
	KindName Label
	Kinds    []LabelOption
	Name     string // the connector's name, in an edit's breadcrumb
	Settings []ConnSetting
	Values   map[string]string
	Errors   map[string]ConnSaid
	Refusal  *Refusal
}

// ConnSaid is what a form says of a field: the catalog's words, or the
// API's own where it refused the field.
type ConnSaid struct {
	Key i18n.Key
	API string
}

// ConnMsgList is a page of a kind's integration messages: the kind's
// tab, the filters, the connectors of the kind to filter by, and the
// rows, or what is wrong.
type ConnMsgList struct {
	Kind       string
	Tabs       []StatusTab
	Filters    ConnMsgFilters
	Connectors []Option
	Directions []LabelOption
	Statuses   []LabelOption
	Rows       []ConnMsgRow
	More       string
	Invalid    bool
	Refusal    *Refusal
}

// ConnMsgFilters are the messages' filters as the address names them.
type ConnMsgFilters struct {
	Connector, Direction, Status, Delivery, Order string
}

// ConnMsgRow is one message: when it was made, its connector, direction
// and kind, the document it is about (an outbound delivery or a purchase
// order) and the material document it posted, its company and plant,
// its status with its attempts and next attempt, and the problem that
// stopped it.
type ConnMsgRow struct {
	At                       time.Time
	Connector, ConnectorPath string
	Direction, Kind, Status  Label
	State                    string
	Document, DocumentPath   string
	Material, MaterialPath   string
	Company, Plant           string
	Attempts                 int32
	Next                     *time.Time
	Problem, Detail          string
}
