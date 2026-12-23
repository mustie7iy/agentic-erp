package web

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// invCountJSON is a count document of the status at plant P100's storage
// location P100S, numbered 0100000001, with its items (a JSON list's
// elements) and further fields (a leading comma each).
func invCountJSON(id uuid.UUID, status, items, extra string) string {
	return fmt.Sprintf(`{"id":%q,"version":3,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z",
		"number":"0100000001","legal_entity_id":%q,"company_code":"2000","fiscal_year":2026,"plant_id":%q,"plant_code":"P100","plant_name":"Main plant",
		"storage_location_id":%q,"storage_location_code":"P100S","storage_location_name":"Main store","document_date":"2026-10-22","status":%q,
		"items":[%s]%s}`, id, uuid.New(), uuid.New(), uuid.New(), uuid.New(), status, items, extra)
}

// invCountItemJSON is an item of a count document: 10 EA of the
// material's book quantity (extra: further fields, a leading comma each).
func invCountItemJSON(no int, number, extra string) string {
	return fmt.Sprintf(`{"item_no":%d,"material_id":%q,"material_number":%q,"material_description":"Bracket %s",
		"book_quantity":{"value":"10","unit":"EA"},"count_no":1,"earlier_counts":[],"added":false%s}`, no, uuid.New(), number, number, extra)
}

// invCountedJSON are an item's fields once counted at 8 EA.
const invCountedJSON = `,"counted_quantity":{"value":"8","unit":"EA"},"entry_quantity":{"value":"8","unit":"EA"},
	"counted_at":"2026-10-22T11:00:00Z","counted_by_name":"Avery","reason_code":"DMG"`

// invCountUnitsStub answers listOrgUnits: plant P100, its storage
// location P100S, and a storage location of a plant the page does not
// list.
func invCountUnitsStub(plant, location uuid.UUID) http.HandlerFunc {
	company := uuid.New()
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("kind") == "plant" {
			answer(200, `{"items":[`+orgUnitJSON(plant, company, "plant", "P100", "")+`]}`)(w, r)
			return
		}
		answer(200, `{"items":[`+orgUnitJSON(location, company, "storage_location", "P100S", plant.String())+`,`+
			orgUnitJSON(uuid.New(), company, "storage_location", "P900S", uuid.NewString())+`]}`)(w, r)
	}
}

// invCountMaterialsStub answers listMaterials by number: MA000001 and
// MA000002 are known, MA000500 fails, any other is none.
func invCountMaterialsStub() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch n := r.URL.Query().Get("number"); n {
		case "MA000001", "MA000002":
			answer(200, `{"items":[`+materialJSON(uuid.New(), n, "Bracket")+`]}`)(w, r)
		case "MA000500":
			answer(500, problemJSON(500, "platform.internal"))(w, r)
		default:
			answer(200, `{"items":[]}`)(w, r)
		}
	}
}

// TestInvCountsStubbed: the count documents' list from a stub behind the
// real sign-in: a page of a plant's documents found by a material's
// number, with a next page and a status the workspace does not know; the
// filters asked of the API; the new document offered to a person who
// may create one; filters that are no ids; a material no material has,
// one that cannot be looked up or that the person may not look up; the
// list refused or unavailable.
func TestInvCountsStubbed(t *testing.T) {
	t.Parallel()
	plant, location, doc := uuid.New(), uuid.New(), uuid.New()
	perms := []string{permReadStock, permReadCompanies, permReadMaterials, permInvCountWrite}
	routes := func(perms ...string) map[string]http.HandlerFunc {
		return map[string]http.HandlerFunc{
			"GET /v1/me":        answer(200, meJSON(perms...)),
			"GET /v1/org-units": invCountUnitsStub(plant, location),
			"GET /v1/materials": invCountMaterialsStub(),
			"GET /v1/physical-inventory-documents": answer(200, `{"items":[`+invCountJSON(doc, "pending_approval", invCountItemJSON(1, "MA000001", ""),
				`,"difference_value":{"amount":"1250.00","currency":"EUR"}`)+`,`+invCountJSON(uuid.New(), "archived", "", "")+`],"next_page_token":"c2"}`),
		}
	}
	st := &stubbed{routes: routes(perms...)}
	_, b, _ := stubStack(t, st)
	q := url.Values{"plant_id": {plant.String()}, "storage_location_id": {location.String()}, "material": {"MA000001"}, "reason_code": {"DMG"},
		"status": {"pending_approval"}}
	r := b.get(ui.CountsPath + "?" + q.Encode() + "&page=c1")
	status(t, "the list", r, http.StatusOK)
	l := r.page(t)
	holds(t, "the list", l.mainText(), "Count documents", "New count", "0100000001 2026-10-22 P100 Main plant P100S Main store 1 Waiting for approval 1,250.00 EUR",
		"archived")
	asked := st.asked("status")
	for name, want := range map[string]string{"plant_id": plant.String(), "storage_location_id": location.String(), "status": "pending_approval",
		"reason_code": "DMG", "page_token": "c1", "page_size": "25"} {
		if got := asked.Get(name); got != want {
			t.Errorf("listPhysicalInventoryDocuments %s: got %q, want %q", name, got, want)
		}
	}
	if asked.Get("material_id") == "" {
		t.Error("listPhysicalInventoryDocuments material_id: got none, want the material's id")
	}
	q.Set("page", "c2")
	if want := ui.CountsPath + "?" + q.Encode(); nextPageOf(l, 0) != want {
		t.Errorf("next page: got %q, want %q", nextPageOf(l, 0), want)
	}
	for _, href := range []string{invCountPath(doc), ui.NewCountPath, ui.CountsPath + "?material=MA000001"} {
		if !linked(l, href) {
			t.Errorf("the list: got no link to %s", href)
		}
	}

	for name, tc := range map[string]struct {
		path   string
		perms  []string
		route  string
		answer http.HandlerFunc
		status int
		says   string
		not    string
	}{
		"a plant that is no id":            {"?plant_id=x", perms, "", nil, 400, "A filter in the address is not valid.", ""},
		"a storage location that is no id": {"?storage_location_id=x", perms, "", nil, 400, "A filter in the address is not valid.", ""},
		"a material none has":              {"?material=MA9", perms, "", nil, 200, "No material has this number.", "0100000001"},
		"a material not looked up":         {"?material=MA000500", perms, "", nil, 200, "could not be looked up just now", "0100000001"},
		"materials not readable":           {"?material=MA000001", []string{permReadStock}, "", nil, 200, "needs a permission you do not have", "New count"},
		"no plants to choose": {"", []string{permReadStock, permReadCompanies}, "GET /v1/org-units", answer(500, problemJSON(500, "platform.internal")),
			200, "0100000001", "Every plant"},
		"the list refused": {"", perms, "GET /v1/physical-inventory-documents", answer(403, problemJSON(403, "identity.permission_missing")), 403,
			"The count documents could not be shown", ""},
		"the list unavailable":  {"", perms, "GET /v1/physical-inventory-documents", answer(503, problemJSON(503, "platform.unavailable")), 503, "", ""},
		"who am I, unavailable": {"", perms, "GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")), 503, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rs := routes(tc.perms...)
			if tc.route != "" {
				rs[tc.route] = tc.answer
			}
			_, b, _ := stubStack(t, &stubbed{routes: rs})
			r := b.get(ui.CountsPath + tc.path)
			status(t, name, r, tc.status)
			if tc.says == "" {
				return
			}
			got := r.page(t).mainText()
			holds(t, name, got, tc.says)
			if tc.not != "" && strings.Contains(got, tc.not) {
				t.Errorf("%s: got %q on the page, want it without", name, tc.not)
			}
		})
	}
}

// cycleDueJSON is a count due of the material at storage location P100S
// (extra: further fields, a leading comma each).
func cycleDueJSON(location uuid.UUID, number, extra string) string {
	return fmt.Sprintf(`{"legal_entity_id":%q,"company_code":"2000","plant_id":%q,"plant_code":"P100","storage_location_id":%q,
		"storage_location_code":"P100S","storage_location_name":"Main store","material_id":%q,"material_number":%q,"material_description":"Bracket",
		"indicator_id":%q,"indicator_code":"A","interval_days":30%s}`, uuid.New(), uuid.New(), location, uuid.New(), number, uuid.New(), extra)
}

// TestInvCountsDueStubbed: the counts due from a stub: the first plant's
// when the address names none, each storage location linking to its own;
// a storage location's, whose materials lead to the new document's form
// for a person who may create one; no plant to choose; filters that are
// no ids; the plant refused; the API unavailable.
func TestInvCountsDueStubbed(t *testing.T) {
	t.Parallel()
	plant, location, last := uuid.New(), uuid.New(), uuid.New()
	perms := []string{permReadStock, permReadCompanies, permReadMaterials, permInvCountWrite}
	due := `{"items":[` + cycleDueJSON(location, "MA000001", "") + `,` + cycleDueJSON(location, "MA000002",
		fmt.Sprintf(`,"last_count_id":%q,"last_count_number":"0100000007","last_counted_on":"2026-08-01","due_on":"2026-08-31"`, last)) +
		`],"next_page_token":"d2"}`
	routes := func(perms ...string) map[string]http.HandlerFunc {
		return map[string]http.HandlerFunc{"GET /v1/me": answer(200, meJSON(perms...)), "GET /v1/org-units": invCountUnitsStub(plant, location),
			"GET /v1/cycle-counts-due": answer(200, due)}
	}
	st := &stubbed{routes: routes(perms...)}
	_, b, _ := stubStack(t, st)
	r := b.get(ui.CountsDuePath)
	status(t, "the first plant's", r, http.StatusOK)
	p := r.page(t)
	holds(t, "the first plant's", p.mainText(), "Counts due", "MA000001 Bracket P100S Main store A 30 days Never counted Never counted Due now",
		"MA000002 Bracket P100S Main store A 30 days 0100000007 2026-08-01 2026-08-31")
	if got := st.asked("plant_id").Get("plant_id"); got != plant.String() {
		t.Errorf("listCycleCountsDue plant_id: got %q, want the first plant", got)
	}
	at := ui.InvCountsDueFor(url.Values{ui.FieldPlant: {plant.String()}, ui.FieldInvCountLocation: {location.String()}})
	for _, href := range []string{at, invCountPath(last), ui.MaterialPath("")} {
		if !linked(p, href) {
			t.Errorf("the counts due: got no link to %s", href)
		}
	}
	if linked(p, ui.NewCountPath) {
		t.Error("every storage location's: got the new document's form, want it once one is chosen")
	}
	if want := ui.InvCountsDueFor(url.Values{ui.FieldPlant: {plant.String()}, ui.FieldPage: {"d2"}}); nextPageOf(p, 0) != want {
		t.Errorf("next page: got %q, want %q", nextPageOf(p, 0), want)
	}
	there := b.get(at).page(t)
	if want := ui.NewInvCountFor(plant.String(), location.String(), []string{"MA000001", "MA000002"}); !linked(there, want) {
		t.Errorf("a storage location's: got no link to %s", want)
	}
	if got := st.asked("storage_location_id").Get("storage_location_id"); got != location.String() {
		t.Errorf("listCycleCountsDue storage_location_id: got %q, want the location chosen", got)
	}

	for name, tc := range map[string]struct {
		path   string
		perms  []string
		route  string
		answer http.HandlerFunc
		status int
		says   string
	}{
		"no plant to choose":               {"", []string{permReadStock}, "", nil, 200, "There is no plant to choose"},
		"a plant that is no id":            {"?plant_id=x", perms, "", nil, 400, "A filter in the address is not valid."},
		"a storage location that is no id": {"?storage_location_id=x", perms, "", nil, 400, "A filter in the address is not valid."},
		"the plant refused": {"", perms, "GET /v1/cycle-counts-due", answer(422, problemJSON(422, "inventory.plant_invalid")), 422,
			"The plant is not an active plant"},
		"unavailable":           {"", perms, "GET /v1/cycle-counts-due", answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
		"who am I, unavailable": {"", perms, "GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rs := routes(tc.perms...)
			if tc.route != "" {
				rs[tc.route] = tc.answer
			}
			_, b, _ := stubStack(t, &stubbed{routes: rs})
			r := b.get(ui.CountsDuePath + tc.path)
			status(t, name, r, tc.status)
			if tc.says != "" {
				holds(t, name, r.page(t).mainText(), tc.says)
			}
		})
	}
}

// TestInvCountFormStubbed: the new document's form from a stub, filled
// from the counts due's address; created, the document's page; what is
// wrong said before any call, with what was typed kept; the API's
// refusal in the form's words; no form, and nothing read, for a person
// who may not create count documents.
func TestInvCountFormStubbed(t *testing.T) {
	plant, location, made := uuid.New(), uuid.New(), uuid.New()
	var sent string
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":        answer(200, meJSON(permReadStock, permReadCompanies, permReadMaterials, permInvCountWrite)),
		"GET /v1/org-units": invCountUnitsStub(plant, location),
		"GET /v1/materials": invCountMaterialsStub(),
		"POST /v1/physical-inventory-documents": func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body) // a test's own stub
			sent = r.Header.Get("Idempotency-Key") + " " + string(body)
			answer(201, invCountJSON(made, "counting", "", ""))(w, r)
		},
	}}
	_, b, token := stubStack(t, st)
	r := b.get(ui.NewInvCountFor(plant.String(), location.String(), []string{"MA000001", "MA000002"}))
	status(t, "the form", r, http.StatusOK)
	fp := r.page(t)
	holds(t, "the form", fp.mainText(), "New count", "P100 / P100S Unit", "P900S Unit")
	f := formTo(fp, ui.NewCountPath)
	if got := typedIn(f, "materials"); got != "MA000001 MA000002" {
		t.Errorf("the materials: got %q, want the counts due's", got)
	}
	key := uuid.NewString()
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "storage_location_id": {location.String()}, "materials": {"MA000001, MA000002 MA000001"}}
		for k, vs := range change {
			v[k] = vs
		}
		return v
	}
	done := b.do(http.MethodPost, ui.NewCountPath, form(nil))
	if done.status != http.StatusSeeOther || done.location() != invCountPath(made)+"?done=created" {
		t.Errorf("created: got %d to %q, want the document's page", done.status, done.location())
	}
	holds(t, "what was sent", sent, key, `"plant_id":"`+plant.String()+`"`, `"storage_location_id":"`+location.String()+`"`)
	if n := strings.Count(sent, "material_id"); n != 2 {
		t.Errorf("the materials sent: got %d, want each once", n)
	}
	if strings.Contains(sent, "stock_type") {
		t.Errorf("no stock type chosen: got %q, want none sent (the API's unrestricted)", sent)
	}
	if got := formValues(f).Get("stock_type"); got != "unrestricted" {
		t.Errorf("the stock type offered: got %q, want unrestricted", got)
	}
	b.do(http.MethodPost, ui.NewCountPath, form(url.Values{"stock_type": {"blocked"}}))
	if n := strings.Count(sent, `"stock_type":"blocked"`); n != 2 {
		t.Errorf("blocked stock counted: got %q, want each item's stock type blocked", sent)
	}

	many := ""
	for i := range 101 {
		many += fmt.Sprintf("M%d ", i)
	}
	for name, tc := range map[string]struct {
		change url.Values
		says   string
		kept   string
	}{
		"no storage location":     {url.Values{"storage_location_id": {""}}, "Choose the storage location to count.", "MA000001, MA000002 MA000001"},
		"a storage location none": {url.Values{"storage_location_id": {uuid.NewString()}}, "Choose one of the storage locations listed.", ""},
		"not an id":               {url.Values{"storage_location_id": {"x"}}, "Choose one of the storage locations listed.", ""},
		"no materials":            {url.Values{"materials": {" , "}}, "Enter the number of at least one material.", ""},
		"too many":                {url.Values{"materials": {many}}, "at most 100 materials", ""},
		"numbers none has":        {url.Values{"materials": {"MA000001 MA9 MA10"}}, "No material has these numbers: MA9 MA10", "MA000001 MA9 MA10"},
		"a lookup that fails":     {url.Values{"materials": {"MA000500"}}, "could not be looked up just now", ""},
		"a stock type none":       {url.Values{"stock_type": {"frozen"}}, "Choose a stock type from the list.", ""},
	} {
		t.Run(name, func(t *testing.T) {
			r := b.do(http.MethodPost, ui.NewCountPath, form(tc.change))
			status(t, name, r, http.StatusUnprocessableEntity)
			p := r.page(t)
			holds(t, name, p.mainText(), tc.says)
			if tc.kept != "" {
				if got := typedIn(formTo(p, ui.NewCountPath), "materials"); got != tc.kept {
					t.Errorf("%s: got %q typed, want %q kept", name, got, tc.kept)
				}
			}
		})
	}
	st.routes["POST /v1/physical-inventory-documents"] = answer(409, problemJSON(409, "inventory.count_open"))
	refused := b.do(http.MethodPost, ui.NewCountPath, form(nil))
	status(t, "a material counted already", refused, http.StatusConflict)
	holds(t, "a material counted already", refused.page(t).mainText(), "The count document was not created", "already counted at this storage location")
	st.routes["POST /v1/physical-inventory-documents"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "unavailable", b.do(http.MethodPost, ui.NewCountPath, form(nil)), http.StatusServiceUnavailable)
	status(t, "not the page's form", b.do(http.MethodPost, ui.NewCountPath, form(url.Values{"idempotency_key": {"x"}})), http.StatusBadRequest)

	barred := &stubbed{routes: map[string]http.HandlerFunc{"GET /v1/me": answer(200, meJSON(permReadStock, permReadCompanies))}}
	_, bb, bt := stubStack(t, barred)
	for name, r := range map[string]response{"the form": bb.get(ui.NewCountPath),
		"sent": bb.do(http.MethodPost, ui.NewCountPath, url.Values{"csrf_token": {bt}, "idempotency_key": {key}})} {
		status(t, "barred, "+name, r, http.StatusForbidden)
		if f := formTo(r.page(t), ui.NewCountPath); f != nil {
			t.Errorf("barred, %s: got a form, want none", name)
		}
	}
	if len(barred.queries) != 2 {
		t.Errorf("barred: got %d calls, want who they are alone", len(barred.queries))
	}
	barred.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I, unavailable", bb.get(ui.NewCountPath), http.StatusServiceUnavailable)
	status(t, "who am I, unavailable, sent", bb.do(http.MethodPost, ui.NewCountPath, url.Values{"csrf_token": {bt}, "idempotency_key": {key}}),
		http.StatusServiceUnavailable)
}

// TestInvCountStubbed: a count document's page from a stub: counting,
// recounting another, with an item counted twice and one open, for a
// person who may count (the entry and the recount offered at its
// version); counted, for one who may post (the posting offered);
// waiting for approval, linked to its request; posted, its differences
// and material documents shown, an item handed to a recount document; a
// version the API does not give; not found, refused or unavailable.
func TestInvCountStubbed(t *testing.T) {
	t.Parallel()
	id, first, req, md, rc := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	earlier := `,"count_no":2,"earlier_counts":[{"count_no":1,"counted_quantity":{"value":"7","unit":"EA"},"entry_quantity":{"value":"7","unit":"EA"},
		"counted_at":"2026-10-22T10:30:00Z","counted_by":"` + uuid.NewString() + `","counted_by_name":"Avery","reason_code":"LOST",
		"recounted_at":"2026-10-22T10:45:00Z","recounted_by":"` + uuid.NewString() + `","recounted_by_name":"Blake"}]`
	counting := invCountJSON(id, "counting", strings.Replace(invCountItemJSON(1, "MA000001", invCountedJSON+earlier), `"count_no":1,"earlier_counts":[],`, "", 1)+
		`,`+invCountItemJSON(2, "MA000002", ""), fmt.Sprintf(`,"recount_of_id":%q,"recount_of_number":"0100000000"`, first))
	counted := invCountJSON(id, "counted", invCountItemJSON(1, "MA000001", invCountedJSON), "")
	pending := invCountJSON(id, "pending_approval", invCountItemJSON(1, "MA000001", invCountedJSON),
		fmt.Sprintf(`,"workflow_request_id":%q,"difference_value":{"amount":"1250.00","currency":"EUR"}`, req))
	posted := invCountJSON(id, "posted", invCountItemJSON(1, "MA000001", invCountedJSON+fmt.Sprintf(`,"difference":{"value":"-2","unit":"EA"},
		"difference_value":{"amount":"-5.00","currency":"EUR"},"material_document_id":%q,"material_document_number":"4900000001"`, md))+`,`+
		invCountItemJSON(2, "MA000002", invCountedJSON+fmt.Sprintf(`,"recount_document_id":%q,"recount_document_number":"0100000009",
		"recount_document_status":"counting"`, rc))+`,`+invCountItemJSON(3, "MA000003", invCountedJSON+
		fmt.Sprintf(`,"recount_document_id":%q,"recount_document_number":"0100000010"`, uuid.New())), "")
	all := []string{permReadStock, permReadMaterials, permReadApprovals, permInvCountWrite, permInvCountPost}
	for name, tc := range map[string]struct {
		perms  []string
		answer http.HandlerFunc
		status int
		says   []string
		forms  []string
		links  []string
		not    []string
	}{
		"counting": {all, tagged(`"3"`, counting), 200, []string{"Counting", "Recounts 0100000000", "MA000001 Bracket MA000001 10 EA 8 EA 2 Avery DMG",
			"Earlier counts", "1 MA000001 1 7 EA LOST Avery", "Blake", "Item 2: MA000002 Bracket MA000002 (EA)", "Recount on this document"},
			[]string{"count", "recount"}, []string{invCountPath(first), ui.MaterialPath("")}, []string{"Post the differences"}},
		"counted": {all, tagged(`"3"`, counted), 200, []string{"Counted", "Post the differences", "Posts each item's counted quantity"},
			[]string{"post", "recount"}, nil, []string{"Enter the counts"}},
		"waiting for approval": {all, tagged(`"3"`, pending), 200, []string{"Waiting for approval", "The differences wait for approval",
			"Value for approval 1,250.00 EUR", "Show the approval request"}, nil, []string{ui.ApprovalsPath + "/" + req.String()},
			[]string{"Post the differences", "Enter the counts", "Recount items"}},
		"posted": {[]string{permReadStock}, answer(200, posted), 200, []string{"Posted", "(2) EA (5.00) EUR 4900000001", "4900000001", "0100000009 Counting", "DMG – – – 0100000010"},
			nil, []string{ui.MovementPath(md.String()), invCountPath(rc)}, []string{"Show the approval request"}},
		"nothing counted yet": {all, answer(200, invCountJSON(id, "counting", invCountItemJSON(1, "MA000001", ""), "")), 200,
			[]string{"Enter the counts", "Item 1: MA000001"}, nil, nil, []string{"Recount items"}},
		"blocked stock counted": {[]string{permReadStock}, answer(200, invCountJSON(id, "counting", invCountItemJSON(1, "MA000001", `,"stock_type":"blocked"`)+`,`+
			invCountItemJSON(2, "MA000002", `,"stock_type":"unrestricted"`), "")), 200, []string{"Stock type", "MA000001 Bracket MA000001 Blocked 10 EA"},
			nil, nil, nil},
		"may only read, counting": {[]string{permReadStock}, tagged(`"3"`, counting), 200, []string{"Counting"}, nil, nil,
			[]string{"Enter the counts", "Recount items"}},
		"refused": {all, answer(403, problemJSON(403, "identity.permission_missing")), 403,
			[]string{"The count document could not be shown", "You do not have the permission this needs."}, nil, []string{ui.CountsPath}, nil},
		"not found":   {all, answer(404, problemJSON(404, "request.not_found")), 404, nil, nil, nil, nil},
		"unavailable": {all, answer(503, problemJSON(503, "platform.unavailable")), 503, nil, nil, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, b, _ := stubStack(t, &stubbed{routes: map[string]http.HandlerFunc{"GET /v1/me": answer(200, meJSON(tc.perms...)),
				"GET /v1/physical-inventory-documents/": tc.answer}})
			r := b.get(invCountPath(id))
			status(t, name, r, tc.status)
			if tc.says == nil {
				return
			}
			p := r.page(t)
			got := p.mainText()
			holds(t, name, got, tc.says...)
			for _, not := range tc.not {
				if strings.Contains(got, not) {
					t.Errorf("%s: got %q on the page, want it without", name, not)
				}
			}
			for _, verb := range tc.forms {
				f := formTo(p, invCountPath(id)+"/"+verb)
				if f == nil || field(f, "if_match") != `"3"` || field(f, "idempotency_key") == "" {
					t.Errorf("%s: the %s form: got %v, want it at the version read with a key", name, verb, f)
				}
			}
			for _, href := range tc.links {
				if !linked(p, href) {
					t.Errorf("%s: got no link to %s", name, href)
				}
			}
		})
	}
	_, b, _ := stubStack(t, &stubbed{routes: map[string]http.HandlerFunc{"GET /v1/me": answer(503, problemJSON(503, "platform.unavailable"))}})
	status(t, "who am I, unavailable", b.get(invCountPath(id)), http.StatusServiceUnavailable)
	status(t, "a document that is no id", b.get(ui.CountPath("x")), http.StatusNotFound)
}

// typedIn is what the form's text area of the name holds.
func typedIn(form *html.Node, name string) string {
	v := ""
	walk(form, func(n *html.Node) {
		if n.Data == "textarea" && attrOf(n, "name") == name {
			v = text(n)
		}
	})
	return v
}

// invCountActStub is the API of a person who may count and post, whose
// count document is counting with item 1 counted and item 2 open; act
// answers the document's actions and records what they were sent.
func invCountActStub(id uuid.UUID, sent *string, act http.HandlerFunc) *stubbed {
	doc := invCountJSON(id, "counting", invCountItemJSON(1, "MA000001", invCountedJSON)+`,`+invCountItemJSON(2, "MA000002", ""), "")
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                            answer(200, meJSON(permReadStock, permInvCountWrite, permInvCountPost)),
		"GET /v1/physical-inventory-documents/": tagged(`"3"`, doc),
		"POST /v1/physical-inventory-documents/": func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body) // a test's own stub
			*sent = r.URL.Path + " " + r.Header.Get("If-Match") + " " + r.Header.Get("Idempotency-Key") + " " + string(body)
			act(w, r)
		},
	}}
}

// TestInvCountActionsStubbed: the counts entered, items sent for a
// recount on the document or by a new one, and the differences posted,
// each at the version the form read with its key: done, the page that
// says so; what is wrong said before any call with what was typed kept;
// the API's refusals in the page's words; a form that is not the
// page's; the API unavailable.
func TestInvCountActionsStubbed(t *testing.T) {
	id, other := uuid.New(), uuid.New()
	var sent string
	reply := answer(200, invCountJSON(id, "counted", "", ""))
	st := invCountActStub(id, &sent, func(w http.ResponseWriter, r *http.Request) { reply(w, r) })
	_, b, token := stubStack(t, st)
	key := uuid.NewString()
	send := func(verb string, more url.Values) response {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "if_match": {`"3"`}}
		for k, vs := range more {
			v[k] = vs
		}
		return b.do(http.MethodPost, invCountPath(id)+"/"+verb, v)
	}
	for name, tc := range map[string]struct {
		verb   string
		form   url.Values
		answer http.HandlerFunc
		goes   string
		sent   []string
	}{
		"counted": {ui.InvCountEnter, url.Values{"quantity_2": {"7.5"}, "reason_2": {" lost "}, "quantity_1": {"3"}}, nil, "?done=counted",
			[]string{":enterCount", `"3"`, key, `{"items":[{"item_no":2,"quantity":{"value":"7.5","unit":"EA"},"reason_code":"LOST"}]}`}},
		"recounted here": {ui.InvCountRecount, url.Values{"item": {"1", "x"}, "op": {ui.InvCountRecountHere}}, nil, "?done=recounted",
			[]string{":recount", `{"items":[{"item_no":1}]}`}},
		"recounted by a new document": {ui.InvCountRecount, url.Values{"item": {"1"}, "op": {ui.InvCountRecountDocument}},
			answer(201, invCountJSON(other, "counting", "", "")), "", []string{":createRecountDocument", `{"items":[{"item_no":1}]}`}},
		"posted":  {ui.InvCountPost, nil, nil, "?done=posted", []string{":postDifferences", `"3"`}},
		"pending": {ui.InvCountPost, nil, answer(200, invCountJSON(id, "pending_approval", "", "")), "?done=pending", []string{":postDifferences"}},
	} {
		t.Run(name, func(t *testing.T) {
			reply = answer(200, invCountJSON(id, "posted", "", ""))
			if tc.answer != nil {
				reply = tc.answer
			}
			r := send(tc.verb, tc.form)
			want := invCountPath(id) + tc.goes
			if tc.goes == "" {
				want = invCountPath(other) + "?done=recount_created"
			}
			if r.status != http.StatusSeeOther || r.location() != want {
				t.Errorf("%s: got %d to %q, want %q", name, r.status, r.location(), want)
			}
			holds(t, name, sent, tc.sent...)
		})
	}

	for name, tc := range map[string]struct {
		verb string
		form url.Values
		says string
		kept map[string]string
	}{
		"a quantity that is none": {ui.InvCountEnter, url.Values{"quantity_2": {"seven"}, "reason_2": {"lost"}}, "Enter a quantity of zero or more",
			map[string]string{"quantity_2": "seven", "reason_2": "lost"}},
		"a quantity below zero": {ui.InvCountEnter, url.Values{"quantity_2": {"-1"}}, "Enter a quantity of zero or more", map[string]string{"quantity_2": "-1"}},
		"nothing counted":       {ui.InvCountEnter, url.Values{"quantity_2": {" "}}, "Enter the quantity counted of at least one item.", nil},
		"nothing to recount":    {ui.InvCountRecount, url.Values{"item": {"x"}}, "Choose at least one item to recount.", nil},
	} {
		t.Run(name, func(t *testing.T) {
			sent = ""
			r := send(tc.verb, tc.form)
			status(t, name, r, http.StatusUnprocessableEntity)
			p := r.page(t)
			holds(t, name, p.mainText(), tc.says)
			for f, want := range tc.kept {
				if got := field(formTo(p, invCountPath(id)+"/"+tc.verb), f); got != want {
					t.Errorf("%s: %s got %q, want %q kept", name, f, got, want)
				}
			}
			if sent != "" {
				t.Errorf("%s: got %q sent, want nothing", name, sent)
			}
		})
	}

	for name, tc := range map[string]struct {
		verb   string
		form   url.Values
		status int
		code   string
		says   string
	}{
		"a reason needed":       {ui.InvCountEnter, url.Values{"quantity_2": {"7"}}, 422, "inventory.movement_reason_required", "The counts were not entered"},
		"counted 99 times":      {ui.InvCountRecount, url.Values{"item": {"1"}}, 409, "inventory.recount_limit", "The items were not sent for a recount"},
		"no difference account": {ui.InvCountPost, nil, 422, "inventory.no_inventory_account", "The differences were not posted"},
		"another version":       {ui.InvCountPost, nil, 412, "request.version_mismatch", "send the form again"},
	} {
		t.Run(name, func(t *testing.T) {
			reply = answer(tc.status, problemJSON(tc.status, tc.code))
			r := send(tc.verb, tc.form)
			status(t, name, r, tc.status)
			holds(t, name, r.page(t).mainText(), tc.says, tc.code)
		})
	}
	reply = answer(503, problemJSON(503, "platform.unavailable"))
	for _, verb := range []string{ui.InvCountEnter, ui.InvCountRecount, ui.InvCountPost} {
		status(t, verb+", unavailable", send(verb, url.Values{"quantity_2": {"7"}, "item": {"1"}}), http.StatusServiceUnavailable)
		status(t, verb+", not the page's form", send(verb, url.Values{"if_match": {""}}), http.StatusBadRequest)
		status(t, verb+", a document that is no id", b.do(http.MethodPost, ui.CountPath("x")+"/"+verb, url.Values{"csrf_token": {token}}),
			http.StatusNotFound)
	}
	st.routes["GET /v1/physical-inventory-documents/"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "the document gone", send(ui.InvCountEnter, url.Values{"quantity_2": {"7"}}), http.StatusNotFound)
	st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I, unavailable", send(ui.InvCountPost, nil), http.StatusServiceUnavailable)
}
