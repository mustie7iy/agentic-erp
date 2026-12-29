package web

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The pick lists of the Administration screens (lookups_admin.go)
// against each screen's stub with the API's lookup: a person who holds
// the lookup's permissions, and not the read of what is behind a list,
// is offered each list and sends what was picked through it.

// counted counts the calls of the stub's route.
func counted(st *stubbed, route string) *atomic.Int32 {
	var n atomic.Int32
	st.mu.Lock()
	defer st.mu.Unlock()
	next := st.routes[route]
	st.routes[route] = func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		next(w, r)
	}
	return &n
}

// TestAccessFormsPickPermissions: a role's grant and a segregation-of-
// duties rule search their permissions in the API's catalog and draw no
// suggestions of their own; a code that is no entry of the catalog is
// said so and nothing is sent; one picked is sent as it is.
func TestAccessFormsPickPermissions(t *testing.T) {
	// Not parallel: its cases share one browser and the counts of what was sent.
	id := newAccessRoleStubIDs()
	st := accessRoleStubs(t, id, picking(permReadAccess, permManageAccess)...)
	_, b, token := stubStack(t, st)
	asked := st.offer(t, nil)
	grant := ui.RoleGrantPath(id.role.String())
	grants, rules := counted(st, "POST /v1/roles/"+id.role.String()+"/permissions"), counted(st, "POST /v1/sod-rules")
	for path, ids := range map[string][]string{grant: {"accessrole-permission"}, ui.NewSodRulePath: {"sodrule-a", "sodrule-b"}} {
		form := b.get(path)
		status(t, path, form, http.StatusOK)
		for _, field := range ids {
			wantPicks(t, path, form.body, map[string][]string{field: {`data-erp-pick="search"`, `hx-get="/lookups/permission"`}})
		}
		if strings.Contains(form.body, `id="accessrole-permissions"`) {
			t.Errorf("%s: got the workspace's suggestions, want the catalog searched alone", path)
		}
	}
	if got := asked(); len(got) != 0 {
		t.Errorf("the forms: got the lists %v read, want none: a search asks as the person types", got)
	}
	for name, tc := range map[string]struct {
		path   string
		fields url.Values
		want   int
	}{
		"a grant of no entry": {grant, url.Values{"permission_code": {"zz.not.listed"}}, http.StatusUnprocessableEntity},
		"a grant picked":      {grant, url.Values{"permission_code": {"payables.invoice.post"}}, http.StatusSeeOther},
		"a rule of no entry": {ui.NewSodRulePath, url.Values{"permission_a": {"payables.invoice.post"}, "permission_b": {"zz.not.listed"}, "description": {"Why"}},
			http.StatusUnprocessableEntity},
		"a rule picked": {ui.NewSodRulePath, url.Values{"permission_a": {"payables.invoice.post"}, "permission_b": {"payments.run.release"},
			"description": {"Why"}}, http.StatusSeeOther},
	} {
		t.Run(name, func(t *testing.T) {
			r := accessRolePost(b, token, tc.path, tc.fields)
			status(t, name, r, tc.want)
			if tc.want == http.StatusUnprocessableEntity {
				holds(t, name, r.page(t).mainText(), notListed)
			}
		})
	}
	if got, want := []int32{grants.Load(), rules.Load()}, []int32{1, 1}; !slices.Equal(got, want) {
		t.Errorf("sent: got %v grants and rules, want %v: a code of no entry sends nothing", got, want)
	}
	if got, want := asked(), slices.Repeat([]string{"permission|"}, 6); !slices.Equal(got, want) {
		t.Errorf("the sends: got the lists %v read, want %v", got, want)
	}
}

// TestControlLinkPicksItsPermission: a control's link searches its
// permission in the catalog; a code of no entry is said so and nothing
// sent; a link of another kind asks no list, whatever its permission's
// field holds.
func TestControlLinkPicksItsPermission(t *testing.T) {
	t.Parallel()
	id := newGrcControlStubIDs()
	st := grcControlStubs(t, id, picking(grcControlAll...)...)
	_, b, token := stubStack(t, st)
	asked := st.offer(t, nil)
	link := ui.GrcControlLinkPath(id.control.String())
	links := counted(st, "POST /v1/controls/"+id.control.String()+"/links")
	form := b.get(link)
	status(t, "the form", form, http.StatusOK)
	wantPicks(t, "the form", form.body, map[string][]string{"grccontrol-permission": {`data-erp-pick="search"`, `hx-get="/lookups/permission"`}})
	if strings.Contains(form.body, `id="grccontrol-permissions"`) {
		t.Error("the form: got the workspace's suggestions, want the catalog searched alone")
	}
	unlisted := grcControlPost(b, token, link, url.Values{"kind": {"permission"}, "permission_code": {"zz.not.listed"}})
	status(t, "a code of no entry", unlisted, http.StatusUnprocessableEntity)
	holds(t, "a code of no entry", unlisted.page(t).mainText(), notListed)
	status(t, "a rule's link", grcControlPost(b, token, link, url.Values{"kind": {"sod_rule"}, "sod_rule_id": {id.rule.String()},
		"permission_code": {"zz.not.listed"}}), http.StatusSeeOther)
	if got := asked(); !slices.Equal(got, []string{"permission|"}) {
		t.Errorf("the lists read: got %v, want the permission's once, for the permission's link alone", got)
	}
	status(t, "a permission picked", grcControlPost(b, token, link, url.Values{"kind": {"permission"}, "permission_code": {"payments.run.release"}}),
		http.StatusSeeOther)
	if got := links.Load(); got != 2 {
		t.Errorf("sent: got %d links, want 2: a code of no entry sends nothing", got)
	}
}

// TestCompanyAndUnitFormsPick: a new company chooses its country from
// the workspace's countries and its currency from the API's; an org
// unit chooses its region from its company's tax jurisdictions (asked
// for again with the company on a new unit), under the lookup's
// permission and no read of the configuration; a company whose tax
// codes name none leaves the region typed.
func TestCompanyAndUnitFormsPick(t *testing.T) {
	t.Parallel()
	o, b, token := newOrgUnitStub(t)
	o.perms.Store(picking(orgUnitPerms...))
	asked := o.st.offer(t, nil)
	company := o.company.String()
	co := b.get(ui.NewCompanyPath)
	status(t, "a new company", co, http.StatusOK)
	wantPicks(t, "a new company", co.body, map[string][]string{"company-new-country": {`<select`, `data-erp-pick="list"`},
		"company-new-currency": {`<select`, `data-erp-pick="list"`}})
	holds(t, "a new company", co.body, `<option value="AE">AE United Arab Emirates</option>`, `<option value="EUR">EUR Euro</option>`)
	if got := asked(); !slices.Equal(got, []string{"currency|"}) {
		t.Errorf("a new company: got the lists %v read, want the currencies alone (the countries are the workspace's)", got)
	}
	unit := b.get(ui.NewOrgUnitPath + "?" + ui.FieldCompany + "=" + company)
	status(t, "a new unit", unit, http.StatusOK)
	wantPicks(t, "a new unit", unit.body, map[string][]string{"orgunit-new-region": {`<select`, `hx-include="#orgunit-new-company"`}})
	holds(t, "a new unit", unit.body, `<option value="AE-DU">AE-DU</option>`, `<option value="CA-ON">CA-ON</option>`)
	edit := b.get(ui.OrgUnitPart(o.plant.String(), ui.OrgUnitEdit))
	status(t, "a plant's change", edit, http.StatusOK)
	wantPicks(t, "a plant's change", edit.body, map[string][]string{"orgunit-region": {`<select`}})
	holds(t, "a plant's change", edit.body, `<option selected value="AE-DU">AE-DU</option>`)
	if got, want := asked(), []string{"tax_jurisdiction|" + company, "tax_jurisdiction|" + company}; !slices.Equal(got, want) {
		t.Errorf("the units' forms: got the lists %v read, want %v", got, want)
	}
	created := orgUnitPost(b, token, ui.NewOrgUnitPath, url.Values{ui.FieldCompany: {company}, "kind": {"plant"}, "code": {"P2"}, "name": {"Plant 2"},
		"region": {"AE-DU"}})
	status(t, "a plant created", created, http.StatusSeeOther)
	holds(t, "a plant created", o.body("createOrgUnit"), `"region":"AE-DU"`)
	made := orgUnitPost(b, token, ui.NewCompanyPath, url.Values{"code": {"4000"}, "name": {"Acme FZ"}, "country_code": {"AE"}, "local_currency": {"AED"},
		"fiscal_calendar_id": {o.calendar.String()}})
	status(t, "a company created", made, http.StatusSeeOther)
	holds(t, "a company created", o.body("createLegalEntity"), `"country_code":"AE"`, `"local_currency":"AED"`)

	o.st.mu.Lock()
	o.st.routes["GET /v1/lookups/"] = answer(200, `{"items":[]}`)
	o.st.mu.Unlock()
	none := b.get(ui.OrgUnitPart(o.plant.String(), ui.OrgUnitEdit))
	status(t, "a company without jurisdictions", none, http.StatusOK)
	if got := controlOf(t, none.body, "orgunit-region"); !strings.Contains(got, `<input`) || strings.Contains(got, "data-erp-pick") {
		t.Errorf("a company without jurisdictions: got %s, want the region typed", got)
	}
	fresh := b.get(ui.NewOrgUnitPath + "?" + ui.FieldCompany + "=" + company)
	status(t, "a new unit in a company without jurisdictions", fresh, http.StatusOK)
	if got := controlOf(t, fresh.body, "orgunit-new-region"); !strings.Contains(got, `<input`) || strings.Contains(got, "data-erp-pick") {
		t.Errorf("a new unit in a company without jurisdictions: got %s, want the region typed", got)
	}
}

// TestUserFormPicksItsCurrency: an agent's budget is in a currency
// chosen from the API's, on a new principal's form and an agent's
// change; a person's change, which shows no profile, reads no list.
func TestUserFormPicksItsCurrency(t *testing.T) {
	t.Parallel()
	us, b, token := newUserStub(t)
	us.perms.Store(picking(userPerms...))
	asked := us.st.offer(t, nil)
	fresh := b.get("/users/new")
	status(t, "a new principal", fresh, http.StatusOK)
	wantPicks(t, "a new principal", fresh.body, map[string][]string{"user-currency": {`<select`, `data-erp-pick="list"`}})
	holds(t, "a new principal", fresh.body, `<option value="AED">AED UAE Dirham</option>`)
	agent := b.get(ui.UserEditPath(us.agent.String()))
	status(t, "an agent's change", agent, http.StatusOK)
	wantPicks(t, "an agent's change", agent.body, map[string][]string{"user-currency": {`<select`}})
	wantPicks(t, "an agent's change", agent.body, map[string][]string{"user-model": {`<select`, `data-erp-pick="list"`}})
	holds(t, "an agent's change", agent.body, `<option selected value="EUR">EUR Euro</option>`, `<option value="erp-close">erp-close</option>`)
	if got, want := asked(), []string{"currency|", "currency|", "model_alias|", "model_alias|"}; !slices.Equal(got, want) {
		t.Errorf("the forms: got the lists %v read, want %v", got, want)
	}
	status(t, "a person's change", b.get(ui.UserEditPath(us.person.String())), http.StatusOK)
	if got := asked(); len(got) != 0 {
		t.Errorf("a person's change: got the lists %v read, want none", got)
	}
	made := userPost(b, token, "/users/new", url.Values{"kind": {"agent"}, "display_name": {"Clerk bot"}, "autonomy_level": {"1"},
		"model": {"erp-default"}, "description": {"Files returns"}, "budget": {"10.00"}, "budget_currency": {"AED"}})
	status(t, "an agent created", made, http.StatusSeeOther)
	holds(t, "an agent created", us.body("createPrincipal"), `"currency":"AED"`)
	changed := userPost(b, token, ui.UserEditPath(us.agent.String()), url.Values{"if_match": {`"3"`}, "kind": {"agent"}, "display_name": {"Clerk bot"},
		"autonomy_level": {"1"}, "model": {"erp-default"}, "description": {"Files returns"}, "budget": {"10.00"}, "budget_currency": {"AED"}})
	status(t, "an agent changed", changed, http.StatusSeeOther)
}

// TestRecordsPagesPick: the holds' and the runs' filters and forms
// choose their fiscal year from the company's years, and a hold's
// partner is searched in the business partners and found there by a
// person who may not read partners; a number that is no entry of the
// list is said so and nothing is sent.
func TestRecordsPagesPick(t *testing.T) {
	t.Parallel()
	id, partner := newRecordsIDs(), uuid.New()
	sent := &hookSent{}
	st := recordsStubs(t, id, sent)
	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, picking(recordsAll...)...))
	st.routes["GET /v1/business-partners"] = recordsDenied
	_, b, token := stubStack(t, st)
	asked := st.offer(t, map[string]uuid.UUID{"business_partner BP100": partner})
	co := id.company.String()
	for path, year := range map[string]string{ui.LegalHoldsPath: "holds-year", ui.ArchivingRunsPath: "runs-year"} {
		every := b.get(path)
		status(t, path, every, http.StatusOK)
		wantPicks(t, path, every.body, map[string][]string{year: {`<select`, `data-erp-pick="list"`}})
		holds(t, path, every.body, `<option selected value="">All</option>`, `<option value="2025">2025</option>`)
		one := b.get(path + "?" + ui.FieldCompany + "=" + co + "&" + ui.FieldYear + "=2025")
		status(t, path+" of a year", one, http.StatusOK)
		holds(t, path+" of a year", one.body, `<option selected value="2025">2025 2025-01-01/2025-12-31</option>`)
		if got, want := asked(), []string{"fiscal_year|" + co, "fiscal_year|" + co}; !slices.Equal(got, want) {
			t.Errorf("%s: got the lists %v read, want %v", path, got, want)
		}
	}
	hold := b.get(ui.NewLegalHoldFor(url.Values{ui.FieldCompany: {co}, ui.FieldYear: {"2025"}}))
	status(t, "a new hold", hold, http.StatusOK)
	wantPicks(t, "a new hold", hold.body, map[string][]string{
		"records-hold-year":    {`<select`, `hx-include="#records-hold-company"`},
		"records-hold-partner": {`data-erp-pick="search"`, `hx-get="/lookups/partner"`}})
	holds(t, "a new hold", hold.body, `<option selected value="2025">`)
	run := b.get(ui.NewArchivingRunPath + "?" + ui.FieldCompany + "=" + co)
	status(t, "a new run", run, http.StatusOK)
	wantPicks(t, "a new run", run.body, map[string][]string{"records-run-year": {`<select`, `hx-include="#records-run-company"`}})
	holds(t, "a new run", run.body, `<option value="2026">2026 2026-01-01/2026-12-31</option>`)
	post := func(path string, fields map[string]string) response {
		v := url.Values{ui.FieldIdempotency: {uuid.NewString()}}
		for k, x := range fields {
			v.Set(k, x)
		}
		return hookPostAs(b, token, path, v)
	}
	unlisted := post(ui.NewLegalHoldPath, map[string]string{ui.FieldRecordsScope: "business_partner", ui.FieldRecordsPartner: "NOPE", ui.FieldRecordsReason: "Dispute"})
	status(t, "a partner of no entry", unlisted, http.StatusUnprocessableEntity)
	holds(t, "a partner of no entry", unlisted.page(t).mainText(), notListed)
	if got := sent.last(); got.path != "" {
		t.Errorf("a partner of no entry: got %s written, want nothing sent", got.path)
	}
	placed := post(ui.NewLegalHoldPath, map[string]string{ui.FieldRecordsScope: "business_partner", ui.FieldRecordsPartner: "BP100", ui.FieldRecordsReason: "Dispute"})
	status(t, "a partner picked", placed, http.StatusSeeOther)
	holds(t, "a partner picked", sent.last().body, `"partner_id":"`+partner.String()+`"`)
	started := post(ui.NewArchivingRunPath, map[string]string{ui.FieldCompany: co, ui.FieldRecordsKind: "journal_entry", ui.FieldYear: "2025"})
	status(t, "a run started", started, http.StatusSeeOther)
	holds(t, "a run started", sent.last().body, `"fiscal_year":2025`)

	st.mu.Lock()
	st.routes["GET /v1/lookups/"] = answer(200, `{"items":[]}`)
	st.mu.Unlock()
	none := b.get(ui.NewArchivingRunPath + "?" + ui.FieldCompany + "=" + co)
	status(t, "a company without fiscal years", none, http.StatusOK)
	if got := controlOf(t, none.body, "records-run-year"); !strings.Contains(got, `<input`) || strings.Contains(got, "data-erp-pick") {
		t.Errorf("a company without fiscal years: got %s, want the year typed", got)
	}
}

// TestLegalHoldTakesAPartnerOffTheList: the partners' pick list leaves
// out a partner whose personal data is blocked, the very partner a hold
// is placed on, so a number that is no entry of the list is still taken
// when the partners' own read has a partner under exactly that number
// (ADR-0087 As built, batch 154); the start of a number is not one, and
// nothing is sent for it.
func TestLegalHoldTakesAPartnerOffTheList(t *testing.T) {
	t.Parallel()
	id, listed, blocked := newRecordsIDs(), uuid.New(), uuid.New()
	sent := &hookSent{}
	st := recordsStubs(t, id, sent)
	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, picking(recordsAll...)...))
	st.routes["GET /v1/business-partners"] = answer(200, `{"items":[`+strings.Replace(customerJSON(blocked), "C0001", "BP9", 1)+`]}`)
	_, b, token := stubStack(t, st)
	st.offer(t, map[string]uuid.UUID{"business_partner BP100": listed})
	post := func(partner string) response {
		return hookPostAs(b, token, ui.NewLegalHoldPath, url.Values{ui.FieldIdempotency: {uuid.NewString()}, ui.FieldRecordsScope: {"business_partner"},
			ui.FieldRecordsPartner: {partner}, ui.FieldRecordsReason: {"Dispute"}})
	}
	part := post("BP")
	status(t, "the start of a number", part, http.StatusUnprocessableEntity)
	holds(t, "the start of a number", part.page(t).mainText(), "Choose an entry from the list.")
	if got := sent.last(); got.path != "" {
		t.Errorf("the start of a number: got %s written, want nothing sent", got.path)
	}
	placed := post("BP9")
	status(t, "a partner the list leaves out", placed, http.StatusSeeOther)
	holds(t, "a partner the list leaves out", sent.last().body, `"partner_id":"`+blocked.String()+`"`)
}

// TestNumberingFiltersPick: the number ranges are filtered by a fiscal
// year chosen from the company's, and the country packs by a country
// chosen from the workspace's, which anyone is offered.
func TestNumberingFiltersPick(t *testing.T) {
	t.Parallel()
	x := newNumberingStub()
	st := x.stub()
	st.routes["GET /v1/me"] = answer(200, meJSON(picking(numberingPerms...)...))
	_, b, _ := stubStack(t, st)
	asked := st.offer(t, nil)
	c := x.company.String()
	ranges := b.get("/number-ranges?" + ui.FieldCompany + "=" + c + "&" + ui.FieldYear + "=2026")
	status(t, "the ranges", ranges, http.StatusOK)
	wantPicks(t, "the ranges", ranges.body, map[string][]string{"ranges-year": {`<select`, `data-erp-pick="list"`},
		"ranges-type": {`<select`, `data-erp-pick="list"`}})
	holds(t, "the ranges", ranges.body, `<option value="">All</option>`, `<option selected value="2026">`,
		`<option value="supplier_invoice">supplier_invoice</option>`)
	if got, want := asked(), []string{"fiscal_year|" + c, "number_range_document_type|" + c}; !slices.Equal(got, want) {
		t.Errorf("the ranges: got the lists %v read, want %v", got, want)
	}
	packs := b.get(ui.CountryPacksPath + "?country=ae")
	status(t, "the packs", packs, http.StatusOK)
	wantPicks(t, "the packs", packs.body, map[string][]string{"packs-country": {`<select`, `data-erp-pick="list"`}})
	holds(t, "the packs", packs.body, `<option value="">All</option>`, `<option selected value="AE">AE United Arab Emirates</option>`)
	if got := asked(); len(got) != 0 {
		t.Errorf("the packs: got the lists %v read, want none: the countries are the workspace's", got)
	}
}

// TestAgentRunFormPicks: the form that asks an agent for a run chooses a
// company, a role and a plan category from drop-downs of the tenant's
// and searches a customer and a material, under the lookup's
// permissions alone; a customer picked is sent by its id and shown by
// its number when the address names it by id, a material by its number;
// what is no entry of a searched list is said so at its field with the
// form's key kept and nothing sent.
func TestAgentRunFormPicks(t *testing.T) {
	as, b := newAgentRunStub(t)
	as.perms.Store(picking(agentRunPerms...))
	customer := uuid.New()
	asked := as.st.offer(t, map[string]uuid.UUID{"customer BP100": customer})
	form := b.get("/agent-runs/new?agent=credit-score&parameters.company=1000&parameters.customer=" + customer.String())
	status(t, "the limit's form", form, http.StatusOK)
	wantPicks(t, "the limit's form", form.body, map[string][]string{
		"agentrun-parameters-company":  {`<select`, `data-erp-pick="list"`},
		"agentrun-parameters-customer": {`data-erp-pick="search"`, `hx-get="/lookups/customer"`, `value="BP100"`}})
	holds(t, "the limit's form", form.body, `<option selected value="1000">1000 Acme GmbH</option>`)
	if got, want := asked(), []string{"customer|", "legal_entity|"}; !slices.Equal(got, want) {
		t.Errorf("the limit's form: got the lists %v read, want %v", got, want)
	}
	for agent, id := range map[string]string{"access-roles": "agentrun-parameters-role", "plan": "agentrun-parameters-category"} {
		page := b.get("/agent-runs/new?agent=" + agent)
		status(t, agent, page, http.StatusOK)
		wantPicks(t, agent, page.body, map[string][]string{id: {`<select`, `data-erp-pick="list"`}})
	}
	holds(t, "the plan's form", b.get("/agent-runs/new?agent=plan").body, `<option value="BUDGET">BUDGET Budget</option>`)
	wantPicks(t, "the forecast's form", b.get("/agent-runs/new?agent=demand-forecast").body,
		map[string][]string{"agentrun-parameters-material": {`data-erp-pick="search"`, `hx-get="/lookups/material"`}})

	scored := agentRunAsk(b, "credit-score", url.Values{"parameters.company": {"1000"}, "parameters.customer": {"bp100"}})
	status(t, "a customer picked", scored, http.StatusSeeOther)
	if body, _, _ := as.sent(); !strings.Contains(body, `"customer":"`+customer.String()+`"`) {
		t.Errorf("a customer picked: got %s sent, want the customer by its id", body)
	}
	status(t, "a material picked", agentRunAsk(b, "demand-forecast", url.Values{"parameters.company": {"1000"}, "parameters.material": {"M-100"}}),
		http.StatusSeeOther)
	if body, _, _ := as.sent(); !strings.Contains(body, `"material":"M-100"`) {
		t.Errorf("a material picked: got %s sent, want the material by its number", body)
	}
	before, _, _ := as.sent()
	for agent, fields := range map[string]url.Values{
		"credit-score":    {"parameters.company": {"1000"}, "parameters.customer": {"NOPE"}},
		"demand-forecast": {"parameters.company": {"1000"}, "parameters.material": {"NOPE"}},
	} {
		v := formValues(formTo(b.get("/agent-runs/new?agent="+agent).page(t), "/agent-runs/new"))
		key := v.Get(ui.FieldIdempotency)
		for k, x := range fields {
			v[k] = x
		}
		r := b.do(http.MethodPost, "/agent-runs/new", v)
		status(t, agent+", no entry", r, http.StatusUnprocessableEntity)
		holds(t, agent+", no entry", r.page(t).mainText(), notListed)
		if got := field(formTo(r.page(t), "/agent-runs/new"), ui.FieldIdempotency); got != key {
			t.Errorf("%s, no entry: got the key %q, want %q kept", agent, got, key)
		}
	}
	if after, _, _ := as.sent(); after != before {
		t.Errorf("no entry: got %s sent, want nothing", after)
	}

	as.perms.Store(agentRunPerms)
	typed := agentRunAsk(b, "credit-score", url.Values{"parameters.company": {"1000"}, "parameters.customer": {customer.String()}})
	status(t, "typed, without the lists", typed, http.StatusSeeOther)
	if body, _, _ := as.sent(); !strings.Contains(body, `"customer":"`+customer.String()+`"`) {
		t.Errorf("typed, without the lists: got %s sent, want the id as typed", body)
	}
}
