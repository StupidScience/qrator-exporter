package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

type jsonRequest struct {
	Method string `json:"method"`
	Params any    `json:"params"`
	ID     int    `json:"id"`
}

type NewCollectorTestCase struct {
	URL           string
	ClientID      string
	Secret        string
	DomainID      int
	ExpectedError bool
}

var (
	ts          = httptest.NewServer(http.HandlerFunc(qratorTestServer))
	clientIDStr = "123"
	clientID    = 123
	secret      = "12345"
	domainID    = 321
)

var NewCollectorTestCases = []NewCollectorTestCase{
	{
		URL:      ts.URL,
		ClientID: clientIDStr,
		Secret:   secret,
		DomainID: domainID,
	},
	{
		URL:           "http://bad_host",
		ClientID:      clientIDStr,
		Secret:        secret,
		DomainID:      domainID,
		ExpectedError: true,
	},
	{
		URL:           "http://bad host",
		ClientID:      clientIDStr,
		Secret:        secret,
		DomainID:      domainID,
		ExpectedError: true,
	},
	{
		URL:           ts.URL,
		ClientID:      "bad_client_id",
		Secret:        secret,
		DomainID:      domainID,
		ExpectedError: true,
	},
	{
		URL:           ts.URL,
		ClientID:      "312",
		Secret:        secret,
		DomainID:      domainID,
		ExpectedError: true,
	},
	{
		URL:           ts.URL,
		ClientID:      clientIDStr,
		Secret:        "bad_secret",
		DomainID:      domainID,
		ExpectedError: true,
	},
	{
		URL: httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"error":"bad_json","id":1`)
		})).URL,
		ClientID:      clientIDStr,
		Secret:        secret,
		DomainID:      domainID,
		ExpectedError: true,
	},
}

func qratorTestServer(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Qrator-Auth") != secret {
		fmt.Fprint(w, `{"result":null,"error":"ACLException","id":1}`)
		return
	}
	switch r.URL.Path {
	case "/client/123":
		qratorTestServerClient(w, r)
	case "/domain/321":
		qratorTestServerDomain(w, r)
	default:
		fmt.Fprint(w, `{"result":null,"error":"BadRequest","id":1}`)
	}
}

func qratorTestServerClient(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	req := jsonRequest{}
	json.NewDecoder(r.Body).Decode(&req)
	var response string
	switch req.Method {
	case "ping":
		response = `{"result":"pong","error":null,"id":1}`
	case "domains_get":
		response = `{"result":[{"id":321,"name":"www.example.com","status":"online","ip":["1.2.3.4"],"ip_json":{"balancer":"roundrobin","weights":false,"backups":true,"clusters":false,"upstreams":[{"type":"primary","ip":"1.2.3.4","weight":1,"name":""}]},"qratorIp":"1.2.3.4","isService":false,"ports":null}],"error":null,"id":1}`
	}

	fmt.Fprint(w, response)
}

func qratorTestServerDomain(w http.ResponseWriter, r *http.Request) {
	response := `{"result":{"time":1557754384,"bsend":4111803.56044,"brecv":4203930.28571,"bout":19965551.42857,"psend":1772.3022,"precv":1898.25275,"reqspeed":151.68681,"reqlonger10s":657,"reqlonger07s":1123,"reqlonger05s":1899,"reqlonger02s":4073,"reqall":27606,"err50x":16,"err501":0,"err502":0,"err503":0,"err504":14,"ban":0,"ban_api":4,"ban_waf":0,"ban_geo":[],"billable":19},"error":null,"id":1}`
	fmt.Fprint(w, response)
}

func TestNewCollector(t *testing.T) {
	for _, tc := range NewCollectorTestCases {
		_, err := NewCollector(tc.URL, tc.ClientID, tc.Secret)
		if err != nil && !tc.ExpectedError {
			t.Errorf("Error was not expected, got: %v", err)
		} else if tc.ExpectedError && err == nil {
			t.Error("Error was expected, got nil")
		}
	}
}

func TestDomains(t *testing.T) {
	for _, tc := range NewCollectorTestCases {
		c := Collector{
			qratorAPIURL: tc.URL,
			clientID:     clientID,
			auth:         tc.Secret,
		}
		qds, err := c.getQratorDomains()
		if err != nil && !tc.ExpectedError {
			t.Errorf("Error was not expected, got: %v", err)
			continue
		} else if err != nil && tc.ExpectedError {
			continue
		}
		if len(qds) == 0 {
			t.Error("Got no domains. Expected www.example.com")
			continue
		}
		if qds[0].Name != "www.example.com" {
			t.Errorf("Wrong domain. Expected www.example.com, got: %s", qds[0].Name)
			continue
		}
	}
}

func TestDomainStats(t *testing.T) {
	for _, tc := range NewCollectorTestCases {
		c := Collector{
			qratorAPIURL: tc.URL,
			clientID:     clientID,
			auth:         tc.Secret,
		}
		qd := qratorDomain{
			ID: tc.DomainID,
		}
		s, err := c.getQratorDomainStats(qd)
		if err != nil && !tc.ExpectedError {
			t.Errorf("Error was not expected, got: %v", err)
			continue
		} else if err != nil && tc.ExpectedError {
			continue
		}
		if s.Result.Reqlonger10S != 657 {
			t.Errorf("Expected 657 for reqlonger10s, got %d", s.Result.Reqlonger10S)
			continue
		}
	}
}

func TestCurrentDomainStats(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request jsonRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		responses := map[string]string{
			"statistics_current_ip":   `{"result":{"bandwidth":{"input":10,"passed":20,"output":30},"packets":{"input":40,"passed":50,"output":60},"blacklist":{"qrator":1,"api":2,"waf":3,"custom":4}},"error":null,"id":1}`,
			"statistics_current_http": `{"result":{"requests":7,"responses":{"0200_0500":1,"0500_0700":2,"0700_1000":3,"1000_1500":4,"1500_2000":5,"2000_5000":6,"5000_inf":7},"errors":{"total":8,"4xx":9,"501":10,"502":11,"503":12,"504":13}},"error":null,"id":1}`,
			"statistics_billable":     `{"result":14,"error":null,"id":1}`,
		}
		if response, ok := responses[request.Method]; ok {
			fmt.Fprint(w, response)
			return
		}
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()

	c := Collector{qratorAPIURL: server.URL, httpClient: server.Client()}
	stats, err := c.getQratorDomainStats(qratorDomain{ID: 1})
	if err != nil {
		t.Fatalf("get current domain stats: %v", err)
	}
	if stats.metrics.bypassedTraffic != 20 || stats.metrics.outgoingPackets != 60 {
		t.Fatalf("unexpected traffic metrics: %#v", stats.metrics)
	}
	if stats.metrics.requestRate != 7 || stats.metrics.errors[1] != 9 || stats.metrics.bannedIPs[3] != 4 {
		t.Fatalf("unexpected current API metrics: %#v", stats.metrics)
	}
	if stats.metrics.slowRequests[0] != 28 || stats.metrics.slowRequests[3] != 22 {
		t.Fatalf("unexpected slow request rates: %#v", stats.metrics.slowRequests)
	}
	if stats.Result.Reqlonger02S != 28 || stats.Result.Reqlonger10S != 22 {
		t.Fatalf("unexpected compatibility slow request values: %d %d", stats.Result.Reqlonger02S, stats.Result.Reqlonger10S)
	}
	if stats.metrics.billableTraffic != 14 {
		t.Fatalf("unexpected billable traffic: %v", stats.metrics.billableTraffic)
	}
}

func TestBillableStatisticsFailureDoesNotFailDomainScrape(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request jsonRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		switch request.Method {
		case "statistics_current_ip":
			fmt.Fprint(w, `{"result":{"bandwidth":{"input":10,"passed":20,"output":30},"packets":{"input":40,"passed":50,"output":60},"blacklist":{"qrator":1,"api":2,"waf":3,"custom":4}},"error":null,"id":1}`)
		case "statistics_current_http":
			fmt.Fprint(w, `{"result":{"requests":7,"responses":{},"errors":{}},"error":null,"id":1}`)
		case "statistics_billable":
			http.Error(w, "billable statistics are unavailable", http.StatusUnavailableForLegalReasons)
		default:
			http.Error(w, "unexpected method", http.StatusBadRequest)
		}
	}))
	defer server.Close()

	c := Collector{qratorAPIURL: server.URL, httpClient: server.Client()}
	stats, err := c.getQratorDomainStats(qratorDomain{ID: 1, Name: "example.test"})
	if err != nil {
		t.Fatalf("billable failure must not fail domain scrape: %v", err)
	}
	if stats.metrics.bypassedTraffic != 20 || stats.metrics.requestRate != 7 {
		t.Fatalf("current statistics were not preserved: %#v", stats.metrics)
	}
	if stats.metrics.billableTraffic != 0 {
		t.Fatalf("billable traffic = %v, want 0 when API returns 451", stats.metrics.billableTraffic)
	}
}

func TestDescribeDoesNotCallAPI(t *testing.T) {
	c := &Collector{}
	c.initMetrics()
	registry := prometheus.NewRegistry()
	if err := registry.Register(c); err != nil {
		t.Fatalf("register collector: %v", err)
	}
}

func TestHTTPErrorIsReturned(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprint(w, "temporarily unavailable")
	}))
	defer server.Close()

	c := Collector{qratorAPIURL: server.URL, httpClient: server.Client()}
	if _, err := c.qratorCall("client", 1, "ping"); err == nil {
		t.Fatal("expected HTTP error")
	}
}

func TestServiceDomainUsesServiceAPIPath(t *testing.T) {
	var gotPath string
	var pathMu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pathMu.Lock()
		gotPath = r.URL.Path
		pathMu.Unlock()
		var request jsonRequest
		_ = json.NewDecoder(r.Body).Decode(&request)
		switch request.Method {
		case "statistics_current_ip":
			fmt.Fprint(w, `{"result":{"bandwidth":{},"packets":{},"blacklist":{}},"error":null,"id":1}`)
		case "statistics_current_http":
			fmt.Fprint(w, `{"result":{"requests":0,"responses":{},"errors":{}},"error":null,"id":1}`)
		case "statistics_billable":
			fmt.Fprint(w, `{"result":0,"error":null,"id":1}`)
		default:
			http.Error(w, "unexpected method", http.StatusBadRequest)
		}
	}))
	defer server.Close()

	c := Collector{qratorAPIURL: server.URL, httpClient: server.Client()}
	if _, err := c.getQratorDomainStats(qratorDomain{ID: 7, IsService: true}); err != nil {
		t.Fatalf("get service stats: %v", err)
	}
	pathMu.Lock()
	path := gotPath
	pathMu.Unlock()
	if path != "/service/7" {
		t.Fatalf("expected service API path, got %q", gotPath)
	}
}

func TestParseLogLevel(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  slog.Level
	}{
		{name: "default", want: slog.LevelInfo},
		{name: "debug", value: "debug", want: slog.LevelDebug},
		{name: "warning", value: "warning", want: slog.LevelWarn},
		{name: "error", value: "error", want: slog.LevelError},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := parseLogLevel(test.value)
			if err != nil {
				t.Fatalf("parse log level: %v", err)
			}
			if got != test.want {
				t.Fatalf("log level = %v, want %v", got, test.want)
			}
		})
	}
}

func TestParseLogLevelRejectsUnknownValue(t *testing.T) {
	if _, err := parseLogLevel("trace"); err == nil {
		t.Fatal("expected invalid log level error")
	}
}

func TestFailedDomainScrapeLogs(t *testing.T) {
	const token = "synthetic-test-token"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req jsonRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		switch req.Method {
		case "domains_get":
			fmt.Fprint(w, `{"result":[{"name":"example.test","id":42}],"error":null,"id":1}`)
		case "statistics_get":
			http.Error(w, r.Header.Get("X-Qrator-Auth"), http.StatusForbidden)
		default:
			fmt.Fprintf(w, `{"result":null,"error":"ACLException %s","id":1}`, token)
		}
	}))
	defer server.Close()

	for _, level := range []slog.Level{slog.LevelInfo, slog.LevelDebug} {
		t.Run(level.String(), func(t *testing.T) {
			var logs bytes.Buffer
			previous := slog.Default()
			t.Cleanup(func() { slog.SetDefault(previous) })
			slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: level})))
			collector := Collector{qratorAPIURL: server.URL, httpClient: server.Client(), auth: token}
			collector.initMetrics()
			registry := prometheus.NewRegistry()
			registry.MustRegister(&collector)
			if _, err := registry.Gather(); err != nil {
				t.Fatal(err)
			}
			output := logs.String()
			for _, want := range []string{"level=ERROR", "failed to retrieve domain statistics", "domain=example.test", "domain_id=42", "ACLException", "statistics_get returned HTTP 403"} {
				if !strings.Contains(output, want) {
					t.Errorf("missing %q in logs", want)
				}
			}
			if strings.Contains(output, token) {
				t.Error("logs contain the API token")
			}
			for _, detail := range []string{"level=DEBUG", "trying legacy method", "api_method=statistics_current_ip", "status=403", "duration="} {
				if strings.Contains(output, detail) != (level == slog.LevelDebug) {
					t.Errorf("unexpected visibility of %q at %s", detail, level)
				}
			}
		})
	}
}
