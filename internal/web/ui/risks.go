package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// The risk register (batch 135, lane risks; ADR-0078 §10-§12, §15,
// ADR-0085): the lane's views, each a Go function that fills a ds page
// template inside Screen (README.md). The texts are the i18n keys that
// begin with Risk. A risk is rated by its likelihood and impact, each
// from 1 to 5, its score their product: inherent (before its controls)
// and, once rated so, residual (after them).

// RisksPath is the risk register, NewRiskPath the form of a new risk.
const (
	RisksPath   = "/risks"
	NewRiskPath = RisksPath + "/new"
)

// RiskPath is a risk's page with its ratings.
func RiskPath(id string) string { return RisksPath + "/" + id }

// RisksFor is the register with the filters q names.
func RisksFor(q url.Values) string { return listPath(RisksPath, q) }

// The segments after a risk's page: its change form, a new rating and
// its closing, each a POST of its own.
const (
	RiskEdit  = "edit"
	RiskRate  = "rate"
	RiskClose = "close"
)

// RiskPart is a page under a risk's: its change form, its rating or its
// closing.
func RiskPart(id, segment string) string { return RiskPath(id) + "/" + segment }

// The fields of the register's filters and of the risks' forms, as the
// API names them. A control is a checkbox of its own, named
// FieldRiskControl and the control's id; the ratings' next page is
// FieldRiskRatings on a risk's page.
const (
	FieldRiskCategory   = "category"
	FieldRiskScoreMin   = "score_min"
	FieldRiskOrder      = "order_by"
	FieldRiskTitle      = "title"
	FieldRiskOwner      = "owner_id"
	FieldRiskLikelihood = "likelihood"
	FieldRiskImpact     = "impact"
	FieldRiskKind       = "kind"
	FieldRiskControl    = "control_"
	FieldRiskRatings    = "ratings"
)

// The register's statuses, a rating's kinds and the register's orders
// the API names (open enumerations), in the order the filters and forms
// offer them. Ordered by neither, the register is by its inherent score.
var (
	RiskStatuses = []EnumValue{{"open", i18n.RiskStatusOpen}, {"closed", i18n.RiskStatusClosed}}
	RiskKinds    = []EnumValue{{"inherent", i18n.RiskKindInherent}, {"residual", i18n.RiskKindResidual}}
	RiskOrders   = []EnumValue{{"residual_score", i18n.RiskOrderResidual}}
	// RiskControlStatuses are a control's, as a risk names it.
	RiskControlStatuses = []EnumValue{{"active", i18n.MasterStatusActive}, {"retired", i18n.RiskControlRetiredStatus}}
)

// RiskScore is a rating as a page shows it: its likelihood and impact,
// their product, who rated and when.
type RiskScore struct {
	Likelihood, Impact, Score int32
	By                        string
	At                        time.Time
}

// RiskFilters are the register's filters as chosen: the status, the
// category (its exact text), the least inherent score and the order.
type RiskFilters struct {
	Status, Category, ScoreMin, Order string
}

// RiskRow is one risk of the register.
type RiskRow struct {
	Path, Title, Category, Owner string
	Inherent                     RiskScore
	Residual                     *RiskScore // nil until rated residually
	Controls                     int
	Status                       Label
}

// RiskList is a page of the register, the highest score first.
type RiskList struct {
	Filters RiskFilters
	New     string // the new risk's form; "" for a person who may not record one
	Rows    []RiskRow
	More    string
	Invalid bool // a filter in the address is not valid
	Refusal *Refusal
}

// RiskControlRow is a control that mitigates a risk, by its code, with
// its status (a control retired after the risk named it stays).
type RiskControlRow struct {
	Code   string
	Status Label
}

// RiskRatingRow is one of a risk's ratings, the latest first.
type RiskRatingRow struct {
	Kind Label
	RiskScore
}

// RiskRateForm is the form that rates a risk again: its kind, likelihood
// and impact as chosen, what is wrong with them and its own key (a
// rating takes no If-Match: the API records every one).
type RiskRateForm struct {
	Action, CSRF, Key            string
	Kind, Likelihood, Impact     string
	LikelihoodError, ImpactError i18n.Key
}

// RiskCloseForm closes a risk for good with the reason it is closed, at
// the version read.
type RiskCloseForm struct {
	Action, CSRF, ETag, Key string
	Text                    string
	TextError               i18n.Key
}

// RiskPage is one risk: what the API returns of it, its controls, its
// ratings and, for a person who may write risks while it is open, its
// change form and its decisions.
type RiskPage struct {
	Title, Category, Owner string
	Status                 Label
	Inherent               RiskScore
	Residual               *RiskScore
	Controls               []RiskControlRow
	CloseReason, ClosedBy  string
	ClosedAt               time.Time
	UpdatedAt              time.Time
	Ratings                []RiskRatingRow
	RatingsMore            string
	RatingsUnread          bool // its ratings could not be read
	Edit                   string
	Rate                   *RiskRateForm
	Close                  *RiskCloseForm
	Done                   i18n.Key
	Refusal                *Refusal
}

// RiskControlChoice is a control a risk's form offers: its id, its code
// and objective, and whether it is retired (one the risk names already).
type RiskControlChoice struct {
	ID, Code, Objective string
	Retired             bool
}

// RiskForm is the form of a new risk or of a risk's change: what was
// typed, what is wrong with it and the API's refusal. A change (Risk
// set) asks for the title, category, owner and controls alone: a new
// rating is its own form.
type RiskForm struct {
	Risk, Name     string // the risk's page and title, for a change
	Action, CSRF   string
	ETag, Key      string
	Values         map[string]string
	Errors         map[string]FormSaid
	Owners         []Option
	Controls       []RiskControlChoice
	ControlsUnread bool // the control library could not be read
	Refusal        *Refusal
	Barred         bool // the person may not write risks: no form
}
