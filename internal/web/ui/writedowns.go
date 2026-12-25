package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// The write-down of inventories to net realisable value (V373; IAS 2 ¶9,
// ¶28-¶34; ADR-0082 As built V373; lane scr147): the values entered for
// the valuations by key date, the form that enters one from a
// valuation's page, the write-down runs with the form that computes one,
// and a run's page with its lines and its posting. The texts are the i18n
// keys that begin with WriteDown and NRV. Every amount is the API's.

// The screens' paths.
const (
	NRVPath          = "/net-realizable-values"
	NewNRVPath       = NRVPath + "/new"
	WriteDownsPath   = "/write-downs"
	NewWriteDownPath = WriteDownsPath + "/new"
	// WriteDownPost is the action that posts a computed run, a segment
	// after its path.
	WriteDownPost = "post"
)

// The forms' and filters' fields besides FieldCompany and FieldKeyDate:
// the valuation a value is entered for, its value, and the run's lines
// written down or not (a tab).
const (
	FieldValuation   = "valuation_id"
	FieldNRVPrice    = "price"
	FieldWrittenDown = "written_down"
)

// WriteDownPath is a run's page; WriteDownFor the page with the query
// (its lines' tab and page).
func WriteDownPath(id string) string { return WriteDownsPath + "/" + id }

func WriteDownFor(id string, q url.Values) string { return listPath(WriteDownPath(id), q) }

// NRVsFor and WriteDownsFor are the lists as the query filters them.
func NRVsFor(q url.Values) string { return listPath(NRVPath, q) }

func WriteDownsFor(q url.Values) string { return listPath(WriteDownsPath, q) }

// NewNRVFor is the form that enters a valuation's net realisable value.
func NewNRVFor(valuation string) string {
	return listPath(NewNRVPath, url.Values{FieldValuation: {valuation}})
}

// NRVRow is a value as the list shows it: the material by number and
// description, its valuation's page ("" where the person may not open
// it), the plant's and the company's codes, the key date, and the value
// per the valuation's price unit.
type NRVRow struct {
	Material, Description, Valuation, Plant, Company string
	KeyDate                                          time.Time
	Price                                            Money
	PriceUnit                                        int32
}

// NRVList is the values' list: the key date typed and what is wrong
// with it, the companies to choose from (nil: none offered), a page of
// rows with the next page's address, and what takes the table's place: a
// filter that is not valid, or the API's refusal.
type NRVList struct {
	KeyDate      string
	KeyDateError i18n.Key
	Companies    []Option
	Rows         []NRVRow
	More         string
	Invalid      bool
	Refusal      *Refusal
}

// NRVForm enters the net realisable value of one valuation for a key
// date: the valuation as the API gives it (its material, plant, company,
// price per price unit and base unit), the key date and the value typed
// with what is wrong with each, and the API's refusal. Barred: the person
// may not enter values; nothing is read.
type NRVForm struct {
	CSRF, Key, Valuation, ValuationPath   string
	Material, Description, Plant, Company string
	Price                                 Money
	PriceUnit                             int32
	Unit                                  string
	KeyDate, Value                        string
	KeyDateError, ValueError              i18n.Key
	Barred                                bool
	Refusal                               *Refusal
}

// WriteDownRow is a run as the list shows it.
type WriteDownRow struct {
	Path, Company       string
	KeyDate             time.Time
	Status              Label
	Carrying, WriteDown Money
	Lines, WrittenDown  int32
	CreatedAt           time.Time
}

// WriteDownCompute is the form that computes a run: the companies, the
// key date typed and what is wrong with each.
type WriteDownCompute struct {
	CSRF, Key, KeyDate         string
	Companies                  []Option
	CompanyError, KeyDateError i18n.Key
}

// WriteDownList is the runs' list: the filters as NRVList's, a page of
// rows, the form that computes a run for a person who may (nil
// otherwise) and the API's refusal of the last one sent.
type WriteDownList struct {
	KeyDate        string
	KeyDateError   i18n.Key
	Companies      []Option
	Rows           []WriteDownRow
	More           string
	Invalid        bool
	Refusal        *Refusal
	Compute        *WriteDownCompute
	ComputeRefusal *Refusal
}

// WriteDownLine is a line of a run: the valuation's material, its page
// ("" where the person may not open it), plant and class, its stock's
// quantity and carrying value, the value per price unit entered for it,
// that value of its stock (both nil without a value) and its write-down.
type WriteDownLine struct {
	No                               int32
	Material, Description, Valuation string
	Plant, Class, Quantity, Unit     string
	Carrying                         Money
	Price, Value                     *Money
	PriceUnit                        int32
	WriteDown                        Money
}

// WriteDownEntry is a journal entry of a run: its number in its year and
// its page ("" where the person may not open it).
type WriteDownEntry struct {
	Number, Path string
	Year         int32
}

// RunDecision is one decision on a run, sent at its ETag with its own key.
type RunDecision struct {
	Action, CSRF, ETag, Key string
}

// WriteDownPage is a run's page: what the API says of it, who computed
// and posted it, its entry and its reversal's, the runs it replaced and
// was reversed by, its lines a page at a time under their tabs (the API's
// refusal in their place), its posting or why there is none, what was
// just done and the API's refusal of it.
type WriteDownPage struct {
	Company                                    string
	KeyDate                                    time.Time
	Status                                     Label
	Carrying, WriteDown                        Money
	Lines, WithoutValue, WrittenDown, Negative int32
	CreatedBy                                  Name
	CreatedAt                                  time.Time
	PostedBy                                   Name
	PostedAt                                   *time.Time
	Entry, Reversal                            *WriteDownEntry
	Replaced, ReversedBy, Audit                string
	Tabs                                       []StatusTab
	Rows                                       []WriteDownLine
	More                                       string
	LinesError                                 *Refusal
	Post                                       *RunDecision
	Why, Done                                  i18n.Key
	Refusal                                    *Refusal
}
