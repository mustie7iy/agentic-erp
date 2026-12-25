package materials_test

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

const unitsPath = "/v1/units-of-measure"

// carton adds the tenant's carton of twelve, counted whole, and returns it
// with its ETag.
func (e env) carton(t *testing.T) (map[string]any, string) {
	t.Helper()
	return e.Must(201, "POST", unitsPath, `{"code": "CT12", "name": "Carton of 12", "decimals": 0, "external_code": "CT"}`, "")
}

// unitCodes are the listed units as "code" each, a tenant's own marked
// "+", a retired one "-".
func unitCodes(t *testing.T, list map[string]any) string {
	t.Helper()
	var out []string
	for _, u := range rows(t, list, "items") {
		c := fmt.Sprint(u["code"])
		if u["standard"] == false {
			c = "+" + c
		}
		if u["retired"] == true {
			c += "-"
		}
		out = append(out, c)
	}
	return strings.Join(out, " ")
}

// TestUnitsOfMeasure: a tenant adds a carton of twelve beside the standard
// units, lists and reads it, gives it to a material as an alternative
// unit, changes its name and external code, retires it (a material keeps
// it, none is given it anew) and takes it back; a unit nothing names is
// removed, one named is not.
func TestUnitsOfMeasure(t *testing.T) {
	e := setup(t)
	ct, tag := e.carton(t)
	fields(t, ct, map[string]any{"code": "CT12", "name": "Carton of 12", "decimals": 0, "external_code": "CT", "standard": false, "retired": false,
		"version": 1})
	if _, ok := ct["dimension"]; ok {
		t.Errorf("dimension: got %v, want none", ct["dimension"])
	}
	if tag != `"1"` {
		t.Errorf("ETag: got %s, want \"1\"", tag)
	}
	id := ct["id"].(string)
	if got := e.audits(t, id, "materials.unit_of_measure.create"); len(got) != 1 || got[0]["code"] != "CT12" {
		t.Errorf("the create's audit: got %v, want one naming CT12", got)
	}
	e.Must(201, "POST", unitsPath, `{"code": "LB", "name": "Pound", "dimension": "mass", "decimals": 3, "external_code": "LBR"}`, "")
	list, _ := e.Must(200, "GET", unitsPath, "", "")
	if got, want := unitCodes(t, list), "BOX CM DAY EA G H KG KWH L M M2 M3 MM PC T +CT12 +LB"; got != want {
		t.Errorf("the units: got %s, want %s", got, want)
	}
	got, _ := e.Must(200, "GET", unitsPath+"/"+id, "", "")
	fields(t, got, map[string]any{"code": "CT12", "version": 1})

	m := e.active(t, map[string]any{"alternative_units": []any{map[string]any{"unit": "CT12", "numerator": 12, "denominator": 1}},
		"base_unit_measures": map[string]any{"gross_weight": "0.5", "weight_unit": "LB"}})
	if u := rows(t, m, "alternative_units"); len(u) != 1 || u[0]["unit_name"] != "Carton of 12" {
		t.Errorf("the material's alternative unit: got %v, want CT12 Carton of 12", u)
	}
	if w := m["base_unit_measures"].(map[string]any)["weight_unit_name"]; w != "Pound" {
		t.Errorf("the base unit's weight unit: got %v, want Pound", w)
	}

	changed, tag := e.Must(200, "PATCH", unitsPath+"/"+id, `{"name": "Carton", "external_code": null, "retired": true}`, tag)
	fields(t, changed, map[string]any{"name": "Carton", "retired": true, "version": 2})
	if _, ok := changed["external_code"]; ok {
		t.Errorf("external code: got %v, want none", changed["external_code"])
	}
	if got := e.audits(t, id, "materials.unit_of_measure.update"); len(got) != 1 {
		t.Errorf("the change's audit: got %d records, want 1", len(got))
	}
	e.Problem(422, "materials.nothing_to_change", "PATCH", unitsPath+"/"+id, `{"retired": true}`, tag)
	e.Problem(412, "request.version_mismatch", "PATCH", unitsPath+"/"+id, `{"name": "Box"}`, `"1"`)
	list, _ = e.Must(200, "GET", unitsPath, "", "")
	if got := unitCodes(t, list); !strings.HasSuffix(got, "+CT12- +LB") {
		t.Errorf("the units: got %s, want CT12 retired", got)
	}
	refused := e.Problem(422, "materials.unit_retired", "POST", path, e.bracket(t, map[string]any{"description": "Steel bracket",
		"alternative_units": []any{map[string]any{"unit": "CT12", "numerator": 12, "denominator": 1}}}), "")
	if field(refused) != "alternative_units[0].unit" {
		t.Errorf("the retired unit's field: got %v, want alternative_units[0].unit", field(refused))
	}
	kept := e.changed(t, m["id"].(string), `{"alternative_units": [{"unit": "CT12", "numerator": 12, "denominator": 1}, {"unit": "BOX", "numerator": 20, "denominator": 1}]}`)
	if got := units(t, kept); got != "BOX 20/1 CT12 12/1" {
		t.Errorf("the material keeps its retired unit: got %s, want BOX 20/1 CT12 12/1", got)
	}
	_, tag = e.Must(200, "PATCH", unitsPath+"/"+id, `{"retired": false}`, tag)
	coded, tag := e.Must(200, "PATCH", unitsPath+"/"+id, `{"external_code": "CTN"}`, tag)
	fields(t, coded, map[string]any{"external_code": "CTN", "retired": false, "version": 4})

	inUse := e.Problem(409, "materials.unit_in_use", "POST", unitsPath+"/"+id+":remove", "", tag)
	if !strings.Contains(fmt.Sprint(inUse["detail"]), "Retire it instead") {
		t.Errorf("in use: got %v, want retiring it suggested", inUse["detail"])
	}
	bag, bagTag := e.Must(201, "POST", unitsPath, `{"code": "BG", "name": "Bag", "decimals": 0}`, "")
	removed, _ := e.Must(200, "POST", unitsPath+"/"+bag["id"].(string)+":remove", "", bagTag)
	fields(t, removed, map[string]any{"code": "BG", "version": 2})
	e.Problem(404, "request.not_found", "GET", unitsPath+"/"+bag["id"].(string), "", "")
	e.Problem(404, "request.not_found", "GET", unitsPath+"/"+uuid.NewString(), "", "")
	e.Problem(409, "materials.unit_taken", "POST", unitsPath, `{"code": "BG", "name": "Bag", "decimals": 0}`, "")
	e.Problem(409, "materials.unit_taken", "POST", unitsPath, `{"code": "EA", "name": "Each", "decimals": 0}`, "")
	e.Problem(409, "materials.unit_taken", "POST", unitsPath, `{"code": "CT12", "name": "Carton", "decimals": 0}`, "")
	e.Problem(422, "materials.unknown_dimension", "POST", unitsPath, `{"code": "X1", "name": "X", "dimension": "weight", "decimals": 0}`, "")
	if got := e.audits(t, bag["id"].(string), "materials.unit_of_measure.remove"); len(got) != 1 {
		t.Errorf("the removal's audit: got %d records, want 1", len(got))
	}
}

// TestUnitsOfMeasureBounded: a tenant has at most 500 units of its own.
func TestUnitsOfMeasureBounded(t *testing.T) {
	e := setup(t)
	pgtest.Exec(t, `INSERT INTO materials.unit_of_measure (tenant_id, id, code, name, decimals, created_by, updated_by)
		SELECT $1, gen_random_uuid(), 'U' || n, 'Unit ' || n, 0, $1, $1 FROM generate_series(1, 500) AS n`, e.Tenant.ID)
	e.Problem(409, "materials.too_many_units", "POST", unitsPath, `{"code": "CT12", "name": "Carton of 12", "decimals": 0}`, "")
}

// TestUnitDecimals: a quantity in a tenant's unit has no more decimals
// than the unit has, nor its value in a base unit of the tenant's; a
// standard unit takes six.
func TestUnitDecimals(t *testing.T) {
	e := setup(t)
	e.carton(t)
	e.Must(201, "POST", unitsPath, `{"code": "RL", "name": "Roll", "decimals": 1}`, "")
	cartons := e.active(t, map[string]any{"alternative_units": []any{map[string]any{"unit": "CT12", "numerator": 12, "denominator": 1}}})
	rolls := e.active(t, map[string]any{"description": "Tape", "base_unit": "RL",
		"alternative_units": []any{map[string]any{"unit": "M", "numerator": 1, "denominator": 50}}})
	var ms map[uuid.UUID]materials.Material
	if err := e.inRequest(t, func(ctx context.Context) error {
		var err error
		ms, err = materials.Materials{}.Materials(ctx, []uuid.UUID{uuid.MustParse(cartons["id"].(string)), uuid.MustParse(rolls["id"].(string))})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	byDescription := map[string]materials.Material{}
	for _, m := range ms {
		byDescription[m.Description] = m
	}
	for name, c := range map[string]struct {
		material, quantity, unit string
		want                     string // "": refused
	}{
		"whole cartons":         {"Machined bracket M10", "2", "CT12", "24.000000"},
		"half a carton":         {"Machined bracket M10", "0.5", "CT12", ""},
		"a part of an each":     {"Machined bracket M10", "0.25", "EA", "0.250000"},
		"a tenth of a roll":     {"Tape", "0.1", "RL", "0.100000"},
		"a hundredth of a roll": {"Tape", "0.01", "RL", ""},
		"5 metres of a roll":    {"Tape", "5", "M", "0.100000"},
		"1 metre of a roll":     {"Tape", "1", "M", ""},
	} {
		t.Run(name, func(t *testing.T) {
			q, _ := new(big.Rat).SetString(c.quantity)
			got, err := byDescription[c.material].Convert(q, c.unit)
			switch {
			case c.want == "" && !errors.Is(err, materials.ErrInexact):
				t.Errorf("got %v, %v, want ErrInexact", got, err)
			case c.want != "" && (err != nil || got.FloatString(6) != c.want):
				t.Errorf("got %v, %v, want %s", got, err, c.want)
			}
		})
	}
}

// TestUnitsOfMeasureFailures: every database failure of the unit
// operations is an error, as is a call outside a unit of work.
func TestUnitsOfMeasureFailures(t *testing.T) {
	e := setup(t)
	h := endpoints(t)
	ct, _ := e.carton(t)
	id := uuid.MustParse(ct["id"].(string))
	bag, _ := e.Must(201, "POST", unitsPath, `{"code": "BG", "name": "Bag", "decimals": 0}`, "")
	calls := map[string]func(ctx context.Context) error{
		"list": func(ctx context.Context) error { _, err := h.ListUnitsOfMeasure(ctx); return err },
		"create": func(ctx context.Context) error {
			_, err := h.CreateUnitOfMeasure(ctx, &gen.UnitOfMeasureCreate{Code: "PAL", Name: "Pallet", Decimals: 0,
				Dimension: gen.NewOptString("count")}, gen.CreateUnitOfMeasureParams{})
			return err
		},
		"get": func(ctx context.Context) error {
			_, err := h.GetUnitOfMeasure(ctx, gen.GetUnitOfMeasureParams{ID: id})
			return err
		},
		"update": func(ctx context.Context) error {
			_, err := h.UpdateUnitOfMeasure(ctx, &gen.UnitOfMeasureUpdate{Name: gen.NewOptString("Carton")},
				gen.UpdateUnitOfMeasureParams{ID: id, IfMatch: `"1"`})
			return err
		},
		"remove": func(ctx context.Context) error {
			_, err := h.RemoveUnitOfMeasure(ctx, gen.RemoveUnitOfMeasureParams{ID: uuid.MustParse(bag["id"].(string)), IfMatch: `"1"`})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got nil error, want an error")
			}
			apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, call)
		})
	}
	err := e.inRequest(t, func(ctx context.Context) error {
		_, err := h.RemoveUnitOfMeasure(ctx, gen.RemoveUnitOfMeasureParams{ID: id, IfMatch: `"9"`})
		return err
	})
	if p := problem.From(err); p.Status != 412 {
		t.Errorf("a removal at another version: got %v, want 412", p)
	}
}

// approveRefused has the approvers approve the change's request until one
// approval is refused, and returns the refusal's status and code.
func (e env) approveRefused(t *testing.T, change string) (int, any) {
	t.Helper()
	for _, approver := range []pgtest.Actor{e.Approver, e.Approver2} {
		pending := e.Pending(t, change)
		status, got, _ := e.As(approver).Do("POST", "/v1/approval-requests/"+pending["id"].(string)+":approve", `{"comment": "ok"}`,
			fmt.Sprintf(`"%v"`, pending["version"]))
		if status != 200 {
			return status, got["code"]
		}
	}
	return 200, nil
}

// TestUnitsChangedWhilePending: a change asking for a tenant's unit is
// checked again when it is approved: a unit retired since is not given to
// the material anew, one removed since is unknown, as is a measure's unit
// removed since; the material keeps its units.
func TestUnitsChangedWhilePending(t *testing.T) {
	e := setup(t)
	ct, ctTag := e.carton(t)
	lb, lbTag := e.Must(201, "POST", unitsPath, `{"code": "LB", "name": "Pound", "dimension": "mass", "decimals": 3}`, "")
	bag, bagTag := e.Must(201, "POST", unitsPath, `{"code": "BG", "name": "Bag", "decimals": 0}`, "")
	m := e.active(t, nil)
	id := m["id"].(string)
	for name, c := range map[string]struct {
		body, unit, tag, patch string
		want                   string
	}{
		"retired since": {`{"alternative_units": [{"unit": "CT12", "numerator": 12, "denominator": 1}]}`, ct["id"].(string), ctTag,
			`{"retired": true}`, "materials.unit_retired"},
		"removed since": {`{"alternative_units": [{"unit": "BG", "numerator": 5, "denominator": 1}]}`, bag["id"].(string), bagTag, "",
			"materials.unknown_unit"},
		"a measure's unit removed since": {`{"base_unit_measures": {"gross_weight": "1", "weight_unit": "LB"}}`, lb["id"].(string), lbTag, "",
			"materials.unknown_unit"},
	} {
		t.Run(name, func(t *testing.T) {
			change := e.change(t, id, c.body)
			if c.patch != "" {
				e.Must(200, "PATCH", unitsPath+"/"+c.unit, c.patch, c.tag)
			} else {
				e.Must(200, "POST", unitsPath+"/"+c.unit+":remove", "", c.tag)
			}
			if status, code := e.approveRefused(t, change["id"].(string)); status != 422 || code != c.want {
				t.Errorf("the approval: got %d %v, want 422 %s", status, code, c.want)
			}
			pending := e.Pending(t, change["id"].(string))
			e.As(e.Approver2).Must(200, "POST", "/v1/approval-requests/"+pending["id"].(string)+":reject", `{"comment": "The unit is gone"}`,
				fmt.Sprintf(`"%v"`, pending["version"]))
		})
	}
	after, _ := e.Must(200, "GET", path+"/"+id, "", "")
	if got := units(t, after); got != "BOX 20/1" {
		t.Errorf("the material's units: got %s, want BOX 20/1", got)
	}
}
