package authn_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/authn"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

func TestDevelopmentIssuer(t *testing.T) {
	dev := authn.NewDevIssuer()
	v, err := authn.New(context.Background(), authn.Development, nil, dev.Static())
	if err != nil {
		t.Fatal(err)
	}
	ten := uuid.New()
	claims, err := v.Verify(context.Background(), dev.Token(ten, "alice"))
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if claims.TenantID != ten {
		t.Errorf("tenant: got %v, want %v", claims.TenantID, ten)
	}
	if claims.Subject != "alice" {
		t.Errorf("subject: got %s, want alice", claims.Subject)
	}
	if claims.Issuer != authn.DevIssuerURL {
		t.Errorf("issuer: got %s, want %s", claims.Issuer, authn.DevIssuerURL)
	}
	// Another dev issuer's key is not trusted; an expired token is refused.
	other := authn.NewDevIssuer()
	if _, err := v.Verify(context.Background(), other.Token(ten, "alice")); err == nil {
		t.Fatal("foreign key accepted")
	}
	dev.Now = func() time.Time { return time.Now().Add(-2 * authn.DevTokenTTL) }
	if _, err := v.Verify(context.Background(), dev.Token(ten, "alice")); err == nil {
		t.Fatal("expired token accepted")
	}
	dev.Now = nil

	// The token endpoint.
	h := dev.Handler()
	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/dev/token", strings.NewReader(body)))
		return rec
	}
	rec := post(`{"tenant_id": "` + ten.String() + `", "subject": "bob"}`)
	var answer struct {
		Token     string
		ExpiresIn int `json:"expires_in"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil {
		t.Fatalf("decode %s: %v", rec.Body, err)
	}
	if rec.Code != 200 || answer.ExpiresIn != 3600 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if claims, err := v.Verify(context.Background(), answer.Token); err != nil || claims.Subject != "bob" {
		t.Fatalf("%+v %v", claims, err)
	}
	for name, body := range map[string]string{
		"not json":        `{`,
		"tenant not uuid": `{"tenant_id": "x", "subject": "bob"}`,
		"no subject":      `{"tenant_id": "` + ten.String() + `"}`,
		"empty subject":   `{"subject": ""}`,
		"sign-in ahead":   `{"subject": "bob", "auth_age_seconds": -1}`,
		"sign-in expired": `{"subject": "bob", "auth_age_seconds": 3601}`,
	} {
		t.Run(name, func(t *testing.T) {
			if rec := post(body); rec.Code != http.StatusBadRequest {
				t.Errorf("%s: got %d, want %d", body, rec.Code, http.StatusBadRequest)
			}
		})
	}
	// Without a tenant the token is an operator's.
	rec = post(`{"subject": "ops"}`)
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil {
		t.Fatalf("decode %s: %v", rec.Body, err)
	}
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if c, err := v.VerifyOperator(context.Background(), answer.Token); err != nil || c.Subject != "ops" {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := v.Verify(context.Background(), answer.Token); err == nil {
		t.Fatal("operator token accepted as a tenant's")
	}
	if _, err := v.VerifyOperator(context.Background(), dev.Token(ten, "alice")); err == nil {
		t.Fatal("tenant token accepted as an operator's")
	}
}

// TestDevelopmentSignIn: a development token shows a sign-in just now with
// a second factor, which the issuer is registered as proving, so it
// passes a step-up; its request may ask for an older sign-in or other
// methods, to show what a step-up refuses.
func TestDevelopmentSignIn(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	dev := authn.NewDevIssuer()
	dev.Now = func() time.Time { return now }
	v, err := authn.New(context.Background(), authn.Development, nil, dev.Static())
	if err != nil {
		t.Fatal(err)
	}
	ten := uuid.New()
	rule := authn.StepUp{MaxAge: 5 * time.Minute}
	minted := func(t *testing.T, body string) reqctx.Claims {
		t.Helper()
		rec := httptest.NewRecorder()
		dev.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/dev/token", strings.NewReader(body)))
		var answer struct{ Token string }
		if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("mint: got %d %s, want a token", rec.Code, rec.Body)
		}
		c, err := v.Verify(context.Background(), answer.Token)
		if err != nil {
			t.Fatalf("verify: %v", err)
		}
		return c
	}
	for _, c := range []struct {
		name, body string
		authTime   time.Time
		amr        string
		passes     bool
	}{
		{"by default", `{"subject": "ada"}`, now, "pwd mfa", true},
		{"signed in ten minutes ago", `{"subject": "ada", "auth_age_seconds": 600}`, now.Add(-10 * time.Minute), "pwd mfa", false},
		{"with a password alone", `{"subject": "ada", "amr": ["pwd"]}`, now, "pwd", false},
		{"by no method named", `{"subject": "ada", "amr": []}`, now, "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := minted(t, `{"tenant_id": "`+ten.String()+`", `+strings.TrimPrefix(c.body, "{"))
			if !got.AuthTime.Equal(c.authTime) {
				t.Errorf("auth_time: got %v, want %v", got.AuthTime, c.authTime)
			}
			if amr := strings.Join(got.AMR, " "); amr != c.amr {
				t.Errorf("amr: got %q, want %q", amr, c.amr)
			}
			if err := authn.CheckStepUp(got, rule, now); (err == nil) != c.passes {
				t.Errorf("step-up: got %v, want passing %v", err, c.passes)
			}
		})
	}
	t.Run("Token", func(t *testing.T) {
		c, err := v.Verify(context.Background(), dev.Token(ten, "ada"))
		if err != nil {
			t.Fatal(err)
		}
		if err := authn.CheckStepUp(c, rule, now); err != nil {
			t.Errorf("step-up: got %v, want passing", err)
		}
		if c.MFA.Required {
			t.Error("multi-factor: got required of every request, want the values alone")
		}
	})
}
