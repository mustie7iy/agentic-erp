package integration

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"maps"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/plaintext"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/secrets"
	"github.com/mustie7iy/agentic-erp/internal/platform/smtpclient"
)

// The tenant's own mail server (V071; ADR-0065 As built V071, product
// owner 2026-12-21): a connector of the kind email names the tenant's SMTP
// submission server, the account mail is submitted as and the address it
// comes from; its password is the connector's secret_ref, resolved under
// the tenant's own vault namespace (ADR-0017 As built, PO 2026-11-16).
// A tenant has one active email connector at a time. Collections sends its
// dunning letters through it (collections.MailServers, wired to Mail).

// Email is the kind of a tenant's mail server.
const Email = "email"

// mailKeys are an email connector's settings.
var mailKeys = []string{"host", "port", "security", "username", "from_address", "from_name"}

// mailHostRe is a host name or an IP address: letters, digits, dots,
// hyphens and colons, as a URL's host holds them without brackets.
var mailHostRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.:-]{0,251}[A-Za-z0-9])?$`)

// mailSettings reads an email connector's settings: the server's host,
// its port (587 for STARTTLS, 465 for TLS when left out), how the
// connection is secured (starttls or tls: never in the clear), the
// account's user name and the address mail comes from, with an optional
// display name. Settings never hold the password.
func mailSettings(settings map[string]any) (smtpclient.Settings, error) {
	for _, k := range slices.Sorted(maps.Keys(settings)) { // the first unknown key by name, whatever the map's order
		if !slices.Contains(mailKeys, k) {
			return smtpclient.Settings{}, problem.Invalid("integration.invalid_settings", "settings."+k, "Not an email setting; the password goes in secret_ref.")
		}
	}
	var s smtpclient.Settings
	s.Host, _ = settings["host"].(string)          // not a string: "", refused below
	s.Security, _ = settings["security"].(string)  // as host
	s.Username, _ = settings["username"].(string)  // as host
	s.From, _ = settings["from_address"].(string)  // as host
	s.FromName, _ = settings["from_name"].(string) // as host; none: no display name
	switch {
	case !mailHostRe.MatchString(s.Host):
		return smtpclient.Settings{}, invalidMail("host", "The SMTP submission server's host name or IP address.")
	case s.Security != smtpclient.StartTLS && s.Security != smtpclient.TLS:
		return smtpclient.Settings{}, invalidMail("security", "starttls (port 587) or tls (port 465): mail is never submitted in the clear.")
	case !plainText(s.Username, 254):
		return smtpclient.Settings{}, invalidMail("username", "The account's user name, 1 to 254 characters without control characters.")
	case !bareAddress(s.From):
		return smtpclient.Settings{}, invalidMail("from_address", "The address mail comes from, such as dunning@example.com, without a name.")
	case s.FromName != "" && !plainText(s.FromName, 100):
		return smtpclient.Settings{}, invalidMail("from_name", "The sender's display name, up to 100 characters without control characters.")
	}
	port, err := mailPort(settings, s.Security)
	if err != nil {
		return smtpclient.Settings{}, err
	}
	s.Port = port
	return s, nil
}

func invalidMail(key, detail string) error {
	return problem.Invalid("integration.invalid_settings", "settings."+key, detail)
}

// mailPort is the settings' port, 587 for STARTTLS and 465 for TLS when
// left out.
func mailPort(settings map[string]any, security string) (int, error) {
	if _, ok := settings["port"]; !ok {
		if security == smtpclient.TLS {
			return 465, nil
		}
		return 587, nil
	}
	port, err := sftpPort(settings)
	if err != nil {
		return 0, invalidMail("port", "The SMTP server's port, from 1 to 65535; 587 for starttls and 465 for tls when left out.")
	}
	return port, nil
}

// plainText tells whether s is 1 to limit characters, not white space
// alone, without control characters.
func plainText(s string, limit int) bool {
	return strings.TrimSpace(s) != "" && len([]rune(s)) <= limit && !strings.ContainsFunc(s, plaintext.Unsafe)
}

// bareAddress tells whether s is an e-mail address alone, as an envelope
// holds it.
func bareAddress(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Name == "" && a.Address == s && len(s) <= 254
}

// mailServerFree refuses a second active email connector of the tenant,
// 409 integration.mail_server_exists, under the tenant's email lock, so
// two writes cannot both make one active.
func mailServerFree(ctx context.Context, tx pgx.Tx, self uuid.UUID) error {
	if err := plantLock(ctx, tx, Email); err != nil {
		return err
	}
	var other string
	err := tx.QueryRow(ctx, `SELECT name FROM integration.connector WHERE kind = $1 AND status = 'active' AND id <> $2 ORDER BY name, id LIMIT 1`,
		Email, self).Scan(&other)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil
	case err != nil:
		return fmt.Errorf("integration: read the tenant's active email connector: %w", err)
	}
	return problem.Conflict("integration.mail_server_exists", "Connector "+other+" is the tenant's active mail server: disable it first; a tenant sends mail through one server.")
}

// Mail is the tenant's mail server as other contexts use it
// (collections.MailServers): read in their transaction, its credentials
// resolved with none open, dialled through Control (egress.DialControl:
// public addresses, and the walkthrough's stand-in, ERP_WALKTHROUGH_SMTP,
// refused outside development) trusting Roots (nil: the system's; the
// stand-in's certificate in the walkthrough).
type Mail struct {
	Secrets Secrets
	Control func(network, address string, c syscall.RawConn) error
	Roots   *x509.CertPool
}

// Server reads the tenant's active email connector in tx: false for none.
// One whose settings no longer read (written around the API) or that names
// no secret_ref is refused.
func (Mail) Server(ctx context.Context, tx pgx.Tx) (smtpclient.Settings, bool, error) {
	rows, _ := tx.Query(ctx, `SELECT `+connectorColumns+` FROM integration.connector WHERE kind = $1 AND status = 'active' ORDER BY name, id LIMIT 1`, Email)
	c, err := pgx.CollectExactlyOneRow(rows, func(r pgx.CollectableRow) (Connector, error) { return scanConnector(r) })
	if errors.Is(err, pgx.ErrNoRows) {
		return smtpclient.Settings{}, false, nil
	}
	if err != nil {
		return smtpclient.Settings{}, false, fmt.Errorf("integration: read the tenant's mail server: %w", err)
	}
	s, err := mailSettings(c.Settings)
	if err != nil {
		return smtpclient.Settings{}, false, err
	}
	if c.SecretRef == nil {
		return smtpclient.Settings{}, false, problem.Unprocessable("integration.secret_required", "Connector "+c.Name+
			" names no secret_ref: the mail server's password is a secret.")
	}
	s.Connector, s.SecretRef = c.Name, *c.SecretRef
	return s, true, nil
}

// Open resolves the server's password under the tenant's own namespace,
// with no transaction open, into the server Send dials. A reference that
// names nothing, or is not the tenant's, is integration.secret_unavailable;
// any other failure (the vault unreachable) is returned as it is.
func (m Mail) Open(ctx context.Context, tenant uuid.UUID, s smtpclient.Settings) (smtpclient.Server, error) {
	password, err := tenantSecret(ctx, m.Secrets, tenant, s.SecretRef)
	switch {
	case errors.Is(err, secrets.ErrNotFound) || errors.Is(err, secrets.ErrNotTenants):
		return smtpclient.Server{}, problem.Unprocessable("integration.secret_unavailable",
			"The mail server's password ("+s.SecretRef+") cannot be resolved.").WithCause(err)
	case err != nil:
		return smtpclient.Server{}, fmt.Errorf("integration: the password of mail server %s: %w", s.Connector, err)
	}
	return smtpclient.Server{Host: s.Host, Port: s.Port, Security: s.Security, Username: s.Username, Password: password,
		Control: m.Control, Roots: m.Roots}, nil
}

// checkOneActive refuses a connector becoming, or staying, active where
// its kind allows only one: a tenant has one mail server
// (mailServerFree), a plant one wms, tms or gts connector of each kind
// (checkPlantsActive).
func checkOneActive(ctx context.Context, tx pgx.Tx, id uuid.UUID, kind, status string, settings map[string]any) error {
	if kind == Email && status == "active" {
		return mailServerFree(ctx, tx, id)
	}
	return checkPlantsActive(ctx, tx, id, kind, status, settings)
}
