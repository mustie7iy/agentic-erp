package web

import (
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A connector's page (getConnector; batch 123, lane connectors): what it
// is, the reference to its credentials in the tenant's vault, its
// settings, and its enable and disable (enableConnector,
// disableConnector), each at the version the page read with the form's
// own idempotency key. Disabling stops the connector's exchange and its
// queued messages wait: a danger, its reason the API records being its
// confirmation. Done, the page says so; refused, it is drawn again fresh
// from the API with the refusal and the reason typed.

// connDone is the notice of what was just done, by the address's word.
var connDone = map[string]i18n.Key{"created": i18n.ConnDoneCreated, "changed": i18n.ConnDoneChanged, "enabled": i18n.ConnDoneEnabled,
	"disabled": i18n.ConnDoneDisabled}

// connTyped is the disable's reason as typed, what is wrong with it, and
// the key it was sent with when the screen refused it (kept: nothing was
// sent under it).
type connTyped struct {
	reason string
	wrong  i18n.Key
	key    string
}

// connDoc is a connector's page.
func (s *Server) connDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showConn(w, r, p, m, id, http.StatusOK, connTyped{}, nil)
}

// connRead is how a connector's first read answers a refusal: on a page
// of its own with the way back to the list.
var connRead = docRead{op: "getConnector", list: ui.ConnectorsPath, title: i18n.ConnDocTitle, heading: i18n.ConnDocRefused, back: i18n.ConnBackList}

// readConn reads the connector and its ETag (the version's where the API
// sends none). ok is false when the answer is already written: not
// found, or the refusal on a page of its own.
func (s *Server) readConn(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.Connector, string, bool) {
	res, err := s.API.GetConnector(r.Context(), gen.GetConnectorParams{ID: id})
	return readTagged(s, w, r, p, m, connRead, res, err, func(got *gen.GetConnectorOKHeaders) (gen.Connector, string) {
		return got.Response, got.ETag.Or(etag.Format(got.Response.Version))
	})
}

// showConn reads the connector and renders its page with status: its
// actions fresh (the connector's current ETag), the reason typed, and the
// API's refusal of what was asked.
func (s *Server) showConn(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t connTyped, refused *ui.Refusal) {
	c, tag, ok := s.readConn(w, r, p, m, id)
	if !ok {
		return
	}
	cp := connPageOf(c, m, p, tag, t)
	cp.Done, cp.Refusal = connDone[r.URL.Query().Get("done")], refused
	s.render(w, r, status, ui.Connector(s.page(i18n.ConnDocTitle, ui.ConnectorsPath, p, m), cp))
}

// connPageOf is the connector as its page shows it, with the actions a
// person who may manage connectors has in its status: its form, enable a
// disabled one, disable an active one; and the messages of a wms, tms or
// gts connector.
func connPageOf(c gen.Connector, m me, p *person, tag string, t connTyped) ui.ConnPage {
	path := connPath(c.ID)
	cp := ui.ConnPage{Path: path, Name: c.Name, Kind: labelOf(connKinds, c.Kind), Status: labelOf(connStatuses, c.Status), State: c.Status,
		Ref: c.SecretRef.Or(""), Created: c.CreatedAt, Updated: c.UpdatedAt, Reason: t.reason, ReasonErr: t.wrong}
	cp.Settings, cp.JSON = connShownOf(c.Kind, c.Settings)
	if ui.ConnHasMessages(c.Kind) {
		cp.Messages = ui.ConnMessagesFor(url.Values{ui.FieldConnKind: {c.Kind}, ui.FieldConnConnector: {c.ID.String()}})
	}
	if !m.may(permConnManage) {
		return cp
	}
	cp.Edit = ui.ConnectorEditPath(c.ID.String())
	switch c.Status {
	case "active":
		cp.Disable = &ui.ConnAction{Action: path + "/" + ui.ConnDisable, CSRF: p.CSRF, ETag: tag, Key: keptOrNew(t.key)}
	case "disabled":
		cp.Enable = &ui.ConnAction{Action: path + "/" + ui.ConnEnable, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	}
	return cp
}

// connAct is a posted action's connector, If-Match and idempotency key,
// and who sends it; ok is false when the answer is already written.
func (s *Server) connAct(w http.ResponseWriter, r *http.Request, p *person) (id uuid.UUID, ifMatch, key string, m me, ok bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return uuid.Nil, "", "", me{}, false
	}
	if ifMatch, key, ok = s.formFields(w, r, connPath(id), i18n.ConnBackTo); !ok {
		return uuid.Nil, "", "", me{}, false
	}
	m, ok = s.whoami(w, r, p)
	return id, ifMatch, key, m, ok
}

// connEnable enables the connector: it exchanges messages again.
func (s *Server) connEnable(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.connAct(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.EnableConnector(r.Context(), gen.EnableConnectorParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	s.connActed(w, r, p, m, id, "enableConnector", "enabled", connTyped{}, res, err)
}

// connDisable disables the connector for the reason typed, which it
// needs: without one the page says so and nothing is sent.
func (s *Server) connDisable(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.connAct(w, r, p)
	if !ok {
		return
	}
	t := connTyped{reason: r.PostForm.Get(ui.FieldComment)}
	if t.wrong = reasonError(t.reason, true); t.wrong != "" {
		t.key = key
		s.showConn(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.DisableConnector(r.Context(), &gen.ReasonInput{Reason: t.reason},
		gen.DisableConnectorParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	s.connActed(w, r, p, m, id, "disableConnector", "disabled", t, res, err)
}

// connActed answers an action: done, the connector's page saying so;
// refused, the page drawn again with the refusal and the reason typed
// (its form under a new key: the API keeps its refusal under the one
// sent).
func (s *Server) connActed(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, op, done string, t connTyped, res any,
	err error) {
	if _, ok := res.(*gen.UpdateConnectorOKHeaders); ok {
		http.Redirect(w, r, connPath(id)+"?done="+done, http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, op, res, err); show {
		t.key = ""
		s.showConn(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.ConnProblems, i18n.ConnActionRefused, prob, m))
	}
}
