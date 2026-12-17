package e2e

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"testing"
	"time"
)

// tryOutPeople is the try-out's people file (scripts/try-it.sh's
// bind_people), which its sign-in stand-in reads.
type tryOutPeople struct {
	People []struct {
		Subject string `json:"subject"`
		Name    string `json:"name"`
	} `json:"people"`
}

// TestCrawlTryOut is the crawl against a running try-out, with the
// story's data: scripts/try-it.sh crawl runs it (docs/try-it.md). It signs
// in through the try-out's sign-in stand-in as each of the people in its
// people file, two at a time, and follows every link each is shown, GET
// alone, at most one page each 250 ms: four a second, of about three API
// calls each and six reads at most, within the API's 50 calls a second of
// a person (04 §4.11). It fails on any finding, which the try-out has
// no known list for, and writes them all to ERP_CRAWL_REPORT. Without
// ERP_CRAWL_URL it is skipped. The workspace's API calls are not recorded:
// the try-out's erp-web is a process of its own (TestCrawl records them).
func TestCrawlTryOut(t *testing.T) {
	addr := os.Getenv("ERP_CRAWL_URL")
	if addr == "" {
		t.Skip("the crawl of a running try-out: scripts/try-it.sh crawl sets ERP_CRAWL_URL")
	}
	base, err := url.Parse(addr)
	if err != nil {
		t.Fatal(err)
	}
	template, people := tryOutClient(t), tryOutActors(t)
	r := newRoutes()
	run, err := crawlEveryone(t.Context(), people, 2, func(p crawlActor) (*crawler, error) {
		hc := personClient(template)
		err := signInOverHTTP(t.Context(), hc, base, os.Getenv("ERP_CRAWL_LOGIN"), p.subject)
		c := newCrawler(p.name, hc, base, r)
		pace := time.NewTicker(250 * time.Millisecond)
		t.Cleanup(pace.Stop)
		c.pace = pace.C
		return c, err
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Log(run.summary())
	all := run.findings()
	report(t, run, all)
	for _, k := range slices.Sorted(maps.Keys(all)) {
		t.Errorf("finding: %s", all[k].literal())
	}
}

// tryOutClient trusts the try-out's own certificate, ERP_CRAWL_CA.
func tryOutClient(t *testing.T) *http.Client {
	t.Helper()
	pem, err := os.ReadFile(os.Getenv("ERP_CRAWL_CA"))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		t.Fatal("ERP_CRAWL_CA: no certificate")
	}
	return &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
}

// tryOutActors are the people of ERP_CRAWL_PEOPLE, by name.
func tryOutActors(t *testing.T) []crawlActor {
	t.Helper()
	b, err := os.ReadFile(os.Getenv("ERP_CRAWL_PEOPLE"))
	if err != nil {
		t.Fatal(err)
	}
	var ro tryOutPeople
	if err := json.Unmarshal(b, &ro); err != nil {
		t.Fatal(err)
	}
	if len(ro.People) == 0 {
		t.Fatal("ERP_CRAWL_PEOPLE: no people")
	}
	actors := make([]crawlActor, len(ro.People))
	for i, p := range ro.People {
		actors[i] = crawlActor{name: p.Name, subject: p.Subject}
	}
	return actors
}
