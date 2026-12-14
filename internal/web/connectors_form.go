package web

import (
	"net/http"
	"strings"

	"github.com/go-faster/jx"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The connector's forms (batch 123, lane connectors; ADR-0017): a new
// connector (createConnector), its kind chosen first as its settings are
// the kind's, and a connector's name, vault reference and settings
// (updateConnector, a merge patch whose settings replace the stored ones
// as a whole, at the version the form was opened at). The vault
// reference names where the credentials are kept (vault:<mount>/tenants/
// <tenant>/<path>#<field>), never the credentials: the API refuses
// anything else, and a reference it refuses is not drawn again, in case
// a value was pasted there by mistake. Every rule of the settings is the
// API's, said beside the field it names with what was typed kept.

// connBarred answers a person who may not manage connectors with the
// form's page that says so (403), reading nothing more; false when they
// may.
func (s *Server) connBarred(w http.ResponseWriter, r *http.Request, p *person, m me, edit bool) bool {
	if m.may(permConnManage) {
		return false
	}
	s.render(w, r, http.StatusForbidden, ui.ConnectorForm(s.page(connFormTitle(edit), ui.ConnectorsPath, p, m), ui.ConnForm{Barred: true, Edit: edit}))
	return true
}

// connFormTitle is the form's page's title.
func connFormTitle(edit bool) i18n.Key {
	if edit {
		return i18n.ConnEditTitle
	}
	return i18n.ConnNew
}

// connNewForm is the new connector's form of the kind holding values,
// under the key ("" for a new one).
func connNewForm(p *person, kind string, values map[string]string, key string) ui.ConnForm {
	return ui.ConnForm{Action: ui.NewConnectorPath, Back: ui.ConnectorsPath, CSRF: p.CSRF, Key: keptOrNew(key), Kind: kind,
		KindName: labelOf(connKinds, kind), Kinds: connKindOptions(kind), Settings: ui.ConnSettingsOf(kind), Values: values}
}

// connNew is the new connector's form: the choice of its kind, or the
// kind's form once the address names it.
func (s *Server) connNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok || s.connBarred(w, r, p, m, false) {
		return
	}
	kind := r.URL.Query().Get(ui.FieldConnKind)
	if !connKindWord.MatchString(kind) {
		kind = ""
	}
	s.render(w, r, http.StatusOK, ui.ConnectorForm(s.page(i18n.ConnNew, ui.ConnectorsPath, p, m), connNewForm(p, kind, map[string]string{}, "")))
}

// connCreate creates the connector: done, the person goes to its page,
// which says so; refused, the form says why with what was typed kept.
func (s *Server) connCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewConnectorPath, i18n.ConnBackList)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.connBarred(w, r, p, m, false) {
		return
	}
	kind := r.PostForm.Get(ui.FieldConnKind)
	if !connKindWord.MatchString(kind) {
		kind = ""
	}
	spec := connSpecSent(r, kind)
	f := connNewForm(p, kind, connSentValues(r, spec), key)
	f.Settings = spec
	shell := s.page(i18n.ConnNew, ui.ConnectorsPath, p, m)
	settings, errs := connSettingsSent(spec, f.Values)
	if f.Errors = errs; kind == "" || len(errs) > 0 {
		s.render(w, r, http.StatusUnprocessableEntity, ui.ConnectorForm(shell, f))
		return
	}
	body := &gen.ConnectorCreate{Kind: kind, Name: f.Values[ui.FieldConnName], Settings: gen.ConnectorCreateSettings(settings),
		SecretRef: optional(f.Values[ui.FieldConnVaultRef])}
	res, err := s.API.CreateConnector(r.Context(), body, gen.CreateConnectorParams{IdempotencyKey: key})
	if got, ok := res.(*gen.ConnectorHeaders); ok {
		http.Redirect(w, r, connPath(got.Response.ID)+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createConnector", res, err); show {
		connRefused(&f, prob, m, i18n.ConnCreateRefused)
		s.render(w, r, int(prob.Status), ui.ConnectorForm(shell, f))
	}
}

// connEditForm is a connector's form holding values, its settings typed
// in spec's fields (as JSON where spec is nil), at the ETag tag under the
// key ("" for a new one).
func connEditForm(p *person, c gen.Connector, tag string, spec []ui.ConnSetting, values map[string]string, key string) ui.ConnForm {
	path := connPath(c.ID)
	return ui.ConnForm{Edit: true, Action: path + "/" + ui.ConnEdit, Back: path, CSRF: p.CSRF, Key: keptOrNew(key), ETag: tag, Kind: c.Kind,
		KindName: labelOf(connKinds, c.Kind), Name: c.Name, Settings: spec, Values: values}
}

// connEdit is a connector's form, holding it as the API gave it: its
// settings in the kind's fields where they hold them exactly, else as
// JSON.
func (s *Server) connEdit(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.connBarred(w, r, p, m, true) {
		return
	}
	c, tag, ok := s.readConn(w, r, p, m, id)
	if !ok {
		return
	}
	spec := ui.ConnSettingsOf(c.Kind)
	values, fits := connValuesOf(c.Kind, c.Settings)
	if !fits {
		spec, values = nil, map[string]string{ui.FieldConnJSON: connJSONOf(c.Settings, true)}
	}
	values[ui.FieldConnName], values[ui.FieldConnVaultRef] = c.Name, c.SecretRef.Or("")
	s.render(w, r, http.StatusOK, ui.ConnectorForm(s.page(i18n.ConnEditTitle, ui.ConnectorsPath, p, m), connEditForm(p, c, tag, spec, values, "")))
}

// connUpdate changes the connector: its name, its settings as a whole and
// its vault reference (none clears it). Done, the person goes to its
// page, which says so; refused, the form says why with what was typed
// kept.
func (s *Server) connUpdate(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.ConnectorEditPath(id.String()), i18n.ConnBackTo)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.connBarred(w, r, p, m, true) {
		return
	}
	c, _, ok := s.readConn(w, r, p, m, id)
	if !ok {
		return
	}
	spec := connSpecSent(r, c.Kind)
	f := connEditForm(p, c, ifMatch, spec, connSentValues(r, spec), key)
	shell := s.page(i18n.ConnEditTitle, ui.ConnectorsPath, p, m)
	settings, errs := connSettingsSent(spec, f.Values)
	if f.Errors = errs; len(errs) > 0 {
		s.render(w, r, http.StatusUnprocessableEntity, ui.ConnectorForm(shell, f))
		return
	}
	body := &gen.ConnectorUpdate{Name: gen.NewOptString(f.Values[ui.FieldConnName]), Settings: gen.NewOptConnectorUpdateSettings(settings),
		SecretRef: gen.NewOptNilString(f.Values[ui.FieldConnVaultRef])}
	if f.Values[ui.FieldConnVaultRef] == "" {
		body.SecretRef.SetToNull()
	}
	res, err := s.API.UpdateConnector(r.Context(), body, gen.UpdateConnectorParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateConnectorOKHeaders); ok {
		http.Redirect(w, r, connPath(id)+"?done=changed", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "updateConnector", res, err); show {
		connRefused(&f, prob, m, i18n.ConnUpdateRefused)
		s.render(w, r, int(prob.Status), ui.ConnectorForm(shell, f))
	}
}

// connSpecSent are the fields the form was sent with: the kind's, none
// (JSON) when the form says so or the kind has none.
func connSpecSent(r *http.Request, kind string) []ui.ConnSetting {
	if r.PostForm.Get(ui.FieldConnMode) == ui.ConnJSON {
		return nil
	}
	return ui.ConnSettingsOf(kind)
}

// connSentValues are the form's fields as sent: the name and the
// reference trimmed, the settings' fields as typed.
func connSentValues(r *http.Request, spec []ui.ConnSetting) map[string]string {
	values := map[string]string{ui.FieldConnName: strings.TrimSpace(r.PostForm.Get(ui.FieldConnName)),
		ui.FieldConnVaultRef: strings.TrimSpace(r.PostForm.Get(ui.FieldConnVaultRef))}
	if spec == nil {
		values[ui.FieldConnJSON] = r.PostForm.Get(ui.FieldConnJSON)
	}
	for _, s := range spec {
		values[ui.FieldConnSetting+s.Key] = r.PostForm.Get(ui.FieldConnSetting + s.Key)
	}
	return values
}

// connSettingsSent are the settings typed, in spec's fields or as JSON,
// and what is wrong with the form (a name is needed).
func connSettingsSent(spec []ui.ConnSetting, values map[string]string) (map[string]jx.Raw, map[string]ui.ConnSaid) {
	var settings map[string]jx.Raw
	errs := map[string]ui.ConnSaid{}
	if spec == nil {
		var wrong i18n.Key
		if settings, wrong = connJSONFrom(values[ui.FieldConnJSON]); wrong != "" {
			errs[ui.FieldConnJSON] = ui.ConnSaid{Key: wrong}
		}
	} else {
		settings, errs = connSettingsFrom(spec, values)
	}
	if values[ui.FieldConnName] == "" {
		errs[ui.FieldConnName] = ui.ConnSaid{Key: i18n.ConnNameNeeded}
	}
	return settings, errs
}

// connRefused puts the API's refusal on the form: explained at its top,
// and each field it names said beside the field in the API's words. The
// form gets a new key (the API keeps its refusal under the one sent), and
// a vault reference refused is not drawn again.
func connRefused(f *ui.ConnForm, prob gen.Problem, m me, title i18n.Key) {
	f.Refusal, f.Key = explainIn(i18n.ConnProblems, title, prob, m), uuid.NewString()
	f.Errors = map[string]ui.ConnSaid{}
	for _, fe := range prob.Errors {
		if name := connFieldOf(fe.Field, f.Settings == nil); name != "" {
			f.Errors[name] = ui.ConnSaid{API: fe.Message}
		}
	}
	if prob.Code == "integration.invalid_secret_ref" {
		f.Values[ui.FieldConnVaultRef] = ""
	}
}

// connFieldOf is the form's field the API's field error names, "" for
// one the form does not have.
func connFieldOf(field string, asJSON bool) string {
	switch {
	case field == "name":
		return ui.FieldConnName
	case field == "secret_ref":
		return ui.FieldConnVaultRef
	case asJSON && strings.HasPrefix(field, "settings"):
		return ui.FieldConnJSON
	case strings.HasPrefix(field, "settings."):
		return ui.FieldConnSetting + strings.TrimPrefix(field, "settings.")
	}
	return ""
}
