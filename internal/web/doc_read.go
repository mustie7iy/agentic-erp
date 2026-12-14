package web

import (
	"net/http"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// docRead is how a document's page answers its first read refused
// (docRefused): the operation's name, the list it belongs to and the
// refusal page's title, heading and way back, which leads to the list
// unless to names another page (a delivery's leads to its subscription).
type docRead struct {
	op, list, to         string
	title, heading, back i18n.Key
}

// readTagged is the document a read answered with its ETag, which doc
// takes from the answer of type H (the version's ETag where the API sends
// none); ok is false when the answer is already written: not found, or
// the refusal on a page of its own (batch 120 integration: the outbound
// delivery's and the S&OP version's reads were one copy).
func readTagged[H, T any](s *Server, w http.ResponseWriter, r *http.Request, p *person, m me, d docRead, res any, err error,
	doc func(*H) (T, string)) (T, string, bool) {
	if got, ok := res.(*H); ok {
		t, tag := doc(got)
		return t, tag, true
	}
	s.docRefused(w, r, p, m, d.op, res, err, d.list, d.title, d.heading, d.back)
	var none T
	return none, "", false
}

// unreadIn answers a document's read the API did not give: not found, or
// its refusal on a page of its own, explained by the screen's codes before
// the general ones (the API down is already answered). Batch 123's
// integration: the users', SoD rules', agents' and webhooks' lanes each
// wrote it.
func (s *Server) unreadIn(w http.ResponseWriter, r *http.Request, p *person, m me, problems map[string]i18n.Key, d docRead, res any,
	err error) {
	prob, show := s.refusal(w, r, p, d.op, res, err)
	switch {
	case !show:
	case prob.Status == http.StatusNotFound:
		s.notFound(w, r)
	default:
		to := d.list
		if d.to != "" {
			to = d.to
		}
		s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(d.title, d.list, p, m), d.heading, to, d.back,
			*explainIn(problems, d.heading, prob, m)))
	}
}
