package collections

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/plaintext"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Dunning letters (V071, ADR-0065 As built V071): a notice written out as
// the plain-text letter a customer is sent, in the company's text for the
// notice's level and the customer's language (companies[].dunning.letters),
// or in the product's shipped text where the company has none for the
// level. Writing a notice out changes nothing; the values are the
// notice's as its run proposed it, the customer's name and the company's
// as they are now.

// Where a letter's text came from: the company's configuration, or the
// product's shipped text.
const (
	LetterConfigured = "configured"
	LetterShipped    = "shipped"
)

// shippedLetter is the text a company with no letter for a notice's level
// writes with: English, for every level, naming the level in its subject.
// The item lines' columns are the ones its header names (itemLine).
var shippedLetter = config.DunningLetter{Language: "en",
	Subject: "Payment reminder from {company_name} (level {level})",
	Body: `Dear {customer_name},

According to our records, the following items of your account {customer_number} were overdue on {key_date}:

Document  Reference  Due date  Days overdue  Amount
{items}

Overdue amount: {overdue_amount}
Dunning charge: {charge_amount}
Interest: {interest_amount}
Total due: {total_amount}

Please pay the total due without delay. If you have paid in the meantime, please disregard this reminder.

Yours faithfully,
{company_name}`}

// Letter is a notice written out: its customer, its level, the letter's
// language and where its text came from (LetterConfigured or
// LetterShipped), and the subject and body with the notice's values in
// place of the placeholders.
type Letter struct {
	NoticeID       uuid.UUID
	RunID          uuid.UUID
	CustomerID     uuid.UUID
	CustomerNumber string
	Level          int32
	Language       string
	Source         string
	Subject        string
	Body           string
}

// letterFrom is what a notice is written out from beside the notice: its
// run, the company's name and dunning settings, and the customer's name
// and language ("" for none).
type letterFrom struct {
	run      Run
	company  string
	dunning  config.Dunning
	customer string
	language string
}

// write writes the notice out: the company's letter for its level in the
// customer's language, else the level's first, else the shipped one. A
// configured letter validated, so it parses; one that does not (a
// configuration written around validation) is an error, never a letter
// sent with its placeholders as they are.
func (f letterFrom) write(n Notice) (Letter, error) {
	text, source := shippedLetter, LetterShipped
	if l, ok := f.dunning.Letter(int(n.Level), f.language); ok {
		text, source = l, LetterConfigured
	}
	values := f.values(n)
	subject, err := fill(text.Subject, values)
	if err != nil {
		return Letter{}, fmt.Errorf("collections: the subject of the level %d letter in %q: %w", n.Level, text.Language, err)
	}
	body, err := fill(text.Body, values)
	if err != nil {
		return Letter{}, fmt.Errorf("collections: the body of the level %d letter in %q: %w", n.Level, text.Language, err)
	}
	return Letter{NoticeID: n.ID, RunID: n.RunID, CustomerID: n.CustomerID, CustomerNumber: n.CustomerNumber, Level: n.Level,
		Language: text.Language, Source: source, Subject: subject, Body: body}, nil
}

// values are what a notice's placeholders stand for. Amounts are written
// as the API writes them, without separators, followed by their
// currency, so no language's way of grouping digits is assumed. Every
// value is kept to its line (plaintext.Line): a name or a reference a
// user entered could otherwise forge a mail header in the subject or an
// item line in the body, or reorder the amounts beside it.
func (f letterFrom) values(n Notice) map[string]string {
	amount := func(m money.Minor) string { return m.Plain(f.run.Exponent) + " " + f.run.Currency }
	lines := make([]string, len(n.Items))
	for i, it := range n.Items {
		lines[i] = itemLine(it)
	}
	return map[string]string{"customer_name": plaintext.Line(f.customer), "customer_number": plaintext.Line(n.CustomerNumber),
		"company_name": plaintext.Line(f.company),
		"key_date":     f.run.KeyDate.Format(time.DateOnly), "level": strconv.Itoa(int(n.Level)),
		"overdue_amount": amount(n.OverdueAmount), "charge_amount": amount(n.ChargeAmount), "interest_amount": amount(n.InterestAmount),
		"total_amount": amount(n.Total()), config.LetterItems: strings.Join(lines, "\n")}
}

// itemLine is an overdue item as a letter lists it: its document number,
// reference ("-" for none), net due date, days overdue and amount in its
// own currency, two spaces apart.
func itemLine(it Item) string {
	reference := "-"
	if it.Reference != nil {
		reference = *it.Reference
	}
	return strings.Join([]string{plaintext.Line(it.DocumentNumber), plaintext.Line(reference), it.NetDueDate.Format(time.DateOnly),
		strconv.Itoa(int(it.DaysOverdue)), it.Amount.Plain(it.Exponent) + " " + it.Currency}, "  ")
}

// fill puts values in place of text's placeholders.
func fill(text string, values map[string]string) (string, error) {
	parts, err := config.ParseLetter(text)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, p := range parts {
		if p.Placeholder == "" {
			b.WriteString(p.Text)
			continue
		}
		b.WriteString(values[p.Placeholder])
	}
	return b.String(), nil
}

// loadNotice reads a notice of the run with its items; one of another run
// is not found.
func loadNotice(ctx context.Context, tx pgx.Tx, run, id uuid.UUID) (Notice, error) {
	rows, _ := tx.Query(ctx, noticeSelect+` WHERE dunning_run_id = $1 AND id = $2`, run, id)
	n, err := pgx.CollectExactlyOneRow(rows, scanNotice)
	if errors.Is(err, pgx.ErrNoRows) {
		return Notice{}, problem.NotFoundOf("dunning notice")
	}
	if err != nil {
		return Notice{}, fmt.Errorf("collections: read dunning notice %s: %w", id, err)
	}
	notices := []Notice{n}
	if err := items(ctx, tx, notices); err != nil {
		return Notice{}, err
	}
	return notices[0], nil
}

// letters writes notices of the run out, reading what they are written
// from once: the company's name and dunning settings, and the customers'
// names and languages.
func (e *Endpoints) letters(ctx context.Context, run Run, notices []Notice) ([]Letter, error) {
	le, _, err := e.LegalEntities.Entity(ctx, run.LegalEntityID) // a stored run's legal entity exists
	if err != nil {
		return nil, fmt.Errorf("collections: company of dunning run %s: %w", run.ID, err)
	}
	doc, _, err := e.Settings.Document(ctx)
	if err != nil {
		return nil, fmt.Errorf("collections: dunning letters of company %s: %w", le.Code, err)
	}
	f := letterFrom{run: run, company: le.Name}
	if co := doc.Company(le.Code); co != nil {
		f.dunning = co.Dunning
	}
	ids := make([]uuid.UUID, len(notices))
	for i, n := range notices {
		ids[i] = n.CustomerID
	}
	names, err := e.Partners.Names(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("collections: names of the customers of dunning run %s: %w", run.ID, err)
	}
	languages, err := e.Partners.Languages(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("collections: languages of the customers of dunning run %s: %w", run.ID, err)
	}
	out := make([]Letter, len(notices))
	for i, n := range notices {
		f.customer, f.language = names[n.CustomerID].Name, languages[n.CustomerID]
		if out[i], err = f.write(n); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// GetDunningLetter implements GET
// /v1/dunning-runs/{id}/notices/{notice_id}/letter: a notice of a run of
// a company the caller may act in, written out.
func (e *Endpoints) GetDunningLetter(ctx context.Context, params gen.GetDunningLetterParams) (gen.GetDunningLetterRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	run, err := GetRun(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	n, err := loadNotice(ctx, tx, run.ID, params.NoticeID)
	if err != nil {
		return nil, err
	}
	ls, err := e.letters(ctx, run, []Notice{n})
	if err != nil {
		return nil, err
	}
	l := ls[0]
	return &gen.DunningLetter{DunningNoticeID: l.NoticeID, DunningRunID: l.RunID, CustomerID: l.CustomerID, CustomerNumber: l.CustomerNumber,
		Level: l.Level, Language: l.Language, Source: l.Source, Subject: l.Subject, Body: l.Body}, nil
}
