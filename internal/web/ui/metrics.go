package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Metric watchers and their alerts (batch 122, lane metrics; ADR-0077,
// ADR-0085): the lane's views, each a Go function that fills a ds page
// template inside Screen (README.md). The texts are the i18n keys that
// begin with Metric, and so do its views' names.

// MetricWatchersPath is the metric watchers' list, MetricAlertsPath the
// alerts'.
const (
	MetricWatchersPath = "/metric-watchers"
	MetricAlertsPath   = "/metric-alerts"
)

// MetricWatcherPath is a metric watcher's page with its alerts.
func MetricWatcherPath(id string) string { return MetricWatchersPath + "/" + id }

// MetricAlertPath is an alert's page.
func MetricAlertPath(id string) string { return MetricAlertsPath + "/" + id }

// NewMetricWatcherPath is the form that sets a new watcher.
const NewMetricWatcherPath = MetricWatchersPath + "/new"

// The actions on a watcher, each a segment after its path (evaluate,
// pause, snooze, resume and remove it), and on an alert (acknowledge it).
const (
	MetricEvaluate    = "evaluate"
	MetricPause       = "pause"
	MetricSnooze      = "snooze"
	MetricResume      = "resume"
	MetricRemove      = "remove"
	MetricAcknowledge = "acknowledge"
)

// MetricWatchersFor is the watchers' list as the query filters it,
// MetricAlertsFor the alerts'.
func MetricWatchersFor(q url.Values) string { return listPath(MetricWatchersPath, q) }

func MetricAlertsFor(q url.Values) string { return listPath(MetricAlertsPath, q) }

// The lane's fields, by the names its forms and filters send them under;
// the status tab is FieldStatus. MetricAll is the tab of every status.
const (
	FieldMetricName      = "name"
	FieldMetricMetric    = "metric"
	FieldMetricCompany   = "company"
	FieldMetricGrain     = "grain"
	FieldMetricKind      = "kind"
	FieldMetricValue     = "value"
	FieldMetricCurrency  = "currency"
	FieldMetricPercent   = "percent"
	FieldMetricPeriods   = "periods"
	FieldMetricPlan      = "plan_category"
	FieldMetricDimension = "dimension"
	FieldMetricValues    = "values"
	FieldMetricUntil     = "until"
	FieldMetricSnoozed   = "snoozed"
	FieldMetricWatcher   = "watcher_id"
	MetricAll            = "all"
)

// MetricCondition is a watcher's condition as the API wrote it: its kind,
// and the value with its currency, the percentage or the periods the kind
// takes ("" or 0 where it takes none).
type MetricCondition struct {
	Kind, Value, Currency, Percent string
	Periods                        int32
}

// MetricFilter is a watcher's filter on a dimension, as the API wrote it.
type MetricFilter struct {
	Dim, Op string
	Values  []string
}

// MetricWatcherRow is a watcher as the list shows it: its name, metric,
// company ("" every company), condition, period, status and the instant
// a snooze holds it until (nil for none).
type MetricWatcherRow struct {
	Path, Name, Metric, Company, Grain, Status string
	Condition                                  MetricCondition
	Snoozed                                    *time.Time
}

// MetricWatcherList is the watchers' list: its status tabs and the status
// shown ("" every one), the metric and snooze filters, whether one of
// them is not valid, a page of watchers and the next page's address, the
// way to a new watcher ("" for a person who may not set one), and the
// API's refusal in the table's place.
type MetricWatcherList struct {
	Tabs            []StatusTab
	Status          string
	Metric, Snoozed string
	Metrics         Lookup // the metrics the person may read, the filter's drop-down
	Invalid         bool
	Rows            []MetricWatcherRow
	More, New       string
	Refusal         *Refusal
}

// MetricAction is one of a watcher's or an alert's actions: where it
// posts, the person's CSRF token, the ETag read, the form's idempotency
// key, and for a snooze the day typed and what is wrong with it.
type MetricAction struct {
	Action, CSRF, ETag, Key string
	Until                   string
	UntilError              i18n.Key
}

// MetricSeriesRow is a company's figure in a currency ("" for a count or a
// ratio), what it was compared with and the change in percent ("" where
// the API gave none), and whether it holds the condition: an evaluation's
// series or an alert's finding.
type MetricSeriesRow struct {
	Company, Currency, Figure, ComparedWith, Percent string
	Holds                                            bool
}

// MetricEvaluation is what an evaluation answered: the period judged
// (Year 0 when nothing was), each series, whether it raised its alert or
// the watcher is held, and the alert of the period ("" for none).
type MetricEvaluation struct {
	Year, Period int32
	Series       []MetricSeriesRow
	Raised, Held bool
	Alert        string
}

// MetricAlertRow is an alert as a list shows it: its watcher's name, the
// metric, the period (Period 0 for a year), the companies that held the
// condition, its status and when it was raised.
type MetricAlertRow struct {
	Path, Watcher, Metric, Status string
	Year, Period                  int32
	Companies                     []string
	Raised                        time.Time
}

// MetricWatcherPage is a watcher's page: what it watches and how, its
// status and snooze, why it failed, when it was set and changed, what was
// just done or refused, its actions (nil where it has none, Why saying
// why there are none), the evaluation just made, a first page of its
// alerts with the way to all of them (NoAlerts for a person who may not
// read them, AlertsRefusal in their place when refused) and its audit
// history's address.
type MetricWatcherPage struct {
	ID, Name, Metric, Company, PlanCategory, Grain, Status string
	Condition                                              MetricCondition
	Filters                                                []MetricFilter
	Snoozed                                                *time.Time
	FailureCode, Failure                                   string
	Created, Updated                                       time.Time
	Done                                                   i18n.Key
	Refusal                                                *Refusal
	Evaluate, Pause, Snooze, Resume, Remove                *MetricAction
	Why                                                    i18n.Key
	Evaluation                                             *MetricEvaluation
	Alerts                                                 []MetricAlertRow
	AlertsAll                                              string
	AlertsRefusal                                          *Refusal
	NoAlerts                                               bool
	Audit                                                  string
}

// MetricAlertList is the alerts' list: its status tabs and the status
// shown, the watcher it is of ("" every one), whether the address's
// filter is not valid, a page of alerts and the next page's address,
// and the API's refusal in the table's place.
type MetricAlertList struct {
	Tabs            []StatusTab
	Status, Watcher string
	Invalid         bool
	Rows            []MetricAlertRow
	More            string
	Refusal         *Refusal
}

// MetricAlertPage is an alert's page: its watcher by name and the way to
// it ("" for a person who may not read watchers), what it watched, the
// period, its findings, who it was raised as and when, its
// acknowledgement, what was just done or refused, the acknowledge form
// (nil where there is none) and its audit history's address.
type MetricAlertPage struct {
	ID, Watcher, WatcherPath, Metric, PlanCategory, Grain, Status string
	Condition                                                     MetricCondition
	Year, Period                                                  int32
	Findings                                                      []MetricSeriesRow
	Raised                                                        time.Time
	RaisedAs, AckedBy                                             string
	Acked                                                         *time.Time
	Done                                                          i18n.Key
	Refusal                                                       *Refusal
	Ack                                                           *MetricAction
	Audit                                                         string
}

// MetricWatcherForm is the form of a new watcher: a person who may not
// set one is Barred; otherwise the CSRF token and the form's key, what
// was typed and what is wrong with it, the model's metrics and
// dimensions and the companies as choices (nil: typed instead, when they
// could not be read), and the API's refusal.
type MetricWatcherForm struct {
	Plans, Currencies              Lookup // the tenant's plan categories and the currencies, each a drop-down
	Barred                         bool
	CSRF, Key                      string
	Values                         map[string]string
	Errors                         map[string]FormSaid
	Metrics, Dimensions, Companies []Option
	MetricList                     Lookup // the metrics' pick list, read when the model could not be (Metrics nil)
	Refusal                        *Refusal
}
