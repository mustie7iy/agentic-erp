package csvupload

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

var columns = map[string]bool{"a": true, "b": true, "c": false}

// messages are a refusal's field errors, as field: message.
func messages(bad []problem.FieldError) string {
	var out []string
	for _, e := range bad {
		out = append(out, e.Field+": "+e.Message)
	}
	return strings.Join(out, "; ")
}

// TestParse: a file's rows by column, its byte order mark dropped, its
// values trimmed, each row with its line in the file.
func TestParse(t *testing.T) {
	rows, bad := Parse([]byte("\xEF\xBB\xBF b , a\n 1 ,2\n\"x\ny\",3\n"), columns, Limits{Bytes: 100, Rows: 2})
	if bad != nil {
		t.Fatal(messages(bad))
	}
	got := fmt.Sprint(rows)
	if want := "[{2 map[a:2 b:1]} {3 map[a:3 b:x\ny]}]"; got != want {
		t.Errorf("rows: got %q, want %q", got, want)
	}
}

// TestParseRefusals: every refusal names the file.
func TestParseRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		file   string
		limits Limits
		want   string
	}{
		"too large":  {"a,b\n1,2\n", Limits{Bytes: 4, Rows: 9}, "file: a UTF-8 CSV file of at most 4 bytes"},
		"a megabyte": {strings.Repeat("a", 1<<20+1), Limits{Bytes: 1 << 20, Rows: 9}, "file: a UTF-8 CSV file of at most 1 MB"},
		"not UTF-8":  {"a,b\n\xff,2\n", Limits{Bytes: 100, Rows: 9}, "file: a UTF-8 CSV file of at most 100 bytes"},
		"empty":      {"", Limits{Bytes: 100, Rows: 9}, "file: a header row naming the columns: EOF"},
		"columns": {"c,x,c\n", Limits{Bytes: 100, Rows: 9}, `file: column "x" is unknown or repeated; file: column "c" is unknown or repeated; ` +
			`file: column "a" is required; file: column "b" is required`},
		"a malformed row": {"a,b\n1\n", Limits{Bytes: 100, Rows: 9}, "file: record on line 2: wrong number of fields"},
		"too many rows":   {"a,b\n1,2\n3,4\n", Limits{Bytes: 100, Rows: 1}, "file: at most 1 rows"},
	} {
		t.Run(name, func(t *testing.T) {
			_, bad := Parse([]byte(c.file), columns, c.limits)
			if got := messages(bad); got != c.want {
				t.Errorf("refusal: got %q, want %q", got, c.want)
			}
		})
	}
}
