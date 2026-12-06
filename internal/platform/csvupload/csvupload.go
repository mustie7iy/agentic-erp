// Package csvupload reads an uploaded CSV file of records, a header row
// naming its columns then a row per record, so that every upload of the
// product refuses a malformed file alike (ADR-0051 §7). A file is UTF-8,
// its byte order mark dropped, of at most a number of bytes and rows; its
// columns come in any order, each once, every required one present and
// none unknown. A file refused is named by the field errors of field
// "file", which the caller makes its own problem of, since only the caller
// knows what the records are.
package csvupload

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Limits bound a file: its bytes and its rows after the header.
type Limits struct {
	Bytes, Rows int
}

// DefaultLimits are an upload's unless its records need others: 1 MB and
// 5000 rows, which one request validates and writes well within its time.
var DefaultLimits = Limits{Bytes: 1 << 20, Rows: 5000}

// Row is a record of the file: its line in the file, as a person reading
// it counts, and its values by column, trimmed.
type Row struct {
	Line   int
	Values map[string]string
}

// Parse reads the file's header and rows, or says what is wrong with the
// file. columns are the file's columns, true for the required ones.
func Parse(file []byte, columns map[string]bool, limits Limits) ([]Row, []problem.FieldError) {
	refuse := func(message string) []problem.FieldError {
		return []problem.FieldError{{Field: "file", Code: "invalid", Message: message}}
	}
	if len(file) > limits.Bytes || !utf8.Valid(file) {
		return nil, refuse(fmt.Sprintf("a UTF-8 CSV file of at most %s", size(limits.Bytes)))
	}
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(file, []byte{0xEF, 0xBB, 0xBF})))
	header, err := r.Read()
	if err != nil {
		return nil, refuse("a header row naming the columns: " + err.Error())
	}
	if bad := checkHeader(header, columns); len(bad) > 0 {
		return nil, bad
	}
	var out []Row
	for {
		rec, err := r.Read()
		switch {
		case errors.Is(err, io.EOF):
			return out, nil
		case err != nil: // a csv.ParseError, naming its line
			return nil, refuse(err.Error())
		case len(out) == limits.Rows:
			return nil, refuse(fmt.Sprintf("at most %d rows", limits.Rows))
		}
		line, _ := r.FieldPos(0)
		row := Row{Line: line, Values: map[string]string{}}
		for i, v := range rec {
			row.Values[header[i]] = strings.TrimSpace(v)
		}
		out = append(out, row)
	}
}

// size is a bound in bytes as a person reads it.
func size(n int) string {
	if n%(1<<20) == 0 {
		return fmt.Sprintf("%d MB", n>>20)
	}
	return fmt.Sprintf("%d bytes", n)
}

// checkHeader refuses unknown, repeated and missing columns, the missing
// ones in the order of their names.
func checkHeader(header []string, columns map[string]bool) []problem.FieldError {
	seen := map[string]bool{}
	var bad []problem.FieldError
	for i, h := range header {
		h = strings.TrimSpace(h)
		header[i] = h
		if _, ok := columns[h]; !ok || seen[h] {
			bad = append(bad, problem.FieldError{Field: "file", Code: "invalid", Message: fmt.Sprintf("column %q is unknown or repeated", h)})
		}
		seen[h] = true
	}
	var missing []string
	for c, required := range columns {
		if required && !seen[c] {
			missing = append(missing, c)
		}
	}
	slices.Sort(missing)
	for _, c := range missing {
		bad = append(bad, problem.FieldError{Field: "file", Code: "invalid", Message: fmt.Sprintf("column %q is required", c)})
	}
	return bad
}
