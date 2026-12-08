// Package analytics answers questions on demand (the analytics context of
// 02-architecture §2.2, run as an API client; ADR-0044). A governed semantic layer
// defines every metric once; the engine computes results deterministically
// from the core store; an agent turns a plain-language question into
// semantic queries and a dashboard spec; the renderer checks that every
// number in the commentary comes from a query result.
package analytics

import (
	_ "embed"
	"fmt"
	"maps"
	"os"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

//go:embed semantic.yaml
var defaultModelYAML []byte

// The semantic model's types are the configuration document's: the model
// lives in its analytics section (ADR-0044, T55g).
type (
	MetricType = config.MetricType
	Dimension  = config.Dimension
	Derived    = config.Derived
	Metric     = config.Metric
)

const (
	Money MetricType = "money"
	Count MetricType = "count"
	Ratio MetricType = "ratio"
	// Quantity is a sum of quantities in a unit of measure (the stock of
	// materials), never of two units (ADR-0044 As built, inventory
	// metrics).
	Quantity MetricType = "quantity"
	// Number is a plain figure derived from two like figures, neither an
	// amount, a quantity, a count nor a share: a stock's turnover, its
	// range of coverage in days (rate, days; ADR-0044 As built V553). It
	// has numberScale digits and is not added across rows.
	Number MetricType = "number"
)

// additive reports whether values of type t add up across rows: a ratio
// or a number of a total is not the sum of its rows'.
func additive(t MetricType) bool { return t != Ratio && t != Number }

// Model is the governed semantic model, indexed for queries.
type Model struct {
	Version          int `yaml:"version"`
	config.Analytics `yaml:",inline"`

	byName map[string]*Metric
}

// DefaultModel returns the embedded semantic model.
func DefaultModel() (*Model, error) { return ParseModel(defaultModelYAML) }

// LoadModel reads a semantic model from a YAML file.
func LoadModel(path string) (*Model, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("analytics: load model: %w", err)
	}
	return ParseModel(b)
}

// FromConfig is the governed model of a configuration document: its
// analytics section, or the seed (semantic.yaml) for a document without
// one, as every tenant's is until a change request adds it (ADR-0044,
// T55g). The document is not changed.
func FromConfig(c *config.Config) (*Model, error) {
	if c == nil || c.Analytics == nil {
		return DefaultModel()
	}
	m := &Model{Version: 1, Analytics: *c.Analytics}
	m.Metrics = slices.Clone(m.Metrics) // index defaults signs in place
	if err := m.index(); err != nil {
		return nil, err
	}
	if err := m.governed(); err != nil {
		return nil, err
	}
	return m, nil
}

// governed refuses what a model from a change request may not hold beyond
// what index checks: a metric over a table that is no fact dataset (which
// no permission would gate and nothing would answer), or of a type the
// engine does not know.
func (m *Model) governed() error {
	for _, met := range m.Metrics {
		if !slices.Contains([]MetricType{Money, Count, Ratio, Quantity, Number}, met.Type) {
			return fmt.Errorf("semantic model: %s has unknown type %q", met.Name, met.Type)
		}
		if met.Source != "" && !slices.ContainsFunc(FactDatasets, func(d FactDataset) bool { return d.Dataset == met.Source }) {
			return fmt.Errorf("semantic model: %s reads unknown dataset %q", met.Name, met.Source)
		}
	}
	return nil
}

// ParseModel reads a semantic model from YAML.
func ParseModel(b []byte) (*Model, error) {
	var m Model
	if err := yaml.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("semantic model: %w", err)
	}
	if err := m.index(); err != nil {
		return nil, err
	}
	return &m, nil
}

func (m *Model) index() error {
	if m.Calendar.FiscalYearStartMonth == 0 {
		m.Calendar.FiscalYearStartMonth = 1
	}
	if s := m.Calendar.FiscalYearStartMonth; s < 1 || s > 12 {
		return fmt.Errorf("semantic model: fiscal_year_start_month %d out of range", s)
	}
	dims := map[string]bool{}
	for _, d := range m.Dimensions {
		dims[d.Name] = true
	}
	m.byName = map[string]*Metric{}
	for i := range m.Metrics {
		met := &m.Metrics[i]
		if _, dup := m.byName[met.Name]; dup {
			return fmt.Errorf("semantic model: duplicate metric %s", met.Name)
		}
		m.byName[met.Name] = met
	}
	for i := range m.Metrics {
		if err := m.checkMetric(&m.Metrics[i], dims); err != nil {
			return err
		}
	}
	walked := map[string]int{}
	for _, met := range m.Metrics {
		if err := m.acyclic(met.Name, walked); err != nil {
			return err
		}
	}
	// Sorted, so a model with several bad defaults reports the same one
	// every time.
	for _, word := range slices.Sorted(maps.Keys(m.Defaults)) {
		if metric := m.Defaults[word]; m.byName[metric] == nil {
			return fmt.Errorf("semantic model: default %q points to unknown metric %s", word, metric)
		}
	}
	return nil
}

// acyclic refuses a metric derived, through any chain, from itself: a
// model from a change request is not trusted to be well formed, and the
// derivations are walked recursively. state is each metric's: 1 while its
// derivation is walked, 2 once it is known acyclic (each walked once).
func (m *Model) acyclic(name string, state map[string]int) error {
	switch state[name] {
	case 1:
		return fmt.Errorf("semantic model: %s derives from itself", name)
	case 2:
		return nil
	}
	state[name] = 1
	if d := m.byName[name].Derived; d != nil {
		if err := m.acyclic(d.Left, state); err != nil {
			return err
		}
		if err := m.acyclic(d.Right, state); err != nil {
			return err
		}
	}
	state[name] = 2
	return nil
}

// checkMetric validates one metric once all metrics are indexed, so a
// derivation may refer to metrics declared after it.
func (m *Model) checkMetric(met *Metric, dims map[string]bool) error {
	switch {
	case met.Derived != nil:
		l, r := m.byName[met.Derived.Left], m.byName[met.Derived.Right]
		if l == nil || r == nil {
			return fmt.Errorf("semantic model: %s derives from unknown metric", met.Name)
		}
		if met.Window != "" {
			return fmt.Errorf("semantic model: %s is derived: its inputs count a look-back period, not it", met.Name)
		}
		if err := m.checkOp(met, l, r); err != nil {
			return err
		}
		return checkDerivedQuantity(met, l, r)
	case met.Source != "":
		return checkSourceMetric(met, dims)
	default:
		return fmt.Errorf("semantic model: %s needs a source or a derivation", met.Name)
	}
}

// checkOp holds a derivation's op to its type: one less a quotient is a
// share of something, a ratio; the mean of two figures is a figure of
// their type; a rate or the days one figure lasts at another's daily rate
// is a number of two figures of one type, the days' right one a period's
// (a metric with the look-back window period), whose days it divides by.
func (m *Model) checkOp(met, l, r *Metric) error {
	like := l.Type == r.Type && (l.Type == Money || l.Type == Quantity)
	var err error
	switch op := met.Derived.Op; op {
	case "subtract", "divide":
		if met.Type == Number {
			err = fmt.Errorf("semantic model: %s is a number: want a rate or days", met.Name)
		}
	case "complement":
		if met.Type != Ratio {
			err = fmt.Errorf("semantic model: %s is a complement of type %q, want ratio", met.Name, met.Type)
		}
	case "mean":
		if !like || met.Type != l.Type {
			err = fmt.Errorf("semantic model: %s is a mean of type %q: want the mean of two amounts or two quantities, of their type", met.Name, met.Type)
		}
	case "rate", "days":
		switch {
		case !like || met.Type != Number:
			err = fmt.Errorf("semantic model: %s is a %s of type %q: want a number of two amounts or two quantities", met.Name, op, met.Type)
		case op == "days" && r.Window != WindowPeriod:
			err = fmt.Errorf("semantic model: %s counts days at %s's daily rate, which is no look-back period's (window period)", met.Name, r.Name)
		}
	default:
		err = fmt.Errorf("semantic model: %s has unknown op %q", met.Name, op)
	}
	return err
}

// checkDerivedQuantity holds a derivation to what a quantity means: a
// quantity metric is the difference of two quantities, and a quantity
// enters no other derivation but a ratio, so a figure is never read as
// money or a count when it is pieces or kilograms.
func checkDerivedQuantity(met, l, r *Metric) error {
	quantities := l.Type == Quantity || r.Type == Quantity
	switch {
	case met.Type == Quantity && ((met.Derived.Op != "subtract" && met.Derived.Op != "mean") || l.Type != Quantity || r.Type != Quantity):
		return fmt.Errorf("semantic model: %s is a quantity: want the difference or the mean of two quantities", met.Name)
	case quantities && met.Type != Quantity && met.Type != Ratio && met.Type != Number:
		return fmt.Errorf("semantic model: %s of type %q derives from a quantity, want a quantity, a ratio or a number", met.Name, met.Type)
	}
	return nil
}

// checkSourceMetric validates a metric read from a fact table and
// defaults its sign to +1. A sign is +1 or -1: any other factor could
// scale an amount out of range. A sum over a dataset of quantities is of
// type quantity, and a quantity metric is such a sum.
func checkSourceMetric(met *Metric, dims map[string]bool) error {
	if met.Aggregate != "sum" && met.Aggregate != "count_distinct" {
		return fmt.Errorf("semantic model: %s has unknown aggregate %q", met.Name, met.Aggregate)
	}
	if sumsQuantities := met.Aggregate == "sum" && slices.Contains(quantityDatasets, met.Source); sumsQuantities != (met.Type == Quantity) {
		return fmt.Errorf("semantic model: %s of type %q is a %s over %s: a sum of quantities is of type quantity, and a quantity is a sum of them",
			met.Name, met.Type, met.Aggregate, met.Source)
	}
	if met.Type == Number {
		return fmt.Errorf("semantic model: %s is a sum of type number: a number is a rate or days of two figures", met.Name)
	}
	switch met.Sign {
	case 0:
		met.Sign = 1
	case 1, -1:
	default:
		return fmt.Errorf("semantic model: %s has sign %d, want 1 or -1", met.Name, met.Sign)
	}
	for _, d := range met.Dimensions {
		if !dims[d] {
			return fmt.Errorf("semantic model: %s uses undeclared dimension %s", met.Name, d)
		}
	}
	if err := checkWindow(met); err != nil {
		return err
	}
	return checkToday(met)
}

// periodNames are a fact's date and the fiscal periods derived from it.
var periodNames = []string{"changed_on", "fiscal_year", "fiscal_quarter", "fiscal_month"}

// checkToday refuses a metric over today's stock that is broken down or
// filtered by a date or a fiscal period: a valuation is the stock as it
// is now, no period's figure (ADR-0044 As built, inventory metrics), so a
// history by period, a forecast or a watcher of it would read today's
// stock as each period's.
func checkToday(met *Metric) error {
	if !slices.Contains(todayDatasets, met.Source) {
		return nil
	}
	for _, d := range periodNames {
		if _, filtered := met.Filter[d]; filtered || slices.Contains(met.Dimensions, d) {
			return fmt.Errorf("semantic model: %s reads today's stock (%s), no period's: it is not broken down or filtered by %s", met.Name, met.Source, d)
		}
	}
	return nil
}

func (m *Model) Metric(name string) *Metric { return m.byName[name] }

// AllowedDimensions returns the dimensions a metric can be broken down by;
// for derived metrics, the dimensions both inputs share.
func (m *Model) AllowedDimensions(name string) []string {
	met := m.byName[name]
	if met == nil {
		return nil
	}
	if met.Derived == nil {
		return met.Dimensions
	}
	left := m.AllowedDimensions(met.Derived.Left)
	right := m.AllowedDimensions(met.Derived.Right)
	var out []string
	for _, d := range left {
		if slices.Contains(right, d) {
			out = append(out, d)
		}
	}
	return out
}

// baseMetrics lists the source metrics a metric is computed from.
func (m *Model) baseMetrics(name string) []string {
	met := m.byName[name]
	if met.Derived == nil {
		return []string{name}
	}
	return append(m.baseMetrics(met.Derived.Left), m.baseMetrics(met.Derived.Right)...)
}

// BaseMetrics lists the source metrics a metric is computed from, each
// once, in the order a derivation names them; nil for an unknown metric.
func (m *Model) BaseMetrics(name string) []string {
	if m.byName[name] == nil {
		return nil
	}
	var out []string
	for _, b := range m.baseMetrics(name) {
		if !slices.Contains(out, b) {
			out = append(out, b)
		}
	}
	return out
}
