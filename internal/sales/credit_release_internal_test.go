package sales

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// TestRefused (V064): only a refusal the check gave stops a customer's
// run and lets the reading go on; a problem that stands for a database
// error, one to be retried, a server error or any other error is the
// run's error, which rolls the reading back.
func TestRefused(t *testing.T) {
	unprocessable := problem.Unprocessable("sales.unknown_tax_code", "Tax code A1 is no longer one.")
	retry := problem.Conflict("request.in_progress", "Retry shortly.")
	retry.RetryAfter = 1
	for _, c := range []struct {
		name string
		err  error
		want bool
	}{
		{"a refusal", unprocessable, true},
		{"a refusal wrapped", fmt.Errorf("sales: credit check: %w", unprocessable), true},
		{"a refusal standing for a database error", problem.Conflict("request.rule_violated", "A rule.").WithCause(&pgconn.PgError{Code: "23514"}), false},
		{"one to be retried", retry, false},
		{"a server error", problem.Internal(errors.New("boom")), false},
		{"another error", errors.New("boom"), false},
		{"none", nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := refused(c.err) != nil; got != c.want {
				t.Errorf("refused: got %v, want %v", got, c.want)
			}
		})
	}
}
