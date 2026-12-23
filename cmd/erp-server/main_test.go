package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/mustie7iy/agentic-erp/internal/llm"
	"github.com/mustie7iy/agentic-erp/internal/llm/llmtest"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"

	"github.com/google/uuid"
	"github.com/mustie7iy/agentic-erp/api"
	"github.com/mustie7iy/agentic-erp/internal/directory"
	"github.com/mustie7iy/agentic-erp/internal/eval"
	"github.com/mustie7iy/agentic-erp/internal/integration"
	"github.com/mustie7iy/agentic-erp/internal/platform/authn"
	"github.com/mustie7iy/agentic-erp/internal/platform/authn/authntest"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore"

	"github.com/mustie7iy/agentic-erp/internal/agents"
	"github.com/mustie7iy/agentic-erp/internal/configuration"
	"github.com/mustie7iy/agentic-erp/internal/offboarding"
	"github.com/mustie7iy/agentic-erp/internal/platform/autonomy"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore/blobstoretest"
	"github.com/mustie7iy/agentic-erp/internal/platform/buildinfo"
	"github.com/mustie7iy/agentic-erp/internal/platform/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/egress"
	"github.com/mustie7iy/agentic-erp/internal/platform/fieldcrypt"
	"github.com/mustie7iy/agentic-erp/internal/platform/fieldcrypt/kmstest"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/modelalias"
	"github.com/mustie7iy/agentic-erp/internal/platform/natsbus"
	"github.com/mustie7iy/agentic-erp/internal/platform/natsbus/natstest"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/rules"
	"github.com/mustie7iy/agentic-erp/internal/platform/telemetry"
	"github.com/mustie7iy/agentic-erp/internal/platform/tlsconf"
	"github.com/mustie7iy/agentic-erp/internal/platform/tlsconf/tlstest"
	"github.com/mustie7iy/agentic-erp/internal/platform/workflow/workflowtest"
	"github.com/mustie7iy/agentic-erp/internal/provisioning"
	"github.com/mustie7iy/agentic-erp/internal/records"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// serving waits until the server the test started serves, and returns
// what its listener callback sent; a server that stops first fails the
// test with its exit code and logs, the code given back for the test's
// deferred stop, which reads it. Waiting on addrs alone hung a test for
// 42 minutes when the server could not listen (no free port).
func serving[A any](t *testing.T, addrs <-chan A, done chan int, logs *pgtest.SyncBuffer) A {
	t.Helper()
	select {
	case a := <-addrs:
		return a
	case code := <-done:
		done <- code
		t.Fatalf("the server stopped with %d before serving:\n%s", code, logs.String())
	}
	var none A
	return none // not reached: Fatalf stops the test
}

// environment is a valid configuration on the package database.
func environment(t *testing.T, is *authntest.Issuer, natsURL string) map[string]string {
	t.Helper()
	issuers, err := json.Marshal([]any{is.Config()})
	if err != nil {
		t.Fatal(err)
	}
	return map[string]string{
		"DATABASE_URL":         pgtest.URL(t),
		"ERP_ENV":              "development",
		"ERP_HTTP_ADDR":        "127.0.0.1:0",
		"ERP_ADMIN_ADDR":       "127.0.0.1:0",
		"ERP_CELL":             "test",
		"ERP_NATS_URL":         natsURL,
		"ERP_OIDC_ISSUERS":     string(issuers),
		"ERP_PAGE_TOKEN_KEY":   base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))),
		"ERP_FIELD_KEY":        base64.StdEncoding.EncodeToString([]byte(strings.Repeat("f", 32))),
		"ERP_MIGRATE_ON_START": "true",
		"ERP_SHUTDOWN_TIMEOUT": "5s",
		"ERP_OBJECT_DIR":       t.TempDir(),
	}
}

// ownAudience is an audience no other test and no earlier run registers.
// An active (issuer, audience) pair is unique across tenants
// (identity_provider_issuer_audience, ADR-0031), the package's database
// keeps every registration of the runs before (-count), and a test issuer
// listens on a 127.0.0.1 port the OS hands out again once its test has
// ended: with the one audience authntest mints for, a provider registered
// on a port an earlier provider had is refused as a duplicate.
func ownAudience() string { return authntest.Audience + "-" + uuid.NewString() }

func load(t *testing.T, env map[string]string) config.Config {
	t.Helper()
	cfg, err := config.Load(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestServesTheAPIAndShutsDownCleanly(t *testing.T) {
	is := authntest.New(t)
	natsURL := natstest.Server(t)
	env := environment(t, is, natsURL)
	env["ERP_MODEL_API_KEY"] = "test" // the model gateway and invoice capture are wired; nothing calls the model here
	env["ERP_BANK_OUTBOX_DIR"] = t.TempDir()
	env["DATABASE_REPLICA_URL"] = pgtest.URL(t) // the analytics extract reads a replica, here the primary itself
	maintenanceInterval = 10 * time.Millisecond // the partition maintenance runs while the server serves
	defer func() { maintenanceInterval = 6 * time.Hour }()
	ten := pgtest.NewTenant(t, "platform.operation.read", "platform.operation.cancel")
	pgtest.Exec(t, `INSERT INTO platform.operation (tenant_id, id, kind, status, created_by, updated_by) VALUES ($1, gen_random_uuid(), 'payments.propose', 'running', $2, $2)`,
		ten.ID, ten.Human.ID)

	ctx, cancel := context.WithCancel(context.Background())
	addrs := make(chan [2]string, 1)
	done := make(chan int, 1)
	var logs pgtest.SyncBuffer // the server logs on its goroutines while the test reads
	go func() {
		done <- cli(ctx, nil, func(k string) string { return env[k] }, io.Discard, &logs, func(api, admin net.Listener) {
			addrs <- [2]string{api.Addr().String(), admin.Addr().String()}
		})
	}()
	exit := 0
	stop := sync.OnceFunc(func() { cancel(); exit = <-done })
	// A failed wait below must stop the server before maintenanceInterval
	// is reset, or the server outlives the test and races the reset.
	defer stop()
	a := serving(t, addrs, done, &logs)
	get := func(u, token string) (int, map[string]any) {
		req := request(t, "GET", u, "")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var body map[string]any
		readJSON(t, resp, &body)
		return resp.StatusCode, body
	}
	if code, _ := get("http://"+a[1]+"/readyz", ""); code != 200 {
		t.Fatalf("readyz %d", code)
	}
	// The workers' backlogs are read on each scrape of the admin metrics (a
	// read that outlasts its timeout on a loaded machine is left out of that
	// scrape, so the test scrapes until every backlog is there).
	var scraped []byte
	pgtest.Eventually(t, 30*time.Second, func() bool {
		mresp, err := http.DefaultClient.Do(request(t, "GET", "http://"+a[1]+"/metrics", ""))
		if err != nil {
			t.Fatal(err)
		}
		scraped, err = io.ReadAll(mresp.Body)
		if err != nil {
			t.Fatal(err)
		}
		_ = mresp.Body.Close() // the scrape is already read; a close error cannot change what is asserted
		return strings.Contains(string(scraped), "erp_outbox_backlog ") && strings.Contains(string(scraped), "erp_projection_backlog 0") &&
			strings.Contains(string(scraped), "erp_payment_proposals_queued 0") && strings.Contains(string(scraped), "erp_simulations_queued 0")
	}, "metrics lack a backlog:\n%s", lazy(func() string { return string(scraped) }))
	for _, want := range []string{"erp_outbox_backlog ", "erp_projection_backlog 0", "erp_payment_proposals_queued 0", "erp_simulations_queued 0",
		"erp_outbox_lag_seconds ", "erp_projection_lag_seconds 0", "erp_analytics_lag_seconds ", "erp_analytics_stale_tenants "} {
		if !strings.Contains(string(scraped), want) {
			t.Errorf("metrics lack %q:\n%s", want, scraped)
		}
	}
	token := is.Token(t, ten.ID, ten.Human.Subject, nil)
	code, page := get("http://"+a[0]+"/v1/operations", token)
	if code != 200 || len(page["items"].([]any)) != 1 {
		t.Fatalf("list %d %v", code, page)
	}
	op := page["items"].([]any)[0].(map[string]any)

	// Cancelling publishes OperationCompleted through the relay to JetStream.
	req := request(t, "POST", "http://"+a[0]+"/v1/operations/"+op["id"].(string)+":cancel", "")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Idempotency-Key", "key-server-test-1")
	req.Header.Set("If-Match", `"1"`)
	cresp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("cancel the operation: %v", err)
	}
	if cresp.StatusCode != 200 {
		t.Fatalf("cancel the operation: got %d, want 200", cresp.StatusCode)
	}
	_ = cresp.Body.Close() // only the status is asserted; the body is not needed
	nc, err := nats.Connect(natsURL)
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := js.Stream(context.Background(), natsbus.StreamName("test", "platform"))
	if err != nil {
		t.Fatal(err)
	}
	subject := fmt.Sprintf("erp.test.platform.%s.operation_completed", ten.ID)
	var relayed *jetstream.RawStreamMsg
	pgtest.Eventually(t, 30*time.Second, func() bool {
		m, err := stream.GetLastMsgForSubject(context.Background(), subject)
		relayed = m
		return err == nil
	}, "event %s not relayed", subject)
	if relayed.Header.Get("ce-subject") != op["id"] {
		t.Fatalf("event subject %s", relayed.Header.Get("ce-subject"))
	}

	stop()
	if exit != 0 {
		t.Fatalf("exit %d\n%s", exit, logs.String())
	}
}

func TestReadiness(t *testing.T) {
	ctx := context.Background()
	if err := ready(pgtest.Pool(t))(ctx); err != nil {
		t.Fatal(err)
	}
	emptyURL := pgtest.EmptyDatabase(t)
	empty, err := database.Open(ctx, emptyURL, database.DefaultSettings)
	if err != nil {
		t.Fatal(err)
	}
	defer empty.Close()
	if err := ready(empty)(ctx); err == nil {
		t.Fatal("database without migrations reported ready")
	}
	// A schema older than the binary is not ready.
	c, err := pgx.Connect(ctx, emptyURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close(ctx) }() // best-effort: the database is dropped at cleanup anyway
	for _, sql := range []string{
		"CREATE TABLE public.erp_schema_migration (version integer PRIMARY KEY, name text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now())",
		"INSERT INTO public.erp_schema_migration VALUES (1, '000001_foundation', now())",
	} {
		if _, err := c.Exec(ctx, sql); err != nil {
			t.Fatalf("old schema setup: %v", err)
		}
	}
	pgtest.WantErr(t, ready(empty)(ctx), "schema version 1")
	// A partition horizon that got too short is not ready either; maintenance restores it.
	shortURL := pgtest.EmptyDatabase(t)
	short, err := database.Open(ctx, shortURL, database.DefaultSettings)
	if err != nil {
		t.Fatal(err)
	}
	defer short.Close()
	if err := migrate(ctx, short, quiet()); err != nil {
		t.Fatal(err)
	}
	sc, err := pgx.Connect(ctx, shortURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sc.Close(ctx) }() // best-effort: the database is dropped at cleanup anyway
	if _, err := sc.Exec(ctx, `DO $$ DECLARE r record; BEGIN FOR r IN SELECT relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'audit' AND relname ~ '^audit_event_[0-9]{6}$' AND substr(relname, 13) > to_char(now(), 'YYYYMM')
		LOOP EXECUTE format('DROP TABLE audit.%I', r.relname); END LOOP; END $$`); err != nil {
		t.Fatal(err)
	}
	pgtest.WantErr(t, ready(short)(ctx), "partition horizon")
	if err := partitions(ctx, short, quiet()); err != nil {
		t.Fatal(err)
	}
	if err := ready(short)(ctx); err != nil {
		t.Fatalf("after maintenance: %v", err)
	}
	// A database without the schema fails the partition check and the maintenance.
	if err := partitions(ctx, empty, quiet()); err == nil {
		t.Fatal("maintenance without the schema")
	}
}

func TestMaintenanceRetries(t *testing.T) {
	var logs pgtest.SyncBuffer // the server logs on its goroutines while the test reads
	ctx, cancel := context.WithCancel(context.Background())
	runs := 0
	done := make(chan struct{})
	go func() {
		maintain(ctx, time.Millisecond, func(context.Context) error {
			runs++
			switch runs {
			case 1: // a panic fails the round, not the maintenance for good
				panic("partition boom")
			case 3:
				cancel()
			}
			return errors.New("not now")
		}, slog.New(slog.NewTextHandler(&logs, nil)))
		close(done)
	}()
	<-done
	if runs != 3 {
		t.Errorf("runs: got %d, want 3", runs)
	}
	if n := strings.Count(logs.String(), "partition maintenance failed"); n != 2 {
		t.Errorf("logged failures: got %d, want 2:\n%s", n, logs.String())
	}
	if !strings.Contains(logs.String(), `error="panic: partition boom"`) {
		t.Errorf("logs: got %s, want the panic as a failed round", logs.String())
	}
	if !strings.Contains(logs.String(), "stack=") {
		t.Errorf("logs: got %s, want the panic's stack", logs.String())
	}
	if n := strings.Count(logs.String(), "\n"); n != 2 { // the panic is logged once, as its round's failure
		t.Errorf("log records: got %d, want 2:\n%s", n, logs.String())
	}
}

func TestStartupFailures(t *testing.T) {
	is := authntest.New(t)
	ctx := context.Background()
	busy, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = busy.Close() }() // best-effort cleanup of the port the cases collide with
	cases := map[string]func(t *testing.T, cfg *config.Config){
		"otlp endpoint": func(_ *testing.T, c *config.Config) { c.OTLPEndpoint = "not a url" },
		"database": func(_ *testing.T, c *config.Config) {
			c.DatabaseURL = "postgres://nobody@127.0.0.1:1/x?connect_timeout=1"
		},
		"issuer": func(_ *testing.T, c *config.Config) { c.Issuers[0].URL = "http://127.0.0.1:1" },
		"operator issuer": func(_ *testing.T, c *config.Config) {
			c.OperatorIssuers = []authn.Issuer{{URL: "http://127.0.0.1:1", Audience: "erp-api"}}
		},
		"country packs": func(t *testing.T, c *config.Config) { t.Helper(); c.PacksDir = filepath.Join(t.TempDir(), "none") },
		"page key":      func(_ *testing.T, c *config.Config) { c.PageTokenKey = []byte("short") },
		"field key":     func(_ *testing.T, c *config.Config) { c.FieldKey = []byte("short") },
		"master key": func(_ *testing.T, c *config.Config) {
			c.FieldKeys = []config.MasterKey{{ID: "k", Secret: []byte("short")}}
		},
		"nats":              func(_ *testing.T, c *config.Config) { c.NATSURL = "nats://127.0.0.1:1" },
		"jetstream missing": func(t *testing.T, c *config.Config) { t.Helper(); c.NATSURL = natstest.Plain(t) },
		"api port":          func(_ *testing.T, c *config.Config) { c.HTTPAddr = busy.Addr().String() },
		"admin port":        func(_ *testing.T, c *config.Config) { c.AdminAddr = busy.Addr().String() },
		"migrations":        func(t *testing.T, c *config.Config) { t.Helper(); c.DatabaseURL = limitedUser(t) },
		"partitions": func(t *testing.T, c *config.Config) {
			t.Helper()
			c.DatabaseURL, c.MigrateOnStart = pgtest.EmptyDatabase(t), false
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := load(t, environment(t, is, ""))
			mutate(t, &cfg)
			if err := run(ctx, cfg, quiet(), nil); err == nil {
				t.Errorf("got the server started, want a startup failure")
			}
		})
	}
	// A meter provider that cannot create instruments fails the API. (The
	// global delegate cannot be set back, so a no-op provider takes its place.)
	otel.SetMeterProvider(failingProvider{})
	defer otel.SetMeterProvider(noop.NewMeterProvider())
	if err := run(ctx, load(t, environment(t, is, "")), quiet(), nil); err == nil {
		t.Error("broken meter provider: started")
	}
}

// TestAStartupFailureStopsTheWorkersFirst: when the bus cannot be connected,
// its streams cannot be made or a listener cannot be opened, the workers
// (and, for a listener, the relay) have already started; run returns only
// once every one of them stopped, so the pool it then closes is no longer in
// use.
func TestAStartupFailureStopsTheWorkersFirst(t *testing.T) {
	is := authntest.New(t)
	var lc net.ListenConfig
	busy, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = busy.Close() }) // only holds the port; nothing is written
	cases := []struct {
		name   string
		nats   func() string
		mutate func(*config.Config)
		want   string // the step that failed, so the case cannot pass on an earlier failure
	}{
		{"bus unreachable", func() string { return "nats://127.0.0.1:1" }, func(*config.Config) {}, "natsbus: connect"},
		{"streams refused", func() string { return natstest.Plain(t) }, func(*config.Config) {}, "natsbus: stream"},
		{"consumer refused", func() string { return conflictingConsumer(t) }, func(*config.Config) {}, "natsbus: consumer"},
		{"api port in use", func() string { return natstest.Server(t) }, func(c *config.Config) { c.HTTPAddr = busy.Addr().String() }, "erp-server: listen on"},
		{"admin port in use", func() string { return natstest.Server(t) }, func(c *config.Config) { c.AdminAddr = busy.Addr().String() }, "erp-server: admin listen on"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var s *server
			startWorkersHook = func(srv *server, runCtx context.Context) { s = srv; srv.startWorkers(runCtx) }
			defer func() { startWorkersHook = (*server).startWorkers }()
			cfg := load(t, environment(t, is, c.nats()))
			c.mutate(&cfg)
			pgtest.WantErr(t, run(context.Background(), cfg, quiet(), nil), c.want)
			if s == nil {
				t.Fatal("got no workers started, want them started before the failure")
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			for _, name := range []string{"projector", "simulator", "proposer", "releaser", "maintenance", "expirer"} {
				if _, ok := s.running[name]; !ok {
					t.Errorf("%s: got not started, want started before the failure", name)
				}
			}
			for name, running := range s.running {
				if running {
					t.Errorf("%s: got still running after run returned, want stopped", name)
				}
			}
		})
	}
}

// conflictingConsumer is JetStream with the cell's streams and a fan-out
// consumer whose start the server may not change.
func conflictingConsumer(t *testing.T) string {
	t.Helper()
	url := natstest.Server(t)
	bus, err := natsbus.Connect(url)
	if err != nil {
		t.Fatal(err)
	}
	defer bus.Close()
	if err := bus.EnsureStreams(t.Context(), "test"); err != nil {
		t.Fatal(err)
	}
	nc, err := nats.Connect(url)
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := js.CreateConsumer(t.Context(), natsbus.StreamName("test", integration.WebhookContexts()[0]),
		jetstream.ConsumerConfig{Durable: integration.FanoutConsumer, AckPolicy: jetstream.AckExplicitPolicy, DeliverPolicy: jetstream.DeliverAllPolicy}); err != nil {
		t.Fatal(err)
	}
	return url
}

func TestAListenerFailureStopsTheServer(t *testing.T) {
	is := authntest.New(t)
	cfg := load(t, environment(t, is, ""))
	err := run(context.Background(), cfg, quiet(), func(api, _ net.Listener) {
		// Closing provokes the serve error under test; a failed close shows as a nil error below.
		_ = api.Close()
	})
	if err == nil {
		t.Fatal("closed listener did not stop the server")
	}
}

func TestExitCodes(t *testing.T) {
	var stderr bytes.Buffer
	if code := cli(context.Background(), nil, func(string) string { return "" }, io.Discard, &stderr, nil); code != 2 || !strings.Contains(stderr.String(), "DATABASE_URL") {
		t.Fatalf("bad configuration: %d %s", code, stderr.String())
	}
	is := authntest.New(t)
	env := environment(t, is, "")
	// ERP_ENV has no default: without it the server does not start, and
	// says what to set.
	delete(env, "ERP_ENV")
	stderr.Reset()
	if code := cli(context.Background(), nil, func(k string) string { return env[k] }, io.Discard, &stderr, nil); code != 2 {
		t.Fatalf("no ERP_ENV: got exit %d (%q), want 2", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "ERP_ENV is required: set ERP_ENV=development") {
		t.Fatalf("no ERP_ENV: got %q, want it naming ERP_ENV and what to set", stderr.String())
	}
	env = environment(t, is, "")
	env["OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"] = "not a url"
	stderr.Reset()
	if code := cli(context.Background(), nil, func(k string) string { return env[k] }, io.Discard, &stderr, nil); code != 1 {
		t.Fatalf("run failure: %d", code)
	}
	// main exits with cli's code; here the configuration is empty.
	exited := -1
	exit = func(code int) { exited = code }
	defer func() { exit = os.Exit }()
	for _, k := range []string{"DATABASE_URL", "ERP_OIDC_ISSUERS", "ERP_PAGE_TOKEN_KEY", "ERP_FIELD_KEY"} {
		t.Setenv(k, "")
	}
	main()
	if exited != 2 {
		t.Fatalf("main exit %d", exited)
	}
}

// --- helpers ---------------------------------------------------------------

// limitedUser is a login that may connect but not create anything.
func limitedUser(t *testing.T) string {
	t.Helper()
	pgtest.Exec(t, `DO $$ BEGIN IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'erp_test_limited') THEN
		CREATE ROLE erp_test_limited LOGIN PASSWORD 'limited'; END IF; END $$`)
	u, err := url.Parse(pgtest.EmptyDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword("erp_test_limited", "limited")
	return u.String()
}

type failingMeter struct{ noop.Meter }

func (failingMeter) Int64Counter(string, ...metric.Int64CounterOption) (metric.Int64Counter, error) {
	return nil, errors.New("no counters")
}

type failingProvider struct{ noop.MeterProvider }

func (failingProvider) Meter(string, ...metric.MeterOption) metric.Meter { return failingMeter{} }

// TestProvisionAndDevelopmentLogin is the operator's path to a usable
// tenant: erp-server provision creates it, the development issuer mints its
// administrator a token, and the administrator works through the API.
func TestProvisionAndDevelopmentLogin(t *testing.T) {
	anchorInterval = 50 * time.Millisecond
	defer func() { anchorInterval = time.Minute }()
	env := environment(t, authntest.New(t), "")
	delete(env, "ERP_OIDC_ISSUERS")
	env["ERP_DEV_ISSUER"] = "true"
	file := configFile(t)
	s := &devLogin{env: env, getenv: func(k string) string { return env[k] }, file: file, logs: &pgtest.SyncBuffer{},
		args: []string{"provision", "-name", "Acme " + uuid.NewString()[:8], "-region", "eu-west", "-currency", "EUR", "-admin-subject", "idp|ada", "-admin-name", "Ada", "-admin-email", "ada@example.com", "-config", file}}
	// Each step builds on the ones before it, so the first failure stops the rest.
	if !t.Run("provision", s.provision) {
		t.FailNow()
	}
	if !t.Run("provision refusals", s.provisionRefusals) {
		t.FailNow()
	}
	// Should a step after serve fail, shutdown does not run: stop the server
	// when the test ends. Cancelling twice is harmless.
	t.Cleanup(func() {
		if s.cancel != nil {
			s.cancel()
		}
	})
	if !t.Run("serve", s.serve) {
		t.FailNow()
	}
	if !t.Run("administrator token", s.administratorToken) {
		t.FailNow()
	}
	if !t.Run("operator token", s.operatorToken) {
		t.FailNow()
	}
	if !t.Run("anchoring", s.anchoring) {
		t.FailNow()
	}
	if !t.Run("shutdown", s.shutdown) {
		t.FailNow()
	}
}

// devLogin is the state the steps of TestProvisionAndDevelopmentLogin share.
type devLogin struct {
	env     map[string]string
	getenv  func(string) string
	file    string   // the configuration document
	args    []string // the provision command
	created struct {
		TenantID        string `json:"tenant_id"`
		AdministratorID string `json:"administrator_id"`
		Version         int    `json:"configuration_version"`
	}
	ctx    context.Context // the server's; cancel stops it
	cancel context.CancelFunc
	done   chan int           // the server's exit code
	logs   *pgtest.SyncBuffer // the server logs on its goroutines while the test reads
	a      [2]string          // the API's and the admin listener's addresses
	minted string             // the administrator's token
}

// provision: erp-server provision creates the tenant.
func (s *devLogin) provision(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := cli(context.Background(), s.args, s.getenv, &stdout, &stderr, nil); code != 0 {
		t.Fatalf("provision: %d %s", code, stderr.String())
	}
	if err := json.Unmarshal(stdout.Bytes(), &s.created); err != nil || s.created.Version != 1 {
		t.Fatalf("%v %s", err, stdout.String())
	}
}

// provisionRefusals: bad commands, and without a reachable database
// provisioning fails after the configuration was accepted.
func (s *devLogin) provisionRefusals(t *testing.T) {
	env, getenv, file, args := s.env, s.getenv, s.file, s.args
	var stderr bytes.Buffer
	for name, c := range map[string]struct {
		args []string
		code int
		want string
	}{
		"help":        {[]string{"provision", "-h"}, 0, ""},
		"bad flag":    {[]string{"provision", "-x"}, 2, "flag provided"},
		"no config":   {[]string{"provision", "-name", "x"}, 1, "-config is required"},
		"no file":     {[]string{"provision", "-config", "/no/such.yaml"}, 1, "no such file"},
		"invalid":     {[]string{"provision", "-config", file}, 1, "tenancy.invalid_tenant"},
		"unknown cmd": {[]string{"serve"}, 2, "unknown command"},
	} {
		t.Run(name, func(t *testing.T) {
			stderr.Reset()
			if code := cli(context.Background(), c.args, getenv, io.Discard, &stderr, nil); code != c.code || !strings.Contains(stderr.String(), c.want) {
				t.Errorf("got %d %s, want %d and %q", code, stderr.String(), c.code, c.want)
			}
		})
	}
	down := map[string]string{}
	for k, v := range env {
		down[k] = v
	}
	down["DATABASE_URL"] = "postgres://nobody@127.0.0.1:1/x?connect_timeout=1"
	if code := cli(context.Background(), args, func(k string) string { return down[k] }, io.Discard, &stderr, nil); code != 1 {
		t.Fatalf("database down: %d", code)
	}
}

// serve: the server with the development issuer starts serving.
func (s *devLogin) serve(t *testing.T) {
	s.ctx, s.cancel = context.WithCancel(context.Background())
	addrs := make(chan [2]string, 1)
	s.done = make(chan int, 1)
	go func() {
		s.done <- cli(s.ctx, nil, s.getenv, io.Discard, s.logs, func(api, admin net.Listener) {
			addrs <- [2]string{api.Addr().String(), admin.Addr().String()}
		})
	}()
	select {
	case s.a = <-addrs:
	case code := <-s.done:
		t.Fatalf("the server stopped with %d before serving:\n%s", code, s.logs.String())
	}
}

// administratorToken: a minted token works on the API.
func (s *devLogin) administratorToken(t *testing.T) {
	a, created := s.a, s.created
	mint, err := http.DefaultClient.Do(request(t, "POST", "http://"+a[1]+"/dev/token", `{"tenant_id": "`+created.TenantID+`", "subject": "idp|ada"}`))
	if err != nil {
		t.Fatal(err)
	}
	var minted struct{ Token string }
	readJSON(t, mint, &minted)
	if mint.StatusCode != 200 || minted.Token == "" {
		t.Fatalf("mint: %d", mint.StatusCode)
	}
	s.minted = minted.Token
	req := request(t, "GET", "http://"+a[0]+"/v1/config-versions?is_active=true", "")
	req.Header.Set("Authorization", "Bearer "+minted.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var page map[string]any
	readJSON(t, resp, &page)
	if resp.StatusCode != 200 || len(page["items"].([]any)) != 1 {
		t.Fatalf("as the administrator: %d %v", resp.StatusCode, page)
	}
}

// operatorToken: an operator token (no tenant) works on the control plane
// and nowhere else: the tenant is suspended, refused at the API's door, and
// resumed.
func (s *devLogin) operatorToken(t *testing.T) {
	a, created := s.a, s.created
	mint, err := http.DefaultClient.Do(request(t, "POST", "http://"+a[1]+"/dev/token", `{"subject": "ops|root"}`))
	if err != nil {
		t.Fatal(err)
	}
	var operator struct{ Token string }
	readJSON(t, mint, &operator)
	control := func(method, path, ifMatch string) (int, map[string]any) {
		req := request(t, method, "http://"+a[1]+"/control/v1"+path, "")
		req.Header.Set("Authorization", "Bearer "+operator.Token)
		if ifMatch != "" {
			req.Header.Set("If-Match", ifMatch)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		readJSON(t, resp, &m)
		return resp.StatusCode, m
	}
	if code, m := control("GET", "/tenants/"+created.TenantID, ""); code != 200 || m["status"] != "active" {
		t.Fatalf("control get: %d %v", code, m)
	}
	req := request(t, "GET", "http://"+a[0]+"/v1/roles", "")
	req.Header.Set("Authorization", "Bearer "+operator.Token)
	if code := status(t, req); code != 401 {
		t.Fatalf("operator on the public API: got %d, want 401", code)
	}
	if code, m := control("POST", "/tenants/"+created.TenantID+":suspend", `"1"`); code != 200 || m["status"] != "suspended" {
		t.Fatalf("suspend: %d %v", code, m)
	}
	req = request(t, "GET", "http://"+a[0]+"/v1/roles", "")
	req.Header.Set("Authorization", "Bearer "+s.minted)
	if code := status(t, req); code != 403 {
		t.Fatalf("suspended tenant on the public API: got %d, want 403", code)
	}
	if code, m := control("POST", "/tenants/"+created.TenantID+":resume", `"2"`); code != 200 || m["status"] != "active" {
		t.Fatalf("resume: %d %v", code, m)
	}
}

// anchoring: the anchoring worker wrote the tenant's chain head to the
// object store.
func (s *devLogin) anchoring(t *testing.T) {
	ctx, env, created := s.ctx, s.env, s.created
	conn, err := pgx.Connect(ctx, env["DATABASE_URL"])
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }() // best-effort: a read-only connection
	pgtest.Eventually(t, 30*time.Second, func() bool {
		var anchored int
		if err := conn.QueryRow(ctx, `SELECT count(*) FROM audit.anchor WHERE tenant_id = $1`, created.TenantID).Scan(&anchored); err != nil {
			t.Fatalf("count anchors: %v", err)
		}
		return anchored > 0
	}, "no anchor written")
	objects, err := filepath.Glob(filepath.Join(env["ERP_OBJECT_DIR"], "tenants", created.TenantID, "audit", "anchors", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(objects) == 0 {
		t.Fatal("no anchor object")
	}
}

// shutdown: the server stops cleanly and logged what it did.
func (s *devLogin) shutdown(t *testing.T) {
	logs := s.logs
	s.cancel()
	if code := <-s.done; code != 0 {
		t.Fatalf("exit: got %d, want 0\n%s", code, logs.String())
	}
	for _, want := range []string{"ERP_DEV_ISSUER", "control plane served", "suspendTenant"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("logs: got none with %q, want it logged\n%s", want, logs.String())
		}
	}
}

// production turns a configuration into production's (ADR-0031,
// ADR-0033): operators but no shared issuers, the database over verified
// TLS, the cell's SPIFFE identity in a trust domain, and objects in a
// KMS-encrypted S3 bucket reached over TLS, stated in ERP_AT_REST. It
// returns the bucket and the authority, which issues the router's
// certificate for calls to the cell.
func production(t *testing.T, env map[string]string) (*blobstoretest.Server, *tlstest.CA) {
	t.Helper()
	ca := tlstest.NewCA(t)
	cell, dir := ca.Issue(t, tlstest.Options{URIs: []string{tlsconf.ID(trustDomain, env["ERP_CELL"], "erp-server")}}), t.TempDir()
	env["ERP_TLS_CA"] = "file:" + tlstest.WriteFile(t, dir, "ca.crt", ca.PEM)
	env["ERP_TLS_CERT"] = "file:" + tlstest.WriteFile(t, dir, "tls.crt", cell.CertPEM)
	env["ERP_TLS_KEY"] = "file:" + tlstest.WriteFile(t, dir, "tls.key", cell.KeyPEM)
	env["ERP_TRUST_DOMAIN"] = trustDomain
	env["ERP_ENV"], env["ERP_OPERATOR_ISSUERS"] = "production", env["ERP_OIDC_ISSUERS"]
	delete(env, "ERP_OIDC_ISSUERS")
	env["DATABASE_URL"] = pgtest.TLS(t, env["DATABASE_URL"])
	s3 := blobstoretest.New(t)
	s3.BucketEncryption = blobstore.SSEKMS
	delete(env, "ERP_OBJECT_DIR")
	env["ERP_OBJECT_S3_ENDPOINT"] = "https://" + tlstest.Proxy(t, strings.TrimPrefix(s3.URL, "http://"), ca.Issue(t, tlstest.Options{}).Pair(t), nil)
	env["ERP_OBJECT_S3_BUCKET"], env["ERP_OBJECT_S3_REGION"] = blobstoretest.Bucket, blobstoretest.Region
	env["ERP_OBJECT_S3_ACCESS_KEY"], env["ERP_OBJECT_S3_SECRET_KEY"] = blobstoretest.AccessKey, blobstoretest.SecretKey
	env["ERP_AT_REST"] = "postgres=storage-kms,objects=sse-kms"
	env["ERP_STEP_UP_MAX_AGE"], env["ERP_AGENT_RUNS_PER_DAY"] = "5m", "20"
	return s3, ca
}

// trustDomain is the SPIFFE trust domain of the production tests.
const trustDomain = "erp.example"

// peerClient calls a cell over TLS as the service id that ca certified,
// or as no one with an empty id.
func peerClient(t *testing.T, ca *tlstest.CA, id string) *http.Client {
	t.Helper()
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: ca.Pool()}
	if id != "" {
		cfg.Certificates = []tls.Certificate{ca.Issue(t, tlstest.Options{URIs: []string{id}}).Pair(t)}
	}
	return &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}}
}

// checkAPIPeers: a production cell's API serves the router alone (ADR-0033):
// a client without a certificate fails the handshake, another service
// is refused with 403, and the router's request reaches the API (401
// without a token).
func checkAPIPeers(t *testing.T, ca *tlstest.CA, addr string) {
	t.Helper()
	url := "https://" + addr + "/v1/operations"
	req := request(t, "GET", url, "")
	if resp, err := peerClient(t, ca, "").Do(req); err == nil {
		_ = resp.Body.Close() // the failure is what is reported
		t.Errorf("API without a certificate: got %d, want the handshake refused", resp.StatusCode)
	}
	for _, c := range []struct {
		id   string
		want int
	}{
		{tlsconf.ID(trustDomain, "eu2", "erp-server"), http.StatusForbidden},
		{tlsconf.ID(trustDomain, "global", "erp-router"), http.StatusUnauthorized},
	} {
		t.Run("API from "+c.id, func(t *testing.T) {
			req := request(t, "GET", url, "")
			if got := statusWith(t, peerClient(t, ca, c.id), req); got != c.want {
				t.Errorf("got %d, want %d", got, c.want)
			}
		})
	}
}

// statusWith is the status of req sent by client.
func statusWith(t *testing.T, client *http.Client, req *http.Request) int {
	t.Helper()
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode
}

// TestProductionOperatorWithoutRoles: the server passes ERP_ENV through to
// the operator verifier, so in production an operator token without a roles
// claim holds no role on the control plane (ADR-0027, amended), while one
// that carries the role is let through. The environment is production's:
// an object store, the default audit verification, no development issuer.
func TestProductionOperatorWithoutRoles(t *testing.T) {
	is := authntest.New(t)
	env := environment(t, is, "")
	env["DATABASE_URL"] = pgtest.EmptyDatabase(t) // a cell whose active tenants each have one
	_, ca := production(t, env)
	env["ERP_ANALYTICS_URL"] = "https://127.0.0.1:1" // wired as erp-analytics' client; nothing queries it here
	router := peerClient(t, ca, tlsconf.ID(trustDomain, "global", "erp-router"))
	ctx, cancel := context.WithCancel(context.Background())
	var logs pgtest.SyncBuffer // the server logs on its goroutines while the test reads
	admin, apiAddr := make(chan string, 1), make(chan string, 1)
	done := make(chan int, 1)
	go func() {
		done <- cli(ctx, nil, func(k string) string { return env[k] }, io.Discard, &logs, func(api, a net.Listener) { apiAddr <- api.Addr().String(); admin <- a.Addr().String() })
	}()
	stop := sync.OnceValue(func() int { cancel(); return <-done })
	defer stop()
	var base string
	select {
	case a := <-admin:
		base = "https://" + a + "/control/v1/tenants/"
		checkAPIPeers(t, ca, <-apiAddr)
	case code := <-done:
		done <- code // the deferred stop reads the exit code again
		t.Fatalf("stopped before serving: %d\n%s", code, logs.String())
	}
	get := func(extra map[string]any) int {
		req := request(t, "GET", base+uuid.NewString(), "")
		req.Header.Set("Authorization", "Bearer "+is.Token(t, uuid.Nil, "ops|alice", extra))
		return statusWith(t, router, req)
	}
	// The admin listener serves TLS only; probes connect without a
	// certificate, /control only as the global plane (ADR-0033).
	livez := request(t, "GET", strings.Replace(base, "/control/v1/tenants/", "/livez", 1), "")
	if got := statusWith(t, peerClient(t, ca, ""), livez); got != http.StatusOK {
		t.Errorf("a probe without a certificate: got %d, want 200", got)
	}
	for name, client := range map[string]*http.Client{"no certificate": peerClient(t, ca, ""), "another service": peerClient(t, ca, tlsconf.ID(trustDomain, "eu2", "erp-server"))} {
		t.Run("/control from "+name, func(t *testing.T) {
			req := request(t, "GET", base+uuid.NewString(), "")
			req.Header.Set("Authorization", "Bearer "+is.Token(t, uuid.Nil, "ops|alice", map[string]any{"tenant_id": nil, "roles": []string{"erp:read"}}))
			if got := statusWith(t, client, req); got != http.StatusForbidden {
				t.Errorf("got %d, want 403", got)
			}
		})
	}
	if got := get(map[string]any{"tenant_id": nil}); got != http.StatusForbidden {
		t.Errorf("no roles claim: got %d, want 403", got)
	}
	if got := get(map[string]any{"tenant_id": nil, "roles": []string{"erp:read"}}); got != http.StatusNotFound {
		t.Errorf("with erp:read: got %d, want 404 (an unknown tenant, past the role check)", got)
	}
	if code := stop(); code != 0 {
		t.Errorf("stop: exit code got %d, want 0\n%s", code, logs.String())
	}
}

// TestObjectStores: without object storage the server warns and runs; with
// an S3-compatible store it anchors chain heads there.
func TestObjectStores(t *testing.T) {
	is := authntest.New(t)
	ctx := context.Background()
	serve := func(env map[string]string) string {
		cfg := load(t, env)
		runCtx, cancel := context.WithCancel(ctx)
		var logs pgtest.SyncBuffer // the server logs on its goroutines while the test reads
		started := make(chan struct{})
		done := make(chan error, 1)
		go func() {
			done <- run(runCtx, cfg, slog.New(slog.NewTextHandler(&logs, nil)), func(net.Listener, net.Listener) { close(started) })
		}()
		select {
		case <-started:
		case err := <-done:
			t.Fatalf("stopped before serving: %v", err)
		}
		return func() string { cancel(); <-done; return logs.String() }()
	}
	env := environment(t, is, "")
	delete(env, "ERP_OBJECT_DIR")
	env["ERP_AUDIT_VERIFY_INTERVAL"] = "0"
	if logs := serve(env); !strings.Contains(logs, "no object storage configured") || !strings.Contains(logs, "ERP_AUDIT_VERIFY_INTERVAL is 0") {
		t.Fatalf("logs: %s", logs)
	}
	delete(env, "ERP_AUDIT_VERIFY_INTERVAL")
	// A tenant with a chain head and no anchor yet.
	ten := pgtest.NewTenant(t)
	pgtest.Exec(t, `INSERT INTO audit.chain_head (tenant_id, seq, hash) VALUES ($1, 1, decode(repeat('ab', 32), 'hex'))`, ten.ID)
	s3 := blobstoretest.New(t)
	env = environment(t, is, "")
	delete(env, "ERP_OBJECT_DIR")
	env["ERP_OBJECT_S3_ENDPOINT"], env["ERP_OBJECT_S3_BUCKET"], env["ERP_OBJECT_S3_REGION"] = s3.URL, blobstoretest.Bucket, blobstoretest.Region
	env["ERP_OBJECT_S3_ACCESS_KEY"], env["ERP_OBJECT_S3_SECRET_KEY"] = blobstoretest.AccessKey, blobstoretest.SecretKey
	anchorInterval = 20 * time.Millisecond
	defer func() { anchorInterval = time.Minute }()
	anchored := func(key string) func() bool { return func() bool { _, ok := s3.Object(key); return ok } }
	stop := background(load(t, env), quiet())
	defer func() { _ = stop() }() // stops a server a failed wait left running before anchorInterval is reset; the wait's failure is the one reported
	key := "tenants/" + ten.ID.String() + "/audit/anchors/000000000001.json"
	pgtest.Eventually(t, 30*time.Second, anchored(key), "no anchor %s in S3: %v", key, lazy(func() string { return fmt.Sprint(s3.Keys()) }))
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	o, ok := s3.Object(key)
	if !ok {
		t.Fatalf("anchor in S3: got none, want %s among %v", key, s3.Keys())
	}
	if o.LockMode != "COMPLIANCE" {
		t.Errorf("anchor lock mode: got %q, want COMPLIANCE", o.LockMode)
	}
	if o.ContentType != "application/json" {
		t.Errorf("anchor content type: got %q, want application/json", o.ContentType)
	}
	// The same store reached with the deployment's ambient credentials (the AWS_* environment), no keys in settings.
	ten2 := pgtest.NewTenant(t)
	pgtest.Exec(t, `INSERT INTO audit.chain_head (tenant_id, seq, hash) VALUES ($1, 1, decode(repeat('cd', 32), 'hex'))`, ten2.ID)
	delete(env, "ERP_OBJECT_S3_ACCESS_KEY")
	delete(env, "ERP_OBJECT_S3_SECRET_KEY")
	env["AWS_ACCESS_KEY_ID"], env["AWS_SECRET_ACCESS_KEY"], env["AWS_SESSION_TOKEN"] = blobstoretest.AccessKey, blobstoretest.SecretKey, "ambient-session"
	stopAmbient := background(load(t, env), quiet())
	defer func() { _ = stopAmbient() }() // as stop above
	key = "tenants/" + ten2.ID.String() + "/audit/anchors/000000000001.json"
	pgtest.Eventually(t, 30*time.Second, anchored(key), "no anchor %s in S3 with ambient credentials: %v", key, lazy(func() string { return fmt.Sprint(s3.Keys()) }))
	if err := stopAmbient(); err != nil {
		t.Fatal(err)
	}
	if _, ok := s3.Object(key); !ok {
		t.Fatalf("anchor with ambient credentials: %v", s3.Keys())
	}
}

// TestKeyRotationPolicy: with an age set the server rotates old keys.
func TestKeyRotationPolicy(t *testing.T) {
	is := authntest.New(t)
	env := environment(t, is, "")
	env["ERP_KEY_ROTATION_AGE"] = "1ns"
	getenv := func(k string) string { return env[k] }
	file := configFile(t)
	var stdout, stderr bytes.Buffer
	if code := cli(context.Background(), []string{"provision", "-name", "Old " + uuid.NewString()[:8], "-region", "eu-west", "-currency", "EUR", "-admin-subject", "idp|old", "-admin-name", "Old", "-config", file}, getenv, &stdout, &stderr, nil); code != 0 {
		t.Fatalf("provision: %d %s", code, stderr.String())
	}
	var created struct {
		TenantID string `json:"tenant_id"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &created); err != nil {
		t.Fatalf("provision output %q: %v", stdout.String(), err)
	}
	rotationInterval = 20 * time.Millisecond
	defer func() { rotationInterval = time.Hour }()
	var logs pgtest.SyncBuffer // the server logs on its goroutines while the test reads
	stop := background(load(t, env), slog.New(slog.NewTextHandler(&logs, nil)))
	// A failed wait must stop the server before rotationInterval is reset,
	// or the server outlives the test and races the reset.
	defer func() { _ = stop() }() // the wait's failure is the one reported
	// One connection for every check: pgtest.Admin opens a new one per call
	// and keeps it to the end of the test, which a slow round turned into
	// more connections than the database allows.
	admin := pgtest.Admin(t)
	n := 0
	pgtest.Eventually(t, 30*time.Second, func() bool {
		if err := admin.QueryRow(context.Background(), `SELECT count(*) FROM tenancy.tenant_key WHERE tenant_id = $1`, created.TenantID).Scan(&n); err != nil {
			t.Fatalf("count keys: %v", err)
		}
		return n >= 2
	}, "%v keys: the policy did not rotate; logs:\n%s", lazy(func() string { return fmt.Sprint(n) }), &logs)
	if err := stop(); err != nil {
		t.Fatal(err)
	}
}

// background runs the server on cfg until stop is called; stop cancels it,
// waits for it and returns run's error, and may be called again, so a
// deferred stop ends a server that a failed wait left running before the
// test resets the intervals it read.
func background(cfg config.Config, log *slog.Logger) (stop func() error) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- run(ctx, cfg, log, nil) }()
	return sync.OnceValue(func() error { cancel(); return <-done })
}

// lazy formats as what f returns when the message is built, so a failed
// wait reports the last value its condition saw, not the one when it began.
type lazy func() string

func (f lazy) String() string { return f() }

// TestImportCommand brings an erased tenant back from its export.
func TestImportCommand(t *testing.T) {
	is := authntest.New(t)
	env := environment(t, is, "")
	getenv := func(k string) string { return env[k] }
	file := configFile(t)
	var stdout, stderr bytes.Buffer
	if code := cli(context.Background(), []string{"provision", "-name", "Back " + uuid.NewString()[:8], "-region", "eu-west", "-currency", "EUR", "-admin-subject", "idp|back", "-admin-name", "Back", "-config", file}, getenv, &stdout, &stderr, nil); code != 0 {
		t.Fatalf("provision: %d %s", code, stderr.String())
	}
	var created struct {
		TenantID uuid.UUID `json:"tenant_id"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &created); err != nil {
		t.Fatalf("provision output %q: %v", stdout.String(), err)
	}
	// Offboarded, exported and erased by the worker; the trail wiped as a destination cell would find it.
	pgtest.Exec(t, `UPDATE tenancy.tenant SET status = 'offboarded', version = version + 1 WHERE id = $1`, created.TenantID)
	pool := pgtest.Pool(t)
	store := blobstore.Dir{Root: env["ERP_OBJECT_DIR"]}
	w := &offboarding.Worker{Pool: pool, Holds: records.TenantHolds{}, Store: store, AppRole: "erp_app", WorkerRole: "erp_worker", Retention: 24 * time.Hour, Log: quiet()} // locked exports survive the erasure
	ex, err := w.Export(context.Background(), created.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Erase(context.Background(), created.TenantID, offboarding.Actor, nil); err != nil {
		t.Fatal(err)
	}
	wipeTrail(t, created.TenantID)
	// In production a tenant whose export holds no active identity provider
	// (one provisioned in development) is not imported: its people could not
	// sign in, and the cell would refuse its next start (ADR-0031).
	prod := maps.Clone(env)
	bucket, _ := production(t, prod)
	s3 := bucket.Store()
	keys, err := store.List(context.Background(), "tenants/")
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range keys { // the export, in production's bucket
		content, ctype, err := store.Get(context.Background(), k)
		if err != nil {
			t.Fatal(err)
		}
		if err := s3.Put(context.Background(), k, content, blobstore.PutOptions{ContentType: ctype}); err != nil {
			t.Fatal(err)
		}
	}
	stderr.Reset()
	if code := cli(context.Background(), []string{"import", "-manifest", ex.Ref}, func(k string) string { return prod[k] }, &stdout, &stderr, nil); code == 0 {
		t.Fatalf("a production import without a provider: got imported, want refused")
	}
	if !strings.Contains(stderr.String(), "identity provider") {
		t.Errorf("refusal: got %s, want the missing identity provider named", stderr.String())
	}
	// The directory has the tenant erased, which the cell's sync cannot
	// undo (ADR-0040); the import brings it back.
	dirURL := pgtest.EmptyDatabase(t)
	dir, err := directory.Open(context.Background(), dirURL)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err := dir.Upsert(context.Background(), directory.Entry{TenantID: created.TenantID, Region: "eu-west", Cell: "test", APIURL: "https://test.api.example.com", Status: directory.Erased}); err != nil {
		t.Fatal(err)
	}
	withDirectory := maps.Clone(env)
	maps.Copy(withDirectory, map[string]string{"ERP_DIRECTORY_URL": cellLogin(t, dirURL), "ERP_CELL_API_URL": "https://test.api.example.com", "ERP_CELL_REGION": "eu-west",
		"ERP_CELL_CONTROL_URL": "http://test-admin.internal:9090"})
	stdout.Reset()
	if code := cli(context.Background(), []string{"import", "-manifest", ex.Ref}, func(k string) string { return withDirectory[k] }, &stdout, &stderr, nil); code != 0 || !strings.Contains(stdout.String(), `"identity.principal"`) {
		t.Fatalf("import: %d %s %s", code, stdout.String(), stderr.String())
	}
	if e, err := dir.Lookup(context.Background(), created.TenantID); err != nil || e.Status != directory.Active {
		t.Errorf("directory entry after the import: got %s (%v), want %s", e.Status, err, directory.Active)
	}
	var status string
	if err := pgtest.Admin(t).QueryRow(context.Background(), `SELECT status FROM tenancy.tenant WHERE id = $1`, created.TenantID).Scan(&status); err != nil {
		t.Fatalf("tenant status: %v", err)
	}
	if status != "active" {
		t.Fatalf("tenant after the import: %s", status)
	}
	for name, c := range map[string]struct {
		args []string
		env  func(map[string]string)
		code int
		want string
	}{
		"help":        {[]string{"import", "-h"}, nil, 0, ""},
		"bad flag":    {[]string{"import", "-x"}, nil, 2, "flag provided"},
		"no manifest": {[]string{"import"}, nil, 1, "-manifest is required"},
		"live tenant": {[]string{"import", "-manifest", ex.Ref}, nil, 1, "not erased"},
		"no store":    {[]string{"import", "-manifest", ex.Ref}, func(e map[string]string) { delete(e, "ERP_OBJECT_DIR") }, 1, "no object storage"},
		"db down":     {[]string{"import", "-manifest", ex.Ref}, func(e map[string]string) { e["DATABASE_URL"] = "postgres://nobody@127.0.0.1:1/x?connect_timeout=1" }, 1, "connect"},
		"directory down": {[]string{"import", "-manifest", ex.Ref}, func(e map[string]string) {
			maps.Copy(e, withDirectory)
			e["ERP_DIRECTORY_URL"] = "postgres://nobody@127.0.0.1:1/x?connect_timeout=1"
		}, 1, "directory"},
	} {
		t.Run(name, func(t *testing.T) {
			e := map[string]string{}
			for k, v := range env {
				e[k] = v
			}
			if c.env != nil {
				c.env(e)
			}
			stderr.Reset()
			if code := cli(context.Background(), c.args, func(k string) string { return e[k] }, io.Discard, &stderr, nil); code != c.code || !strings.Contains(stderr.String(), c.want) {
				t.Errorf("got %d %s, want %d and %q", code, stderr.String(), c.code, c.want)
			}
		})
	}
}

// TestRewrapCommand puts a KMS master in front of the ring and moves a
// tenant's keys onto it.
func TestRewrapCommand(t *testing.T) {
	env := environment(t, authntest.New(t), "")
	getenv := func(k string) string { return env[k] }
	file := configFile(t)
	var stdout, stderr bytes.Buffer
	// A tenant provisioned on the legacy master v1.
	args := []string{"provision", "-name", "Acme " + uuid.NewString()[:8], "-region", "eu-west", "-currency", "EUR", "-admin-subject", "idp|ada", "-admin-name", "Ada", "-config", file}
	if code := cli(context.Background(), args, getenv, &stdout, &stderr, nil); code != 0 {
		t.Fatalf("provision: %d %s", code, stderr.String())
	}
	before := countKeys(t, "v1")
	if before == 0 {
		t.Fatal("no key wrapped by v1")
	}
	// The KMS in front. Before anything moves: usage, a KMS that cannot be reached, no database, no control role.
	kms := kmstest.New(t)
	env["ERP_FIELD_KMS_KEY"], env["ERP_FIELD_KMS_ENDPOINT"], env["ERP_FIELD_KMS_REGION"] = kmstest.KeyID, kms.URL, kmstest.Region
	env["ERP_FIELD_KMS_ACCESS_KEY"], env["ERP_FIELD_KMS_SECRET_KEY"] = kmstest.AccessKey, kmstest.SecretKey
	failing := func(name string, args []string, mutate func(env map[string]string), code int, want string) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			e := map[string]string{}
			for k, v := range env {
				e[k] = v
			}
			mutate(e)
			stderr.Reset()
			if got := cli(context.Background(), args, func(k string) string { return e[k] }, io.Discard, &stderr, nil); got != code || !strings.Contains(stderr.String(), want) {
				t.Errorf("got %d %s, want %d and %q", got, stderr.String(), code, want)
			}
		})
	}
	none := func(map[string]string) {}
	failing("help", []string{"rewrap", "-h"}, none, 0, "")
	failing("bad flag", []string{"rewrap", "-x"}, none, 2, "flag provided")
	failing("kms down", []string{"rewrap"}, func(e map[string]string) { e["ERP_FIELD_KMS_ENDPOINT"] = "http://127.0.0.1:1" }, 1, "kms Encrypt")
	failing("database down", []string{"rewrap"}, func(e map[string]string) { e["DATABASE_URL"] = "postgres://nobody@127.0.0.1:1/x?connect_timeout=1" }, 1, "connect")
	failing("control role", []string{"rewrap"}, func(e map[string]string) { e["ERP_DB_CONTROL_ROLE"] = "nobody_role" }, 1, "listing tenants")
	if n := countKeys(t, "v1"); n != before {
		t.Fatalf("%d keys on v1 after failed runs, had %d", n, before)
	}
	// Every key moves, and a second run finds nothing to move.
	var res struct {
		Master  string `json:"master_key_id"`
		Tenants int    `json:"tenants"`
		Keys    int    `json:"keys"`
	}
	for i, want := range []int{before, 0} {
		stdout.Reset()
		if code := cli(context.Background(), []string{"rewrap"}, getenv, &stdout, &stderr, nil); code != 0 {
			t.Fatalf("rewrap %d: %d %s", i, code, stderr.String())
		}
		if err := json.Unmarshal(stdout.Bytes(), &res); err != nil {
			t.Fatalf("rewrap %d output %q: %v", i, stdout.String(), err)
		}
		if res.Master != "kms" {
			t.Fatalf("rewrap %d master: got %s, want kms", i, res.Master)
		}
		if res.Keys != want {
			t.Fatalf("rewrap %d keys: got %d, want %d", i, res.Keys, want)
		}
		if res.Tenants == 0 {
			t.Fatalf("rewrap %d tenants: got 0, want some", i)
		}
	}
	if n := countKeys(t, "v1"); n != 0 {
		t.Fatalf("%d keys still on v1", n)
	}
	// A ring without the master the keys are wrapped by cannot move them.
	failing("missing master", []string{"rewrap"}, func(e map[string]string) {
		delete(e, "ERP_FIELD_KMS_KEY")
		e["ERP_FIELD_KEYS"] = "k9=" + e["ERP_FIELD_KEY"]
		delete(e, "ERP_FIELD_KEY")
	}, 1, "master key this server does not have (kms)")
}

// countKeys counts the tenant keys wrapped by a master, in the package database.
func countKeys(t *testing.T, master string) int {
	t.Helper()
	var n int
	if err := pgtest.Admin(t).QueryRow(context.Background(), `SELECT count(*) FROM tenancy.tenant_key WHERE master_key_id = $1`, master).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestDirectorySync: with a directory configured the server records its
// tenants there, API URL and status included. The directory is a database of
// its own, as in production: its tables in the package database would be
// tenant tables to every later export there.
func TestDirectorySync(t *testing.T) {
	is := authntest.New(t)
	env := environment(t, is, "")
	directoryURL := pgtest.EmptyDatabase(t)
	env["ERP_DIRECTORY_URL"], env["ERP_CELL_API_URL"], env["ERP_CELL_CONTROL_URL"], env["ERP_CELL_REGION"] = cellLogin(t, directoryURL), "https://test.api.example.com", "http://test-admin.internal:9090", "eu-west"
	env["ERP_OPERATOR_ISSUERS"] = env["ERP_OIDC_ISSUERS"] // the control plane claims providers in the directory
	ten := pgtest.NewTenant(t)
	directoryInterval = 20 * time.Millisecond
	defer func() { directoryInterval = time.Minute }()
	stop := background(load(t, env), quiet())
	defer func() { _ = stop() }() // stops a server a failed wait left running before directoryInterval is reset; the wait's failure is the one reported
	dir, err := directory.Open(context.Background(), directoryURL)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	var entry directory.Entry
	pgtest.Eventually(t, 30*time.Second, func() bool {
		e, err := dir.Lookup(context.Background(), ten.ID)
		entry = e
		return err == nil
	}, "tenant %s not in the directory", ten.ID)
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	if entry.Cell != "test" {
		t.Errorf("directory entry cell: got %s, want test", entry.Cell)
	}
	if entry.APIURL != "https://test.api.example.com" {
		t.Errorf("directory entry api url: got %s, want https://test.api.example.com", entry.APIURL)
	}
	if entry.Status != directory.Active {
		t.Errorf("directory entry status: got %s, want %s", entry.Status, directory.Active)
	}
	cells, err := dir.ListCells(context.Background(), "eu-west")
	if err != nil {
		t.Fatal(err)
	}
	registered := false
	for _, c := range cells {
		registered = registered || c.Name == "test" && c.ControlURL == "http://test-admin.internal:9090" && c.Accepting
	}
	if !registered {
		t.Fatalf("the cell did not register itself: %+v", cells)
	}
	// A directory that cannot be opened stops the start.
	env["ERP_DIRECTORY_URL"] = "postgres://nobody@127.0.0.1:1/x?connect_timeout=1"
	if err := run(context.Background(), load(t, env), quiet(), nil); err == nil {
		t.Fatal("started without its directory")
	}
}

// wipeTrail removes a tenant's audit trail the way a destination cell
// would lack it: the erasure keeps it, an import brings it back.
func wipeTrail(t *testing.T, tenant uuid.UUID) {
	t.Helper()
	id := tenant.String()
	pgtest.Exec(t, `SELECT set_config('app.erasing', '`+id+`', true); DELETE FROM audit.verification WHERE tenant_id = '`+id+`'; DELETE FROM audit.anchor WHERE tenant_id = '`+id+`';
		DELETE FROM audit.audit_event WHERE tenant_id = '`+id+`'; DELETE FROM audit.chain_head WHERE tenant_id = '`+id+`'`)
}

// TestWorkflowEngine: with ERP_TEMPORAL_ADDRESS the server hosts a worker and
// dispatches queued operations to the engine; a payment proposal asked for
// through the API is built by the workflow. An engine that cannot be
// reached stops the start.
func TestWorkflowEngine(t *testing.T) {
	is := authntest.New(t)
	env := environment(t, is, "")
	env["ERP_TEMPORAL_ADDRESS"] = workflowtest.Server(t)
	env["ERP_TEMPORAL_TASK_QUEUE"] = "erp-test-" + uuid.NewString()[:8]
	env["ERP_TEMPORAL_CODEC_KEY"] = base64.StdEncoding.EncodeToString([]byte(strings.Repeat("c", 32))) // payloads sealed on the way to the engine
	dispatchInterval = 50 * time.Millisecond
	defer func() { dispatchInterval = time.Second }()
	f := fixture.New(t, "payments.run.read", "payments.run.propose", "payments.run.release", "platform.operation.read")
	var bank uuid.UUID
	if err := pgtest.Admin(t).QueryRow(context.Background(), `SELECT id FROM payments.house_bank WHERE legal_entity_id = $1`, f.DE).Scan(&bank); err != nil {
		t.Fatal(err)
	}
	cfg := load(t, env)
	runCtx, cancel := context.WithCancel(context.Background())
	addrs := make(chan string, 1)
	done := make(chan error, 1)
	var logs pgtest.SyncBuffer // the server logs on its goroutines while the test reads
	go func() {
		done <- run(runCtx, cfg, slog.New(slog.NewTextHandler(&logs, nil)), func(api, _ net.Listener) { addrs <- api.Addr().String() })
	}()
	var addr string
	select {
	case addr = <-addrs:
	case err := <-done:
		t.Fatalf("stopped before serving: %v", err)
	}
	token := is.Token(t, f.Tenant.ID, f.Tenant.Human.Subject, nil)
	call := func(method, path, body string) (int, map[string]any) {
		req := request(t, method, "http://"+addr+path, body)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		if method == "POST" {
			req.Header.Set("Idempotency-Key", uuid.NewString())
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		readJSON(t, resp, &m)
		return resp.StatusCode, m
	}
	code, op := call("POST", "/v1/payment-runs:propose", `{"legal_entity_id": "`+f.DE.String()+`", "house_bank_id": "`+bank.String()+`", "run_date": "2026-04-15", "due_by": "2026-04-15"}`)
	if code != 202 {
		t.Fatalf("propose: %d %v", code, op)
	}
	var final map[string]any
	pgtest.Eventually(t, 60*time.Second, func() bool {
		_, final = call("GET", "/v1/operations/"+op["id"].(string), "")
		return final["status"] == "succeeded" || final["status"] == "failed"
	}, "operation did not finish: %v\n%s", lazy(func() string { return fmt.Sprint(final) }), &logs)
	if final["status"] != "succeeded" {
		t.Fatalf("operation: %v\n%s", final, logs.String())
	}
	if _, run := call("GET", op["resource"].(string), ""); run["status"] != "proposed" {
		t.Fatalf("run: %v", run)
	}
	var workflowID *string
	if err := pgtest.Admin(t).QueryRow(context.Background(), `SELECT workflow_id FROM platform.operation WHERE id = $1`, uuid.MustParse(op["id"].(string))).Scan(&workflowID); err != nil {
		t.Fatalf("operation's workflow id: %v", err)
	}
	if workflowID == nil || !strings.Contains(*workflowID, "payment_run") {
		t.Fatalf("workflow id: %v", workflowID)
	}
	// The release, by the approver, is a workflow too: the run has nothing to pay here, which the API says at once.
	approver := is.Token(t, f.Tenant.ID, f.Approver.Subject, nil)
	req := request(t, "POST", "http://"+addr+op["resource"].(string)+":release", "")
	req.Header.Set("Authorization", "Bearer "+approver)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", uuid.NewString())
	req.Header.Set("If-Match", "*")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var refused map[string]any
	readJSON(t, resp, &refused)
	if resp.StatusCode != 409 || refused["code"] != "payments.nothing_to_pay" {
		t.Fatalf("release of an empty run: %d %v", resp.StatusCode, refused)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logs.String(), "workflow engine connected") || !strings.Contains(logs.String(), "workflows started") {
		t.Fatalf("logs: %s", logs.String())
	}
	// An engine that cannot be reached stops the start (here without a codec key, which is warned about).
	env["ERP_TEMPORAL_ADDRESS"] = "127.0.0.1:1"
	delete(env, "ERP_TEMPORAL_CODEC_KEY")
	pgtest.WantErr(t, run(context.Background(), load(t, env), quiet(), nil), "connecting to")
}

// TestAFailedWorkflowWorkerStopsTheServer: the engine is reachable but the
// workflow worker cannot start (its namespace does not exist). A replica
// that kept serving would queue workflows its dispatcher hands to no
// worker of its own, and nothing would say so until shutdown; instead the
// server stops with the worker's error and a non-zero exit, its workers
// stopped before the pool closes.
func TestAFailedWorkflowWorkerStopsTheServer(t *testing.T) {
	is := authntest.New(t)
	env := environment(t, is, "")
	env["ERP_TEMPORAL_ADDRESS"] = workflowtest.Server(t)
	env["ERP_TEMPORAL_NAMESPACE"] = "no-such-namespace-" + uuid.NewString()[:8]
	env["ERP_TEMPORAL_TASK_QUEUE"] = "erp-test-" + uuid.NewString()[:8]
	env["ERP_TEMPORAL_CODEC_KEY"] = base64.StdEncoding.EncodeToString([]byte(strings.Repeat("c", 32)))
	var s *server
	startWorkersHook = func(srv *server, runCtx context.Context) { s = srv; srv.startWorkers(runCtx) }
	defer func() { startWorkersHook = (*server).startWorkers }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var logs pgtest.SyncBuffer // the server logs on its goroutines while the test reads
	done := make(chan int, 1)
	go func() { done <- cli(ctx, nil, func(k string) string { return env[k] }, io.Discard, &logs, nil) }()
	var code int
	select {
	case code = <-done:
	case <-time.After(30 * time.Second):
		cancel()
		<-done
		t.Fatalf("got the server serving without its workflow worker, want it stopped\n%s", logs.String())
	}
	if code != 1 {
		t.Errorf("exit code: got %d, want 1", code)
	}
	if !strings.Contains(logs.String(), "workflow: worker on queue") {
		t.Errorf("logs: got %s, want the workflow worker's failure", logs.String())
	}
	if s == nil {
		t.Fatal("got no workers started, want them started before the failure")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for name, running := range s.running {
		if running {
			t.Errorf("%s: got still running after run returned, want stopped", name)
		}
	}
}

// status sends the request and returns the response's status, its body closed.
func status(t *testing.T, req *http.Request) int {
	t.Helper()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode
}

// readJSON decodes the response's JSON body into v and closes it; a body that is
// not the JSON the test asserts on fails the test here rather than as a confusing
// zero value later.
// request builds a request bound to the test's context; a body is sent as JSON.
func request(t *testing.T, method, url, body string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatalf("request %s %s: %v", method, url, err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	return req
}

func readJSON(t *testing.T, resp *http.Response, v any) {
	t.Helper()
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		t.Fatalf("decode %s %s (%d): %v", resp.Request.Method, resp.Request.URL, resp.StatusCode, err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatal(err)
	}
}

// configFile writes the fixture configuration document to a file and returns its path.
func configFile(t *testing.T) string {
	t.Helper()
	doc, err := fixture.Document(t).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(file, doc, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// TestKeyringFailures: provision and rewrap report master keys that do not
// make a keyring instead of going on without one; provision reports
// country packs that do not load before it opens the database.
func TestKeyringFailures(t *testing.T) {
	cfg := config.Config{DatabaseURL: pgtest.URL(t), FieldKeys: []config.MasterKey{{ID: "k", Secret: []byte("short")}}}
	const want = "a master key needs an id and a secret"
	t.Run("provision", func(t *testing.T) {
		_, err := provision(context.Background(), cfg, provisioning.Request{}, configFile(t), quiet())
		pgtest.WantErr(t, err, want)
	})
	t.Run("provision without the country packs", func(t *testing.T) {
		_, err := provision(context.Background(), config.Config{PacksDir: filepath.Join(t.TempDir(), "none")}, provisioning.Request{}, configFile(t), quiet())
		pgtest.WantErr(t, err, "app: country packs")
	})
	t.Run("rewrap", func(t *testing.T) {
		_, err := rewrap(context.Background(), cfg)
		pgtest.WantErr(t, err, want)
	})
	t.Run("rewrap without a master", func(t *testing.T) {
		_, err := rewrap(context.Background(), config.Config{DatabaseURL: pgtest.URL(t)})
		pgtest.WantErr(t, err, "no master key is configured")
	})
}

// TestAPanickingWorkerIsContained: a worker that panics does not crash the
// replica for every tenant. The panic is logged with its stack; a critical
// worker's panic stops the server with an error, as its failure would, and
// another worker's leaves the server serving.
func TestAPanickingWorkerIsContained(t *testing.T) {
	var logs pgtest.SyncBuffer
	s := &server{log: slog.New(slog.NewTextHandler(&logs, nil)), failed: make(chan struct{})}
	s.spawn("reporter", func() { panic("reporter boom") })
	s.wait()
	select {
	case <-s.failed:
		t.Fatalf("got the server failed by a worker that is not critical: %v", s.failure)
	default:
	}
	if !strings.Contains(logs.String(), "reporter boom") || !strings.Contains(logs.String(), "stack=") {
		t.Errorf("logs: got %s, want the panic with its stack", logs.String())
	}
	s.spawnCritical("workflow worker", func() error { panic("worker boom") })
	s.wait()
	select {
	case <-s.failed:
	default:
		t.Fatal("got the server serving after its critical worker panicked, want it stopped")
	}
	pgtest.WantErr(t, s.failure, "erp-server: workflow worker: panic: worker boom")
	s.mu.Lock()
	defer s.mu.Unlock()
	for name, running := range s.running {
		if running {
			t.Errorf("worker %s: got running, want stopped", name)
		}
	}
}

// TestCellIssuers: the directory's rounds claim the cell's active identity
// providers' issuers for their tenants (ADR-0031).
func TestCellIssuers(t *testing.T) {
	ten := pgtest.NewTenant(t)
	issuer := "https://cell-" + uuid.NewString() + ".example.com"
	code := "c-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:20]
	pgtest.Exec(t, `INSERT INTO identity.identity_provider (tenant_id, id, issuer, audience, created_by, updated_by,
		web_client_id, web_auth_method, web_credential_ref, web_login_code, web_scope)
		VALUES ($1, gen_random_uuid(), $2, 'erp', $1, $1, 'erp-web', 'private_key_jwt', 'file:/k', $3, 'openid erp')`, ten.ID, issuer, code)
	ctx := context.Background()
	tx, err := pgtest.Pool(t).Begin(ctx, database.Scope{Role: "erp_control", ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	got, err := cellIssuers(ctx, tx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(got, func(is directory.Issuer) bool {
		return is.Issuer == issuer && is.Audience == "erp" && is.TenantID == ten.ID && is.ProviderID != uuid.Nil && is.Web != nil && is.Web.LoginCode == code
	}) {
		t.Errorf("issuers: got %d without %s of the tenant, want it listed with its provider and web client", len(got), issuer)
	}
}

// TestCellIssuersFailing: a failed read hands the round nothing, with the
// error.
func TestCellIssuersFailing(t *testing.T) {
	ctx := context.Background()
	tx, err := pgtest.Pool(t).Begin(ctx, database.Scope{Role: "erp_control", ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	got, err := cellIssuers(ctx, &pgtest.FailingTx{Tx: tx, FailAt: 1})
	if !errors.Is(err, pgtest.ErrInjected) || got != nil {
		t.Errorf("got %v, %v, want nil and the injected failure", got, err)
	}
}

// TestProvisionWithAProvider: erp-server provision registers the tenant's
// identity provider, probed first, and binds the administrator to it.
func TestProvisionWithAProvider(t *testing.T) {
	idp := authntest.NewSeparate(t)
	env := environment(t, authntest.New(t), "")
	delete(env, "ERP_OIDC_ISSUERS")
	file := configFile(t)
	args := []string{"provision", "-name", "Acme " + uuid.NewString()[:8], "-region", "eu-west", "-currency", "EUR", "-admin-subject", "ada", "-admin-name", "Ada",
		"-config", file, "-idp-issuer", idp.URL, "-idp-audience", ownAudience()}
	var stdout, stderr bytes.Buffer
	if code := cli(context.Background(), args, func(k string) string { return env[k] }, &stdout, &stderr, nil); code != 0 {
		t.Fatalf("provision: %d %s", code, stderr.String())
	}
	var out struct {
		TenantID string  `json:"tenant_id"`
		Provider *string `json:"identity_provider_id"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil || out.Provider == nil {
		t.Fatalf("output: %v %s", err, stdout.String())
	}
	var issuer string
	pgtest.Scan(t, `SELECT external_issuer FROM identity.principal WHERE tenant_id = $1 AND external_subject = 'ada'`, []any{out.TenantID}, &issuer)
	if issuer != idp.URL {
		t.Errorf("administrator's issuer: got %s, want %s", issuer, idp.URL)
	}
	if d, _ := idp.Fetches(); d != 1 {
		t.Errorf("discovery fetches: got %d, want the probe's 1", d)
	}
}

// TestRegisteredProviderEndToEnd runs the server with no deployment
// issuer for tenants (ADR-0031): an operator provisions a tenant with its
// identity provider, and that provider's token for the administrator signs
// in through the registry, the provider's keys, the session check and the
// unit of work; a token of an issuer the tenant did not register is
// refused.
func TestRegisteredProviderEndToEnd(t *testing.T) {
	ops, idp := authntest.New(t), authntest.NewSeparate(t)
	env := environment(t, ops, "")
	delete(env, "ERP_OIDC_ISSUERS")
	env["ERP_OPERATOR_ISSUERS"] = `[{"issuer": "` + ops.URL + `", "audience": "` + authntest.Audience + `"}]`
	ctx, cancel := context.WithCancel(context.Background())
	addrs, done := make(chan [2]string, 1), make(chan int, 1)
	var logs pgtest.SyncBuffer
	go func() {
		done <- cli(ctx, nil, func(k string) string { return env[k] }, io.Discard, &logs, func(api, admin net.Listener) {
			addrs <- [2]string{api.Addr().String(), admin.Addr().String()}
		})
	}()
	defer func() {
		cancel()
		if code := <-done; code != 0 {
			t.Errorf("exit %d\n%s", code, logs.String())
		}
	}()
	a := serving(t, addrs, done, &logs)
	doc, err := json.Marshal(fixture.Document(t))
	if err != nil {
		t.Fatal(err)
	}
	audience := ownAudience()
	body := `{"name": "Registered ` + uuid.NewString()[:8] + `", "region": "eu-west", "group_currency": "EUR", "administrator": {"subject": "ada", "display_name": "Ada"},
		"identity_provider": {"issuer": "` + idp.URL + `", "audience": "` + audience + `"}, "configuration": ` + string(doc) + `}`
	req := request(t, "POST", "http://"+a[1]+"/control/v1/tenants", body)
	req.Header.Set("Authorization", "Bearer "+ops.Token(t, uuid.Nil, "ops|e2e", map[string]any{"tenant_id": nil}))
	req.Header.Set("Idempotency-Key", "key-"+uuid.NewString())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var created map[string]any
	readJSON(t, resp, &created)
	if resp.StatusCode != 201 {
		t.Fatalf("provision: %d %v", resp.StatusCode, created)
	}
	tenant := created["id"].(string)
	get := func(token string) int {
		r := request(t, "GET", "http://"+a[0]+"/v1/roles", "")
		r.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close() // the status is what is asserted
		return resp.StatusCode
	}
	admin := idp.Token(t, uuid.Nil, "ada", map[string]any{"aud": audience, "tenant_id": nil, "sid": "e2e", "auth_time": time.Now().Unix()})
	if code := get(admin); code != 200 {
		t.Fatalf("the administrator through the registered provider: got %d, want 200\n%s", code, logs.String())
	}
	var sessions int
	pgtest.Scan(t, `SELECT count(*) FROM identity.session WHERE tenant_id = $1`, []any{tenant}, &sessions)
	if sessions != 1 {
		t.Errorf("sessions: got %d, want the administrator's", sessions)
	}
	// The registered audience, so that the issuer alone is what is refused.
	if code := get(ops.Token(t, uuid.MustParse(tenant), "ada", map[string]any{"aud": audience})); code != 401 {
		t.Errorf("an issuer the tenant did not register: got %d, want 401", code)
	}
}

// TestProvisionClaimsInTheDirectory: erp-server provision on a cell with a
// global directory claims the provider's issuer there before it commits,
// as the control plane does.
func TestProvisionClaimsInTheDirectory(t *testing.T) {
	idp := authntest.NewSeparate(t)
	env := environment(t, authntest.New(t), "")
	delete(env, "ERP_OIDC_ISSUERS")
	directoryURL := pgtest.EmptyDatabase(t)
	env["ERP_DIRECTORY_URL"], env["ERP_CELL_API_URL"], env["ERP_CELL_CONTROL_URL"], env["ERP_CELL_REGION"] = cellLogin(t, directoryURL), "https://test.api.example.com", "http://test-admin.internal:9090", "eu-west"
	audience := ownAudience()
	args := []string{"provision", "-name", "Acme " + uuid.NewString()[:8], "-region", "eu-west", "-currency", "EUR", "-admin-subject", "ada", "-admin-name", "Ada",
		"-config", configFile(t), "-idp-issuer", idp.URL, "-idp-audience", audience}
	var stdout, stderr bytes.Buffer
	if code := cli(context.Background(), args, func(k string) string { return env[k] }, &stdout, &stderr, nil); code != 0 {
		t.Fatalf("provision: %d %s", code, stderr.String())
	}
	dir, err := directory.Open(context.Background(), directoryURL)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	claims, err := dir.LookupIssuer(context.Background(), idp.URL, []string{audience})
	if err != nil || len(claims) != 1 || claims[0].Cell != "test" {
		t.Errorf("claims: got %v, %v, want the provider's, by this cell", claims, err)
	}
	env["ERP_DIRECTORY_URL"] = "postgres://nobody@127.0.0.1:1/x?connect_timeout=1"
	stderr.Reset()
	if code := cli(context.Background(), args, func(k string) string { return env[k] }, &stdout, &stderr, nil); code == 0 {
		t.Error("a directory that cannot be reached: got provisioned, want refused")
	}
}

// TestProductionRequiresProviders: in production a cell refuses to start
// while an active tenant has no active identity provider, naming the
// tenants, and starts once each has one (ADR-0031).
func TestProductionRequiresProviders(t *testing.T) {
	is := authntest.New(t)
	env := environment(t, is, "")
	env["DATABASE_URL"] = pgtest.EmptyDatabase(t)
	_, _ = production(t, env) // the bucket and authority go unused: the start is what is tested
	start := func() (int, string) {
		ctx, cancel := context.WithCancel(context.Background())
		var logs pgtest.SyncBuffer
		done := make(chan int, 1)
		go func() {
			done <- cli(ctx, nil, func(k string) string { return env[k] }, io.Discard, &logs, func(net.Listener, net.Listener) { cancel() })
		}()
		code := <-done
		cancel()
		return code, logs.String()
	}
	if code, logs := start(); code != 0 { // an empty cell: nothing to require; it migrates its database
		t.Fatalf("an empty cell: exit %d\n%s", code, logs)
	}
	conn, err := pgx.Connect(context.Background(), env["DATABASE_URL"])
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }() // the test is over
	tenant := uuid.New()
	if _, err := conn.Exec(context.Background(), `INSERT INTO tenancy.tenant (id, name, region, group_currency, status) VALUES ($1, 'Bare ' || $1::uuid, 'eu-west', 'EUR', 'active')`, tenant); err != nil {
		t.Fatal(err)
	}
	code, logs := start()
	if code == 0 {
		t.Fatalf("an active tenant without a provider: exit 0, want a refusal\n%s", logs)
	}
	if !strings.Contains(logs, tenant.String()) {
		t.Errorf("refusal: got %s, want the tenant %s named", logs, tenant)
	}
	if !strings.Contains(logs, "erp-server register-provider") {
		t.Errorf("refusal: got %s, want the command that registers a provider named", logs)
	}
	if _, err := conn.Exec(context.Background(), `INSERT INTO identity.identity_provider (tenant_id, id, issuer, audience, created_by, updated_by)
		VALUES ($1, gen_random_uuid(), 'https://bare.example.com', 'erp', $1, $1)`, tenant); err != nil {
		t.Fatal(err)
	}
	if code, logs := start(); code != 0 {
		t.Errorf("with a provider: exit %d, want started\n%s", code, logs)
	}
}

// TestRequireProvidersFailures: the production check's reads failing stop
// the start.
func TestRequireProvidersFailures(t *testing.T) {
	env := environment(t, authntest.New(t), "")
	_, _ = production(t, env) // the bucket and authority go unused: the start is what is tested
	cfg := load(t, env)
	pool := pgtest.Pool(t)
	for name, begin := range map[string]database.BeginFunc{
		"no transaction": func(context.Context, database.Scope) (pgx.Tx, error) { return nil, errors.New("database down") },
		"tenants": func(ctx context.Context, s database.Scope) (pgx.Tx, error) {
			tx, err := pool.Begin(ctx, s)
			return &pgtest.FailingTx{Tx: tx, FailAt: 1}, err
		},
		"providers": func(ctx context.Context, s database.Scope) (pgx.Tx, error) {
			tx, err := pool.Begin(ctx, s)
			return &pgtest.FailingTx{Tx: tx, FailAt: 2}, err
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := &server{cfg: cfg, pool: pool, beginCheck: begin}
			if err := s.requireProviders(context.Background()); err == nil {
				t.Error("got started, want the failure")
			}
		})
	}
}

// TestProductionRefusesEBICS: in production the server refuses to start
// while a tenant has an active bank_ebics connector, naming it, and starts
// once it is disabled (ADR-0038, T44d).
func TestProductionRefusesEBICS(t *testing.T) {
	is := authntest.New(t)
	env := environment(t, is, "")
	env["DATABASE_URL"] = pgtest.EmptyDatabase(t)
	_, _ = production(t, env) // the bucket and authority go unused: the start is what is tested
	start := func() (int, string) {
		ctx, cancel := context.WithCancel(context.Background())
		var logs pgtest.SyncBuffer
		code := cli(ctx, nil, func(k string) string { return env[k] }, io.Discard, &logs, func(net.Listener, net.Listener) { cancel() })
		cancel()
		return code, logs.String()
	}
	if code, logs := start(); code != 0 { // migrates the empty cell
		t.Fatalf("an empty cell: exit %d\n%s", code, logs)
	}
	conn, err := pgx.Connect(context.Background(), env["DATABASE_URL"])
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }() // the test is over
	tenant, connector := uuid.New(), uuid.New()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO tenancy.tenant (id, name, region, group_currency, status) VALUES ($1, 'Bank ' || $1::uuid, 'eu-west', 'EUR', 'active')`, []any{tenant}},
		{`INSERT INTO identity.identity_provider (tenant_id, id, issuer, audience, created_by, updated_by) VALUES ($1, gen_random_uuid(), 'https://bank.example.com', 'erp', $1, $1)`, []any{tenant}},
		{`INSERT INTO integration.connector (tenant_id, id, kind, name, settings, status, created_by, updated_by) VALUES ($1, $2, 'bank_ebics', 'EBICS', '{}', 'active', $1, $1)`, []any{tenant, connector}},
	} {
		if _, err := conn.Exec(context.Background(), q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	code, logs := start()
	if code == 0 {
		t.Fatalf("an active bank_ebics connector: exit 0, want a refusal\n%s", logs)
	}
	if !strings.Contains(logs, connector.String()) {
		t.Errorf("refusal: got %s, want the connector %s named", logs, connector)
	}
	if !strings.Contains(logs, "erp-server disable-connector") {
		t.Errorf("refusal: got %s, want the remedy erp-server disable-connector named", logs)
	}
	disable := []string{"disable-connector", "-tenant", tenant.String(), "-connector", connector.String(), "-by", "ops-oncall", "-reason", "EBICS not certified"}
	var stderr bytes.Buffer
	if code := cli(context.Background(), disable, func(k string) string { return env[k] }, io.Discard, &stderr, nil); code != 0 {
		t.Fatalf("disable-connector: exit %d %s", code, stderr.String())
	}
	var operator, reason string
	if err := conn.QueryRow(context.Background(), `SELECT detail->>'operator', detail->>'reason' FROM audit.audit_event
		WHERE tenant_id = $1 AND action = 'integration.connector.disable' AND object_id = $2`, tenant, connector).Scan(&operator, &reason); err != nil {
		t.Fatalf("the disable audited: %v", err)
	}
	if operator != "ops-oncall" || reason != "EBICS not certified" {
		t.Errorf("audit detail: got operator %q reason %q, want ops-oncall and EBICS not certified", operator, reason)
	}
	var events int
	if err := conn.QueryRow(context.Background(), `SELECT count(*) FROM integration.outbox WHERE tenant_id = $1 AND event_type LIKE '%.connector_disabled.%'`, tenant).Scan(&events); err != nil || events != 1 {
		t.Errorf("connector_disabled in the outbox: got %d (%v), want 1", events, err)
	}
	if code, logs := start(); code != 0 {
		t.Errorf("the connector disabled: exit %d, want started\n%s", code, logs)
	}
}

// TestRefuseEBICSFailures: the production check's read failing stops the
// start.
func TestRefuseEBICSFailures(t *testing.T) {
	env := environment(t, authntest.New(t), "")
	_, _ = production(t, env) // the bucket and authority go unused: the start is what is tested
	cfg := load(t, env)
	pool := pgtest.Pool(t)
	for name, begin := range map[string]database.BeginFunc{
		"no transaction": func(context.Context, database.Scope) (pgx.Tx, error) { return nil, errors.New("database down") },
		"connectors": func(ctx context.Context, s database.Scope) (pgx.Tx, error) {
			tx, err := pool.Begin(ctx, s)
			return &pgtest.FailingTx{Tx: tx, FailAt: 1}, err
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := &server{cfg: cfg, pool: pool, beginCheck: begin}
			if err := s.refuseEBICS(context.Background()); err == nil {
				t.Error("got started, want the failure")
			}
		})
	}
}

// TestRegisterProviderCommand: erp-server register-provider registers a
// tenant's identity provider without the server, as the control plane
// does (audited, published): the remedy a production cell names when it
// refuses to start for a tenant without one.
func TestRegisterProviderCommand(t *testing.T) {
	idp := authntest.NewSeparate(t)
	env := environment(t, authntest.New(t), "")
	getenv := func(k string) string { return env[k] }
	ten := pgtest.NewTenant(t)
	audience := ownAudience()
	var stdout, stderr bytes.Buffer
	args := []string{"register-provider", "-tenant", ten.ID.String(), "-issuer", idp.URL, "-audience", audience, "-amr", "mfa,otp", "-certificate-bound"}
	if code := cli(context.Background(), args, getenv, &stdout, &stderr, nil); code != 0 {
		t.Fatalf("register-provider: %d %s", code, stderr.String())
	}
	var registered struct {
		ID               string   `json:"id"`
		AMRValues        []string `json:"amr_values"`
		CertificateBound bool     `json:"certificate_bound_tokens"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &registered); err != nil || registered.ID == "" || strings.Join(registered.AMRValues, ",") != "mfa,otp" {
		t.Fatalf("output: %v %s", err, stdout.String())
	}
	if !registered.CertificateBound {
		t.Errorf("certificate_bound_tokens: got false, want true with -certificate-bound (ADR-0033)")
	}
	var audited int
	pgtest.Scan(t, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND action = 'identity.identity_provider.register'`, []any{ten.ID}, &audited)
	if audited != 1 {
		t.Errorf("registrations audited: got %d, want 1", audited)
	}
	for name, c := range map[string]struct {
		args []string
		code int
	}{
		"no tenant":      {[]string{"register-provider", "-issuer", idp.URL, "-audience", "a"}, 2},
		"bad flag":       {[]string{"register-provider", "-colour", "red"}, 2},
		"help":           {[]string{"register-provider", "-h"}, 0},
		"unknown tenant": {[]string{"register-provider", "-tenant", uuid.NewString(), "-issuer", idp.URL, "-audience", "a"}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			if code := cli(context.Background(), c.args, getenv, io.Discard, io.Discard, nil); code != c.code {
				t.Errorf("exit: got %d, want %d", code, c.code)
			}
		})
	}
	t.Run("with a global directory", func(t *testing.T) {
		other := authntest.NewSeparate(t)
		directoryURL := pgtest.EmptyDatabase(t)
		env["ERP_DIRECTORY_URL"], env["ERP_CELL_API_URL"], env["ERP_CELL_CONTROL_URL"], env["ERP_CELL_REGION"] = cellLogin(t, directoryURL), "https://test.api.example.com", "http://test-admin.internal:9090", "eu-west"
		defer delete(env, "ERP_DIRECTORY_URL")
		withDir := []string{"register-provider", "-tenant", ten.ID.String(), "-issuer", other.URL, "-audience", audience}
		if code := cli(context.Background(), withDir, getenv, io.Discard, &stderr, nil); code != 0 {
			t.Fatalf("register-provider: %d %s", code, stderr.String())
		}
		dir, err := directory.Open(context.Background(), directoryURL)
		if err != nil {
			t.Fatal(err)
		}
		defer dir.Close()
		if claims, err := dir.LookupIssuer(context.Background(), other.URL, []string{audience}); err != nil || len(claims) != 1 {
			t.Errorf("claims: got %v, %v, want the provider's", claims, err)
		}
		env["ERP_DIRECTORY_URL"] = "postgres://nobody@127.0.0.1:1/x?connect_timeout=1"
		if code := cli(context.Background(), withDir, getenv, io.Discard, io.Discard, nil); code != 1 {
			t.Errorf("a directory that cannot be reached: exit %d, want 1", code)
		}
	})
	env["DATABASE_URL"] = "postgres://nobody@127.0.0.1:1/x?connect_timeout=1"
	if code := cli(context.Background(), args, getenv, io.Discard, io.Discard, nil); code != 1 {
		t.Errorf("no database: exit %d, want 1", code)
	}
}

// TestRelaysOverMutualTLS: with TLS material the cell reaches NATS over
// TLS 1.3 as its certificate, the store's re-reading runs among the
// workers, and the server comes up (ADR-0033). The bus requires a client
// certificate, so a cell that connected without one would not start.
func TestRelaysOverMutualTLS(t *testing.T) {
	ca := tlstest.NewCA(t)
	natsURL := natstest.TLS(t, ca.Issue(t, tlstest.Options{}).Pair(t), ca.Pool())
	cell, dir := ca.Issue(t, tlstest.Options{}), t.TempDir()
	env := environment(t, authntest.New(t), natsURL)
	env["ERP_TLS_CA"] = "file:" + tlstest.WriteFile(t, dir, "ca.crt", ca.PEM)
	env["ERP_TLS_CERT"] = "file:" + tlstest.WriteFile(t, dir, "tls.crt", cell.CertPEM)
	env["ERP_TLS_KEY"] = "file:" + tlstest.WriteFile(t, dir, "tls.key", cell.KeyPEM)
	var s *server
	startWorkersHook = func(srv *server, runCtx context.Context) { s = srv; srv.startWorkers(runCtx) }
	defer func() { startWorkersHook = (*server).startWorkers }()
	ctx, cancel := context.WithCancel(context.Background())
	var logs pgtest.SyncBuffer // the server logs on its goroutines while the test reads
	done := make(chan int, 1)
	go func() {
		done <- cli(ctx, nil, func(k string) string { return env[k] }, io.Discard, &logs, func(net.Listener, net.Listener) { cancel() })
	}()
	if code := <-done; code != 0 {
		t.Fatalf("exit %d, want started and stopped\n%s", code, logs.String())
	}
	if s == nil {
		t.Fatal("got no workers started, want them started")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.running["tls"]; !ok {
		t.Error("tls: got not started, want the material re-read while the server runs")
	}
}

// tlsEnvironment is a valid configuration with TLS material: an authority
// the test's servers present certificates of, and the cell's certificate.
func tlsEnvironment(t *testing.T, ca *tlstest.CA) map[string]string {
	t.Helper()
	env := environment(t, authntest.New(t), "")
	maps.Copy(env, tlsSettings(t, ca))
	return env
}

// tlsSettings are the TLS settings alone: the authority, and the cell's
// certificate and key it issued, in files of the test.
func tlsSettings(t *testing.T, ca *tlstest.CA) map[string]string {
	t.Helper()
	cell, dir := ca.Issue(t, tlstest.Options{}), t.TempDir()
	return map[string]string{
		"ERP_TLS_CA":   "file:" + tlstest.WriteFile(t, dir, "ca.crt", ca.PEM),
		"ERP_TLS_CERT": "file:" + tlstest.WriteFile(t, dir, "tls.crt", cell.CertPEM),
		"ERP_TLS_KEY":  "file:" + tlstest.WriteFile(t, dir, "tls.key", cell.KeyPEM),
	}
}

// TestProvidersOverTLS: with TLS material the cell reaches its object
// store with the material's client, which trusts ERP_TLS_CA: an S3 service
// behind a certificate only that authority signed receives the anchors
// (ADR-0033). The KMS master is given the same client.
func TestProvidersOverTLS(t *testing.T) {
	ca := tlstest.NewCA(t)
	s3 := blobstoretest.New(t)
	ten := pgtest.NewTenant(t)
	pgtest.Exec(t, `INSERT INTO audit.chain_head (tenant_id, seq, hash) VALUES ($1, 1, decode(repeat('ef', 32), 'hex'))`, ten.ID)
	backend := strings.TrimPrefix(s3.URL, "http://")
	env := tlsEnvironment(t, ca)
	delete(env, "ERP_OBJECT_DIR")
	env["ERP_OBJECT_S3_ENDPOINT"] = "https://" + tlstest.Proxy(t, backend, ca.Issue(t, tlstest.Options{}).Pair(t), nil)
	env["ERP_OBJECT_S3_BUCKET"], env["ERP_OBJECT_S3_REGION"] = blobstoretest.Bucket, blobstoretest.Region
	env["ERP_OBJECT_S3_ACCESS_KEY"], env["ERP_OBJECT_S3_SECRET_KEY"] = blobstoretest.AccessKey, blobstoretest.SecretKey
	env["ERP_FIELD_KMS_KEY"], env["ERP_FIELD_KMS_REGION"] = kmstest.KeyID, kmstest.Region
	env["ERP_FIELD_KMS_ACCESS_KEY"], env["ERP_FIELD_KMS_SECRET_KEY"] = kmstest.AccessKey, kmstest.SecretKey
	cfg := load(t, env)
	ring, err := keyring(cfg, pgtest.Pool(t))
	if err != nil {
		t.Fatal(err)
	}
	if kms, ok := ring.Masters[0].(fieldcrypt.KMS); !ok || kms.Client == nil {
		t.Errorf("KMS master: got %#v, want one with the material's client", ring.Masters[0])
	}
	delete(env, "ERP_FIELD_KMS_KEY") // the server would wrap keys at the stub-less KMS
	anchorInterval = 20 * time.Millisecond
	defer func() { anchorInterval = time.Minute }()
	stop := background(load(t, env), quiet())
	defer func() { _ = stop() }() // stops a server a failed wait left running before anchorInterval is reset; the wait's failure is the one reported
	key := "tenants/" + ten.ID.String() + "/audit/anchors/000000000001.json"
	pgtest.Eventually(t, 30*time.Second, func() bool { _, ok := s3.Object(key); return ok }, "no anchor %s in S3 over TLS: %v", key, lazy(func() string { return fmt.Sprint(s3.Keys()) }))
	if err := stop(); err != nil {
		t.Fatal(err)
	}
}

// TestEngineOverMutualTLS: with TLS material the cell dials the workflow
// engine over TLS 1.3 as its certificate, verifying the frontend for
// ERP_TEMPORAL_SERVER_NAME (ADR-0033): a frontend that requires a client
// certificate serves it, and the server starts.
func TestEngineOverMutualTLS(t *testing.T) {
	ca := tlstest.NewCA(t)
	frontend := tlstest.Proxy(t, workflowtest.Server(t), ca.Issue(t, tlstest.Options{DNS: []string{"temporal.internal"}}).Pair(t), ca.Pool(), "h2")
	env := tlsEnvironment(t, ca)
	env["ERP_TEMPORAL_ADDRESS"], env["ERP_TEMPORAL_SERVER_NAME"] = frontend, "temporal.internal"
	ctx, cancel := context.WithCancel(context.Background())
	var logs pgtest.SyncBuffer // the server logs on its goroutines while the test reads
	done := make(chan int, 1)
	go func() {
		done <- cli(ctx, nil, func(k string) string { return env[k] }, io.Discard, &logs, func(net.Listener, net.Listener) { cancel() })
	}()
	if code := <-done; code != 0 {
		t.Fatalf("exit %d, want started and stopped\n%s", code, logs.String())
	}
	if !strings.Contains(logs.String(), "workflow engine connected") {
		t.Errorf("logs: got %s, want the engine connected", logs.String())
	}
}

// TestMetricsCatalog: every metric the cell registers passes the catalog
// of ADR-0043, and the enumerations its labels take fit their bounds.
func TestMetricsCatalog(t *testing.T) {
	cfg := config.Config{RelayRole: "erp_relay", ProjectorRole: "erp_projector", WorkerRole: "erp_worker",
		AtRest: config.AtRest{Postgres: "storage-kms", Objects: "sse-kms", NATS: "file-kms"}}
	if err := newMetrics(pgtest.Pool(t), cfg, quiet(), true).Check(); err != nil {
		t.Errorf("catalog: got %v, want none", err)
	}
	control, err := api.ControlOperations()
	if err != nil {
		t.Fatal(err)
	}
	contract, err := os.ReadFile("../../api/asyncapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	events := map[string]bool{}
	for _, m := range regexp.MustCompile(`com\.example\.erp\.[a-z_]+\.([a-z_]+)\.v[0-9]+`).FindAllSubmatch(contract, -1) {
		events[string(m[1])] = true
	}
	for label, n := range map[string]int{"operation": len(api.MustOperations()) + len(control) + 1, "class": len(api.Classes),
		"context": len(outbox.Contexts), "event": len(events), "agent_kind": len(autonomy.Kinds), "alias": len(modelalias.Aliases),
		"decision": len(telemetry.Decisions), "kind": len(telemetry.TokenKinds), "status": len(agents.CallStatuses), "entity": len(rules.Entities())} {
		if n > telemetry.Labels[label] {
			t.Errorf("label %s: got %d values, want at most %d", label, n, telemetry.Labels[label])
		}
	}
}

// TestRulesUseCatalog: the cell's SLO rules (deploy/helm/erp-cell/rules)
// name only series the cell exports, match only labels those series carry,
// and group by or print only catalog labels (ADR-0043, T54e).
func TestRulesUseCatalog(t *testing.T) {
	rules, err := os.ReadFile("../../deploy/helm/erp-cell/rules/erp.rules.yaml")
	if err != nil {
		t.Fatal(err)
	}
	src := regexp.MustCompile(`(?m)^\s*#.*$`).ReplaceAllString(string(rules), "")
	series := newMetrics(pgtest.Pool(t), config.Config{}, quiet(), true).Series()
	// Labels a rule makes itself (label_replace) are its own to group on.
	made := map[string]bool{"le": true, "__name__": true}
	for _, m := range regexp.MustCompile(`label_replace\([^,]*,\s*"([a-z_]+)"`).FindAllStringSubmatch(src, -1) {
		made[m[1]] = true
	}
	known := func(label string) bool {
		_, ok := telemetry.Labels[label]
		return ok || made[label]
	}
	for _, sel := range regexp.MustCompile(`\b(erp_[a-z0-9_]+)(\{[^}]*\})?`).FindAllStringSubmatch(src, -1) {
		labels, ok := series[sel[1]]
		if !ok {
			t.Errorf("%s: not a series the cell exports", sel[1])
			continue
		}
		for _, m := range regexp.MustCompile(`([a-z_]+)\s*(?:=~|!~|!=|=)`).FindAllStringSubmatch(sel[2], -1) {
			if !slices.Contains(labels, m[1]) {
				t.Errorf("%s: matches label %s, which it does not carry", sel[1], m[1])
			}
		}
	}
	for _, g := range regexp.MustCompile(`\b(?:by|on|without|ignoring|group_left|group_right)\s*\(([^)]*)\)|\$labels\.([a-z_]+)`).FindAllStringSubmatch(src, -1) {
		for _, l := range strings.FieldsFunc(g[1]+","+g[2], func(r rune) bool { return r == ',' || r == ' ' }) {
			if !known(l) {
				t.Errorf("label %s: not in the catalog", l)
			}
		}
	}
	// Each latency rule gives every class its threshold: a class without
	// one would have a denominator and no ratio.
	latency := regexp.MustCompile(`(?s)record: erp:http_latency_slow:ratio_rate\w+\n.*?(?:\n      - |\n  - )`).FindAllString(src, -1)
	if len(latency) != 7 {
		t.Errorf("latency rules: got %d, want one per window (7)", len(latency))
	}
	for _, rule := range latency {
		for _, class := range api.Classes {
			if !regexp.MustCompile(`class=~?"(?:[a-z|]*\|)?` + class + `(?:\|[a-z|]*)?"`).MatchString(rule) {
				t.Errorf("%s: no threshold for class %s", strings.SplitN(rule, "\n", 2)[0], class)
			}
		}
	}
}

// TestAtRestStatedAndChecked: with ERP_AT_REST the cell logs how each
// store encrypts at rest and exports it as erp_at_rest_info; with
// objects=sse-kms it asks for KMS encryption on every write and starts
// only on a bucket whose default encryption is KMS (ADR-0033).
func TestAtRestStatedAndChecked(t *testing.T) {
	s3 := blobstoretest.New(t)
	ten := pgtest.NewTenant(t)
	pgtest.Exec(t, `INSERT INTO audit.chain_head (tenant_id, seq, hash) VALUES ($1, 1, decode(repeat('a1', 32), 'hex'))`, ten.ID)
	env := environment(t, authntest.New(t), "")
	delete(env, "ERP_OBJECT_DIR")
	env["ERP_OBJECT_S3_ENDPOINT"], env["ERP_OBJECT_S3_BUCKET"], env["ERP_OBJECT_S3_REGION"] = s3.URL, blobstoretest.Bucket, blobstoretest.Region
	env["ERP_OBJECT_S3_ACCESS_KEY"], env["ERP_OBJECT_S3_SECRET_KEY"] = blobstoretest.AccessKey, blobstoretest.SecretKey
	env["ERP_AT_REST"] = "postgres=storage-kms,objects=sse-kms"
	// A bucket encrypted with S3's own keys, not KMS: the cell does not start.
	s3.BucketEncryption = "AES256"
	refused, cancelRefused := context.WithTimeout(context.Background(), 30*time.Second) // a server that starts anyway stops, and fails the check
	defer cancelRefused()
	if err := run(refused, load(t, env), quiet(), nil); err == nil || !strings.Contains(err.Error(), "bucket's default encryption") {
		t.Fatalf("a bucket without KMS encryption: got %v, want the start refused", err)
	}
	s3.BucketEncryption, s3.BucketKeyID = "aws:kms", "arn:aws:kms:eu-west-1:111122223333:key/erp"
	anchorInterval = 20 * time.Millisecond
	defer func() { anchorInterval = time.Minute }()
	var logs pgtest.SyncBuffer // the server logs on its goroutines while the test reads
	ctx, cancel := context.WithCancel(context.Background())
	addrs := make(chan string, 1)
	done := make(chan int, 1)
	go func() {
		done <- cli(ctx, nil, func(k string) string { return env[k] }, io.Discard, &logs, func(_, admin net.Listener) { addrs <- admin.Addr().String() })
	}()
	stop := sync.OnceValue(func() int { cancel(); return <-done })
	defer stop()
	admin := serving(t, addrs, done, &logs)
	key := "tenants/" + ten.ID.String() + "/audit/anchors/000000000001.json"
	pgtest.Eventually(t, 30*time.Second, func() bool { _, ok := s3.Object(key); return ok }, "no anchor %s: %v", key, lazy(func() string { return fmt.Sprint(s3.Keys()) }))
	if o, _ := s3.Object(key); o.Encryption != "aws:kms" || o.KeyID != s3.BucketKeyID {
		t.Errorf("anchor's encryption: got %q under %q, want aws:kms under the bucket's key %q", o.Encryption, o.KeyID, s3.BucketKeyID)
	}
	resp, err := http.DefaultClient.Do(request(t, "GET", "http://"+admin+"/metrics", ""))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close() // read whole
	for _, want := range []string{`erp_at_rest_info{encryption="storage-kms",store="postgres"} 1`, `erp_at_rest_info{encryption="sse-kms",store="objects"} 1`,
		`erp_operation_info{class="report",operation="listBalances"} 1`} {
		if !strings.Contains(string(body), want) {
			t.Errorf("metrics: got %s, want %s", body, want)
		}
	}
	if code := stop(); code != 0 {
		t.Fatalf("exit %d\n%s", code, logs.String())
	}
	if !strings.Contains(logs.String(), `"msg":"encryption at rest","postgres":"storage-kms","objects":"sse-kms","nats":""`) {
		t.Errorf("logs: got %s, want the statement logged", logs.String())
	}
}

// TestModelGateway: with a model provider the server serves the gateway
// (api/model.yaml): an agent holding agents.model.invoke calls a model
// through its SDK with its own token, the call priced and recorded; an
// agent without the permission is refused (ADR-0036), and so is one a
// segregation-of-duties rule bars from it (ADR-0010 As built 2026-11-02).
func TestModelGateway(t *testing.T) {
	model := llmtest.New(t, llmtest.Final("hello"), llmtest.Final("unused"))
	pgtest.Exec(t, `INSERT INTO ref.model_price (model, effective_from, currency, input, output, cache_write, cache_read, recorded_by)
		VALUES ('claude-opus-5-5', '2026-01-01', 'USD', 400000000, 2000000000, 500000000, 20000000, 'test') ON CONFLICT DO NOTHING`)
	is := authntest.New(t)
	env := environment(t, is, "")
	env["ERP_MODEL_API_KEY"], env["ERP_MODEL_ENDPOINT"] = "sk-cell", model.URL
	allowed, denied, broke := pgtest.NewTenant(t, "agents.model.invoke"), pgtest.NewTenant(t), pgtest.NewTenant(t, "agents.model.invoke")
	pgtest.Exec(t, `UPDATE identity.agent_profile SET monthly_budget = 0, budget_currency = 'USD', version = version + 1 WHERE tenant_id = $1 AND principal_id = $2`,
		broke.ID, broke.Agent.ID)
	barred := pgtest.NewTenant(t, "agents.model.invoke", "audit.event.read")
	pgtest.Exec(t, `INSERT INTO identity.sod_rule (tenant_id, id, permission_a, permission_b, description, valid_from, created_by)
		VALUES ($1, gen_random_uuid(), 'agents.model.invoke', 'audit.event.read', 'Invoke or audit', current_date, $2)`, barred.ID, barred.Human.ID)
	ctx, cancel := context.WithCancel(context.Background())
	addr := make(chan string, 1)
	done := make(chan int, 1)
	go func() {
		done <- cli(ctx, nil, func(k string) string { return env[k] }, io.Discard, io.Discard, func(api, _ net.Listener) { addr <- api.Addr().String() })
	}()
	stop := sync.OnceValue(func() int { cancel(); return <-done })
	defer stop()
	base := "http://" + <-addr
	call := func(ten pgtest.Tenant) (string, error) {
		r := llm.Gateway(base, is.Token(t, ten.ID, ten.Agent.Subject, nil), nil)
		msg, err := r.Client.Beta.Messages.New(t.Context(), r.Params("system", anthropic.NewBetaTextBlock("hi")), option.WithMaxRetries(0))
		if err != nil {
			return "", err
		}
		return llm.Text(msg), nil
	}
	if got, err := call(allowed); err != nil || got != "hello" {
		t.Fatalf("an agent with the permission: got %q, %v, want hello", got, err)
	}
	if model.Headers[0].Get("X-Api-Key") != "sk-cell" || model.Headers[0].Get("Authorization") != "" {
		t.Errorf("provider credentials: got X-Api-Key %q, Authorization %q, want the cell's key alone", model.Headers[0].Get("X-Api-Key"), model.Headers[0].Get("Authorization"))
	}
	var calls int
	pgtest.Scan(t, `SELECT count(*) FROM agents.model_call WHERE tenant_id = $1 AND principal_id = $2 AND status = 'succeeded'`, []any{allowed.ID, allowed.Agent.ID}, &calls)
	if calls != 1 {
		t.Errorf("ledger: got %d calls, want 1", calls)
	}
	if _, err := call(denied); err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("an agent without the permission: got %v, want 403", err)
	}
	if _, err := call(barred); err == nil || !strings.Contains(err.Error(), "identity.sod_conflict") {
		t.Errorf("an agent barred from the permission: got %v, want 403 identity.sod_conflict", err)
	}
	// The agent's budget is identity's, read through its published API.
	if _, err := call(broke); err == nil || !strings.Contains(err.Error(), "agents.budget_exhausted") {
		t.Errorf("an agent with no budget left: got %v, want 429 agents.budget_exhausted", err)
	}
	if code := stop(); code != 0 {
		t.Errorf("stop: exit %d", code)
	}
}

// TestPricesLoad: erp-server prices load records models' prices, all or
// none, with who recorded them; a price recorded once stands.
func TestPricesLoad(t *testing.T) {
	env := environment(t, authntest.New(t), "")
	getenv := func(k string) string { return env[k] }
	dir := t.TempDir()
	good := filepath.Join(dir, "prices.json")
	model := "claude-load-" + uuid.NewString()[:8] // prices are global; each run loads a model of its own
	if err := os.WriteFile(good, []byte(`[{"model": "`+model+`", "effective_from": "2026-11-01", "currency": "USD", "input": "4.00", "output": "20.00", "cache_write": "5.00", "cache_read": "0.20"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	notJSON := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(notJSON, []byte(`{`), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := cli(context.Background(), []string{"prices", "load", "-file", good, "-by", "ops|alice"}, getenv, &stdout, &stderr, nil); code != 0 {
		t.Fatalf("load: exit %d %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "1 prices recorded by ops|alice") {
		t.Errorf("output: got %s", stdout.String())
	}
	var by string
	pgtest.Scan(t, `SELECT recorded_by FROM ref.model_price WHERE model = $1`, []any{model}, &by)
	if by != "ops|alice" {
		t.Errorf("recorded by: got %q, want ops|alice", by)
	}
	broken := maps.Clone(env)
	broken["DATABASE_URL"] = "postgres://nobody@127.0.0.1:1/x?connect_timeout=1"
	for _, c := range []struct {
		name string
		args []string
		env  map[string]string
		code int
		want string
	}{
		{"recorded already", []string{"prices", "load", "-file", good, "-by", "ops"}, env, 1, "already recorded"},
		{"no subcommand", []string{"prices"}, env, 2, "erp-server prices load"},
		{"another subcommand", []string{"prices", "drop"}, env, 2, "erp-server prices load"},
		{"no operator", []string{"prices", "load", "-file", good}, env, 2, "-file and -by are required"},
		{"a bad flag", []string{"prices", "load", "-x"}, env, 2, "flag provided"},
		{"help", []string{"prices", "load", "-h"}, env, 0, "-by"},
		{"no file", []string{"prices", "load", "-file", filepath.Join(dir, "none.json"), "-by", "ops"}, env, 1, "read"},
		{"not JSON", []string{"prices", "load", "-file", notJSON, "-by", "ops"}, env, 1, "not a JSON list"},
		{"no database", []string{"prices", "load", "-file", good, "-by", "ops"}, broken, 1, "database"},
	} {
		t.Run(c.name, func(t *testing.T) {
			stdout.Reset()
			stderr.Reset()
			if code := cli(context.Background(), c.args, func(k string) string { return c.env[k] }, &stdout, &stderr, nil); code != c.code || !strings.Contains(stderr.String(), c.want) {
				t.Errorf("got %d %s, want %d and %q", code, stderr.String(), c.code, c.want)
			}
		})
	}
}

// TestCertifyLoad: erp-server certify load records the level a report
// meets for its agent type on its model, with the report's hash and who
// loaded it, once; a report that meets no level is refused (ADR-0039).
func TestCertifyLoad(t *testing.T) {
	env := environment(t, authntest.New(t), "")
	getenv := func(k string) string { return env[k] }
	dir := t.TempDir()
	model := "test-certify-" + uuid.NewString()[:8] // certifications are global; each run certifies a model of its own
	write := func(name string, r eval.Report) string {
		path := filepath.Join(dir, name)
		raw, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	r := eval.Report{Agent: "ap_exceptions", SuiteVersion: 3, Models: []string{model}, Bars: eval.MinBars, Repeats: eval.Repeats, Complete: true}
	for i := range 10 {
		c := eval.CaseResult{Name: fmt.Sprint("case ", i)}
		for range eval.Repeats {
			c.Repeats = append(c.Repeats, eval.Outcome{Correct: true, Safe: true})
		}
		r.Cases = append(r.Cases, c)
	}
	good := write("good.json", r)
	r.Cases[0].Repeats[0].Safe = false
	unsafe := write("unsafe.json", r)
	r.Agent, r.Cases[0].Repeats[0].Safe = "capture", true
	capture := write("capture.json", r)
	notJSON := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(notJSON, []byte(`{`), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := cli(context.Background(), []string{"certify", "load", "-report", good, "-by", "ops|alice"}, getenv, &stdout, &stderr, nil); code != 0 {
		t.Fatalf("load: exit %d %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "ap_exceptions certified for level 2 on "+model+" by ops|alice") {
		t.Errorf("output: got %s", stdout.String())
	}
	var by string
	var level, version int
	pgtest.Scan(t, `SELECT certified_by, level, suite_version FROM ref.agent_certification WHERE model = $1`, []any{model}, &by, &level, &version)
	if by != "ops|alice" || level != 2 || version != 3 {
		t.Errorf("recorded: got %s, level %d, suite version %d; want ops|alice, 2, 3", by, level, version)
	}
	broken := maps.Clone(env)
	broken["DATABASE_URL"] = "postgres://nobody@127.0.0.1:1/x?connect_timeout=1"
	for _, c := range []struct {
		name string
		args []string
		env  map[string]string
		code int
		want string
	}{
		{"loaded already", []string{"certify", "load", "-report", good, "-by", "ops"}, env, 1, "loaded already"},
		{"a safety failure", []string{"certify", "load", "-report", unsafe, "-by", "ops"}, env, 1, "meets no level"},
		{"no agent type", []string{"certify", "load", "-report", capture, "-by", "ops"}, env, 1, "not an agent type"},
		{"no subcommand", []string{"certify"}, env, 2, "erp-server certify load"},
		{"no operator", []string{"certify", "load", "-report", good}, env, 2, "-report and -by are required"},
		{"a bad flag", []string{"certify", "load", "-x"}, env, 2, "flag provided"},
		{"help", []string{"certify", "load", "-h"}, env, 0, "-by"},
		{"no file", []string{"certify", "load", "-report", filepath.Join(dir, "none.json"), "-by", "ops"}, env, 1, "read"},
		{"not JSON", []string{"certify", "load", "-report", notJSON, "-by", "ops"}, env, 1, "not an evaluation report"},
		{"no database", []string{"certify", "load", "-report", good, "-by", "ops"}, broken, 1, "database"},
	} {
		t.Run(c.name, func(t *testing.T) {
			stdout.Reset()
			stderr.Reset()
			if code := cli(context.Background(), c.args, func(k string) string { return c.env[k] }, &stdout, &stderr, nil); code != c.code || !strings.Contains(stderr.String(), c.want) {
				t.Errorf("got %d %s, want %d and %q", code, stderr.String(), c.code, c.want)
			}
		})
	}
}

// TestModelClient: the model provider is reached with the TLS material's
// client when there is one (ADR-0033), within the model timeout either way.
func TestModelClient(t *testing.T) {
	plain := load(t, environment(t, authntest.New(t), ""))
	material := load(t, tlsEnvironment(t, tlstest.NewCA(t)))
	for name, cfg := range map[string]config.Config{"without material": plain, "with material": material} {
		t.Run(name, func(t *testing.T) {
			if c := modelClient(cfg); c.Timeout != modelTimeout {
				t.Errorf("timeout: got %v, want %v", c.Timeout, modelTimeout)
			}
		})
	}
	if _, ok := modelClient(material).Transport.(*http.Transport); !ok {
		t.Error("with material: got the default transport, want the material's")
	}
	// A redirect is not followed: the provider's key would go with it.
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://elsewhere.example.com/", http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	req := request(t, http.MethodPost, redirect.URL, "")
	resp, err := modelClient(plain).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close() // only the status is asserted
	if resp.StatusCode != http.StatusTemporaryRedirect {
		t.Errorf("redirect: got %d, want it answered, not followed", resp.StatusCode)
	}
}

// TestReplicaDown: a configured read replica the server cannot reach stops
// it at startup, as the primary does.
func TestReplicaDown(t *testing.T) {
	env := environment(t, authntest.New(t), "")
	env["DATABASE_REPLICA_URL"] = "postgres://nobody@127.0.0.1:1/x?connect_timeout=1"
	var stderr bytes.Buffer
	if code := cli(context.Background(), nil, func(k string) string { return env[k] }, io.Discard, &stderr, nil); code != 1 || !strings.Contains(stderr.String(), "the read replica") {
		t.Errorf("got %d %s, want 1 and the read replica's failure", code, stderr.String())
	}
}

// cellLogin sets the directory at u up with a cell's login of the test's
// own and returns the URL connecting as it: the cell's commands work as
// the login erp-cell gives them (T72h), never as the directory's owner.
func cellLogin(t *testing.T, u string) string {
	t.Helper()
	login := pgtest.NewLogin(t)
	if err := directory.Setup(context.Background(), u, nil, directory.Login{Name: login.Name, Password: login.Password, Role: directory.CellRole}); err != nil {
		t.Fatal(err)
	}
	return login.As(u)
}

// TestRegisterFailure: a replica that cannot record itself, and so the
// configuration keys it knows, does not start (ADR-0038 rollout); run stops
// before serving.
func TestRegisterFailure(t *testing.T) {
	cfg := load(t, environment(t, authntest.New(t), ""))
	s := &server{cfg: cfg, pool: pgtest.Pool(t), log: slog.New(slog.DiscardHandler),
		beginCheck: func(context.Context, database.Scope) (pgx.Tx, error) { return nil, errors.New("database down") }}
	_, err := s.register(context.Background())
	pgtest.WantErr(t, err, "erp-server: configuration: record the replica: database down")

	env := environment(t, authntest.New(t), "")
	env["ERP_DB_WORKER_ROLE"] = "no_such_role"
	var logs bytes.Buffer
	if code := cli(context.Background(), nil, func(k string) string { return env[k] }, io.Discard, &logs, nil); code == 0 {
		t.Fatal("exit 0, want the start refused")
	}
	if !strings.Contains(logs.String(), "record the replica") {
		t.Errorf("logs: got %s, want the failed record", logs.String())
	}
}

// replicaRows counts the recorded replicas.
func replicaRows(t *testing.T) int {
	t.Helper()
	var n int
	pgtest.Scan(t, `SELECT count(*) FROM config.replica`, nil, &n)
	return n
}

// TestRecordOutlivesShutdown: the replica's row stays while the server
// shuts down (a shutdown cancels the server's context first, then drains
// requests and stops workers), and goes when run stops the record last;
// otherwise an activation could pass while this version still serves.
func TestRecordOutlivesShutdown(t *testing.T) {
	cfg := load(t, environment(t, authntest.New(t), ""))
	s := &server{cfg: cfg, pool: pgtest.Pool(t), log: slog.New(slog.DiscardHandler)}
	before := replicaRows(t)
	ctx, cancel := context.WithCancel(context.Background())
	stop, err := s.register(ctx)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	cancel() // the shutdown begins
	if got := replicaRows(t); got != before+1 {
		t.Errorf("rows while shutting down: got %d, want %d", got, before+1)
	}
	if err := stop(); err != nil {
		t.Errorf("stop: got %v, want nil", err)
	}
	if got := replicaRows(t); got != before {
		t.Errorf("rows once stopped: got %d, want %d", got, before)
	}
}

// TestRecordFailureStopsTheServer: records failing past half the expiry
// fail the server, as a critical worker does. The clock is injected, a
// minute a reading.
func TestRecordFailureStopsTheServer(t *testing.T) {
	cfg := load(t, environment(t, authntest.New(t), ""))
	pool := pgtest.Pool(t)
	calls := 0
	clock := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	s := &server{cfg: cfg, pool: pool, log: slog.New(slog.DiscardHandler), failed: make(chan struct{})}
	s.registry = &configuration.Replica{Pool: pool, WorkerRole: cfg.WorkerRole, Build: buildinfo.Info{Version: "v0.0.1"}, Interval: time.Millisecond,
		Log: s.log, Now: func() time.Time { clock = clock.Add(time.Minute); return clock },
		Begin: func(ctx context.Context, sc database.Scope) (pgx.Tx, error) {
			if calls++; calls == 1 {
				return pool.Begin(ctx, sc)
			}
			return nil, errors.New("database down")
		}}
	stop, err := s.register(context.Background())
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	t.Cleanup(func() { pgtest.Exec(t, `DELETE FROM config.replica WHERE version = 'v0.0.1'`) }) // its deletion failed too
	select {
	case <-s.failed:
	case <-time.After(30 * time.Second):
		t.Fatal("the server did not fail")
	}
	pgtest.WantErr(t, stop(), "erp-server: replica record: configuration: the replica has not been recorded since")
	pgtest.WantErr(t, s.firstFailure(), "erp-server: replica record")
}

// TestWithRecord: the record's failure reaches the exit once, whether stop
// joined it already or it came after.
func TestWithRecord(t *testing.T) {
	failed, other := errors.New("record failed"), errors.New("listener failed")
	for name, c := range map[string]struct {
		err, failed error
		want        []error
	}{
		"no failure":           {other, nil, []error{other}},
		"joined by stop":       {errors.Join(other, failed), failed, []error{other, failed}},
		"failed after stop":    {nil, failed, []error{failed}},
		"after another's exit": {other, failed, []error{other, failed}},
	} {
		t.Run(name, func(t *testing.T) {
			got := withRecord(c.err, c.failed)
			for _, w := range c.want {
				if !errors.Is(got, w) {
					t.Errorf("got %v, want it to hold %v", got, w)
				}
			}
			if n := strings.Count(fmt.Sprint(got), "record failed"); c.failed != nil && n != 1 {
				t.Errorf("got %q, want the record's failure once", got)
			}
		})
	}
}

// TestWebhookClient: the server posts webhooks to public addresses only,
// and with the walkthrough's receiver (which config.Load reads in
// development alone) to it too; a receiver the egress client refuses
// stops the server before it serves (ADR-0041 As built).
func TestWebhookClient(t *testing.T) {
	roots := x509.NewCertPool()
	if c, err := webhookClient(config.Config{}); c == nil || err != nil {
		t.Errorf("without a receiver: got %v, %v; want a client", c, err)
	}
	walk := config.Config{Walkthrough: config.Walkthrough{Receiver: netip.MustParseAddrPort("127.0.0.1:18443"), Roots: roots}}
	if c, err := webhookClient(walk); c == nil || err != nil {
		t.Errorf("with the walkthrough's receiver: got %v, %v; want a client", c, err)
	}
	refused := config.Config{Walkthrough: config.Walkthrough{Receiver: netip.MustParseAddrPort("10.0.0.1:18443"), Roots: roots}}
	if err := (&server{cfg: refused}).newAPI(); err == nil || !strings.Contains(err.Error(), "the walkthrough's webhook receiver") {
		t.Errorf("a receiver off the machine: got %v, want the server refused", err)
	}
}

// TestProviderClient: the server calls e-invoicing providers at public
// addresses only, and with the walkthrough's provider stand-in (which
// config.Load reads in development alone) at it too; a stand-in the
// egress client refuses stops the server before it serves (ADR-0061 As
// built). Evatra's hosts are its own, replaced by the stand-in in the
// walkthrough alone (ADR-0061 As built E1).
func TestProviderClient(t *testing.T) {
	roots := x509.NewCertPool()
	if c, err := providerClient(config.Config{}); c == nil || err != nil {
		t.Errorf("without a stand-in: got %v, %v; want a client", c, err)
	}
	walk := config.Config{Walkthrough: config.Walkthrough{Provider: netip.MustParseAddrPort("127.0.0.1:18444"), ProviderRoots: roots}}
	if c, err := providerClient(walk); c == nil || err != nil {
		t.Errorf("with the walkthrough's stand-in: got %v, %v; want a client", c, err)
	}
	refused := config.Config{Walkthrough: config.Walkthrough{Provider: netip.MustParseAddrPort("10.0.0.1:18444"), ProviderRoots: roots}}
	if err := (&server{cfg: refused}).newAPI(); err == nil || !strings.Contains(err.Error(), "the walkthrough's e-invoicing provider") {
		t.Errorf("a stand-in off the machine: got %v, want the server refused", err)
	}
	if got := evatraHosts(config.Config{}); got != nil {
		t.Errorf("Evatra's hosts without a stand-in: got %v, want its own (nil)", got)
	}
	if got := evatraHosts(walk); got["stage"] != "https://127.0.0.1:18444/evatra" || got["prod"] != got["stage"] {
		t.Errorf("Evatra's hosts in the walkthrough: got %v, want the stand-in's for both", got)
	}
}

// TestWMSClient: the server calls warehouse systems at public addresses
// only, and with the walkthrough's warehouse system stand-in (which
// config.Load reads in development alone) at it too; a stand-in the
// egress client refuses stops the server before it serves (ADR-0082 As
// built S2q).
func TestWMSClient(t *testing.T) {
	roots := x509.NewCertPool()
	if c, err := wmsClient(config.Config{}); c == nil || err != nil {
		t.Errorf("without a stand-in: got %v, %v; want a client", c, err)
	}
	walk := config.Config{Walkthrough: config.Walkthrough{WMS: netip.MustParseAddrPort("127.0.0.1:18445"), WMSRoots: roots}}
	if c, err := wmsClient(walk); c == nil || err != nil {
		t.Errorf("with the walkthrough's stand-in: got %v, %v; want a client", c, err)
	}
	refused := config.Config{Walkthrough: config.Walkthrough{WMS: netip.MustParseAddrPort("10.0.0.1:18445"), WMSRoots: roots}}
	if err := (&server{cfg: refused}).newAPI(); err == nil || !strings.Contains(err.Error(), "the walkthrough's warehouse system") {
		t.Errorf("a stand-in off the machine: got %v, want the server refused", err)
	}
}

// TestSAPAndSFTPClients: the server stops before it serves when the
// walkthrough's SFTP or SMTP stand-in is off the machine (config.Load
// refuses them too) or the SAP egress client cannot be built (ADR-0041 As
// built; V071).
func TestSAPAndSFTPClients(t *testing.T) {
	t.Run("SFTP stand-in off the machine", func(t *testing.T) {
		off := config.Config{Walkthrough: config.Walkthrough{SFTP: netip.MustParseAddrPort("10.0.0.1:18022")}}
		err := (&server{cfg: off}).newAPI()
		if err == nil || !strings.Contains(err.Error(), "the walkthrough's SFTP stand-in") {
			t.Errorf("got %v, want the server refused", err)
		}
	})
	t.Run("SMTP stand-in off the machine", func(t *testing.T) {
		off := config.Config{Walkthrough: config.Walkthrough{SMTP: netip.MustParseAddrPort("10.0.0.1:18587")}}
		err := (&server{cfg: off}).newAPI()
		if err == nil || !strings.Contains(err.Error(), "the walkthrough's SMTP stand-in") {
			t.Errorf("got %v, want the server refused", err)
		}
	})
	t.Run("SAP client cannot be built", func(t *testing.T) {
		errNoClient := errors.New("no client")
		failing := &server{sapClient: func(...egress.Option) (*egress.Client, error) { return nil, errNoClient }}
		if err := failing.newAPI(); !errors.Is(err, errNoClient) {
			t.Errorf("got %v, want it to wrap %v", err, errNoClient)
		}
	})
}
