package web

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The control matrix (getControlMatrix; ADR-0078 §7-§8): the active
// controls by code with their links to what enforces them in the product,
// judged by the API on its date today, filtered by the state of the links
// (a tab), by process and by framework reference (the filter bar), with
// the API's totals over every page; a link's removal
// (removeControlLink, at the link's version: nothing is deleted, and the
// same target can be linked again); and a control's new link
// (createControlLink) on a form of its own: a permission typed with the
// workspace's suggestions, a segregation-of-duties rule chosen, or a path
// of the configuration typed. The matrix and the links need
// identity.access.read and config.version.read besides the library's
// permission (x-also-permissions): the navigation's row asks for both,
// and the API refuses the rest.

// grcControlMatrixTabs are the matrix's views by the state of the
// controls' links: all first, then those with a link that does not hold,
// those whose links all hold and those without a link.
var grcControlMatrixTabs = []accessRoleTab{{"", i18n.GrcControlTabAll}, {"broken", i18n.GrcControlStateBroken},
	{"holding", i18n.GrcControlStateHolding}, {"none", i18n.GrcControlStateNone}}

// grcControlMaxRules is how many segregation-of-duties rules a link's
// form offers: one page, the API's largest.
const grcControlMaxRules = 500

// grcControlMatrix is the control matrix as the address filters it.
func (s *Server) grcControlMatrix(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showGrcControlMatrix(w, r, p, m, r.URL.Query(), http.StatusOK, nil)
}

// showGrcControlMatrix renders the matrix of the query with status, with
// the API's refusal of a removal when there is one.
func (s *Server) showGrcControlMatrix(w http.ResponseWriter, r *http.Request, p *person, m me, q url.Values, status int, refused *ui.Refusal) {
	tabs := make([]ui.StatusTab, 0, len(grcControlMatrixTabs))
	for _, t := range grcControlMatrixTabs {
		tabs = append(tabs, ui.StatusTab{Label: t.label, Path: ui.GrcControlMatrixFor(with(q, ui.FieldGrcControlLinkState, t.status)),
			Current: q.Get(ui.FieldGrcControlLinkState) == t.status})
	}
	mx := ui.GrcControlMatrix{Tabs: tabs, Process: q.Get(ui.FieldGrcControlProcess), Framework: q.Get(ui.FieldGrcControlFramework),
		Refused: refused}
	if refused == nil {
		mx.Done = grcControlDone[q.Get(ui.FieldGrcControlDone)]
	}
	params, valid := grcControlMatrixParams(q)
	if !valid {
		s.render(w, r, http.StatusBadRequest, ui.GrcControlMatrixPage(s.page(i18n.GrcControlMatrixTitle, ui.GrcControlMatrixPath, p, m),
			ui.GrcControlMatrix{Tabs: tabs, Process: mx.Process, Framework: mx.Framework, Invalid: true}))
		return
	}
	res, err := s.API.GetControlMatrix(r.Context(), params)
	got, ok := res.(*gen.ControlMatrix)
	if !ok {
		prob, show := s.refusal(w, r, p, "getControlMatrix", res, err)
		if !show {
			return
		}
		mx.Refusal, status = explainIn(i18n.GrcControlProblems, i18n.GrcControlMatrixRefused, prob, m), int(prob.Status)
	} else {
		mx.AsOf, mx.Totals = got.AsOf, grcControlTotals(got.Totals)
		mx.Rows = grcControlMatrixRows(got.Items, p.CSRF, m.may(permGrcControlWrite), grcControlMatrixFilters(q))
		mx.More = nextList(ui.GrcControlMatrixFor, without(q, ui.FieldGrcControlDone), got.NextPageToken)
	}
	s.render(w, r, status, ui.GrcControlMatrixPage(s.page(i18n.GrcControlMatrixTitle, ui.GrcControlMatrixPath, p, m), mx))
}

// grcControlMatrixParams are the API's filters the query asks for, by
// code, and whether each is of a length the contract takes.
func grcControlMatrixParams(q url.Values) (gen.GetControlMatrixParams, bool) {
	params := gen.GetControlMatrixParams{PageSize: gen.NewOptInt32(grcControlPageSize), OrderBy: gen.NewOptString("code")}
	process, framework, state := q.Get(ui.FieldGrcControlProcess), q.Get(ui.FieldGrcControlFramework), q.Get(ui.FieldGrcControlLinkState)
	setString(&params.Process, process)
	setString(&params.FrameworkReference, framework)
	setString(&params.LinkState, state)
	setString(&params.PageToken, q.Get(ui.FieldPage))
	return params, len(process) <= 100 && len(framework) <= 200 && len(state) <= 20
}

// grcControlMatrixFilters are the query's filters and page alone, which a
// removal carries on its address so that the matrix it redraws or goes
// back to is the one the person was looking at.
func grcControlMatrixFilters(q url.Values) url.Values {
	out := url.Values{}
	for _, k := range []string{ui.FieldGrcControlProcess, ui.FieldGrcControlFramework, ui.FieldGrcControlLinkState, ui.FieldPage} {
		if v := q.Get(k); v != "" {
			out.Set(k, v)
		}
	}
	return out
}

// grcControlTotals are the matrix's totals as the page shows them.
func grcControlTotals(t gen.ControlMatrixTotals) ui.GrcControlTotals {
	return ui.GrcControlTotals{Controls: t.Controls, Holding: t.ControlsHolding, Broken: t.ControlsBroken, Unlinked: t.ControlsWithoutLinks,
		Links: t.Links, LinksHolding: t.LinksHolding, LinksBroken: t.LinksBroken}
}

// grcControlMatrixRows are the matrix's controls as the page shows them,
// each link with its removal for a person who may write the library, sent
// with the matrix's filters.
func grcControlMatrixRows(items []gen.ControlMatrixRow, csrf string, write bool, filters url.Values) []ui.GrcControlMatrixRow {
	out := make([]ui.GrcControlMatrixRow, 0, len(items))
	for _, it := range items {
		c := it.Control
		row := ui.GrcControlMatrixRow{Path: ui.GrcControlPath(c.ID.String()), Code: c.Code, Objective: c.Objective, Process: c.Process,
			State: labelOf(grcControlStates, it.LinkState), Stated: it.LinkState}
		for _, l := range it.Links {
			link := grcControlLinkRow(l)
			if write {
				link.Remove = &ui.GrcControlAction{Action: ui.GrcControlUnlinkFor(c.ID.String(), l.ID.String(), filters), CSRF: csrf,
					ETag: etag.Format(l.Version), Key: uuid.NewString()}
			}
			row.Links = append(row.Links, link)
		}
		out = append(out, row)
	}
	return out
}

// grcControlLinkRow is a link as the matrix shows it: what it names by
// its kind, with what the API says of it, and whether it holds.
func grcControlLinkRow(l gen.ControlLink) ui.GrcControlLinkRow {
	row := ui.GrcControlLinkRow{Kind: labelOf(grcControlKinds, l.Kind), Holds: l.Holds, Broken: labelOf(grcControlBroken, l.BrokenReason.Or(""))}
	switch {
	case l.PermissionCode.Set:
		row.Target, row.Detail = l.PermissionCode.Value, l.PermissionDescription.Or("")
	case l.SodRuleID.Set:
		row.Target, row.Href = l.SodRuleID.Value.String(), ui.SodRulePath(l.SodRuleID.Value.String())
		if rule, ok := l.SodRule.Get(); ok {
			row.Target, row.Detail = rule.PermissionA+" / "+rule.PermissionB, rule.Description
		}
	case l.ConfigurationPath.Set:
		row.Target = l.ConfigurationPath.Value
		if v, ok := l.ConfigurationVersion.Get(); ok {
			row.Detail = "v" + strconv.FormatInt(int64(v), 10)
		}
	}
	return row
}

// grcControlUnlink removes the link at the version the matrix was drawn
// with: done, the matrix says so; refused, the matrix is drawn again
// with why; either way with the filters it was drawn with.
func (s *Server) grcControlUnlink(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.grcControlID(w, r)
	if !ok {
		return
	}
	link, err := uuid.Parse(r.PathValue("link"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.GrcControlMatrixPath, i18n.GrcControlBackMatrix)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	filters := grcControlMatrixFilters(r.URL.Query())
	res, err := s.API.RemoveControlLink(r.Context(), gen.RemoveControlLinkParams{ID: id, LinkID: link, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.ControlLinkHeaders); ok {
		http.Redirect(w, r, ui.GrcControlMatrixFor(with(filters, ui.FieldGrcControlDone, "unlinked")), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "removeControlLink", res, err); show {
		s.showGrcControlMatrix(w, r, p, m, filters, int(prob.Status), explainIn(i18n.GrcControlProblems, i18n.GrcControlUnlinkRefused, prob, m))
	}
}

// grcControlLinkFields are a link's fields, with the API's name of each:
// its kind, and the field of each kind, checked when it is the kind's.
var grcControlLinkFields = []supplierField{
	{name: ui.FieldGrcControlKind, api: "kind", required: true, max: 40},
	{name: ui.FieldGrcControlPerm, api: "permission_code", max: 200, shape: accessRolePermForm},
	{name: ui.FieldGrcControlRule, api: "sod_rule_id", max: 36, shape: uuidText},
	{name: ui.FieldGrcControlPath, api: "configuration_path", max: 500},
}

// grcControlKindField is the field each kind of link sends.
var grcControlKindField = map[string]string{"permission": ui.FieldGrcControlPerm, "sod_rule": ui.FieldGrcControlRule,
	"configuration_path": ui.FieldGrcControlPath}

// grcControlLinkMay is grcControlRecordMay for a link's form.
func (s *Server) grcControlLinkMay(w http.ResponseWriter, r *http.Request, p *person) (me, gen.Control, bool) {
	return s.grcControlRecordMay(w, r, p, permGrcControlWrite, func(sh ui.Shell) templ.Component {
		return ui.GrcControlLinkPage(sh, ui.GrcControlLinkForm{Barred: true})
	})
}

// grcControlLinkNew is the form of a new link of the control, a
// permission first.
func (s *Server) grcControlLinkNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, c, ok := s.grcControlLinkMay(w, r, p)
	if !ok {
		return
	}
	s.showGrcControlLink(w, r, p, m, http.StatusOK, c, uuid.NewString(), supplierDraft{values: map[string]string{ui.FieldGrcControlKind: "permission"}})
}

// showGrcControlLink renders a link's form with status, holding what was
// typed, what is wrong with it and the key it is sent with.
func (s *Server) showGrcControlLink(w http.ResponseWriter, r *http.Request, p *person, m me, status int, c gen.Control, key string, d supplierDraft) {
	f := ui.GrcControlLinkForm{ID: c.ID.String(), Code: c.Code, Objective: c.Objective, CSRF: p.CSRF, Key: key,
		Permissions: s.lookupOf(m, ui.LookupPermission), Suggested: accessRoleCatalog(),
		Rules: s.grcControlRules(r.Context(), d.values[ui.FieldGrcControlRule]), Values: d.values, Errors: d.errs, Refusal: d.refusal}
	s.render(w, r, status, ui.GrcControlLinkPage(s.page(i18n.GrcControlLinkTitle, ui.GrcControlsPath, p, m), f))
}

// grcControlRules are the tenant's segregation-of-duties rules, in force
// or not yet (a link may name either), each by its pair of permissions,
// the chosen one selected; nil when they could not be read (logged): the
// rule's id is typed then.
func (s *Server) grcControlRules(ctx context.Context, chosen string) []ui.Option {
	res, err := s.API.ListSodRules(ctx, gen.ListSodRulesParams{PageSize: gen.NewOptInt32(grcControlMaxRules), OrderBy: gen.NewOptString("created_at")})
	page, ok := res.(*gen.SodRulePage)
	if !ok {
		s.Log.WarnContext(ctx, "web: the segregation-of-duties rules could not be read", unanswered("listSodRules", res, err)...)
		return nil
	}
	out := []ui.Option{}
	for _, rule := range page.Items {
		text := rule.PermissionA + " / " + rule.PermissionB + " (" + rule.ValidFrom.Format(time.DateOnly) + ")"
		out = append(out, ui.Option{Value: rule.ID.String(), Text: text, Selected: rule.ID.String() == chosen})
	}
	return out
}

// grcControlLinkDraft is the link's form as typed, checked: its kind,
// and the field the kind sends, which it needs; the other kinds' fields
// are neither checked nor sent.
func grcControlLinkDraft(d supplierDraft) supplierDraft {
	field := grcControlKindField[d.values[ui.FieldGrcControlKind]]
	var checked []supplierField
	for _, sf := range grcControlLinkFields {
		if sf.name == field {
			sf.required = true
		}
		if sf.name == field || sf.name == ui.FieldGrcControlKind {
			checked = append(checked, sf)
		}
	}
	d.fields = checked
	d.check()
	d.fields = grcControlLinkFields
	return d
}

// grcControlLinkSend links the control: done, the person goes to the
// matrix of its process, which shows the link; not valid or refused, the
// form says why and keeps what was typed.
func (s *Server) grcControlLinkSend(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.grcControlID(w, r)
	if !ok {
		return
	}
	key, ok := s.formKey(w, r, ui.GrcControlPath(id.String()), i18n.GrcControlBack)
	if !ok {
		return
	}
	m, c, ok := s.grcControlLinkMay(w, r, p)
	if !ok {
		return
	}
	d := grcControlLinkDraft(readPartnerDraft(r.PostForm, grcControlLinkFields))
	if d.values[ui.FieldGrcControlKind] == "permission" {
		s.permissionsPicked(r.Context(), m, &d, ui.FieldGrcControlPerm)
	}
	if !d.valid() {
		s.showGrcControlLink(w, r, p, m, http.StatusUnprocessableEntity, c, key, d)
		return
	}
	v := d.values
	body := gen.ControlLinkCreate{Kind: v[ui.FieldGrcControlKind]}
	switch body.Kind {
	case "permission":
		body.PermissionCode = gen.NewOptString(v[ui.FieldGrcControlPerm])
	case "sod_rule":
		body.SodRuleID = gen.NewOptUUID(uuid.MustParse(v[ui.FieldGrcControlRule]))
	case "configuration_path":
		body.ConfigurationPath = gen.NewOptString(v[ui.FieldGrcControlPath])
	}
	res, err := s.API.CreateControlLink(r.Context(), &body, gen.CreateControlLinkParams{ID: id, IdempotencyKey: key})
	if _, ok := res.(*gen.ControlLinkHeaders); ok {
		q := url.Values{ui.FieldGrcControlProcess: {c.Process}, ui.FieldGrcControlDone: {"linked"}}
		http.Redirect(w, r, ui.GrcControlMatrixFor(q), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createControlLink", res, err); show {
		d.refused(prob)
		d.refusal = explainIn(i18n.GrcControlProblems, i18n.GrcControlLinkRefused, prob, m)
		s.showGrcControlLink(w, r, p, m, int(prob.Status), c, keptOrNew(""), d)
	}
}
