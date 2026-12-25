package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// The allowance for expected credit losses on trade receivables (V020;
// IFRS 9's simplified approach; ADR-0063 As built V020; lane scr147): a
// company's provision matrix and the form that sets it up or changes its
// rates, the rates its write-offs propose, the runs with the form that
// computes one, and a run's page with its report, its customers, its
// posting and its reversal.

// The screens' addresses.
const (
	ECLRunsPath     = "/credit-losses"
	NewECLRunPath   = ECLRunsPath + "/new"
	ECLMatrixPath   = "/credit-loss-matrix"
	NewECLMatrix    = ECLMatrixPath + "/new"
	EditECLMatrix   = ECLMatrixPath + "/edit"
	ECLProposalPath = "/credit-loss-proposal"
	ECLPost         = "post"
	ECLReverse      = "reverse"
)

// The forms' fields (the buckets' days are FieldAgingDays): the rates of the customers in no
// group (a group's are FieldLossRate and "." and its code), the proposal's
// dates and the reversal's reason.
const (
	FieldLossRate      = "rate"
	FieldCohortDate    = "cohort_date"
	FieldObservedUntil = "observed_until"
	FieldLossReason    = "reason"
)

// CreditLossPath is a run's page; CreditLossFor the page with the query
// (its customers' page).
func CreditLossPath(id string) string { return ECLRunsPath + "/" + id }

func CreditLossFor(id string, q url.Values) string { return listPath(CreditLossPath(id), q) }

// CreditLossesFor, CreditLossMatrixFor and CreditLossProposalFor are the
// pages as the query filters them.
func CreditLossesFor(q url.Values) string { return listPath(ECLRunsPath, q) }

func CreditLossMatrixFor(q url.Values) string { return listPath(ECLMatrixPath, q) }

func CreditLossProposalFor(q url.Values) string { return listPath(ECLProposalPath, q) }

// LossRateField is the name of a group's rates in the matrix's form; ""
// names the rates of the customers in no group.
func LossRateField(group string) string {
	if group == "" {
		return FieldLossRate
	}
	return FieldLossRate + "." + group
}

// LossRateRow is a row of rates of a matrix: the customers in no group
// (Code "") or a group, with its customers, a rate per bucket.
type LossRateRow struct {
	Code, Name string
	Customers  []PartyName
	Rates      []string
	Error      i18n.Key // what is wrong with the rates typed, "" for nothing
}

// CreditLossMatrixPage is a company's matrix (getCreditLossMatrix), or
// the way to set one up when it has none.
type CreditLossMatrixPage struct {
	Companies   []Option
	Company     string // the company's id, "" until one is chosen
	CompanyCode string
	Buckets     []ReceivableBucket
	Rows        []LossRateRow
	Version     int32
	UpdatedAt   *time.Time
	Missing     bool   // the company has no matrix yet
	Edit, New   string // the forms, for a person who may write; "" otherwise
	Proposal    string
	Done        bool
	Refusal     *Refusal
}

// CreditLossMatrixForm sets up (Update false) or changes a company's
// matrix: the buckets' days and a row of rates per bucket for the
// customers in no group and each group. A changed number of buckets
// draws the rows again with as many rates.
type CreditLossMatrixForm struct {
	Update          bool
	Barred          bool
	CSRF, Key, ETag string
	Company, Code   string
	AgingDays       string
	AgingDaysError  i18n.Key
	Buckets         []ReceivableBucket
	Rows            []LossRateRow
	Refusal         *Refusal
	Proposal        *MatrixProposal // the rates the proposal filled in; nil when none was
	Cancel          string
}

// MatrixProposal is what a proposal (getCreditLossRateProposal, read by
// the form itself) filled in: its cohort date, and the buckets it had no
// rate for, each keeping the matrix's rate (or left empty on a new
// matrix).
type MatrixProposal struct {
	Cohort  string
	Missing []MissingRate
}

// MissingRate is a bucket of a row (a group's, Code set, or the
// customers' in no group) the proposal had no rate for.
type MissingRate struct {
	Code, Name string
	Bucket     ReceivableBucket
}

// LossProposalRow is a bucket of a row of the proposal: a group's (Code
// set) or the other customers'.
type LossProposalRow struct {
	Code, Name                string
	Customers                 int32
	Bucket                    ReceivableBucket
	Items                     int32
	Open, WrittenOff          Money
	Proposed, Current         string // "" when there is none
	FirstOfGroup, LastOfGroup bool
}

// CreditLossProposalPage is the rates a company's write-offs propose
// (getCreditLossRateProposal), as the filters ask them.
type CreditLossProposalPage struct {
	Companies                  []Option
	Cohort, Observed           string
	CohortError, ObservedError i18n.Key
	Rows                       []LossProposalRow
	ObservedUntil              *time.Time
	Use                        string // the matrix's form with the proposed rates, "" when they cannot be used
	Asked                      bool
	Invalid                    bool
	Refusal                    *Refusal
}

// CreditLossRow is one run of the list.
type CreditLossRow struct {
	Path                  string
	Company               string
	KeyDate               time.Time
	Status                Label
	Open, Base, Allowance Money
	Customers             int32
	CreatedAt             time.Time
}

// CreditLossCompute is the form that computes a run, as the write-downs'
// list has it.
type CreditLossCompute = WriteDownCompute

// CreditLossList is a page of runs, with the form that computes one.
type CreditLossList struct {
	Companies      []Option
	Rows           []CreditLossRow
	More           string
	Invalid        bool
	Refusal        *Refusal
	Compute        *CreditLossCompute
	ComputeRefusal *Refusal
}

// CreditLossReportRow is a bucket and rate group of a run's report.
type CreditLossReportRow struct {
	Bucket                        ReceivableBucket
	Group                         string
	Customers, Items              int32
	Open, Credit, Base, Allowance Money
	Rate                          string
}

// CreditLossCustomer is a customer of a run.
type CreditLossCustomer struct {
	Customer                      PartyName
	Group                         string
	Items                         int32
	Open, Credit, Base, Allowance Money
}

// CreditLossEntry is a journal entry of a run, linked where the person
// may open it.
type CreditLossEntry struct {
	Number, Path string
}

// CreditLossReverseForm reverses the run in force with a reason.
type CreditLossReverseForm struct {
	Action, CSRF, ETag, Key, Reason string
	ReasonError                     i18n.Key
}

// CreditLossPage is a run's page.
type CreditLossPage struct {
	Company                       string
	KeyDate                       time.Time
	Status                        Label
	MatrixVersion                 int32
	Customers, Items              int32
	Open, Credit, Base, Allowance Money
	CreatedBy                     Name
	CreatedAt                     time.Time
	Matrix, Audit                 string
	Previous                      *Money // the allowance it was or would be posted against
	PreviousKeyDate               *time.Time
	Change                        *Money
	Posted                        bool // the change is posted, not what posting would post
	PostedAt                      *time.Time
	PostedBy                      Name
	Entry, ReversalEntry          *CreditLossEntry
	ReversedAt                    *time.Time
	ReversedBy                    Name
	Reason                        string
	Report                        []CreditLossReportRow
	ReportError                   *Refusal
	Rows                          []CreditLossCustomer
	More                          string
	CustomersError                *Refusal
	Post                          *RunDecision
	Reverse                       *CreditLossReverseForm
	Why                           i18n.Key
	Done                          i18n.Key
	Refusal                       *Refusal
}
