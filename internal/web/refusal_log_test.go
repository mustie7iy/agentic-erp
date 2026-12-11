package web

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/api/gen"
)

// TestUnansweredLogsNoAnswer: a log line about an API call that did not
// answer as expected names the operation, the problem's status, code and
// trace id and the transport's error; what the answer itself holds (a
// problem's detail, a partner's name, a bank account's number) is never
// written.
func TestUnansweredLogsNoAnswer(t *testing.T) {
	const secret = "DE89370400440532013000"
	for name, tc := range map[string]struct {
		res  any
		err  error
		want []string
	}{
		"a problem": {&gen.GetBusinessPartnerNotFound{Status: 404, Code: "request.not_found", Title: "Not found: " + secret,
			Detail: gen.NewOptString(secret), TraceID: gen.NewOptString("trace-1")},
			nil, []string{`"operation":"getBusinessPartner"`, `"status":404`, `"code":"request.not_found"`, `"trace_id":"trace-1"`}},
		"a problem with headers": {&gen.UnauthorizedHeaders{Response: gen.Problem{Status: 401, Code: "authn.invalid_token", Detail: gen.NewOptString(secret)}},
			nil, []string{`"status":401`, `"code":"authn.invalid_token"`}},
		"another answer": {&gen.BusinessPartnerPage{Items: []gen.BusinessPartner{{Name: secret}}}, nil, []string{`"answer_type":"*gen.BusinessPartnerPage"`}},
		"no answer":      {nil, errors.New("connection refused"), []string{`"operation":"getBusinessPartner"`, `"error":"connection refused"`}},
		// net/http's error names the address called, with what the person
		// typed in its query: the query is not logged.
		"the address's query": {nil, fmt.Errorf("do request: %w", &url.Error{Op: "Get", URL: "http://user:pw@api.internal/v1/business-partners?name_prefix=" + secret + "#x",
			Err: errors.New("dial tcp: connection refused")}), []string{`Get \"http://api.internal/v1/business-partners\": dial tcp: connection refused`}},
		"an address that is none": {nil, &url.Error{Op: "Get", URL: "http://[::1/v1/x?number=" + secret, Err: errors.New("no such host")},
			[]string{`Get \"http://[::1/v1/x\": no such host`}},
	} {
		t.Run(name, func(t *testing.T) {
			s, logs := testServer(t)
			s.Log.WarnContext(context.Background(), "web: unread", unanswered("getBusinessPartner", tc.res, tc.err)...)
			holds(t, name, logs.String(), tc.want...)
			if strings.Contains(logs.String(), secret) {
				t.Errorf("the log holds the answer's own data: %s", logs.String())
			}
			if tc.err == nil && strings.Contains(logs.String(), `"error"`) {
				t.Errorf("the log names an error where there was none: %s", logs.String())
			}
		})
	}
}
