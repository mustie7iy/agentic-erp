package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// An internal order's actions (batch 121, lane intorders): its release
// for posting (releaseInternalOrder; SAP KO02's release) and its close
// for good (closeInternalOrder; SAP KO02's technical completion), each at
// the version the page read with the form's own idempotency key. Done,
// the page says so; refused, it is drawn again fresh from the API with
// the refusal. Every rule is the API's: a close needs the order's costs
// settled, which the lane settlements' page does.

// intOrderAct is a posted action's order, If-Match and idempotency key,
// and who sends it; ok is false when the answer is already written.
func (s *Server) intOrderAct(w http.ResponseWriter, r *http.Request, p *person) (id uuid.UUID, ifMatch, key string, m me, ok bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return uuid.Nil, "", "", me{}, false
	}
	if ifMatch, key, ok = s.formFields(w, r, intOrderPath(id), i18n.IntOrderBack); !ok {
		return uuid.Nil, "", "", me{}, false
	}
	m, ok = s.whoami(w, r, p)
	return id, ifMatch, key, m, ok
}

// intOrderRelease releases the order for posting.
func (s *Server) intOrderRelease(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.intOrderAct(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.ReleaseInternalOrder(r.Context(), gen.ReleaseInternalOrderParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	s.intOrderActed(w, r, p, m, id, "releaseInternalOrder", "released", i18n.IntOrderReleaseRefused, res, err)
}

// intOrderClose closes the order for good: it takes no posting after.
func (s *Server) intOrderClose(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.intOrderAct(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.CloseInternalOrder(r.Context(), gen.CloseInternalOrderParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	s.intOrderActed(w, r, p, m, id, "closeInternalOrder", "closed", i18n.IntOrderCloseRefused, res, err)
}

// intOrderActed answers an action: done, the order's page saying so;
// refused, the page drawn again with the refusal.
func (s *Server) intOrderActed(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, op, done string, title i18n.Key, res any,
	err error) {
	if _, ok := res.(*gen.CloseInternalOrderOKHeaders); ok {
		http.Redirect(w, r, intOrderPath(id)+"?done="+done, http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, op, res, err); show {
		s.showIntOrder(w, r, p, m, id, int(prob.Status), explainIn(i18n.IntOrderProblems, title, prob, m))
	}
}
