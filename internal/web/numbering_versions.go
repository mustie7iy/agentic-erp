package web

import (
	"bytes"
	"cmp"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The configuration versions (list, page) and an entity's custom fields
// (lane numbering, ADR-0004, ADR-0046). A version's document is the
// tenant's whole configuration: the page shows it by section, each
// section's settings flattened to where they are in the document and
// their value as written, a page at a time. Nothing is computed from a
// value: an amount or a rate in the configuration is shown as written.

// numberingSources are the words for how a version came about.
var numberingSources = map[string]i18n.Key{"bootstrap": i18n.NumberingSourceBootstrap, "change_request": i18n.NumberingSourceChange,
	"rollback": i18n.NumberingSourceRollback}

// numberingEntityReads are the permission that reads each extensible
// entity, as getSchema's x-entity-permissions lists them: the active
// version's page links an entity's custom fields for a person who may
// read it, and an entity the list does not know for everyone (the API
// decides).
var numberingEntityReads = map[string]string{"business_partner": permReadSuppliers, "purchase_order": permReadOrders,
	"supplier_invoice": permReadInvoices}

// numberingVersions is the configuration versions' list
// (listConfigVersions), the newest first, of the number and the state
// the query names.
func (s *Server) numberingVersions(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.NumberingVersionList{Number: q.Get(ui.FieldNumber), Active: q.Get(ui.FieldNumberingActive)}
	params := gen.ListConfigVersionsParams{PageSize: gen.NewOptInt32(numberingPageSize)}
	setString(&params.PageToken, q.Get(ui.FieldPage))
	n, wrong := numberIn(l.Number, 1, math.MaxInt32, i18n.NumberingVersionNumberInvalid)
	setNumber(&params.Number, n)
	l.NumberError = wrong
	switch l.Active {
	case "":
	case ui.NumberingActive, ui.NumberingInactive:
		params.IsActive = gen.NewOptBool(l.Active == ui.NumberingActive)
	default:
		l.Invalid = true
	}
	l.Invalid = l.Invalid || wrong != ""
	status := http.StatusOK
	if l.Invalid {
		status = http.StatusBadRequest
	} else {
		res, err := s.API.ListConfigVersions(ctx, params)
		page, isPage := res.(*gen.ConfigVersionPage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listConfigVersions", res, err)
			if !show {
				return
			}
			l.Refusal, status = explain(i18n.NumberingVersionsRefused, prob, m), int(prob.Status)
		} else {
			ids := make([]uuid.UUID, 0, len(page.Items))
			for _, v := range page.Items {
				ids = append(ids, v.ActivatedBy)
			}
			names := s.names(ctx, p, ids)
			for _, v := range page.Items {
				l.Rows = append(l.Rows, numberingVersionRow(v, names, m))
			}
			l.More = nextList(ui.ConfigVersionsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.ConfigVersions(s.page(i18n.NumberingVersionsTitle, ui.ConfigVersionsPath, p, m), l))
}

// numberingVersionRow is a version as the list and its page show it: who
// activated it by name, and the change request behind it for a person
// who reads them.
func numberingVersionRow(v gen.ConfigVersion, names map[uuid.UUID]ui.Name, m me) ui.NumberingVersionRow {
	row := ui.NumberingVersionRow{Path: ui.ConfigVersionPath(v.ID.String()), Number: v.Number, Source: labelOf(numberingSources, v.Source),
		Active: v.IsActive, ActivatedAt: v.ActivatedAt, ActivatedBy: names[v.ActivatedBy]}
	if cr, ok := v.ChangeRequestID.Get(); ok && m.may(permReadConfig) {
		row.Change = ui.ChangeRequestPath(cr.String())
	}
	return row
}

// numberingVersion is one configuration version (getConfigVersion): its
// document's sections, the chosen section's settings from the one the
// query names, and on the active version the custom fields it declares.
// A section the document does not have, or a first setting beyond the
// section, is refused before anything is shown.
func (s *Server) numberingVersion(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx := r.Context()
	res, err := s.API.GetConfigVersion(ctx, gen.GetConfigVersionParams{ID: id})
	got, ok := res.(*gen.ConfigVersionHeaders)
	if !ok {
		s.masterRefused(w, r, p, m, "getConfigVersion", res, err, i18n.NumberingVersionTitle, i18n.NumberingVersionRefused, ui.ConfigVersionsPath,
			i18n.NumberingNavVersions)
		return
	}
	v := got.Response
	vp := ui.NumberingVersionPage{Row: numberingVersionRow(v, s.names(ctx, p, []uuid.UUID{v.ActivatedBy}), m)}
	if from, ok := v.RestoredFrom.Get(); ok {
		vp.RestoredFrom, vp.Restored = from, ui.ConfigVersionsFor(url.Values{ui.FieldNumber: {strconv.Itoa(int(from))}})
	}
	if v.IsActive {
		vp.Custom = numberingCustomLinks(v.Document["extensions"], m)
	}
	if !numberingSections(&vp, v.Document, r.URL.Query()) {
		s.render(w, r, http.StatusBadRequest, ui.RefusalScreen(s.page(i18n.NumberingVersionTitle, ui.ConfigVersionsPath, p, m),
			i18n.NumberingVersionRefused, ui.ConfigVersionPath(id.String()), i18n.NumberingVersionTitle,
			ui.Refusal{Title: i18n.NumberingVersionRefused, Message: i18n.NumberingSectionInvalid}))
		return
	}
	s.render(w, r, http.StatusOK, ui.ConfigVersion(s.page(i18n.NumberingVersionTitle, ui.ConfigVersionsPath, p, m), vp))
}

// numberingSections fills the page's sections, by name, and the chosen
// one's settings from the first the query names; false when the document
// has no such section or the section no such setting.
func numberingSections(vp *ui.NumberingVersionPage, doc gen.ConfigVersionDocument, q url.Values) bool {
	path := vp.Row.Path
	chosen := q.Get(ui.FieldNumberingSection)
	names := make([]string, 0, len(doc))
	for name := range doc {
		names = append(names, name)
	}
	slices.Sort(names)
	var settings []ui.NumberingSetting
	for _, name := range names {
		flat := numberingFlatten(name, doc[name])
		vp.Sections = append(vp.Sections, ui.NumberingSection{Name: name, Settings: len(flat), Current: name == chosen,
			Path: path + "?" + url.Values{ui.FieldNumberingSection: {name}}.Encode()})
		if name == chosen {
			settings = flat
		}
	}
	if chosen == "" {
		return true
	}
	at, err := strconv.Atoi(cmp.Or(q.Get(ui.FieldNumberingAt), "0"))
	if settings == nil || err != nil || at < 0 || at >= len(settings) {
		return false
	}
	vp.Section, vp.At, vp.Total = chosen, at, len(settings)
	vp.Settings = settings[at:min(at+numberingPageSize, len(settings))]
	page := func(from int) string {
		return path + "?" + url.Values{ui.FieldNumberingSection: {chosen}, ui.FieldNumberingAt: {strconv.Itoa(from)}}.Encode()
	}
	if at > 0 {
		vp.Prev = page(max(0, at-numberingPageSize))
	}
	if at+numberingPageSize < len(settings) {
		vp.Next = page(at + numberingPageSize)
	}
	return true
}

// numberingFlatten is a section's settings: every value of raw with where
// it is under name (companies[0].code), objects' keys in order. An empty
// object or list is a setting of its own, written as such, so a section
// always shows what it holds; a value that is no JSON (the API never
// sends one) is shown as it came.
func numberingFlatten(name string, raw []byte) []ui.NumberingSetting {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return []ui.NumberingSetting{{Path: name, Value: string(raw)}}
	}
	var out []ui.NumberingSetting
	numberingWalk(name, v, &out)
	return out
}

// numberingWalk adds v's settings under path to out.
func numberingWalk(path string, v any, out *[]ui.NumberingSetting) {
	switch t := v.(type) {
	case map[string]any:
		if len(t) == 0 {
			*out = append(*out, ui.NumberingSetting{Path: path, Value: "{}"})
		}
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			numberingWalk(path+"."+k, t[k], out)
		}
	case []any:
		if len(t) == 0 {
			*out = append(*out, ui.NumberingSetting{Path: path, Value: "[]"})
		}
		for i, e := range t {
			numberingWalk(path+"["+strconv.Itoa(i)+"]", e, out)
		}
	case string:
		*out = append(*out, ui.NumberingSetting{Path: path, Value: t})
	case nil:
		*out = append(*out, ui.NumberingSetting{Path: path, Value: "null"})
	default: // a json.Number as written, or a bool
		*out = append(*out, ui.NumberingSetting{Path: path, Value: numberingScalar(t)})
	}
}

// numberingScalar is a number as the document writes it, or a flag.
func numberingScalar(v any) string {
	if n, ok := v.(json.Number); ok {
		return n.String()
	}
	b, _ := v.(bool) // the decoder's last kind of value: a flag
	return strconv.FormatBool(b)
}

// numberingCustomLinks are the entities the version's extensions declare
// custom fields for, by name, each the person may read; none where the
// version has no extensions or they are not an object.
func numberingCustomLinks(raw []byte, m me) []ui.NumberingCustomLink {
	var schemas map[string]json.RawMessage
	if json.Unmarshal(raw, &schemas) != nil {
		return nil // no extensions, or none the page can name: there is nothing to link
	}
	entities := make([]string, 0, len(schemas))
	for e := range schemas {
		if perm, known := numberingEntityReads[e]; !known || m.may(perm) {
			entities = append(entities, e)
		}
	}
	slices.Sort(entities)
	out := make([]ui.NumberingCustomLink, 0, len(entities))
	for _, e := range entities {
		out = append(out, ui.NumberingCustomLink{Entity: e, Path: ui.CustomFieldsOf(e)})
	}
	return out
}

// numberingCustom is an entity's custom fields in the active
// configuration version (getSchema).
func (s *Server) numberingCustom(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	entity := r.PathValue("entity")
	res, err := s.API.GetSchema(r.Context(), gen.GetSchemaParams{Entity: entity})
	got, ok := res.(*gen.CustomFieldSchemaHeaders)
	if !ok {
		s.masterRefused(w, r, p, m, "getSchema", res, err, i18n.NumberingCustomTitle, i18n.NumberingCustomRefused, ui.ConfigVersionsPath,
			i18n.NumberingNavVersions)
		return
	}
	sc := got.Response
	cp := ui.NumberingCustomPage{Entity: sc.Entity, Version: sc.Version, ConfigVersion: sc.ConfigVersion,
		Versions: ui.ConfigVersionsFor(url.Values{ui.FieldNumber: {strconv.Itoa(int(sc.ConfigVersion))}}), Fields: numberingFields(sc.Schema)}
	s.render(w, r, http.StatusOK, ui.CustomFields(s.page(i18n.NumberingCustomTitle, ui.ConfigVersionsPath, p, m), cp))
}

// numberingProperty is a custom field as the schema's restricted JSON
// Schema declares it (ADR-0046); its limits stay as written.
type numberingProperty struct {
	Type        string      `json:"type"`
	Format      string      `json:"format"`
	MaxLength   int         `json:"maxLength"`
	Enum        []string    `json:"enum"`
	Minimum     json.Number `json:"minimum"`
	Maximum     json.Number `json:"maximum"`
	Title       string      `json:"title"`
	Description string      `json:"description"`
	PII         string      `json:"x-pii"`
	CostObject  string      `json:"x-cost-object"`
}

// numberingFields are the schema's fields by name, each required one so
// marked; a part the page cannot read (the API never sends one) shows no
// field rather than a wrong one.
func numberingFields(schema gen.CustomFieldSchemaSchema) []ui.NumberingField {
	var props map[string]numberingProperty
	var required []string
	for key, into := range map[string]any{"properties": &props, "required": &required} {
		if raw, given := schema[key]; given && json.Unmarshal(raw, into) != nil {
			return nil // a schema the contract does not describe: no field is better than a wrong one
		}
	}
	names := make([]string, 0, len(props))
	for n := range props {
		names = append(names, n)
	}
	slices.Sort(names)
	out := make([]ui.NumberingField, 0, len(names))
	for _, n := range names {
		pr := props[n]
		out = append(out, ui.NumberingField{Name: n, Title: pr.Title, Description: pr.Description, Type: pr.Type, Format: pr.Format,
			Required: slices.Contains(required, n), PII: pr.PII, CostObject: pr.CostObject, MaxLength: pr.MaxLength, Minimum: pr.Minimum.String(),
			Maximum: pr.Maximum.String(), Enum: pr.Enum})
	}
	return out
}
