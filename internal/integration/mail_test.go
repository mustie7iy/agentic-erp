package integration_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/integration"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/platform/secrets/vaulttest"
	"github.com/mustie7iy/agentic-erp/internal/platform/smtpclient"
)

const mailBase = `"host": "smtp.example.com", "username": "dunning@acme.example", "from_address": "dunning@acme.example"`

// createConnector creates a connector of the kind with the settings,
// active, its credentials the tenant's secret smtp.
func createConnector(t *testing.T, f fixture.Env, kind, name, settings string) (gen.Connector, error) {
	t.Helper()
	var out gen.Connector
	err := apitest.Committed(t, f.Tenant, f.Tenant.Human, func(ctx context.Context) error {
		res, err := (&integration.Endpoints{}).CreateConnector(ctx, &gen.ConnectorCreate{Kind: kind, Name: name, Settings: decoded(t, settings),
			SecretRef: gen.NewOptString(vaulttest.TenantRef(f.Tenant.ID, "smtp"))}, gen.CreateConnectorParams{})
		if err == nil {
			out = res.(*gen.ConnectorHeaders).Response
		}
		return err
	})
	return out, err
}

// TestMailConnectorSettings (V071): an email connector names the server,
// how it is secured (never in the clear), the account and the address
// mail comes from, the port defaulting by the security; anything else is
// refused, naming the setting.
func TestMailConnectorSettings(t *testing.T) {
	f := fixture.New(t)
	for _, c := range []struct{ name, settings, field string }{
		{"an unknown setting", `{` + mailBase + `, "security": "tls", "password": "x"}`, "settings.password"},
		{"no host", `{"security": "starttls"}`, "settings.host"},
		{"a host with a scheme", `{"host": "smtp://smtp.example.com", "security": "tls"}`, "settings.host"},
		{"in the clear", `{` + mailBase + `, "security": "none"}`, "settings.security"},
		{"no user name", `{"host": "smtp.example.com", "security": "tls", "from_address": "a@acme.example"}`, "settings.username"},
		{"a user name over two lines", `{"host": "smtp.example.com", "security": "tls", "username": "a\nb", "from_address": "a@acme.example"}`, "settings.username"},
		{"a sender with a name", `{"host": "smtp.example.com", "security": "tls", "username": "u", "from_address": "Acme <a@acme.example>"}`, "settings.from_address"},
		{"a display name over two lines", `{` + mailBase + `, "security": "tls", "from_name": "A\r\nBcc: x"}`, "settings.from_name"},
		{"port 0", `{` + mailBase + `, "security": "tls", "port": 0}`, "settings.port"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := createConnector(t, f, integration.Email, "Mail "+c.name, c.settings)
			if p := problem.From(err); p.Code != "integration.invalid_settings" || len(p.Errors) != 1 || p.Errors[0].Field != c.field {
				t.Errorf("got %v, want integration.invalid_settings naming %s", err, c.field)
			}
		})
	}
	for _, c := range []struct {
		name, settings string
		port           int
	}{{"starttls", `{` + mailBase + `, "security": "starttls"}`, 587}, {"tls", `{` + mailBase + `, "security": "tls"}`, 465},
		{"a port of its own", `{` + mailBase + `, "security": "tls", "port": 2465}`, 2465}} {
		t.Run(c.name, func(t *testing.T) {
			got, err := createConnector(t, f, integration.Email, "Mail "+c.name, c.settings)
			if err != nil {
				t.Fatal(err)
			}
			s, _, err := mailServer(t, f, integration.Mail{})
			if err != nil || s.Port != c.port {
				t.Errorf("port: got %d, %v, want %d", s.Port, err, c.port)
			}
			pgtest.Exec(t, `UPDATE integration.connector SET status = 'disabled', version = version + 1 WHERE tenant_id = $1 AND id = $2`, f.Tenant.ID, got.ID)
		})
	}
	// A kind whose settings the server does not read yet takes any.
	if _, err := createConnector(t, f, "ticketing", "Tickets", `{}`); err != nil {
		t.Errorf("a ticketing connector: got %v, want it created", err)
	}
}

// TestOneMailServer (V071): a tenant has one active email connector: a
// second is refused when created or enabled, naming the first; another
// kind's connector is not concerned; once the first is disabled the
// second is enabled.
func TestOneMailServer(t *testing.T) {
	f := fixture.New(t)
	settings := `{` + mailBase + `, "security": "starttls"}`
	first, err := createConnector(t, f, integration.Email, "First mail", settings)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := createConnector(t, f, integration.Email, "Second mail", settings); problem.From(err).Code != "integration.mail_server_exists" ||
		!strings.Contains(err.Error(), "First mail") {
		t.Errorf("a second active mail server: got %v, want integration.mail_server_exists naming First mail", err)
	}
	if _, err := createConnector(t, f, integration.WMS, "Warehouse", `{`+wmsBase+`, "plants": {"1000": ["P1"]}}`); err != nil {
		t.Errorf("a wms connector beside it: got %v, want created", err)
	}
	second := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO integration.connector (tenant_id, id, kind, name, settings, secret_ref, status, created_by, updated_by)
		VALUES ($1, $2, 'email', 'Second mail', $3, $4, 'disabled', $5, $5)`, f.Tenant.ID, second, settings, vaulttest.TenantRef(f.Tenant.ID, "smtp"),
		f.Tenant.Human.ID)
	enable := func() error {
		return apitest.Committed(t, f.Tenant, f.Tenant.Human, func(ctx context.Context) error {
			_, err := (&integration.Endpoints{}).EnableConnector(ctx, gen.EnableConnectorParams{ID: second, IfMatch: etag.Format(1)})
			return err
		})
	}
	if err := enable(); problem.From(err).Code != "integration.mail_server_exists" {
		t.Errorf("enabling a second: got %v, want integration.mail_server_exists", err)
	}
	apitest.EveryFailure(t, f.Tenant, f.Tenant.Human, "a second mail server", func(ctx context.Context) error {
		_, err := (&integration.Endpoints{}).CreateConnector(ctx, &gen.ConnectorCreate{Kind: integration.Email, Name: "Third mail", Settings: decoded(t, settings),
			SecretRef: gen.NewOptString(vaulttest.TenantRef(f.Tenant.ID, "smtp"))}, gen.CreateConnectorParams{})
		if problem.From(err).Code == "integration.mail_server_exists" {
			return nil
		}
		return err
	})
	if err := apitest.Committed(t, f.Tenant, f.Tenant.Human, func(ctx context.Context) error {
		_, err := integration.SetConnectorStatus(ctx, first.ID, func(int32) error { return nil }, "disabled", "test")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := enable(); err != nil {
		t.Errorf("enabling the second once the first is disabled: got %v, want enabled", err)
	}
}

// mailServer reads the tenant's mail server in a request.
func mailServer(t *testing.T, f fixture.Env, m integration.Mail) (s smtpclient.Settings, ok bool, err error) {
	t.Helper()
	err = apitest.InRequest(t, f.Tenant, f.Tenant.Human, func(ctx context.Context) error {
		tx, _, rerr := reqctx.Request(ctx)
		if rerr != nil {
			return rerr
		}
		s, ok, err = m.Server(ctx, tx)
		return err
	})
	return s, ok, err
}

// TestMailServer (V071): the active email connector is read with its
// settings and opened with the password its secret_ref names under the
// tenant's namespace; none active is none; one without a secret_ref, or
// whose settings no longer read, is refused; a secret not the tenant's or
// naming nothing is unavailable, a vault down another error.
func TestMailServer(t *testing.T) {
	f := fixture.New(t)
	ref := vaulttest.TenantRef(f.Tenant.ID, "smtp")
	other := vaulttest.TenantRef(uuid.New(), "smtp")
	m := integration.Mail{Secrets: vaulttest.Refs{ref: "s3cret", other: "s3cret"}}
	if _, ok, err := mailServer(t, f, m); ok || err != nil {
		t.Fatalf("no connector: got %v, %v, want none", ok, err)
	}
	id := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO integration.connector (tenant_id, id, kind, name, settings, secret_ref, status, created_by, updated_by)
		VALUES ($1, $2, 'email', 'Acme mail', $3, $4, 'active', $5, $5)`, f.Tenant.ID, id, `{`+mailBase+`, "security": "starttls", "from_name": "Acme GmbH"}`, ref,
		f.Tenant.Human.ID)
	s, ok, err := mailServer(t, f, m)
	if err != nil || !ok {
		t.Fatalf("the server: got %v, %v, want it", ok, err)
	}
	if want := (smtpclient.Settings{Connector: "Acme mail", Host: "smtp.example.com", Port: 587, Security: smtpclient.StartTLS, Username: "dunning@acme.example",
		From: "dunning@acme.example", FromName: "Acme GmbH", SecretRef: ref}); s != want {
		t.Errorf("settings: got %+v, want %+v", s, want)
	}
	srv, err := m.Open(context.Background(), f.Tenant.ID, s)
	if err != nil || srv.Password != "s3cret" || srv.Username != "dunning@acme.example" || srv.Host != "smtp.example.com" || srv.Port != 587 {
		t.Errorf("opened: got %+v, %v, want the account with its password", srv, err)
	}
	for name, ref := range map[string]string{"another tenant's secret": other, "a secret naming nothing": vaulttest.TenantRef(f.Tenant.ID, "nothing")} {
		s.SecretRef = ref
		if _, err := m.Open(context.Background(), f.Tenant.ID, s); problem.From(err).Code != "integration.secret_unavailable" {
			t.Errorf("%s: got %v, want integration.secret_unavailable", name, err)
		}
	}
	s.SecretRef = ref
	if _, err := (integration.Mail{Secrets: failingSecrets{}}).Open(context.Background(), f.Tenant.ID, s); err == nil || problem.From(err).Status != 500 {
		t.Errorf("the vault down: got %v, want an internal error, tried again", err)
	}
	pgtest.Exec(t, `UPDATE integration.connector SET secret_ref = NULL, version = version + 1 WHERE id = $1`, id)
	if _, _, err := mailServer(t, f, m); problem.From(err).Code != "integration.secret_required" {
		t.Errorf("no secret_ref: got %v, want integration.secret_required", err)
	}
	pgtest.Exec(t, `UPDATE integration.connector SET secret_ref = $2, settings = '{"host": "x"}', version = version + 1 WHERE id = $1`, id, ref)
	if _, _, err := mailServer(t, f, m); problem.From(err).Code != "integration.invalid_settings" {
		t.Errorf("settings written around the API: got %v, want integration.invalid_settings", err)
	}
	if err := apitest.InRequest(t, f.Tenant, f.Tenant.Human, func(ctx context.Context) error {
		tx, _, err := reqctx.Request(ctx)
		if err != nil {
			return err
		}
		_, _, err = m.Server(ctx, &pgtest.FailingTx{Tx: tx, FailAt: 1, Count: new(int)})
		return err
	}); !errors.Is(err, pgtest.ErrInjected) {
		t.Errorf("the read failing: got %v, want the injected failure", err)
	}
}
