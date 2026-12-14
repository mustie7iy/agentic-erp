package web

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A subscription's actions (ADR-0041): each sent at the version read with
// the form's own key. Paused, resumed, deleted or replayed, the page says
// so (a replay with how many deliveries it queued); pinged, the ping's
// delivery is shown; the key rotated, the new one is drawn on this
// answer, once. Refused, the page is read again and drawn with the
// refusal.

// hookAct takes the action verb on the subscription.
func (s *Server) hookAct(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, ui.WebhookPath(id.String()), i18n.HookBackOne)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		var since time.Time
		if verb == ui.HookReplay {
			typed := strings.TrimSpace(r.PostForm.Get(ui.FieldHookSince))
			day, why := requiredDate(typed)
			if why != "" {
				// Nothing was sent: the form keeps its key.
				s.showHook(w, r, p, m, id, http.StatusUnprocessableEntity, hookShown{since: typed, sinceError: why, key: key})
				return
			}
			since = day
		}
		res, err := s.hookCall(r.Context(), verb, id, ifMatch, key, since)
		if s.hookActed(w, r, p, m, id, verb, res) {
			return
		}
		if prob, show := s.refusal(w, r, p, opHookActions[verb].ID, res, err); show {
			shown := hookShown{refused: explainIn(i18n.HookProblems, i18n.HookActionRefused, prob, m)}
			if verb == ui.HookReplay && prob.Code == "integration.invalid_replay_since" {
				shown.since, shown.sinceError = r.PostForm.Get(ui.FieldHookSince), i18n.HookSinceInvalid
			}
			s.showHook(w, r, p, m, id, int(prob.Status), shown)
		}
	}
}

// hookActed answers an action the API took: the rotated key on this
// answer's own page, the ping's delivery, or the subscription's page
// saying what was done. It is false for an answer that is no success.
func (s *Server) hookActed(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, verb string, res any) bool {
	sub := ui.WebhookPath(id.String())
	switch got := res.(type) {
	case *gen.UpdateWebhookSubscriptionOKHeaders:
		if verb != ui.HookRotate {
			http.Redirect(w, r, hookDonePath(sub, verb), http.StatusSeeOther)
			return true
		}
		v := got.Response
		signing, ok := v.Secret.Get()
		if !ok {
			// A replay of the rotation: the API answers without the key,
			// shown once on the first answer.
			http.Redirect(w, r, hookDonePath(sub, "rotated_again"), http.StatusSeeOther)
			return true
		}
		s.render(w, r, http.StatusOK, ui.HookKeyDocument(s.page(i18n.HookKeyRotatedTitle, ui.WebhooksPath, p, m), ui.HookKeyPage{Rotated: true,
			SigningKey: signing, Path: sub, Endpoint: hookEndpoint(v.URL), PreviousUntil: instantOf(v.PreviousSecretExpiresAt)}))
		return true
	case *gen.RedeliverWebhookDeliveryOKHeaders:
		http.Redirect(w, r, hookDonePath(ui.WebhookDeliveryPath(id.String(), got.Response.ID.String()), ui.HookPing), http.StatusSeeOther) // #nosec G710 -- a fixed path and two UUIDs
		return true
	case *gen.WebhookReplayResultHeaders:
		q := url.Values{"done": {ui.HookReplay}, "queued": {strconv.FormatInt(int64(got.Response.Queued), 10)}}
		http.Redirect(w, r, sub+"?"+q.Encode(), http.StatusSeeOther)
		return true
	}
	return false
}

// hookDonePath is a page with the notice of what was just done.
func hookDonePath(page, done string) string {
	return page + "?" + url.Values{"done": {done}}.Encode()
}

// hookCall sends the action verb on the subscription; a replay sends the
// events from the start of the day typed, in UTC.
func (s *Server) hookCall(ctx context.Context, verb string, id uuid.UUID, ifMatch, key string, since time.Time) (any, error) {
	switch verb {
	case ui.HookPause:
		return s.API.PauseWebhookSubscription(ctx, gen.PauseWebhookSubscriptionParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.HookResume:
		return s.API.ResumeWebhookSubscription(ctx, gen.ResumeWebhookSubscriptionParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.HookPing:
		return s.API.PingWebhookSubscription(ctx, gen.PingWebhookSubscriptionParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.HookReplay:
		return s.API.ReplayWebhookDeliveries(ctx, &gen.WebhookReplay{Since: since.UTC()},
			gen.ReplayWebhookDeliveriesParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.HookRotate:
		return s.API.RotateWebhookSubscriptionSecret(ctx, gen.RotateWebhookSubscriptionSecretParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	}
	return s.API.DeleteWebhookSubscription(ctx, gen.DeleteWebhookSubscriptionParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
}
