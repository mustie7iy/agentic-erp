package ui

import (
	"cmp"
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Risk is one risk on the document template: its decisions first for a
// person who may write risks while it is open (rate it again; close it
// for good), its facts (its category, owner and both ratings), the
// controls that mitigate it and every rating, the latest first.
func Risk(s Shell, rp RiskPage) templ.Component {
	return Screen(s, riskDocument(rp))
}

// riskDocument fills the document.
func riskDocument(rp RiskPage) ds.DocumentPage {
	var forms []ds.ActionForm
	if rp.Rate != nil {
		forms = append(forms, riskRateForm(*rp.Rate))
	}
	if rp.Close != nil {
		forms = append(forms, riskCloseForm(*rp.Close))
	}
	body := ds.Group(ds.Decisions{Label: ds.M(i18n.RiskDecisions), Forms: forms},
		ds.Card{Title: ds.M(i18n.RiskFacts), Body: ds.Facts{Rows: true, Items: riskFacts(rp)}},
		ds.Card{Title: ds.M(i18n.RiskControls), Body: riskControlTable(rp.Controls)},
		ds.Card{Title: ds.M(i18n.RiskRatings), Body: riskRatings(rp)})
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.RiskTitle), Href: RisksPath}, {Label: ds.Raw(rp.Title)}},
		Title:      ds.M(i18n.RiskOne), Status: riskStatus(rp.Status),
		Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.RiskTitleField), Value: ds.Data(rp.Title)}, {Label: ds.M(i18n.RiskInherent), Value: riskScore(&rp.Inherent)},
			{Label: ds.M(i18n.RiskResidual), Value: riskScore(rp.Residual)}}},
	}
	if rp.Edit != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.RiskEditTitle), Icon: "edit", Href: rp.Edit}
	}
	return ds.DocumentPage{Header: header, Notice: journalNotice("risk-done", rp.Done, rp.Refusal), Body: body}
}

// riskFacts are a risk's facts: its category and owner, who rated it
// when, before and after its controls, and why and when it was closed.
func riskFacts(rp RiskPage) []ds.Fact {
	facts := []ds.Fact{{Label: ds.M(i18n.RiskCategory), Value: ds.Data(rp.Category)}, {Label: ds.M(i18n.RiskOwner), Value: party(rp.Owner)},
		{Label: ds.M(i18n.RiskInherentRated), Value: riskRated(&rp.Inherent)}, {Label: ds.M(i18n.RiskResidualRated), Value: riskRated(rp.Residual)}}
	if rp.ClosedBy != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.RiskClosedBy), Value: ds.Group(party(rp.ClosedBy), ds.Data(" · "), ds.DateTime(rp.ClosedAt.UTC()))},
			ds.Fact{Label: ds.M(i18n.RiskCloseReason), Value: ds.Data(rp.CloseReason)})
	}
	return append(facts, ds.Fact{Label: ds.M(i18n.MasterUpdated), Value: ds.DateTime(rp.UpdatedAt.UTC())})
}

// riskRated is who recorded a rating and when, or the word for none
// where there is no such rating yet.
func riskRated(s *RiskScore) templ.Component {
	if s == nil {
		return ds.M(i18n.RiskNotRated)
	}
	return ds.Group(party(s.By), ds.Data(" · "), ds.DateTime(s.At.UTC()))
}

// riskControlTable are the controls that mitigate the risk, by code.
func riskControlTable(rows []RiskControlRow) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.RiskControls), Columns: columns([]i18n.Key{i18n.RiskControlCode, i18n.MasterStatus}),
		Empty: ds.Empty{Title: ds.M(i18n.RiskControlsNone)}}
	for _, c := range rows {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(c.Code), masterStatus(c.Status)}})
	}
	return t
}

// riskRatings are the risk's ratings, the latest first, with the way to
// the next page; a warning where they could not be read.
func riskRatings(rp RiskPage) templ.Component {
	if rp.RatingsUnread {
		return ds.Message{Tone: ds.Warning, ID: "risk-ratings-unread", Title: ds.M(i18n.RiskRatingsUnread)}
	}
	t := ds.Table{Caption: ds.M(i18n.RiskRatings),
		Columns: columns([]i18n.Key{i18n.RiskKind, i18n.RiskScoreLabel, i18n.RiskRatedBy, i18n.RiskRatedAt}, i18n.RiskScoreLabel),
		Empty:   ds.Empty{Title: ds.M(i18n.RiskRatingsNone)}, Pagination: ds.Pagination{Next: rp.RatingsMore}}
	for _, r := range rp.Ratings {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{labelMsg(r.Kind), riskScore(&r.RiskScore), party(r.By), ds.DateTime(r.At.UTC())}})
	}
	return t
}

// riskLevels are the choices of a likelihood or an impact: none chosen,
// then 1 (least) to 5 (most).
func riskLevels(chosen string) []ds.Option {
	out := []ds.Option{{Value: "", Label: ds.M(i18n.RiskLevelChoose)}}
	for n := 1; n <= 5; n++ {
		v := strconv.Itoa(n)
		out = append(out, ds.Option{Value: v, Label: ds.M(riskLevelKeys[n-1]), Selected: v == chosen})
	}
	return out
}

// riskLevelKeys name the levels 1 to 5.
var riskLevelKeys = []i18n.Key{i18n.RiskLevel1, i18n.RiskLevel2, i18n.RiskLevel3, i18n.RiskLevel4, i18n.RiskLevel5}

// riskLevelFields are a rating's likelihood and impact, ids after the
// prefix, with what is wrong with each.
func riskLevelFields(prefix, likelihood, impact string, likelihoodErr, impactErr i18n.Key) []ds.Field {
	return []ds.Field{
		msgError(ds.Field{Kind: ds.SelectField, ID: prefix + "-likelihood", Name: FieldRiskLikelihood, Label: ds.M(i18n.RiskLikelihood),
			Help: ds.M(i18n.RiskLikelihoodHint), Required: true, Options: riskLevels(likelihood)}, likelihoodErr),
		msgError(ds.Field{Kind: ds.SelectField, ID: prefix + "-impact", Name: FieldRiskImpact, Label: ds.M(i18n.RiskImpact),
			Help: ds.M(i18n.RiskImpactHint), Required: true, Options: riskLevels(impact)}, impactErr),
	}
}

// riskRateForm rates the risk again, before or after its controls: a
// fold, as it asks for its kind and both levels. The kind always sends a
// value, inherent until another is chosen, which is the API's own
// default: the form shows what is sent rather than leave it to the API.
func riskRateForm(f RiskRateForm) ds.ActionForm {
	kind := ds.Field{Kind: ds.SelectField, ID: "risk-rate-kind", Name: FieldRiskKind, Label: ds.M(i18n.RiskKind), Help: ds.M(i18n.RiskKindHint),
		Required: true, Options: choices("", RiskKinds, cmp.Or(f.Kind, RiskKinds[0].Value))}
	return ds.ActionForm{ID: "risk-rate", Action: f.Action, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Help: ds.M(i18n.RiskRateHint), Fields: append([]ds.Field{kind}, riskLevelFields("risk-rate", f.Likelihood, f.Impact, f.LikelihoodError, f.ImpactError)...),
		Submit: ds.Button{Label: ds.M(i18n.RiskRateButton), Kind: ds.Primary, Attrs: templ.Attributes{"id": "risk-rate-button"}}}
}

// riskCloseForm closes the risk for good with its reason: the danger
// kind, confirmed in its fold.
func riskCloseForm(f RiskCloseForm) ds.ActionForm {
	field := commentField("risk-close-text", i18n.RiskCloseReason, i18n.RiskCloseReasonHint, f.Text, f.TextError)
	field.Required = true
	return dangerFieldForm("risk-close", f.Action, f.CSRF, sentHidden(f.ETag, f.Key), i18n.RiskCloseHint, i18n.RiskCloseButton, field)
}
