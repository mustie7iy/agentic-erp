package agents

import (
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// ParamKind is what a run parameter's value is (ADR-0086 §3): each value
// is a string, held to its kind before a run is queued, so the runner
// passes the agent nothing its command would not take.
type ParamKind int

// The kinds of run parameters.
const (
	// Code is a code or number: 1 to 40 letters, digits, '.', '_' or '-'
	// (a company's code, a role's code or id, a material's number).
	Code ParamKind = iota
	// ID is a UUID.
	ID
	// Date is a day, YYYY-MM-DD.
	Date
	// Period is FROM..TO, two days, FROM on or before TO.
	Period
	// Year is a year, 1900 to 9999.
	Year
	// Count is a whole number, 1 to 100.
	Count
	// Codes are 1 to 50 codes, comma-separated.
	Codes
	// Text is 1 to 200 characters on one line: a value an agent matches
	// exactly (a control's process), never prose for its prompt.
	Text
	// Company is a company's code, a Code that must name a legal entity
	// the person asking may act in, when they ask and when the run is
	// claimed (ADR-0086 S2).
	Company
	// HeldInvoice is a supplier invoice's id, an ID that must name an
	// invoice on hold, of a company the person asking may act in, with no
	// open recommendation, when they ask and when the run is claimed
	// (ADR-0086 As built 2026-12-30).
	HeldInvoice
)

// Param is a parameter an agent takes.
type Param struct {
	Name     string
	Kind     ParamKind
	Required bool
}

// Askable is an agent a person may ask for (ADR-0086 §3): its command's
// name (erp agent <name>), its type, the operations its tools read, as
// its own package declares them, and its parameters.
type Askable struct {
	Name   string
	Type   string
	Reads  []string
	Params []Param
	// requires are the permissions a person asking for it must hold:
	// those of every operation it reads (NewCatalog).
	requires []string
}

// Requires returns the permissions a person asking for the agent must
// hold, sorted.
func (a Askable) Requires() []string { return slices.Clone(a.requires) }

// Catalog is the allow-list of agents a person may ask for, by name.
type Catalog map[string]Askable

var agentName = regexp.MustCompile(`^[a-z][a-z-]{0,39}$`)

// NewCatalog derives what asking for each agent requires from the
// contract's operations: the x-permission, x-also-permissions and every
// x-entity-permissions of each operation it reads. An agent whose reads
// name an operation the contract does not have or one that is not a read
// (a GET, or x-autonomy: read) is refused, and so are a name of another
// form than the database takes and a name given twice: the allow-list is
// recommending agents that only read (ADR-0086 §3).
func NewCatalog(ops map[string]api.Operation, agents ...Askable) (Catalog, error) {
	c := Catalog{}
	for _, a := range agents {
		if !agentName.MatchString(a.Name) {
			return nil, fmt.Errorf("agents: askable agent %q: not a command's name", a.Name)
		}
		if _, ok := c[a.Name]; ok {
			return nil, fmt.Errorf("agents: askable agent %s given twice", a.Name)
		}
		need := map[string]bool{}
		for _, id := range a.Reads {
			op, ok := ops[id]
			if !ok || (op.Method != http.MethodGet && !op.Reads) {
				return nil, fmt.Errorf("agents: askable agent %s: %s is not a read of the contract", a.Name, id)
			}
			for _, p := range slices.Concat([]string{op.Permission}, op.AlsoPermissions, slices.Collect(maps.Values(op.EntityPermissions))) {
				if p != "" {
					need[p] = true
				}
			}
		}
		a.requires = slices.Sorted(maps.Keys(need))
		c[a.Name] = a
	}
	return c, nil
}

// Names are the agents of the catalog, sorted.
func (c Catalog) Names() []string { return slices.Sorted(maps.Keys(c)) }

// agent is the named agent of the catalog, or 422 agents.agent_not_askable
// naming those that may be asked for.
func (c Catalog) agent(name string) (Askable, error) {
	a, ok := c[name]
	if !ok {
		return a, problem.Unprocessable("agents.agent_not_askable", "Agent "+strconv.Quote(name)+" cannot be asked for; the agents that may be are: "+
			strings.Join(c.Names(), ", ")+".", problem.FieldError{Field: "agent", Code: "not_askable", Message: "an agent of the allow-list"})
	}
	return a, nil
}

// check holds parameters to the agent's: each one it takes, of its kind,
// and each it requires given; every refusal is listed at once (422
// agents.invalid_parameters, each naming parameters.<name>).
func (a Askable) check(params map[string]string) error {
	var errs []problem.FieldError
	for _, name := range slices.Sorted(maps.Keys(params)) {
		i := slices.IndexFunc(a.Params, func(p Param) bool { return p.Name == name })
		if i < 0 {
			errs = append(errs, problem.FieldError{Field: "parameters." + name, Code: "unknown", Message: "a parameter " + a.Name + " does not take"})
		} else if msg := a.Params[i].Kind.invalid(params[name]); msg != "" {
			errs = append(errs, problem.FieldError{Field: "parameters." + name, Code: "invalid", Message: msg})
		}
	}
	for _, p := range a.Params {
		if _, ok := params[p.Name]; p.Required && !ok {
			errs = append(errs, problem.FieldError{Field: "parameters." + p.Name, Code: "required", Message: "required by " + a.Name})
		}
	}
	if len(errs) > 0 {
		return problem.Unprocessable("agents.invalid_parameters", "The parameters are not those agent "+a.Name+" takes.", errs...)
	}
	return nil
}

var code = regexp.MustCompile(`^[A-Za-z0-9._-]{1,40}$`)

// invalid says what a value of the kind must be, or "" when it is one.
func (k ParamKind) invalid(v string) string {
	switch k {
	case ID, HeldInvoice:
		if _, err := uuid.Parse(v); err != nil || len(v) != 36 {
			return "a UUID"
		}
	case Date:
		if _, err := time.Parse(time.DateOnly, v); err != nil {
			return "a day, YYYY-MM-DD"
		}
	case Period:
		return period(v)
	case Year, Count:
		return number(k, v)
	case Codes:
		parts := strings.Split(v, ",")
		if len(parts) > 50 || slices.ContainsFunc(parts, func(s string) bool { return !code.MatchString(s) }) {
			return "1 to 50 codes, comma-separated"
		}
	case Text:
		if n := utf8.RuneCountInString(v); n == 0 || n > 200 || strings.TrimSpace(v) == "" || strings.ContainsFunc(v, unicode.IsControl) {
			return "1 to 200 characters on one line"
		}
	default:
		if !code.MatchString(v) {
			return "a code: 1 to 40 letters, digits, '.', '_' or '-'"
		}
	}
	return ""
}

// period checks FROM..TO.
func period(v string) string {
	from, to, ok := strings.Cut(v, "..")
	f, err1 := time.Parse(time.DateOnly, from)
	t, err2 := time.Parse(time.DateOnly, to)
	if !ok || err1 != nil || err2 != nil || t.Before(f) {
		return "FROM..TO, YYYY-MM-DD..YYYY-MM-DD, FROM on or before TO"
	}
	return ""
}

// number checks a year or a count, written in digits alone.
func number(k ParamKind, v string) string {
	lo, hi, what := 1900, 9999, "a year, 1900 to 9999"
	if k == Count {
		lo, hi, what = 1, 100, "a whole number, 1 to 100"
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < lo || n > hi || strings.TrimLeft(v, "0123456789") != "" {
		return what
	}
	return ""
}
