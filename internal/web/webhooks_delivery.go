package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A delivery's page and its redelivery (getWebhookDelivery,
// redeliverWebhookDelivery; ADR-0041): the event, its status and the
// outcome of its last attempt, and for a person who may manage webhooks
// the form that queues it again, at the version read with its own key.
// The API refuses it for a deleted or disabled subscription: the page
// shows that refusal, it does not guess it.

// hookDeliveryIDs are the subscription's and the delivery's ids in the
// address; ok is false when either is none (the answer written).
func (s *Server) hookDeliveryIDs(w http.ResponseWriter, r *http.Request) (sub, delivery uuid.UUID, ok bool) {
	sub, err := uuid.Parse(r.PathValue("id"))
	if err == nil {
		delivery, err = uuid.Parse(r.PathValue("delivery"))
	}
	if err != nil {
		s.notFound(w, r)
		return sub, delivery, false
	}
	return sub, delivery, true
}

// hookDelivery is a delivery's page.
func (s *Server) hookDelivery(w http.ResponseWriter, r *http.Request, p *person) {
	sub, delivery, ok := s.hookDeliveryIDs(w, r)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showHookDelivery(w, r, p, m, sub, delivery, http.StatusOK, nil)
}

// showHookDelivery reads the delivery and renders its page with status,
// its redelivery fresh (its current ETag, a new idempotency key).
func (s *Server) showHookDelivery(w http.ResponseWriter, r *http.Request, p *person, m me, sub, delivery uuid.UUID, status int,
	refused *ui.Refusal) {
	res, err := s.API.GetWebhookDelivery(r.Context(), gen.GetWebhookDeliveryParams{ID: sub, DeliveryID: delivery})
	got, ok := res.(*gen.WebhookDeliveryHeaders)
	if !ok {
		s.hookUnread(w, r, p, m, "getWebhookDelivery", res, err, i18n.HookDeliveryRefused, ui.WebhookPath(sub.String()))
		return
	}
	d := got.Response
	page := ui.HookDeliveryPage{ID: d.ID.String(), Subscription: ui.WebhookPath(sub.String()), Type: d.Type, Event: d.EventID.String(),
		Subject: d.Subject.String(), Status: d.Status, Occurred: d.OccurredAt, Created: d.CreatedAt, Updated: d.UpdatedAt, Attempts: d.Attempts,
		LastStatus: d.LastStatus.Or(0), LastError: d.LastError.Or(""), Next: instantOf(d.NextAttemptAt), Delivered: instantOf(d.DeliveredAt),
		Done: hookDone[r.URL.Query().Get("done")], Refusal: refused}
	if m.may(permHookManage) {
		page.Redeliver = &ui.HookAction{Action: ui.WebhookDeliveryPath(sub.String(), d.ID.String()) + "/" + ui.HookRedeliver, CSRF: p.CSRF,
			ETag: got.ETag.Or(etag.Format(d.Version)), Key: uuid.NewString()}
	}
	s.render(w, r, status, ui.HookDeliveryDocument(s.page(i18n.HookDeliveryTitle, ui.WebhooksPath, p, m), page))
}

// hookRedeliver queues the delivery again: done, its page says so;
// refused, it is read again and drawn with the refusal.
func (s *Server) hookRedeliver(w http.ResponseWriter, r *http.Request, p *person) {
	sub, delivery, ok := s.hookDeliveryIDs(w, r)
	if !ok {
		return
	}
	page := ui.WebhookDeliveryPath(sub.String(), delivery.String())
	ifMatch, key, ok := s.formFields(w, r, page, i18n.HookBackOne)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.RedeliverWebhookDelivery(r.Context(), gen.RedeliverWebhookDeliveryParams{ID: sub, DeliveryID: delivery, IfMatch: ifMatch,
		IdempotencyKey: key})
	if _, ok := res.(*gen.RedeliverWebhookDeliveryOKHeaders); ok {
		http.Redirect(w, r, hookDonePath(page, ui.HookRedeliver), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "redeliverWebhookDelivery", res, err); show {
		s.showHookDelivery(w, r, p, m, sub, delivery, int(prob.Status), explainIn(i18n.HookProblems, i18n.HookActionRefused, prob, m))
	}
}
