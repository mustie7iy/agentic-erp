package web

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// TestCountAgentReadsAreTheAPIs: the counts due offer the count planning
// agent by the permissions the API requires of a person asking for it.
func TestCountAgentReadsAreTheAPIs(t *testing.T) {
	catalog, err := app.Askable()
	if err != nil {
		t.Fatal(err)
	}
	want := slices.DeleteFunc(catalog[countAgent].Requires(), func(perm string) bool { return perm == permReadCompanies })
	if got := slices.Sorted(slices.Values(countAgentReads)); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// countPropStub is agentAdminStub with its open recommendation a count
// proposal: a bolt and a serial-managed wrench at P100/SL01, a nut on the
// materials' second page at P100/SL02, and two lines of reasons, one with
// a tag in it. All three materials are kept at both storage locations.
type countPropStub struct {
	*agentAdminStub
	plant, main, spares, bolt, wrench, nut uuid.UUID
}

var countPropPerms = []string{permReadRecommendations, permDecideRecommendations, permReadMaterials, permReadCompanies, permInvCountWrite}

// countPropLine is a line of the agent's form.
func countPropLine(number, place string, material, location uuid.UUID) string {
	return fmt.Sprintf("Count %s at P100/%s (material %s, storage location %s): class A, 3 movements since 2025-12-30, never counted", number, place, material, location)
}

// materials answers listMaterials: the bolt and the wrench, then the nut.
func (c *countPropStub) materials(t *testing.T) http.HandlerFunc {
	t.Helper()
	places := fmt.Sprintf(`"plants":[{"plant_id":%q,"plant_code":"P100","plant_name":"Toronto","legal_entity_id":%q,"company_code":"3000","receipts_to_quality_inspection":false,
		"storage_locations":[{"storage_location_id":%q,"code":"SL01","name":"Main"},{"storage_location_id":%q,"code":"SL02","name":"Spares"}]}]`,
		c.plant, uuid.New(), c.main, c.spares)
	kept := func(id uuid.UUID, number, description string) string {
		return strings.Replace(materialJSON(id, number, description), `"plants":[]`, places, 1)
	}
	serial := strings.Replace(kept(c.wrench, "MA000011", "Torque wrench"), `"serial_managed":false`, `"serial_managed":true`, 1)
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page_token") == "m2" {
			answer(200, `{"items":[`+kept(c.nut, "MA 9", "Nut M8")+`]}`)(w, r)
			return
		}
		answer(200, `{"items":[`+kept(c.bolt, "MA000001", "Bolt M8")+`,`+serial+`],"next_page_token":"m2"}`)(w, r)
	}
}

func newCountPropStub(t *testing.T) (*countPropStub, *browser) {
	t.Helper()
	as, b := newAgentAdminStub(t)
	c := &countPropStub{agentAdminStub: as, plant: uuid.New(), main: uuid.New(), spares: uuid.New(), bolt: uuid.New(), wrench: uuid.New(), nut: uuid.New()}
	as.perms.Store(countPropPerms)
	line := countPropLine
	as.open.ObjectType, as.open.ObjectID, as.open.Kind = countPlantObject, c.plant, countProposalKind
	as.open.Content = strings.Join([]string{line("MA000001", "SL01", c.bolt, c.main), line("MA000011", "SL01", c.wrench, c.main),
		line("MA 9", "SL02", c.nut, c.spares), "Most of the plant's use.", "Count nothing <b>else</b>."}, "\n")
	as.st.routes["GET /v1/recommendations"] = answerOf(t, &gen.RecommendationPage{Items: []gen.Recommendation{as.open}})
	as.st.routes["GET /v1/materials"] = c.materials(t)
	return c, b
}

// decided answers the decision with h, and keeps what was sent.
func (c *countPropStub) decided(h http.HandlerFunc) {
	c.st.routes["POST /v1/recommendations/"] = h
}

// TestCountProposalStubbed: an open count proposal's page names its
// materials with their pages, sets the agent's reasons apart as plain
// text and offers the decision, and no count yet; without the materials'
// read, or when it fails, the lines stand as text, unconfirmed; without
// the decision's permission the page says so. Followed, it leads to one count document's
// form for each storage location, without the wrench, for a person who may
// create one; ignored, to none.
func TestCountProposalStubbed(t *testing.T) {
	c, b := newCountPropStub(t)
	page := ui.RecommendationPath(c.open.ID.String())
	r := b.get(page)
	status(t, "open", r, http.StatusOK)
	p := r.page(t)
	holds(t, "open", p.mainText(), "Count these materials", "MA000001 Bolt M8 P100/SL01 class A, 3 movements since 2025-12-30, never counted",
		"MA000011 Torque wrench P100/SL01", "Counted by serial number.", "MA 9 Nut M8 P100/SL02", "The agent's reasons",
		"Most of the plant's use. Count nothing <b>else</b>.", "Your decision is recorded and creates nothing.")
	for _, href := range []string{ui.MaterialPath(c.bolt.String()), ui.OrgUnitPath(c.plant.String())} {
		if !linked(p, href) {
			t.Errorf("open: got no link to %s", href)
		}
	}
	if strings.Contains(p.mainText(), c.bolt.String()) || strings.Contains(p.raw, ui.NewCountPath) {
		t.Error("open: got an id in the text or the count offered, want neither before the decision")
	}
	if got := c.st.asked("plant_id").Get("plant_id"); got != c.plant.String() {
		t.Errorf("listMaterials plant_id: got %q, want the proposal's plant", got)
	}
	holds(t, "the list", b.get(ui.RecommendationsPath).page(t).mainText(), "MA000001 (P100/SL01): class A", "Plant")

	read := c.st.routes["GET /v1/materials"]
	c.st.routes["GET /v1/materials"] = answer(503, problemJSON(503, "platform.unavailable"))
	holds(t, "materials unread", b.get(page+"?done=decided").page(t).mainText(), "Some lines could not be confirmed", "MA000001 (P100/SL01): class A", "MA000011 (P100/SL01)")
	if strings.Contains(b.get(page+"?done=decided").body, "is recorded.") {
		t.Error("still open: got the decision said to be recorded, want it once it is")
	}
	c.st.routes["GET /v1/materials"] = read
	c.perms.Store([]string{permReadRecommendations})
	reader := b.get(page).page(t)
	holds(t, "a reader", reader.mainText(), "MA000001")
	if formTo(reader, page+"/decide") != nil || linked(reader, ui.MaterialPath(c.bolt.String())) {
		t.Error("a reader: got the decision or a material's page, want neither")
	}

	c.perms.Store(countPropPerms)
	c.open.Outcome, c.open.DecidedBy = gen.NewOptString("accepted"), gen.NewOptUUID(c.human)
	followed := b.get(page + "?done=decided").page(t)
	holds(t, "followed", followed.mainText(), "Your decision on the recommendation is recorded.", "Count the materials at P100/SL01", "Count the materials at P100/SL02")
	for _, want := range []string{ui.NewInvCountFor(c.plant.String(), c.main.String(), []string{"MA000001"}),
		ui.NewInvCountFor(c.plant.String(), c.spares.String(), []string{"MA 9"})} {
		if !linked(followed, want) {
			t.Errorf("followed: got no link to %s", want)
		}
	}
	c.perms.Store([]string{permReadRecommendations, permReadMaterials})
	if strings.Contains(b.get(page).body, ui.NewCountPath) {
		t.Error("followed, a person who may not count: got the count offered, want none")
	}
	c.perms.Store(countPropPerms)
	c.open.Outcome = gen.NewOptString("ignored")
	if p := b.get(page).page(t); strings.Contains(p.raw, ui.NewCountPath) || formTo(p, page+"/decide") != nil {
		t.Error("ignored: got the count or the decision offered, want neither")
	}
}

// TestCountProposalUnconfirmedStubbed: any agent may record a count
// proposal, so a line is offered for a count only when its material, by
// its number, is kept at the storage location of the code it says, under
// the proposal's plant; and none is when the materials could not all be
// read, the serial-managed one among them. Such lines stand as text.
func TestCountProposalUnconfirmedStubbed(t *testing.T) {
	c, b := newCountPropStub(t)
	page := ui.RecommendationPath(c.open.ID.String())
	c.open.Outcome, c.open.DecidedBy = gen.NewOptString("accepted"), gen.NewOptUUID(c.human)
	good := c.open.Content
	for name, line := range map[string]string{
		"another location's id": countPropLine("MA000001", "SL01", c.bolt, c.spares),
		"no location of its":    countPropLine("MA000001", "SL01", c.bolt, uuid.New()),
		"another number":        countPropLine("MA000002", "SL01", c.bolt, c.main),
		"no material's id":      countPropLine("MA000001", "SL01", uuid.New(), c.main),
	} {
		c.open.Content = line
		p := b.get(page).page(t)
		holds(t, name, p.mainText(), "Some lines could not be confirmed", "An agent wrote this.", "(P100/SL01): class A")
		if strings.Contains(p.raw, ui.NewCountPath) {
			t.Errorf("%s: got the count offered, want none", name)
		}
	}
	c.open.Content, c.open.ObjectID = good, uuid.New()
	if strings.Contains(b.get(page).body, ui.NewCountPath) {
		t.Error("another plant's materials: got the count offered, want none")
	}
	c.open.ObjectID = c.plant
	first := c.materials(t)
	c.st.routes["GET /v1/materials"] = func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("page_token") {
			answer(503, problemJSON(503, "platform.unavailable"))(w, r)
			return
		}
		first(w, r)
	}
	half := b.get(page).page(t)
	holds(t, "the second page unread", half.mainText(), "Some lines could not be confirmed", "MA 9 (P100/SL02)", "Count the materials at P100/SL01")
	if strings.Contains(half.raw, "MA+9") {
		t.Error("the second page unread: got its material offered for a count, want it left out")
	}
	c.st.routes["GET /v1/materials"] = answer(503, problemJSON(503, "platform.unavailable"))
	if strings.Contains(b.get(page).body, ui.NewCountPath) {
		t.Error("the materials unread: got the count offered, want none")
	}
}

// TestCountProposalDecideStubbed: the decision goes to the API with the
// version read and the form's key; without an answer, or with too long a
// comment, it is not sent and the form holds what was typed; a proposal
// decided meanwhile says so; another kind of recommendation is not
// decided here, nor one that is not found, no id's, unread or with a
// broken form; the API down fails the page.
func TestCountProposalDecideStubbed(t *testing.T) {
	c, b := newCountPropStub(t)
	page := ui.RecommendationPath(c.open.ID.String())
	var sent []string
	record := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body) // a test's own stub: a short body read whole
			sent = append(sent, r.URL.Path+" "+r.Header.Get("If-Match")+" "+string(body))
			next(w, r)
		}
	}
	c.decided(record(answerOf(t, &c.accepted)))
	form := formValues(formTo(b.get(page).page(t), page+"/decide"))
	send := func(path, outcome, comment string) response {
		v := url.Values{}
		for k, x := range form {
			v[k] = x
		}
		v.Set(ui.FieldOutcome, outcome)
		v.Set(ui.FieldComment, comment)
		return b.do(http.MethodPost, path, v)
	}
	r := send(page+"/decide", "", "why")
	status(t, "no answer", r, http.StatusUnprocessableEntity)
	holds(t, "no answer", r.page(t).mainText(), "why", "Choose what you did")
	status(t, "too long", send(page+"/decide", "accepted", strings.Repeat("x", 2001)), http.StatusUnprocessableEntity)
	if len(sent) != 0 {
		t.Fatalf("wrong input: got %v sent, want nothing", sent)
	}
	r = send(page+"/decide", "accepted", "Agreed")
	if got := r.header.Get("Location"); r.status != http.StatusSeeOther || got != page+"?done=decided" {
		t.Errorf("decided: got %d to %q, want the page saying so", r.status, got)
	}
	status(t, "decided without a comment", send(page+"/decide", "ignored", ""), http.StatusSeeOther)
	want := []string{"/v1/recommendations/" + c.open.ID.String() + `:decide "1" {"outcome":"accepted","comment":"Agreed"}`,
		"/v1/recommendations/" + c.open.ID.String() + `:decide "1" {"outcome":"ignored"}`}
	if !slices.Equal(sent, want) {
		t.Errorf("sent: got %q, want %q", sent, want)
	}

	for code, problem := range map[int]string{409: "agents.already_decided", 412: "request.version_mismatch"} {
		c.decided(func(w http.ResponseWriter, r *http.Request) { // someone decided it meanwhile
			c.open.Outcome, c.open.DecidedBy = gen.NewOptString("ignored"), gen.NewOptUUID(c.human)
			answer(code, problemJSON(code, problem))(w, r)
		})
		r = send(page+"/decide", "accepted", "Agreed")
		status(t, problem, r, code)
		holds(t, problem, r.page(t).mainText(), "Someone has already decided this recommendation.", "Ignored", "Ada Approver")
		c.open.Outcome, c.open.DecidedBy = gen.OptString{}, gen.OptUUID{}
	}
	c.decided(answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "down", send(page+"/decide", "accepted", ""), http.StatusServiceUnavailable)

	c.decided(record(answerOf(t, &c.accepted)))
	sent = nil
	status(t, "another kind", send(ui.RecommendationDecidePath(c.accepted.ID.String()), "accepted", ""), http.StatusNotFound)
	status(t, "not found", send(ui.RecommendationDecidePath(uuid.NewString()), "accepted", ""), http.StatusNotFound)
	status(t, "no id", send(ui.RecommendationDecidePath("x"), "accepted", ""), http.StatusNotFound)
	key := form.Get("idempotency_key")
	form.Set("idempotency_key", "")
	status(t, "a broken form", send(page+"/decide", "accepted", ""), http.StatusBadRequest)
	form.Set("idempotency_key", key)
	c.st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I, unavailable", send(page+"/decide", "accepted", ""), http.StatusServiceUnavailable)
	if len(sent) != 0 {
		t.Errorf("none of these: got %v sent, want nothing", sent)
	}
}

// TestAskCountAgentStubbed: the counts due lead a person who may ask the
// count planning agent to its form for the plant shown, its company and
// plant filled in; one missing any of the permissions, and one whose
// companies cannot be read, are not led there.
func TestAskCountAgentStubbed(t *testing.T) {
	t.Parallel()
	company, plant := uuid.New(), uuid.New()
	perms := []string{permReadStock, permReadMaterials, permReadCompanies, permAgentRunRequest, permReadRecommendations}
	page := func(t *testing.T, perms []string, companies http.HandlerFunc) page {
		t.Helper()
		st := &stubbed{routes: map[string]http.HandlerFunc{"GET /v1/me": answer(200, meJSON(perms...)),
			"GET /v1/org-units":        answer(200, `{"items":[`+orgUnitJSON(plant, company, "plant", "P100", "")+`]}`),
			"GET /v1/cycle-counts-due": answer(200, `{"items":[]}`), "GET /v1/legal-entities": companies}}
		_, b, _ := stubStack(t, st)
		r := b.get(ui.CountsDuePath)
		status(t, "the counts due", r, http.StatusOK)
		return r.page(t)
	}
	companies := answer(200, `{"items":[`+masterEntityJSON(company, "3000", "active")+`]}`)
	want := ui.NewAgentRunFor(url.Values{ui.FieldAgentRunAgent: {"count-plan"}, ui.FieldAgentRunParam + "company": {"3000"}, ui.FieldAgentRunParam + "plant": {"P100"}})
	if p := page(t, perms, companies); !linked(p, want) {
		t.Errorf("got no link to %s", want)
	}
	for _, missing := range []string{permReadMaterials, permAgentRunRequest, permReadRecommendations} {
		without := slices.DeleteFunc(slices.Clone(perms), func(p string) bool { return p == missing })
		if p := page(t, without, companies); strings.Contains(p.raw, ui.NewAgentRunPath) {
			t.Errorf("without %s: got the agent offered, want none", missing)
		}
	}
	if p := page(t, perms, answer(500, problemJSON(500, "platform.internal"))); strings.Contains(p.raw, ui.NewAgentRunPath) {
		t.Error("companies unread: got the agent offered, want none")
	}
}
