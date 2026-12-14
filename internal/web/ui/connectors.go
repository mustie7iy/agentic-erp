package ui

// Connectors and their integration messages (batch 123, lane connectors;
// ADR-0017, ADR-0085): the lane's views, each a Go function that fills a
// ds page template inside Screen (README.md). The texts are the i18n keys
// that begin with Conn, its names too (Connector and Connectors are the
// e-invoice form's). The messages are top level (/integration-messages):
// /connectors/messages would meet /connectors/{id}/edit.

// ConnectorsPath is the connectors' list, IntegrationMessagesPath the
// WMS, TMS and GTS messages'.
const (
	ConnectorsPath          = "/connectors"
	IntegrationMessagesPath = "/integration-messages"
)

// ConnectorPath is a connector's page.
func ConnectorPath(id string) string { return ConnectorsPath + "/" + id }
