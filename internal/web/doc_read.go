package web

import (
	"net/http"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// docRead is how a document's page answers its first read refused
// (docRefused): the operation's name, the list it belongs to and the
// refusal page's title, heading and way back.
type docRead struct {
	op, list             string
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
