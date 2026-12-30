package partner

import (
	"context"
	"fmt"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/fieldcrypt"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// The checks of a partner's tax number against its scheme, and the
// non-resident simplified registrations (ADR-0088; product owner
// 2026-12-30, unsigned).

// The Canadian schemes whose numbers say that their holder is a
// non-resident registered under the simplified rules: a GST/HST number
// ending RT9999 and a QST number starting NR (the product owner's rule 6).
const (
	canadaGST           = "CA_GST_HST"
	canadaQST           = "CA_QST"
	nonResidentGSTLast4 = "9999"
	nonResidentGSTEnd   = "RT" + nonResidentGSTLast4
	nonResidentQSTStart = "NR"
)

// normaliseTaxNumber is a tax number as it is checked and stored: without
// spaces and hyphens, a typeset hyphen or dash included, in capitals. It
// stays text, so leading zeros are kept.
func normaliseTaxNumber(v string) string {
	return fieldcrypt.Normalize(strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Pd, r) {
			return -1
		}
		return r
	}, v))
}

// compilePattern is a scheme's pattern matched against the whole of a
// number, nil for none.
func compilePattern(pattern string) (*regexp.Regexp, error) {
	if pattern == "" {
		return nil, nil //nolint:nilnil // a scheme without a pattern checks nothing
	}
	if _, err := regexp.Compile(pattern); err != nil {
		return nil, fmt.Errorf("partner: tax number pattern: %w", err) // compiled alone first: the group below would hide an unbalanced parenthesis
	}
	whole, err := regexp.Compile(`\A(?:` + pattern + `)\z`)
	if err != nil {
		return nil, fmt.Errorf("partner: tax number pattern: %w", err) // an unclosed \Q compiles alone and quotes the group's end
	}
	return whole, nil
}

// checkTaxNumber checks a normalised number against its scheme: a problem
// on the field for one that is refused, a warning for one that is recorded
// although it does not match.
func checkTaxNumber(s taxScheme, value, field string) (warning string, err error) {
	if value == "" {
		return "", problem.Invalid("partner.tax_number_mismatch", field, "Give the number, or leave the line out.")
	}
	re, err := compilePattern(s.Pattern)
	if err != nil {
		return "", err
	}
	if re == nil || re.MatchString(value) {
		return "", nil
	}
	msg := s.expected()
	if s.OnMismatch == mismatchWarning {
		return msg, nil
	}
	return "", problem.Invalid("partner.tax_number_mismatch", field, msg)
}

// expected says in plain words what a number of the scheme is, with an
// example made up from its pattern; a pattern describe has no words for is
// given as it is.
func (s taxScheme) expected() string {
	article, name := "A", []rune(s.Name)
	vowels := "AEIOU"
	if len(name) > 1 && unicode.IsUpper(name[1]) {
		vowels = "AEFHILMNORSX" // an abbreviation, said by its letters: an RST number
	}
	if strings.ContainsRune(vowels, unicode.ToUpper(name[0])) {
		article = "An"
	}
	if words, example, ok := describePattern(s.Pattern); ok {
		return fmt.Sprintf("%s %s is %s, for example %s.", article, s.Name, words, example)
	}
	return fmt.Sprintf("%s %s matches %s.", article, s.Name, s.Pattern)
}

// describePattern puts a pattern made of digits, capital letters and
// alternatives of them into words ("9 digits, RT and 4 digits") with an
// example of its first alternative; ok is false for any other.
func describePattern(pattern string) (words, example string, ok bool) {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return "", "", false
	}
	var alternatives []string
	for _, alt := range patternAlternatives(re) {
		w, ex, ok := describeSequence(alt)
		if !ok {
			return "", "", false
		}
		alternatives = append(alternatives, w)
		if example == "" {
			example = ex
		}
	}
	return strings.Join(alternatives, ", or "), example, true
}

// patternAlternatives are the sequences a pattern lets a number be, its
// anchors and groups taken off.
func patternAlternatives(re *syntax.Regexp) [][]*syntax.Regexp {
	parts := sequence(re)
	if len(parts) == 1 && parts[0].Op == syntax.OpAlternate {
		var out [][]*syntax.Regexp
		for _, sub := range parts[0].Sub {
			out = append(out, patternAlternatives(sub)...)
		}
		return out
	}
	return [][]*syntax.Regexp{parts}
}

// sequence is a pattern's parts in order, without anchors and groups.
func sequence(re *syntax.Regexp) []*syntax.Regexp {
	switch re.Op {
	case syntax.OpBeginText, syntax.OpEndText:
		return nil
	case syntax.OpCapture, syntax.OpConcat:
		var out []*syntax.Regexp
		for _, sub := range re.Sub {
			out = append(out, sequence(sub)...)
		}
		return out
	default:
		return []*syntax.Regexp{re}
	}
}

// describeSequence puts one sequence of literals and runs of digits into
// words with an example: the first run counts up from 1, a later one is 1
// with leading zeros.
func describeSequence(parts []*syntax.Regexp) (words, example string, ok bool) {
	var said []string
	digits := false
	for _, part := range parts {
		if part.Op == syntax.OpLiteral && part.Flags&syntax.FoldCase == 0 {
			said, example = append(said, string(part.Rune)), example+string(part.Rune)
			continue
		}
		n, ok := digitRun(part)
		if !ok {
			return "", "", false
		}
		unit := "digits"
		if n == 1 {
			unit = "digit"
		}
		said = append(said, fmt.Sprintf("%d %s", n, unit))
		if digits {
			example += fmt.Sprintf("%0*d", n, 1)
		} else {
			example += strings.Repeat("1234567890", n/10+1)[:n]
		}
		digits = true
	}
	if len(said) == 0 {
		return "", "", false
	}
	if last := len(said) - 1; last > 0 {
		return strings.Join(said[:last], ", ") + " and " + said[last], example, true
	}
	return said[0], example, true
}

// digitRun is how many digits the part of a pattern stands for: \d, or \d
// a fixed number of times.
func digitRun(re *syntax.Regexp) (int, bool) {
	n := 1
	if re.Op == syntax.OpRepeat && re.Min == re.Max && re.Min > 0 {
		n, re = re.Min, re.Sub[0]
	}
	return n, re.Op == syntax.OpCharClass && slices.Equal(re.Rune, []rune("09"))
}

// checkedTaxes normalises the numbers and checks each against its scheme,
// one number a scheme. A migration run's partner (unlisted) may hold a
// number under a scheme that is not in the list: it loads as the source
// has it and is listed for review.
func checkedTaxes(ctx context.Context, tx pgx.Tx, in []TaxInput, unlisted bool) ([]TaxInput, []string, error) {
	if len(in) == 0 {
		return nil, nil, nil
	}
	schemes, err := schemesOf(ctx, tx, in)
	if err != nil {
		return nil, nil, err
	}
	out, warnings := make([]TaxInput, len(in)), make([]string, len(in))
	seen := map[string]bool{}
	for i, t := range in {
		field := fmt.Sprintf("tax_identifiers[%d].", i)
		if seen[t.Scheme] {
			return nil, nil, problem.Invalid("partner.duplicate_tax_scheme", field+"scheme", "one identifier per scheme")
		}
		seen[t.Scheme] = true
		out[i] = TaxInput{Scheme: t.Scheme, Value: normaliseTaxNumber(t.Value)}
		s, listed := schemes[t.Scheme]
		if unlisted && !listed {
			s = taxScheme{} // no pattern
		} else if !s.Active {
			return nil, nil, problem.Invalid("partner.unknown_tax_scheme", field+"scheme", t.Scheme+" is not an active tax number scheme.")
		}
		if warnings[i], err = checkTaxNumber(s, out[i].Value, field+"value"); err != nil {
			return nil, nil, err
		}
	}
	return out, warnings, nil
}

// schemesOf are the schemes the numbers name, by code, active or not.
func schemesOf(ctx context.Context, tx pgx.Tx, in []TaxInput) (map[string]taxScheme, error) {
	codes := make([]string, len(in))
	for i, t := range in {
		codes[i] = t.Scheme
	}
	rows, _ := tx.Query(ctx, `SELECT `+taxSchemeColumns+` FROM partner.tax_number_scheme WHERE code = ANY($1)`, codes)
	schemes, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (taxScheme, error) { return scanTaxScheme(r) })
	if err != nil {
		return nil, fmt.Errorf("partner: read the tax number schemes %v: %w", codes, err)
	}
	out := map[string]taxScheme{}
	for _, s := range schemes {
		out[s.Code] = s
	}
	return out, nil
}

// taxIdentifierAPI is a tax identifier as the API gives it, before
// flagNonResidents.
func taxIdentifierAPI(t TaxIdentifier) gen.TaxIdentifier {
	return gen.TaxIdentifier{Scheme: t.Scheme, ValueLast4: t.ValueLast4}
}

// nonResident reports whether a number is a non-resident simplified
// registration's (canadaGST, canadaQST).
func nonResident(scheme, value string) bool {
	value = normaliseTaxNumber(value)
	return scheme == canadaGST && strings.HasSuffix(value, nonResidentGSTEnd) || scheme == canadaQST && strings.HasPrefix(value, nonResidentQSTStart)
}

// heldScheme is a tax number of a partner, by its scheme.
type heldScheme struct {
	partner uuid.UUID
	scheme  string
}

// nonResidentRegistrations are the partners' tax numbers that are
// non-resident simplified registrations. The flag is derived, so it holds
// for a number recorded before it was: only the numbers that can be one
// are opened, a QST number and a GST/HST number whose last characters say
// 9999, and none whose holder's personal data is blocked (ADR-0079 §11).
func nonResidentRegistrations(ctx context.Context, tx pgx.Tx, keys *fieldcrypt.Keyring, tenant uuid.UUID, partners []uuid.UUID) (map[heldScheme]bool, error) {
	rows, _ := tx.Query(ctx, `SELECT t.partner_id, t.scheme, t.value_cipher FROM partner.tax_identifier t
			JOIN partner.business_partner p ON p.tenant_id = t.tenant_id AND p.id = t.partner_id AND p.personal_data_blocked_at IS NULL
		WHERE t.partner_id = ANY($1) AND (t.scheme = $2 OR t.scheme = $3 AND t.value_last4 = $4)`, partners, canadaQST, canadaGST, nonResidentGSTLast4)
	out := map[heldScheme]bool{}
	var h heldScheme
	var sealed []byte
	if _, err := pgx.ForEachRow(rows, []any{&h.partner, &h.scheme, &sealed}, func() error {
		value, err := keys.Open(ctx, tenant, sealed)
		if err != nil {
			return fmt.Errorf("open the %s number of partner %s: %w", h.scheme, h.partner, err)
		}
		if nonResident(h.scheme, value) {
			out[h] = true
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("partner: non-resident registrations of %d partners: %w", len(partners), err)
	}
	return out, nil
}

// flagNonResidents marks the partners' tax numbers that are non-resident
// simplified registrations; partners holding neither Canadian scheme read
// nothing.
func flagNonResidents(ctx context.Context, keys *fieldcrypt.Keyring, reps ...*gen.BusinessPartner) error {
	var ids []uuid.UUID
	for _, r := range reps {
		if slices.ContainsFunc(r.TaxIdentifiers, func(t gen.TaxIdentifier) bool { return t.Scheme == canadaGST || t.Scheme == canadaQST }) {
			ids = append(ids, r.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return err
	}
	flagged, err := nonResidentRegistrations(ctx, tx, keys, p.TenantID, ids)
	if err != nil {
		return err
	}
	for _, r := range reps {
		for i, t := range r.TaxIdentifiers {
			if flagged[heldScheme{partner: r.ID, scheme: t.Scheme}] {
				r.TaxIdentifiers[i].NonResidentRegistration = gen.NewOptBool(true)
			}
		}
	}
	return nil
}

// NonResidentRegistration returns the scheme of a tax number of the
// partner's that is a non-resident simplified registration, "" for none
// (the first by code of two): input tax its holder charges is not claimed
// without a person's review (ADR-0088). A partner whose personal data is
// blocked answers "": nothing is entered or posted for it.
func (p Payees) NonResidentRegistration(ctx context.Context, partnerID uuid.UUID) (string, error) {
	tx, pr, err := reqctx.Request(ctx)
	if err != nil {
		return "", err
	}
	flagged, err := nonResidentRegistrations(ctx, tx, p.Keys, pr.TenantID, []uuid.UUID{partnerID})
	if err != nil {
		return "", err
	}
	for _, scheme := range []string{canadaGST, canadaQST} {
		if flagged[heldScheme{partner: partnerID, scheme: scheme}] {
			return scheme, nil
		}
	}
	return "", nil
}
