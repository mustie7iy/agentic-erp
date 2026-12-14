package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// connComponents are the lane connectors's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func connComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"ConnectorList":         ConnectorList(signedIn(), connListOf(true)),
		"conn list plain":       connListPage(connListOf(false)),
		"conn list refused":     connListPage(ConnList{Refusal: &r}),
		"Connector":             Connector(signedIn(), connPageOf(true)),
		"conn page plain":       connDocument(connPageOf(false)),
		"conn page as JSON":     connDocument(ConnPage{Name: "Mail", Kind: Label{Raw: "fax"}, Status: Label{Raw: "odd"}, State: "odd", JSON: `{"a":1}`}),
		"ConnectorForm":         ConnectorForm(signedIn(), connFormOf(true)),
		"conn form kind":        connFormPage(ConnForm{Back: ConnectorsPath, Kinds: []LabelOption{{Value: "wms", Label: Label{Key: i18n.ConnKindWMS}}}}),
		"conn form barred":      connFormPage(ConnForm{Barred: true}),
		"conn form edit JSON":   connFormPage(connFormOf(false)),
		"ConnMessages":          ConnMessages(signedIn(), connMsgListOf(true)),
		"conn messages plain":   connMsgPage(connMsgListOf(false)),
		"conn messages invalid": connMsgPage(ConnMsgList{Kind: ConnKindWMS, Invalid: true}),
		"conn messages refused": connMsgPage(ConnMsgList{Kind: ConnKindGTS, Refusal: &r}),
	}
}

// connListOf is the list: filtered by a kind with the way to a new one
// and a next page, or one row alone.
func connListOf(full bool) ConnList {
	row := ConnRow{Path: "/connectors/1", Name: "Warehouse", Kind: Label{Key: i18n.ConnKindWMS}, Status: Label{Key: i18n.ConnStatusActive}, State: "active",
		Updated: day}
	if !full {
		return ConnList{Rows: []ConnRow{row}}
	}
	odd := ConnRow{Path: "/connectors/2", Name: "Fax", Kind: Label{Raw: "fax"}, Status: Label{Raw: "archived"}, State: "archived", Updated: day}
	return ConnList{Kind: "wms", Kinds: []LabelOption{{Value: "wms", Label: Label{Key: i18n.ConnKindWMS}, Selected: true}}, New: NewConnectorPath,
		Rows: []ConnRow{row, odd}, More: "/connectors?page=n"}
}

// connPageOf is a connector: active with its form, its messages, its
// disable with a reason refused and its settings as fields, or disabled
// with none and its enable.
func connPageOf(full bool) ConnPage {
	cp := ConnPage{Path: "/connectors/1", Name: "Warehouse", Kind: Label{Key: i18n.ConnKindWMS}, Status: Label{Key: i18n.ConnStatusDisabled},
		State: "disabled", Created: day, Updated: day, Enable: &ConnAction{Action: "/connectors/1/enable", CSRF: "t", ETag: `"2"`, Key: "k"}}
	if !full {
		return cp
	}
	r := refusal()
	return ConnPage{Path: "/connectors/1", Name: "Warehouse", Kind: Label{Key: i18n.ConnKindWMS}, Status: Label{Key: i18n.ConnStatusActive},
		State: "active", Ref: "vault:secret/tenants/t/wms#value", Settings: []ConnShown{{Label: i18n.ConnSetBaseURL, Value: "https://wms.example.com"}},
		Created: day, Updated: day, Edit: "/connectors/1/edit", Messages: "/integration-messages?kind=wms", ReasonErr: i18n.ConnNameNeeded,
		Done: i18n.ConnDoneChanged, Refusal: &r, Disable: &ConnAction{Action: "/connectors/1/disable", CSRF: "t", ETag: `"2"`, Key: "k"}}
}

// connFormOf is a new connector's form of every shape of field, two
// wrong (in the catalog's and the API's words), refused; or a
// connector's form with its settings as JSON.
func connFormOf(full bool) ConnForm {
	if !full {
		return ConnForm{Edit: true, Action: "/connectors/1/edit", Back: "/connectors/1", CSRF: "t", Key: "k", ETag: `"1"`, Kind: "email",
			KindName: Label{Key: i18n.ConnKindEmail}, Name: "Mail", Values: map[string]string{FieldConnName: "Mail", FieldConnJSON: "{}"}}
	}
	r := refusal()
	spec := []ConnSetting{{Key: "url", Label: i18n.ConnSetURL}, {Key: "host_key", Label: i18n.ConnSetHostKey, Shape: ConnLong},
		{Key: "port", Label: i18n.ConnSetPort, Help: i18n.ConnSetPortHint, Shape: ConnNumber},
		{Key: "format", Label: i18n.ConnSetFormat, Shape: ConnChoice, Choices: []string{"jsonl", "csv"}},
		{Key: "companies", Label: i18n.ConnSetCompanies, Shape: ConnCodes}, {Key: "participants", Label: i18n.ConnSetParticipants, Shape: ConnPairs},
		{Key: "plants", Label: i18n.ConnSetPlants, Shape: ConnLists}}
	return ConnForm{Action: NewConnectorPath, Back: ConnectorsPath, CSRF: "t", Key: "k", Kind: "treasury_export",
		KindName: Label{Key: i18n.ConnKindTreasury}, Settings: spec, Refusal: &r,
		Values: map[string]string{FieldConnName: "", FieldConnSetting + "format": "csv", FieldConnSetting + "port": "x"},
		Errors: map[string]ConnSaid{FieldConnName: {Key: i18n.ConnNameNeeded}, FieldConnSetting + "port": {API: "A port from 1 to 65535."}}}
}

// connMsgListOf is a page of WMS messages filtered by everything, with a
// pending message to a delivery and a failed one with its problem, or a
// plain row of TMS's.
func connMsgListOf(full bool) ConnMsgList {
	row := ConnMsgRow{At: day, Connector: "Transport", ConnectorPath: "/connectors/2", Direction: Label{Key: i18n.ConnMsgOutbound},
		Kind: Label{Raw: "odd"}, Status: Label{Raw: "odd"}, State: "odd", Attempts: 1}
	if !full {
		return ConnMsgList{Kind: ConnKindTMS, Rows: []ConnMsgRow{row}}
	}
	next := day
	pending := ConnMsgRow{At: day, Connector: "Warehouse", ConnectorPath: "/connectors/1", Direction: Label{Key: i18n.ConnMsgOutbound},
		Kind: Label{Key: i18n.ConnMsgKindDelivery}, Status: Label{Key: i18n.ConnMsgPending}, State: "pending", Document: "OD-1",
		DocumentPath: "/outbound-deliveries/1", Company: "2000", Plant: "P100", Attempts: 2, Next: &next, Problem: "platform.unavailable"}
	failed := ConnMsgRow{At: day, Connector: "Warehouse", Direction: Label{Key: i18n.ConnMsgInbound}, Kind: Label{Key: i18n.ConnMsgKindGoodsReceipt},
		Status: Label{Key: i18n.ConnMsgFailed}, State: "failed", Document: "PO-1", Material: "MD-1", MaterialPath: "/stock/movements/1",
		Problem: "stock.insufficient", Detail: "Not enough stock"}
	return ConnMsgList{Kind: ConnKindWMS, Tabs: []StatusTab{{Label: i18n.ConnKindWMS, Path: "/integration-messages?kind=wms", Current: true}},
		Filters:    ConnMsgFilters{Connector: "c1", Direction: "outbound", Status: "pending", Delivery: "d1", Order: "o1"},
		Connectors: []Option{{Value: "c1", Text: "Warehouse", Selected: true}},
		Directions: []LabelOption{{Value: "outbound", Label: Label{Key: i18n.ConnMsgOutbound}}},
		Statuses:   []LabelOption{{Value: "pending", Label: Label{Key: i18n.ConnMsgPending}}}, Rows: []ConnMsgRow{pending, failed},
		More: "/integration-messages?page=n"}
}
