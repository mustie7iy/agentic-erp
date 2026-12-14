package ui

import "github.com/mustie7iy/agentic-erp/internal/web/i18n"

// A connector's settings by its kind (api/openapi.yaml, Connector's
// settings; internal/integration checks them): a field each, in the
// order the contract names them, for the kinds whose settings the
// contract describes. Another kind's settings (edi_as2, email,
// tax_engine, ticketing, a kind added later) are typed as JSON, and so
// are a connector's whose settings the fields cannot hold exactly (a key
// or a shape the form does not know), so an edit never drops one. The
// settings are never a secret: credentials are the vault reference's.

// The shapes of a setting's field: a text, a long text (a key in
// authorized_keys form), a whole number, a choice of the API's values,
// a list of codes (company codes, comma separated), codes with a value
// each (a company's participant identifier: one "1000 = value" a line)
// and codes with a list each (a company's plants: "1000 = P1, P2").
const (
	ConnText = iota
	ConnLong
	ConnNumber
	ConnChoice
	ConnCodes
	ConnPairs
	ConnLists
)

// ConnSetting is one of a kind's settings: the API's name, its label
// and help, its shape and, for a choice, the API's values.
type ConnSetting struct {
	Key     string
	Label   i18n.Key
	Help    i18n.Key
	Shape   int
	Choices []string
}

// The settings several kinds share: an https base URL, an SFTP server's
// (ADR-0038) and a stand-in's adapter with the plants it serves.
var (
	connBaseURL = ConnSetting{Key: "base_url", Label: i18n.ConnSetBaseURL, Help: i18n.ConnSetBaseURLHint}
	connSystem  = ConnSetting{Key: "system", Label: i18n.ConnSetSystem, Help: i18n.ConnSetSystemHint}
	connSFTP    = []ConnSetting{{Key: "host", Label: i18n.ConnSetHost}, {Key: "port", Label: i18n.ConnSetPort, Help: i18n.ConnSetPortHint, Shape: ConnNumber},
		{Key: "user", Label: i18n.ConnSetUser}, {Key: "host_key", Label: i18n.ConnSetHostKey, Help: i18n.ConnSetHostKeyHint, Shape: ConnLong},
		{Key: "directory", Label: i18n.ConnSetDirectory, Help: i18n.ConnSetDirectoryHint}}
	connPlantKinds = []ConnSetting{{Key: "adapter", Label: i18n.ConnSetAdapter, Shape: ConnChoice, Choices: []string{"standin"}}, connBaseURL,
		{Key: "plants", Label: i18n.ConnSetPlants, Help: i18n.ConnSetPlantsHint, Shape: ConnLists}}
)

// connKindSettings are the settings of each kind the form has fields for.
var connKindSettings = map[string][]ConnSetting{
	"sap_file": {{Key: "path", Label: i18n.ConnSetPath, Help: i18n.ConnSetPathHint}, connSystem,
		{Key: "amount_format", Label: i18n.ConnSetAmountFormat, Help: i18n.ConnSetAmountFormatHint, Shape: ConnChoice, Choices: []string{"internal", "external"}}},
	"sap_odata": {connBaseURL, {Key: "client", Label: i18n.ConnSetClient},
		{Key: "page_size", Label: i18n.ConnSetPageSize, Help: i18n.ConnSetPageSizeHint, Shape: ConnNumber}, connSystem},
	"bank_sftp": append(append([]ConnSetting{}, connSFTP...), ConnSetting{Key: "statements_directory", Label: i18n.ConnSetStatements,
		Help: i18n.ConnSetStatementsHint}, ConnSetting{Key: "statements_archive", Label: i18n.ConnSetArchive, Help: i18n.ConnSetArchiveHint}),
	"bank_ebics": {{Key: "url", Label: i18n.ConnSetURL, Help: i18n.ConnSetBaseURLHint}, {Key: "host_id", Label: i18n.ConnSetHostID},
		{Key: "partner_id", Label: i18n.ConnSetPartnerID}, {Key: "user_id", Label: i18n.ConnSetUserID}},
	"treasury_export": append(append([]ConnSetting{}, connSFTP...), ConnSetting{Key: "format", Label: i18n.ConnSetFormat, Shape: ConnChoice,
		Choices: []string{"jsonl", "csv"}}, ConnSetting{Key: "companies", Label: i18n.ConnSetCompanies, Help: i18n.ConnSetCompaniesHint, Shape: ConnCodes}),
	"einvoice_provider": {{Key: "adapter", Label: i18n.ConnSetAdapter, Help: i18n.ConnSetProviderHint, Shape: ConnChoice,
		Choices: []string{"evatra", "standin"}}, {Key: "format", Label: i18n.ConnSetFormat, Shape: ConnChoice, Choices: []string{"pint_ae"}},
		{Key: "participants", Label: i18n.ConnSetParticipants, Help: i18n.ConnSetParticipantsHint, Shape: ConnPairs}, connBaseURL,
		{Key: "environment", Label: i18n.ConnSetEnvironment, Shape: ConnChoice, Choices: []string{"stage", "prod"}},
		{Key: "company_id", Label: i18n.ConnSetCompanyID}},
	ConnKindWMS: connPlantKinds,
	ConnKindTMS: connPlantKinds,
	ConnKindGTS: connPlantKinds,
}

// ConnSettingsOf are the settings of the kind the form has fields for,
// nil for a kind it types as JSON.
func ConnSettingsOf(kind string) []ConnSetting { return connKindSettings[kind] }

// ConnHasMessages is whether the messages' page lists the kind's.
func ConnHasMessages(kind string) bool {
	return kind == ConnKindWMS || kind == ConnKindTMS || kind == ConnKindGTS
}
