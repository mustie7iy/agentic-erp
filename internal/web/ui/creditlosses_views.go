package ui

import (
	"context"
	"io"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// CreditLosses is the credit loss runs' list (listCreditLossRuns), the
// latest key date first, with the form that computes one above it for a
// person who may.
func CreditLosses(s Shell, l CreditLossList) templ.Component { return Screen(s, creditLossesPage(l)) }

// creditLossesPage fills the list: the computation's form and its
// refusal are its notices.
func creditLossesPage(l CreditLossList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.ECLTitle), Sub: ds.M(i18n.ECLLead),
		Actions: ds.Button{Label: ds.M(i18n.ECLMatrixTitle), Href: ECLMatrixPath}}}
	if l.Companies != nil {
		p.Filters = ds.FilterBar{Action: ECLRunsPath, Clear: ECLRunsPath, Fields: []ds.Field{companyChoice("credit-losses-company", l.Companies)}}
	}
	var notices []templ.Component
	if l.ComputeRefusal != nil {
		notices = append(notices, RefusalMessage(*l.ComputeRefusal))
	}
	if l.Compute != nil {
		notices = append(notices, ds.Card{Body: creditLossComputeForm(*l.Compute)})
	}
	switch {
	case l.Invalid:
		notices = append(notices, ds.Message{Tone: ds.Danger, Title: ds.M(i18n.ECLRefused), Body: ds.M(i18n.FilterInvalid)})
	case l.Refusal != nil:
		notices = append(notices, RefusalMessage(*l.Refusal))
	default:
		p.Table = creditLossesTable(l)
	}
	p.Notice = noticeGroup(notices)
	return p
}

// creditLossComputeForm computes a run (runComputeForm).
func creditLossComputeForm(f CreditLossCompute) ds.Form {
	return runComputeForm(f, computeWords{id: "credit-loss-compute", action: NewECLRunPath, company: i18n.ECLCompany,
		keyDate: i18n.ECLKeyDate, title: i18n.ECLComputeTitle, lead: i18n.ECLComputeLead, submit: i18n.ECLComputeSubmit})
}

// creditLossColumns are the list's caption, empty state and columns.
var creditLossColumns = runsWords{caption: i18n.ECLTitle, empty: i18n.ECLEmpty, hint: i18n.ECLEmptyHint,
	labels: []i18n.Key{i18n.ECLCompany, i18n.ECLKeyDate, i18n.ECLStatus, i18n.ECLOpen, i18n.ECLBase,
		i18n.ECLAllowance, i18n.ECLCustomers, i18n.ECLComputedAt},
	numeric: []i18n.Key{i18n.ECLOpen, i18n.ECLBase, i18n.ECLAllowance, i18n.ECLCustomers}}

// creditLossesTable is a page of runs, each leading to its page.
func creditLossesTable(l CreditLossList) ds.Table {
	t := runListTable(creditLossColumns, l.More)
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, runListRow(r.Path, r.Company, r.KeyDate, creditLossStatus(r.Status), r.CreatedAt, money(r.Open), money(r.Base),
			money(r.Allowance), number(r.Customers)))
	}
	return t
}

// creditLossStatus is a run's status in its words: posted is the run in
// force.
func creditLossStatus(l Label) ds.Tag {
	switch l.Key {
	case i18n.ECLStatusPosted:
		return labelTag(l, ds.Success)
	case i18n.ECLStatusComputed:
		return labelTag(l, ds.Info)
	default:
		return labelTag(l, ds.Neutral)
	}
}

// oneCompany is the choice of one company (a page about one), the chosen
// selected; nothing to choose from when they could not be listed.
func oneCompany(id string, companies []Option) []ds.Field {
	if companies == nil {
		return nil
	}
	return []ds.Field{{Kind: ds.SelectField, ID: id, Name: FieldCompany, Label: ds.M(i18n.ECLCompany), Options: options(companies)}}
}

// CreditLossMatrix is a company's provision matrix (getCreditLossMatrix):
// a row of rates per bucket for its customers in no group and each
// group, and the groups' customers; the way to set one up when it has
// none.
func CreditLossMatrix(s Shell, p CreditLossMatrixPage) templ.Component {
	return Screen(s, creditLossMatrixPage(p))
}

// creditLossMatrixPage fills the page, under the runs in the breadcrumb.
func creditLossMatrixPage(p CreditLossMatrixPage) ds.DocumentPage {
	d := ds.DocumentPage{Header: ds.PageHeader{Title: ds.M(i18n.ECLMatrixTitle), Sub: ds.M(i18n.ECLMatrixLead), Code: p.CompanyCode,
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ECLTitle), Href: ECLRunsPath}, {Label: ds.M(i18n.ECLMatrixTitle)}}}}
	var actions []templ.Component
	if p.Edit != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.ECLMatrixEdit), Kind: ds.Primary, Href: p.Edit, Attrs: templ.Attributes{"id": "matrix-edit"}})
	}
	if p.New != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.ECLMatrixNew), Kind: ds.Primary, Href: p.New, Attrs: templ.Attributes{"id": "matrix-new"}})
	}
	if p.Proposal != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.ECLProposalLink), Href: p.Proposal})
	}
	d.Header.Actions = ds.Group(actions...)
	var notices []templ.Component
	if p.Done {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "matrix-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(i18n.ECLMatrixDone)})
	}
	if p.Refusal != nil {
		notices = append(notices, RefusalMessage(*p.Refusal))
	}
	d.Notice = noticeGroup(notices)
	choose := ds.FilterBar{Action: ECLMatrixPath, Fields: oneCompany("matrix-company", p.Companies)}
	switch {
	case p.Refusal != nil:
		d.Body = choose
	case p.Company == "":
		d.Body = ds.Group(choose, ds.Empty{Icon: "table", Title: ds.M(i18n.ECLMatrixChoose)})
	case p.Missing:
		d.Body = ds.Group(choose, ds.Empty{Icon: "table", Title: ds.M(i18n.ECLMatrixMissing), Body: ds.M(i18n.ECLMatrixMissingHint)})
	default:
		d.Header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.ECLMatrixVersion), Value: number(p.Version)},
			{Label: ds.M(i18n.ECLMatrixUpdated), Value: ds.DateTime(*p.UpdatedAt)}}}
		d.Body = ds.Group(choose, ds.Card{Title: ds.M(i18n.ECLMatrixRates), Body: lossRatesTable(p.Buckets, p.Rows)},
			ds.Card{Title: ds.M(i18n.ECLMatrixGroups), Body: lossGroups(p.Rows)})
	}
	return d
}

// lossRatesTable is a row per group (the customers in no group first)
// and a rate column per bucket.
func lossRatesTable(buckets []ReceivableBucket, rows []LossRateRow) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ECLMatrixRates), Columns: []ds.Column{{Label: ds.M(i18n.ECLGroup)}}}
	for _, b := range buckets {
		t.Columns = append(t.Columns, ds.Column{Label: receivableBucketLabel(b), Numeric: true})
	}
	for _, r := range rows {
		cells := []templ.Component{lossGroupName(r)}
		for _, rate := range r.Rates {
			cells = append(cells, ds.Number(rate))
		}
		t.Rows = append(t.Rows, ds.Row{Cells: cells})
	}
	return t
}

// lossGroupName is a group by its code and name (its code alone where
// only that is known), or the customers in no group.
func lossGroupName(r LossRateRow) templ.Component {
	switch {
	case r.Code == "":
		return ds.M(i18n.ECLNoGroup)
	case r.Name == "":
		return code(r.Code)
	}
	return ds.Group(code(r.Code), ds.Value(" "), ds.Data(r.Name))
}

// lossGroups are the groups' customers, or that there is no group.
func lossGroups(rows []LossRateRow) templ.Component {
	t := ds.Table{Caption: ds.M(i18n.ECLMatrixGroups), Columns: columns([]i18n.Key{i18n.ECLGroup, i18n.ECLCustomers}),
		Empty: ds.Empty{Icon: "people", Title: ds.M(i18n.ECLMatrixNoGroups)}}
	for _, r := range rows {
		for _, c := range r.Customers {
			t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{code(r.Code), partyCell(c)}})
		}
	}
	return t
}

// CreditLossMatrixEdit is the form that sets up or changes a company's
// matrix (createCreditLossMatrix, updateCreditLossMatrix).
func CreditLossMatrixEdit(s Shell, f CreditLossMatrixForm) templ.Component {
	return Screen(s, creditLossMatrixFormPage(f))
}

// creditLossMatrixFormPage fills the page: the buckets' days, then a
// section of rates per row, a field per bucket.
func creditLossMatrixFormPage(f CreditLossMatrixForm) templ.Component {
	title, action := i18n.ECLMatrixNew, NewECLMatrix
	if f.Update {
		title, action = i18n.ECLMatrixEdit, EditECLMatrix
	}
	header := ds.PageHeader{Title: ds.M(title), Sub: ds.M(i18n.ECLMatrixFormLead), Code: f.Code,
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ECLMatrixTitle), Href: f.Cancel}, {Label: ds.M(title)}}}
	if f.Barred {
		return barredPage(header, i18n.ECLMatrixBarredTitle, i18n.ECLMatrixBarred)
	}
	sections := []ds.Section{{Fields: []ds.Field{msgError(ds.Field{ID: "matrix-days", Name: FieldAgingDays, Label: ds.M(i18n.ECLAgingDays),
		Help: ds.M(i18n.ECLAgingDaysHint), Value: f.AgingDays, Required: true, Attrs: templ.Attributes{"inputmode": "numeric"}}, f.AgingDaysError)}}}
	for i, r := range f.Rows {
		sections = append(sections, lossRateSection(i, r, f.Buckets))
	}
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: FieldCompany, Value: f.Company}}
	if f.Update {
		hidden = append(hidden, ds.Hidden{Name: FieldIfMatch, Value: f.ETag})
	}
	form := ds.Form{ID: "matrix-form", Action: action, CSRF: f.CSRF, Hidden: hidden, Sections: sections,
		Actions: formActions(i18n.ECLMatrixSave, "matrix-save", i18n.ECLMatrixBack, f.Cancel)}
	var notices []templ.Component
	if f.Proposal != nil {
		notices = append(notices, ds.Message{Tone: ds.Info, ID: "matrix-proposed", Body: proposalNotice(*f.Proposal, f.Update)})
	}
	if f.Refusal != nil {
		notices = append(notices, RefusalMessage(*f.Refusal))
	}
	return ds.FormPage{Header: header, Notice: noticeGroup(notices), Form: form}
}

// proposalNotice says the cohort date whose proposal filled the rates
// and, when it had none for some buckets, which ones kept the matrix's
// rate (or, on a new matrix, are left to be typed).
func proposalNotice(p MatrixProposal, update bool) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		if err := ds.M(i18n.ECLProposedFrom, p.Cohort).Render(ctx, w); err != nil || len(p.Missing) == 0 {
			return err
		}
		if err := ds.Raw(" ").Render(ctx, w); err != nil {
			return err
		}
		names := make([]string, 0, len(p.Missing))
		for _, m := range p.Missing {
			row := ds.M(i18n.ECLNoGroup)
			if m.Code != "" {
				row = ds.M(i18n.ECLGroupRates, m.Code, m.Name)
			}
			names = append(names, row.String(ctx)+": "+receivableBucketLabel(m.Bucket).String(ctx))
		}
		kept := i18n.ECLProposedKept
		if !update {
			kept = i18n.ECLProposedEmpty
		}
		return ds.M(kept, strings.Join(names, "; ")).Render(ctx, w)
	})
}

// lossRateSection is a row's rates, a field per bucket named for the row,
// the row's error at its first.
func lossRateSection(i int, r LossRateRow, buckets []ReceivableBucket) ds.Section {
	s := ds.Section{Title: ds.M(i18n.ECLNoGroup)}
	if r.Code != "" {
		s.Title = ds.M(i18n.ECLGroupRates, r.Code, r.Name)
	}
	for j, b := range buckets {
		v := ""
		if j < len(r.Rates) {
			v = r.Rates[j]
		}
		f := ds.Field{Kind: ds.AmountField, ID: "matrix-rate-" + strconv.Itoa(i) + "-" + strconv.Itoa(j), Name: LossRateField(r.Code),
			Label: receivableBucketLabel(b), Unit: "%", Value: v, Required: true}
		if j == 0 {
			f = msgError(f, r.Error)
		}
		s.Fields = append(s.Fields, f)
	}
	return s
}

// CreditLossProposal is the rates a company's write-offs propose
// (getCreditLossRateProposal) beside the matrix's, with the way to the
// matrix's form holding them.
func CreditLossProposal(s Shell, p CreditLossProposalPage) templ.Component {
	return Screen(s, creditLossProposalPage(p))
}

// creditLossProposalPage fills the page; nothing is asked until a company
// and a cohort date are chosen.
func creditLossProposalPage(p CreditLossProposalPage) ds.ListPage {
	l := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.ECLProposalTitle), Sub: ds.M(i18n.ECLProposalLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ECLMatrixTitle), Href: ECLMatrixPath}, {Label: ds.M(i18n.ECLProposalTitle)}}}}
	if p.Use != "" {
		l.Header.Actions = ds.Button{Label: ds.M(i18n.ECLProposalUse), Kind: ds.Primary, Href: p.Use, Attrs: templ.Attributes{"id": "proposal-use"}}
	}
	fields := append(oneCompany("proposal-company", p.Companies),
		msgError(ds.Field{Kind: ds.DateField, ID: "proposal-cohort", Name: FieldCohortDate, Label: ds.M(i18n.ECLCohortDate), Value: p.Cohort},
			p.CohortError),
		msgError(ds.Field{Kind: ds.DateField, ID: "proposal-observed", Name: FieldObservedUntil, Label: ds.M(i18n.ECLObservedUntil),
			Value: p.Observed, Optional: true}, p.ObservedError))
	l.Filters = ds.FilterBar{Action: ECLProposalPath, Clear: ECLProposalPath, Fields: fields}
	switch {
	case p.Invalid:
		l.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.ECLProposalRefused), Body: ds.M(i18n.FilterInvalid)}
	case p.Refusal != nil:
		l.Notice = RefusalMessage(*p.Refusal)
	case !p.Asked:
		l.Notice = ds.Empty{Icon: "data-histogram", Title: ds.M(i18n.ECLProposalAsk), Body: ds.M(i18n.ECLProposalAskHint)}
	default:
		l.Table = lossProposalTable(p.Rows)
	}
	return l
}

// lossProposalTable is a row per group and bucket, the group named on
// its first.
func lossProposalTable(rows []LossProposalRow) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ECLProposalTitle),
		Columns: columns([]i18n.Key{i18n.ECLGroup, i18n.ECLBucket, i18n.ECLItems, i18n.ECLOpen, i18n.ECLWrittenOff,
			i18n.ECLProposed, i18n.ECLCurrent}, i18n.ECLItems, i18n.ECLOpen, i18n.ECLWrittenOff, i18n.ECLProposed,
			i18n.ECLCurrent),
		Empty: ds.Empty{Icon: "data-histogram", Title: ds.M(i18n.ECLProposalEmpty)}, Density: "compact"}
	for _, r := range rows {
		group := templ.Component(ds.Value(""))
		if r.FirstOfGroup {
			group = lossGroupName(LossRateRow{Code: r.Code, Name: r.Name})
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{group, receivableBucketLabel(r.Bucket), number(r.Items), money(r.Open),
			money(r.WrittenOff), lossRate(r.Proposed), lossRate(r.Current)}})
	}
	return t
}

// lossRate is a rate in percent, the dash for none.
func lossRate(rate string) templ.Component {
	if rate == "" {
		return none
	}
	return ds.Number(rate)
}
