package web

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The movement's form as a form of pick lists (movements_picked.go)
// against the movement's stub with the API's lookup: what the form
// reads and offers, what a send finds through the lists, and what it
// refuses before any call.

// newMovementPickStub is the movement's stub for a person who holds the
// permissions and the lookup's own, with the company listed and the pick
// lists of its plants P100 and P200, their storage locations P100/FG01
// and P200/FG02, the material M-100 and the cost center CC-100, each by
// the stub's ids; MKT is a cost center the list names without an id.
func newMovementPickStub(t *testing.T, permissions ...string) *movementStub {
	t.Helper()
	o := newMovementStub(t, append(slices.Clone(permissions), lookupPermissions...)...)
	lists := newLookupStub(t)
	listed := func(code, name string, id uuid.UUID) gen.LookupEntry {
		return gen.LookupEntry{Code: code, Name: name, ID: gen.NewOptUUID(id)}
	}
	lists.lists["material"] = []gen.LookupEntry{listed("M-100", "Bolt M8", o.material)}
	lists.lists["plant"] = []gen.LookupEntry{listed("P100", "Main plant", o.plant), listed("P200", "Second plant", o.other)}
	lists.lists["storage_location"] = []gen.LookupEntry{listed("P100/FG01", "Finished goods", o.location), listed("P200/FG02", "Yard", o.otherLocation)}
	lists.lists["cost_center"] = []gen.LookupEntry{listed("CC-100", "Marketing", o.center), entry("MKT", "Events")}
	o.routes["GET /v1/lookups/"] = lists.serve()
	o.routes["GET /v1/legal-entities"] = answer(200, `{"items":[`+companyJSON(o.company, "2000", "Acme GmbH", "DE", "EUR")+`]}`)
	return o
}

// movementPickPerms are what a person who posts movements from the pick
// lists alone holds: no read of the org units' plants beyond the
// companies, of the materials or of the cost centers.
var movementPickPerms = []string{permReadStock, permMovementPost, permReadCompanies}

// TestMovementFormPicks: a person who reads the pick lists and a company
// gets the form with its company chosen, the company's plants and
// storage locations, the units and the reasons as drop-downs and the
// materials and cost centers searched, with none of the suggestions'
// reads; a person without a company, or without the lookup's
// permission, types the codes as before.
func TestMovementFormPicks(t *testing.T) {
	t.Parallel()
	o := newMovementPickStub(t, movementPickPerms...)
	_, b, _ := o.stack(t)
	r := b.get(ui.NewMovementFor("301"))
	status(t, "the form", r, http.StatusOK)
	wantPicks(t, "the form", r.body, map[string][]string{
		"movement-company":     {`<select`, `name="legal_entity_id"`},
		"movement-to-plant":    {`<select`, `data-erp-pick="list"`, `hx-get="/lookups/plant"`, `hx-include="#movement-company"`},
		"movement-to-location": {`<select`, `hx-get="/lookups/storage-location"`},
		"movement-reason":      {`<select`, `data-erp-pick="list"`},
		"line-1-item_material": {`data-erp-pick="search"`, `hx-get="/lookups/material"`},
		"line-1-item_plant":    {`<select`, `hx-include="#movement-company"`},
		"line-1-item_location": {`<select`, `data-erp-pick="list"`},
		"line-1-item_unit":     {`<select`, `data-erp-pick="list"`},
	})
	holds(t, "the form", r.body, `<option selected value="`+o.company.String()+`">`, "P100/FG01 Finished goods", "P200 Second plant", "0010 Damaged", "EA Each")
	for _, not := range []string{`id="movement-materials"`, `id="movement-plants"`} {
		if strings.Contains(r.body, not) {
			t.Errorf("the form: got the suggestions %s, want none beside the pick lists", not)
		}
	}
	for _, path := range []string{"/v1/org-units", "/v1/materials", "/v1/cost-centers", "/v1/units-of-measure"} {
		if got := o.query(path); got != nil {
			t.Errorf("the form: got %s read (%v), want the pick lists alone", path, got)
		}
	}
	if got := o.query("/v1/lookups/plant").Get("legal_entity_id"); got != o.company.String() {
		t.Errorf("the plants read: got the company %q, want %s", got, o.company)
	}
	wantPicks(t, "an issue's form", b.get(ui.NewMovementFor("201")).body, map[string][]string{
		"movement-center": {`data-erp-pick="search"`, `hx-get="/lookups/cost-center"`, `hx-include="#movement-company"`}})

	for name, tc := range map[string]struct {
		perms     []string
		companies string
		control   string
	}{
		"no company to read the lists for": {append(slices.Clone(movementPickPerms), lookupPermissions...), `{"items":[]}`, `id="line-1-item_plant"`},
		"the lists not the person's":       {movementPickPerms, "", `data-erp-pick="typed"`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := newMovementStub(t, tc.perms...)
			o.routes["GET /v1/legal-entities"] = answer(200, tc.companies)
			_, b, _ := o.stack(t)
			r := b.get(ui.NewMovementFor("201"))
			status(t, name, r, http.StatusOK)
			holds(t, name, r.body, tc.control, `id="movement-plants"`)
			if strings.Contains(r.body, `id="movement-company"`) || strings.Contains(controlOf(t, r.body, "line-1-item_plant"), "<select") {
				t.Errorf("%s: got the form that picks, want the codes typed", name)
			}
			if tc.companies != "" && strings.Contains(r.body, `data-erp-pick="typed"`) {
				t.Errorf("%s: got the hint of a list not read, want plain fields", name)
			}
		})
	}
}

// TestMovementFormPicked: what a person picked is found in the pick
// lists under the lookup's permissions and sent by its id: an issue with
// its cost center and reason, a transfer between plants and one between
// storage locations; a line without a unit takes its material's base
// unit for a person who may read materials.
func TestMovementFormPicked(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		perms  []string
		kind   string
		header map[string]string
		line   [5]string
		want   []string
	}{
		"an issue": {movementPickPerms, "201", map[string]string{"cost_center": "cc-100", "reason": "0010"}, [5]string{"m-100", "P100", "P100/FG01", "2.5", "EA"},
			[]string{`"movement_type":"201"`, `"material_id":"%material`, `"plant_id":"%plant`, `"storage_location_id":"%location`,
				`"quantity":{"value":"2.5","unit":"EA"}`, `"cost_center_id":"%center`, `"reason_code":"0010"`}},
		"a transfer between plants": {movementPickPerms, "301", map[string]string{"to_plant": "P200", "to_location": "P200/FG02"},
			[5]string{"M-100", "P100", "P100/FG01", "1", "EA"}, []string{`"to_plant_id":"%other`, `"to_storage_location_id":"%yard`}},
		"a transfer between locations": {movementPickPerms, "311", map[string]string{"to_location": "p100/fg01"}, [5]string{"M-100", "P100", "P100/FG01", "1", "EA"},
			[]string{`"to_storage_location_id":"%location`}},
		"the base unit": {append(slices.Clone(movementPickPerms), permReadMaterials), "201", map[string]string{"cost_center": "CC-100"},
			[5]string{"M-100", "P100", "P100/FG01", "1", ""}, []string{`"quantity":{"value":"1","unit":"EA"}`}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := newMovementPickStub(t, tc.perms...)
			made := uuid.New()
			o.routes["POST /v1/material-documents"] = answer(201, movementDocJSON(t, made, tc.kind, nil))
			_, b, token := o.stack(t)
			tc.header[ui.FieldCompany] = o.company.String()
			v := movementSent(token, tc.kind, tc.header, tc.line, tc.line, [5]string{})
			r := b.do(http.MethodPost, ui.NewMovementFor(tc.kind), v)
			if r.status != http.StatusSeeOther || r.location() != movementPath(made)+"?done=posted" {
				t.Fatalf("posted: got %d to %q, want the document's page", r.status, r.location())
			}
			ids := strings.NewReplacer("%material", o.material.String(), "%plant", o.plant.String(), "%location", o.location.String(),
				"%center", o.center.String(), "%other", o.other.String(), "%yard", o.otherLocation.String())
			sent := o.writtenWith(v.Get("idempotency_key"))
			for _, want := range tc.want {
				holds(t, "what was sent", sent, ids.Replace(want))
			}
			if strings.Contains(sent, "to_plant") != (tc.kind == "301") {
				t.Errorf("what was sent: got %q, want a receiving plant only on a transfer between plants", sent)
			}
			if got := o.query("/v1/org-units"); got != nil {
				t.Errorf("the org units: got them read (%v), want the pick lists alone", got)
			}
		})
	}
}

// TestMovementFormPickRefused: what is no entry of its list is said on
// its field and nothing is sent: a form without its company, a material,
// a plant, a storage location, a cost center the lists do not hold, a
// cost center listed without an id, a storage location of another plant,
// where a transfer is received; a line without a unit by a person who
// may not read the material; codes beyond what one send looks up. The
// form drawn again keeps what was chosen.
func TestMovementFormPickRefused(t *testing.T) {
	t.Parallel()
	good := [5]string{"M-100", "P100", "P100/FG01", "1", "EA"}
	for name, tc := range map[string]struct {
		kind   string
		header map[string]string
		line   [5]string
		says   string
	}{
		"no company":                      {"201", map[string]string{"legal_entity_id": "", "cost_center": "CC-100"}, good, "Choose the company."},
		"a material not listed":           {"201", map[string]string{"cost_center": "CC-100"}, [5]string{"NOPE", "P100", "P100/FG01", "1", "EA"}, "Choose an entry from the list."},
		"a plant not listed":              {"201", map[string]string{"cost_center": "CC-100"}, [5]string{"M-100", "P999", "P100/FG01", "1", "EA"}, "Choose an entry from the list."},
		"a location not listed":           {"201", map[string]string{"cost_center": "CC-100"}, [5]string{"M-100", "P100", "P100/XX", "1", "EA"}, "Choose an entry from the list."},
		"a location of another plant":     {"201", map[string]string{"cost_center": "CC-100"}, [5]string{"M-100", "P100", "P200/FG02", "1", "EA"}, "The plant has no active storage location with this code."},
		"a cost center not listed":        {"201", map[string]string{"cost_center": "CC-999"}, good, "Choose an entry from the list."},
		"a cost center without an id":     {"201", map[string]string{"cost_center": "MKT"}, good, "Choose an entry from the list."},
		"received at a plant not listed":  {"301", map[string]string{"to_plant": "P999", "to_location": "P200/FG02"}, good, "Choose an entry from the list."},
		"received at another plant's":     {"301", map[string]string{"to_plant": "P200", "to_location": "P100/FG01"}, good, "The plant has no active storage location with this code."},
		"moved to another plant's":        {"311", map[string]string{"to_location": "P200/FG02"}, good, "The plant has no active storage location with this code."},
		"a unit not chosen, none to read": {"201", map[string]string{"cost_center": "CC-100"}, [5]string{"M-100", "P100", "P100/FG01", "1", ""}, "A quantity needs its unit."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := newMovementPickStub(t, movementPickPerms...)
			_, b, token := o.stack(t)
			header := map[string]string{ui.FieldCompany: o.company.String()}
			for k, v := range tc.header {
				header[k] = v
			}
			action := ui.NewMovementFor(tc.kind)
			r := b.do(http.MethodPost, action, movementSent(token, tc.kind, header, tc.line))
			status(t, name, r, http.StatusUnprocessableEntity)
			holds(t, name, r.page(t).mainText(), tc.says)
			if got := o.written(); got != "" {
				t.Errorf("%s: got %q sent, want nothing", name, got)
			}
			if got := formValues(formTo(r.page(t), action)).Get(ui.FieldMovementPlant); got != tc.line[1] && tc.line[1] != "P999" {
				t.Errorf("%s: got the plant %q kept, want %q", name, got, tc.line[1])
			}
		})
	}

	o := newMovementPickStub(t, append(slices.Clone(movementPickPerms), permReadMaterials)...)
	_, b, token := o.stack(t)
	lines := make([][5]string, 0, maxCodeLookups+1)
	for i := range maxCodeLookups + 1 {
		lines = append(lines, [5]string{"X" + strconv.Itoa(i), "P100", "P100/FG01", "1", ""})
	}
	v := movementSent(token, "201", map[string]string{ui.FieldCompany: o.company.String(), "cost_center": "CC-100"}, lines...)
	many := b.do(http.MethodPost, ui.NewMovementFor("201"), v)
	status(t, "more codes than are looked up", many, http.StatusUnprocessableEntity)
	holds(t, "more codes than are looked up", many.page(t).mainText(), "than are looked up at once")
	if got := o.query("/v1/materials"); got != nil {
		t.Errorf("more codes than are looked up: got the materials read (%v), want none for a material that is no entry", got)
	}
}
