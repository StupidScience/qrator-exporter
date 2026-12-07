package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

const (
	namespace            = "qrator"
	requestID            = 1
	requestTimeout       = 10 * time.Second
	maxResponseBodyLen   = 16 << 20
	maxConcurrentDomains = 8
)

var defaultHTTPClient = &http.Client{Timeout: requestTimeout}

type qratorRequest struct {
	Method string `json:"method"`
	Params any    `json:"params"`
	ID     int    `json:"id"`
}

type qratorDomain struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	QratorIP  string `json:"qratorIp"`
	IsService bool   `json:"isService"`
}

type qratorDomains struct {
	Domains []qratorDomain `json:"result"`
	Error   string         `json:"error"`
	ID      int            `json:"id"`
}

type legacyStatistics struct {
	Bsend        float64 `json:"bsend"`
	Brecv        float64 `json:"brecv"`
	Bout         float64 `json:"bout"`
	Psend        float64 `json:"psend"`
	Precv        float64 `json:"precv"`
	Reqspeed     float64 `json:"reqspeed"`
	Reqlonger10S int     `json:"reqlonger10s"`
	Reqlonger07S int     `json:"reqlonger07s"`
	Reqlonger05S int     `json:"reqlonger05s"`
	Reqlonger02S int     `json:"reqlonger02s"`
	Reqall       int     `json:"reqall"`
	Err50X       int     `json:"err50x"`
	Err501       int     `json:"err501"`
	Err502       int     `json:"err502"`
	Err503       int     `json:"err503"`
	Err504       int     `json:"err504"`
	Ban          int     `json:"ban"`
	BanAPI       int     `json:"ban_api"`
	BanWAF       int     `json:"ban_waf"`
	Billable     float64 `json:"billable"`
}

// qratorDomainStat keeps the legacy result shape for compatibility with
// callers and tests that use this type directly.
type qratorDomainStat struct {
	Result legacyStatistics `json:"result"`
	Error  string           `json:"error"`
	ID     int              `json:"id"`

	metrics domainMetricValues
}

type domainMetricValues struct {
	bypassedTraffic float64
	incomingTraffic float64
	outgoingTraffic float64
	bypassedPackets float64
	incomingPackets float64
	outgoingPackets float64
	requestRate     float64
	slowRequests    [4]float64
	requestsCount   float64
	errors          [6]float64
	bannedIPs       [4]float64
	billableTraffic float64
}

type qratorResponse struct {
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
	ID     int             `json:"id"`
}

type qratorIPStatistics struct {
	Bandwidth struct {
		Input  float64 `json:"input"`
		Passed float64 `json:"passed"`
		Output float64 `json:"output"`
	} `json:"bandwidth"`
	Packets struct {
		Input  float64 `json:"input"`
		Passed float64 `json:"passed"`
		Output float64 `json:"output"`
	} `json:"packets"`
	Blacklist struct {
		Qrator float64 `json:"qrator"`
		API    float64 `json:"api"`
		WAF    float64 `json:"waf"`
		Custom float64 `json:"custom"`
	} `json:"blacklist"`
}

type qratorHTTPStatistics struct {
	Requests  float64 `json:"requests"`
	Responses struct {
		ZeroToTwo       float64 `json:"0000_0200"`
		TwoToFive       float64 `json:"0200_0500"`
		FiveToSeven     float64 `json:"0500_0700"`
		SevenToTen      float64 `json:"0700_1000"`
		TenToFifteen    float64 `json:"1000_1500"`
		FifteenToTwenty float64 `json:"1500_2000"`
		TwentyToFifty   float64 `json:"2000_5000"`
		OverFifty       float64 `json:"5000_inf"`
	} `json:"responses"`
	Errors struct {
		Total            float64 `json:"total"`
		FourXX           float64 `json:"4xx"`
		FiveHundred      float64 `json:"500"`
		FiveHundredOne   float64 `json:"501"`
		FiveHundredTwo   float64 `json:"502"`
		FiveHundredThree float64 `json:"503"`
		FiveHundredFour  float64 `json:"504"`
	} `json:"errors"`
}

type Collector struct {
	auth         string
	clientID     int
	qratorAPIURL string
	httpClient   *http.Client

	BypassedTraffic   prometheus.GaugeVec
	IncomingTraffic   prometheus.GaugeVec
	OutgoingTraffic   prometheus.GaugeVec
	BypassedPackets   prometheus.GaugeVec
	IncomingPackets   prometheus.GaugeVec
	OutgoingPackets   prometheus.GaugeVec
	RequestRate       prometheus.GaugeVec
	SlowRequestsCount prometheus.GaugeVec
	RequestsCount     prometheus.GaugeVec
	ErrorsCount       prometheus.GaugeVec
	BannedIPs         prometheus.GaugeVec
	BillableTraffic   prometheus.GaugeVec

	totalScrapes             prometheus.Counter
	failedDomainScrapes      prometheus.Counter
	failedDomainStatsScrapes prometheus.Counter
}

// Describe implements prometheus.Collector without performing network calls
// during registration.
func (c *Collector) Describe(ch chan<- *prometheus.Desc) {
	for _, metric := range []*prometheus.GaugeVec{
		&c.BypassedTraffic,
		&c.IncomingTraffic,
		&c.OutgoingTraffic,
		&c.BypassedPackets,
		&c.IncomingPackets,
		&c.OutgoingPackets,
		&c.RequestRate,
		&c.SlowRequestsCount,
		&c.RequestsCount,
		&c.ErrorsCount,
		&c.BannedIPs,
		&c.BillableTraffic,
	} {
		metric.Describe(ch)
	}
	c.totalScrapes.Describe(ch)
	c.failedDomainScrapes.Describe(ch)
	c.failedDomainStatsScrapes.Describe(ch)
}

// Collect implements prometheus.Collector.
func (c *Collector) Collect(ch chan<- prometheus.Metric) {
	c.totalScrapes.Inc()

	domains, err := c.getQratorDomains()
	if err != nil {
		c.failedDomainScrapes.Inc()
		slog.Error("failed to retrieve domains", "client_id", c.clientID, "error", err)
	} else {
		domains = uniqueDomains(domains)
		slog.Debug("retrieved domains", "client_id", c.clientID, "count", len(domains))
	}

	var wg sync.WaitGroup
	semaphore := make(chan struct{}, maxConcurrentDomains)
	for _, domain := range domains {
		semaphore <- struct{}{}
		wg.Add(1)
		go func(domain qratorDomain) {
			defer wg.Done()
			defer func() { <-semaphore }()
			stats, statsErr := c.getQratorDomainStats(domain)
			if statsErr != nil {
				c.failedDomainStatsScrapes.Inc()
				slog.Error("failed to retrieve domain statistics", "domain", domain.Name, "domain_id", domain.ID, "method_class", domainMethodClass(domain), "error", statsErr)
				return
			}
			c.setDomainMetrics(domain.Name, stats)
		}(domain)
	}
	wg.Wait()

	for _, metric := range []*prometheus.GaugeVec{
		&c.BypassedTraffic,
		&c.IncomingTraffic,
		&c.OutgoingTraffic,
		&c.BypassedPackets,
		&c.IncomingPackets,
		&c.OutgoingPackets,
		&c.RequestRate,
		&c.SlowRequestsCount,
		&c.RequestsCount,
		&c.ErrorsCount,
		&c.BannedIPs,
		&c.BillableTraffic,
	} {
		metric.Collect(ch)
	}
	ch <- c.totalScrapes
	ch <- c.failedDomainScrapes
	ch <- c.failedDomainStatsScrapes
}

func domainMethodClass(domain qratorDomain) string {
	if domain.IsService {
		return "service"
	}
	return "domain"
}

func uniqueDomains(domains []qratorDomain) []qratorDomain {
	seen := make(map[string]struct{}, len(domains))
	result := make([]qratorDomain, 0, len(domains))
	for _, domain := range domains {
		key := domain.Name
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, domain)
	}
	return result
}

func (c *Collector) setDomainMetrics(domain string, stats qratorDomainStat) {
	values := stats.metrics
	c.BypassedTraffic.WithLabelValues(domain).Set(values.bypassedTraffic)
	c.IncomingTraffic.WithLabelValues(domain).Set(values.incomingTraffic)
	c.OutgoingTraffic.WithLabelValues(domain).Set(values.outgoingTraffic)
	c.BypassedPackets.WithLabelValues(domain).Set(values.bypassedPackets)
	c.IncomingPackets.WithLabelValues(domain).Set(values.incomingPackets)
	c.OutgoingPackets.WithLabelValues(domain).Set(values.outgoingPackets)
	c.RequestRate.WithLabelValues(domain).Set(values.requestRate)
	c.SlowRequestsCount.WithLabelValues(domain, "0.2").Set(values.slowRequests[0])
	c.SlowRequestsCount.WithLabelValues(domain, "0.5").Set(values.slowRequests[1])
	c.SlowRequestsCount.WithLabelValues(domain, "0.7").Set(values.slowRequests[2])
	c.SlowRequestsCount.WithLabelValues(domain, "1.0").Set(values.slowRequests[3])
	c.RequestsCount.WithLabelValues(domain).Set(values.requestsCount)
	c.ErrorsCount.WithLabelValues(domain, "50X").Set(values.errors[0])
	c.ErrorsCount.WithLabelValues(domain, "4XX").Set(values.errors[1])
	c.ErrorsCount.WithLabelValues(domain, "501").Set(values.errors[2])
	c.ErrorsCount.WithLabelValues(domain, "502").Set(values.errors[3])
	c.ErrorsCount.WithLabelValues(domain, "503").Set(values.errors[4])
	c.ErrorsCount.WithLabelValues(domain, "504").Set(values.errors[5])
	c.BannedIPs.WithLabelValues(domain, "Qrator").Set(values.bannedIPs[0])
	c.BannedIPs.WithLabelValues(domain, "Qrator.API").Set(values.bannedIPs[1])
	c.BannedIPs.WithLabelValues(domain, "WAF").Set(values.bannedIPs[2])
	c.BannedIPs.WithLabelValues(domain, "Custom").Set(values.bannedIPs[3])
	c.BillableTraffic.WithLabelValues(domain).Set(values.billableTraffic)
}

func (c *Collector) qratorPostRequest(methodClass string, id int, method string) (*http.Response, error) {
	reqURL := fmt.Sprintf("%s/%s/%d", strings.TrimRight(c.qratorAPIURL, "/"), methodClass, id)
	body, err := json.Marshal(qratorRequest{Method: method, Params: nil, ID: requestID})
	if err != nil {
		return nil, fmt.Errorf("marshal %s request: %w", method, err)
	}
	req, err := http.NewRequest(http.MethodPost, reqURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create %s request: invalid API URL", method)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.auth != "" {
		req.Header.Set("X-Qrator-Auth", c.auth)
	}
	client := c.httpClient
	if client == nil {
		client = defaultHTTPClient
	}
	response, err := client.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err // The URL in url.Error may contain credentials.
		}
		return nil, fmt.Errorf("execute %s request: %w", method, err)
	}
	return response, nil
}

func (c *Collector) qratorCall(methodClass string, id int, method string) (result json.RawMessage, err error) {
	started := time.Now()
	response, err := c.qratorPostRequest(methodClass, id, method)
	defer func() {
		if !slog.Default().Enabled(context.Background(), slog.LevelDebug) {
			return
		}
		attrs := []any{"api_method", method, "method_class", methodClass, "entity_id", id, "duration", time.Since(started)}
		if response != nil {
			attrs = append(attrs, "status", response.StatusCode)
		}
		if err != nil {
			attrs = append(attrs, "error", err)
		}
		slog.Debug("Curator API call", attrs...)
	}()
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("%s returned HTTP %d %s", method, response.StatusCode, http.StatusText(response.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBodyLen+1))
	if err != nil {
		return nil, fmt.Errorf("read %s response: %w", method, err)
	}
	if len(body) > maxResponseBodyLen {
		return nil, fmt.Errorf("%s response exceeds %d bytes", method, maxResponseBodyLen)
	}
	var envelope qratorResponse
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("decode %s response: %w", method, err)
	}
	if envelope.ID != requestID {
		return nil, fmt.Errorf("%s response has unexpected id %d", method, envelope.ID)
	}
	if message := apiError(envelope.Error); message != "" {
		if c.auth != "" {
			message = strings.ReplaceAll(message, c.auth, "[redacted]")
		}
		return nil, fmt.Errorf("%s API error: %.512s", method, message)
	}
	return envelope.Result, nil
}

func apiError(raw json.RawMessage) string {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return ""
	}
	var message string
	if json.Unmarshal(raw, &message) == nil {
		return message
	}
	var details struct{ Message string }
	if json.Unmarshal(raw, &details) == nil && details.Message != "" {
		return details.Message
	}
	return "unrecognized JSON-RPC error"
}

func (c *Collector) getQratorDomainStats(domain qratorDomain) (qratorDomainStat, error) {
	methodClass := domainMethodClass(domain)
	stats, err := c.getCurrentDomainStats(methodClass, domain)
	if err == nil {
		return stats, nil
	}
	slog.Debug("current domain statistics methods failed, trying legacy method", "domain", domain.Name, "domain_id", domain.ID, "method_class", methodClass, "error", err)
	legacy, legacyErr := c.getLegacyDomainStats(methodClass, domain)
	if legacyErr == nil {
		return legacy, nil
	}
	return qratorDomainStat{}, fmt.Errorf("current statistics: %v; legacy statistics: %w", err, legacyErr)
}

func (c *Collector) getCurrentDomainStats(methodClass string, domain qratorDomain) (qratorDomainStat, error) {
	type result struct {
		method string
		value  json.RawMessage
		err    error
	}
	methods := []string{"statistics_current_ip", "statistics_current_http", "statistics_billable"}
	results := make(chan result, len(methods))
	var wg sync.WaitGroup
	for _, method := range methods {
		wg.Add(1)
		go func(method string) {
			defer wg.Done()
			value, err := c.qratorCall(methodClass, domain.ID, method)
			results <- result{method: method, value: value, err: err}
		}(method)
	}
	wg.Wait()
	close(results)

	var currentIP qratorIPStatistics
	var currentHTTP qratorHTTPStatistics
	var billable float64
	var legacy legacyStatistics
	legacyFound := false
	for response := range results {
		if response.err != nil {
			if response.method == "statistics_billable" {
				slog.Debug("billable statistics unavailable, continuing with other domain metrics", "domain", domain.Name, "domain_id", domain.ID, "method_class", methodClass, "error", response.err)
				continue
			}
			return qratorDomainStat{}, response.err
		}
		if value, ok := decodeLegacyStatistics(response.value); ok {
			legacy = value
			legacyFound = true
			continue
		}
		switch response.method {
		case "statistics_current_ip":
			if err := decodeCurrentStatistics(response.value, domain.ID, &currentIP, "bandwidth"); err != nil {
				return qratorDomainStat{}, fmt.Errorf("decode current IP statistics: %w", err)
			}
		case "statistics_current_http":
			if err := decodeCurrentStatistics(response.value, domain.ID, &currentHTTP, "requests"); err != nil {
				return qratorDomainStat{}, fmt.Errorf("decode current HTTP statistics: %w", err)
			}
		case "statistics_billable":
			if err := json.Unmarshal(response.value, &billable); err != nil {
				slog.Debug("billable statistics response could not be decoded, continuing with other domain metrics", "domain", domain.Name, "domain_id", domain.ID, "method_class", methodClass, "error", fmt.Errorf("decode billable statistics: %w", err))
			}
		}
	}
	if legacyFound {
		stats := qratorDomainStat{Result: legacy}
		populateLegacyMetrics(&stats)
		return stats, nil
	}

	stats := qratorDomainStat{}
	stats.Result.Bsend = currentIP.Bandwidth.Passed
	stats.Result.Brecv = currentIP.Bandwidth.Input
	stats.Result.Bout = currentIP.Bandwidth.Output
	stats.Result.Psend = currentIP.Packets.Passed
	stats.Result.Precv = currentIP.Packets.Input
	stats.Result.Reqspeed = currentHTTP.Requests
	stats.Result.Reqall = int(currentHTTP.Requests)
	stats.Result.Err50X = int(currentHTTP.Errors.Total)
	stats.Result.Err501 = int(currentHTTP.Errors.FiveHundredOne)
	stats.Result.Err502 = int(currentHTTP.Errors.FiveHundredTwo)
	stats.Result.Err503 = int(currentHTTP.Errors.FiveHundredThree)
	stats.Result.Err504 = int(currentHTTP.Errors.FiveHundredFour)
	stats.Result.Ban = int(currentIP.Blacklist.Qrator)
	stats.Result.BanAPI = int(currentIP.Blacklist.API)
	stats.Result.BanWAF = int(currentIP.Blacklist.WAF)
	stats.Result.Billable = billable
	stats.metrics = domainMetricValues{
		bypassedTraffic: currentIP.Bandwidth.Passed,
		incomingTraffic: currentIP.Bandwidth.Input,
		outgoingTraffic: currentIP.Bandwidth.Output,
		bypassedPackets: currentIP.Packets.Passed,
		incomingPackets: currentIP.Packets.Input,
		outgoingPackets: currentIP.Packets.Output,
		requestRate:     currentHTTP.Requests,
		requestsCount:   currentHTTP.Requests,
		errors: [6]float64{
			currentHTTP.Errors.Total,
			currentHTTP.Errors.FourXX,
			currentHTTP.Errors.FiveHundredOne,
			currentHTTP.Errors.FiveHundredTwo,
			currentHTTP.Errors.FiveHundredThree,
			currentHTTP.Errors.FiveHundredFour,
		},
		bannedIPs: [4]float64{
			currentIP.Blacklist.Qrator,
			currentIP.Blacklist.API,
			currentIP.Blacklist.WAF,
			currentIP.Blacklist.Custom,
		},
		billableTraffic: billable,
	}
	stats.metrics.slowRequests[0] = currentHTTP.Responses.TwoToFive + currentHTTP.Responses.FiveToSeven + currentHTTP.Responses.SevenToTen + currentHTTP.Responses.TenToFifteen + currentHTTP.Responses.FifteenToTwenty + currentHTTP.Responses.TwentyToFifty + currentHTTP.Responses.OverFifty
	stats.metrics.slowRequests[1] = currentHTTP.Responses.FiveToSeven + currentHTTP.Responses.SevenToTen + currentHTTP.Responses.TenToFifteen + currentHTTP.Responses.FifteenToTwenty + currentHTTP.Responses.TwentyToFifty + currentHTTP.Responses.OverFifty
	stats.metrics.slowRequests[2] = currentHTTP.Responses.SevenToTen + currentHTTP.Responses.TenToFifteen + currentHTTP.Responses.FifteenToTwenty + currentHTTP.Responses.TwentyToFifty + currentHTTP.Responses.OverFifty
	stats.metrics.slowRequests[3] = currentHTTP.Responses.TenToFifteen + currentHTTP.Responses.FifteenToTwenty + currentHTTP.Responses.TwentyToFifty + currentHTTP.Responses.OverFifty
	stats.Result.Reqlonger02S = int(stats.metrics.slowRequests[0])
	stats.Result.Reqlonger05S = int(stats.metrics.slowRequests[1])
	stats.Result.Reqlonger07S = int(stats.metrics.slowRequests[2])
	stats.Result.Reqlonger10S = int(stats.metrics.slowRequests[3])
	return stats, nil
}

func decodeCurrentStatistics(raw json.RawMessage, resourceID int, target any, directField string) error {
	var values map[string]json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil {
		return err
	}
	if value, ok := values[strconv.Itoa(resourceID)]; ok {
		return json.Unmarshal(value, target)
	}
	if _, ok := values[directField]; ok {
		return json.Unmarshal(raw, target)
	}
	return fmt.Errorf("response does not contain resource %d", resourceID)
}

func decodeLegacyStatistics(raw json.RawMessage) (legacyStatistics, bool) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return legacyStatistics{}, false
	}
	if _, ok := fields["bsend"]; !ok {
		return legacyStatistics{}, false
	}
	var stats legacyStatistics
	if err := json.Unmarshal(raw, &stats); err != nil {
		return legacyStatistics{}, false
	}
	return stats, true
}

func (c *Collector) getLegacyDomainStats(methodClass string, domain qratorDomain) (qratorDomainStat, error) {
	result, err := c.qratorCall(methodClass, domain.ID, "statistics_get")
	if err != nil {
		return qratorDomainStat{}, err
	}
	var stats legacyStatistics
	if err := json.Unmarshal(result, &stats); err != nil {
		return qratorDomainStat{}, fmt.Errorf("decode legacy domain statistics: %w", err)
	}
	response := qratorDomainStat{Result: stats}
	populateLegacyMetrics(&response)
	return response, nil
}

func populateLegacyMetrics(stats *qratorDomainStat) {
	stats.metrics = domainMetricValues{
		bypassedTraffic: stats.Result.Bsend,
		incomingTraffic: stats.Result.Brecv,
		outgoingTraffic: stats.Result.Bout,
		bypassedPackets: stats.Result.Psend,
		incomingPackets: stats.Result.Precv,
		requestRate:     stats.Result.Reqspeed,
		requestsCount:   float64(stats.Result.Reqall),
		slowRequests: [4]float64{
			float64(stats.Result.Reqlonger02S),
			float64(stats.Result.Reqlonger05S),
			float64(stats.Result.Reqlonger07S),
			float64(stats.Result.Reqlonger10S),
		},
		errors: [6]float64{
			float64(stats.Result.Err50X),
			0,
			float64(stats.Result.Err501),
			float64(stats.Result.Err502),
			float64(stats.Result.Err503),
			float64(stats.Result.Err504),
		},
		bannedIPs: [4]float64{
			float64(stats.Result.Ban),
			float64(stats.Result.BanAPI),
			float64(stats.Result.BanWAF),
			0,
		},
		billableTraffic: stats.Result.Billable,
	}
}

func (c *Collector) getQratorDomains() ([]qratorDomain, error) {
	result, err := c.qratorCall("client", c.clientID, "domains_get")
	if err != nil {
		return nil, err
	}
	var domains []qratorDomain
	if err := json.Unmarshal(result, &domains); err != nil {
		return nil, fmt.Errorf("decode domains response: %w", err)
	}
	return domains, nil
}

func (c *Collector) qratorCheck() error {
	result, err := c.qratorCall("client", c.clientID, "ping")
	if err != nil {
		return err
	}
	var ping string
	if err := json.Unmarshal(result, &ping); err != nil {
		return fmt.Errorf("decode ping response: %w", err)
	}
	if ping != "pong" {
		return errors.New("unexpected ping response (expected pong)")
	}
	return nil
}

func validateAPIURL(apiURL string) error {
	parsed, err := url.ParseRequestURI(apiURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return errors.New("invalid API URL")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("unsupported API URL scheme %q", parsed.Scheme)
	}
	return nil
}

// NewCollector creates a collector and verifies API credentials with ping.
func NewCollector(apiURL, clientID, auth string) (*Collector, error) {
	if err := validateAPIURL(apiURL); err != nil {
		return nil, err
	}
	id, err := strconv.Atoi(clientID)
	if err != nil {
		return nil, fmt.Errorf("expected digits only in client id, got %q: %w", clientID, err)
	}
	c := &Collector{
		auth:         auth,
		clientID:     id,
		qratorAPIURL: strings.TrimRight(apiURL, "/"),
		httpClient:   &http.Client{Timeout: requestTimeout},
	}
	c.initMetrics()
	if err := c.qratorCheck(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Collector) initMetrics() {
	c.totalScrapes = prometheus.NewCounter(prometheus.CounterOpts{Namespace: namespace, Name: "exporter_scrapes_total", Help: "Total number of exporter scrapes."})
	c.failedDomainScrapes = prometheus.NewCounter(prometheus.CounterOpts{Namespace: namespace, Name: "exporter_failed_domain_scrapes_total", Help: "Number of scrapes that failed to retrieve the domain list."})
	c.failedDomainStatsScrapes = prometheus.NewCounter(prometheus.CounterOpts{Namespace: namespace, Name: "exporter_failed_domain_stats_scrapes_total", Help: "Number of domain statistics requests that failed."})
	c.BypassedTraffic = *prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: namespace, Name: "bypassed_traffic", Help: "Bypassed traffic in bits per second."}, []string{"domain"})
	c.IncomingTraffic = *prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: namespace, Name: "incoming_traffic", Help: "Incoming traffic in bits per second."}, []string{"domain"})
	c.OutgoingTraffic = *prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: namespace, Name: "outgoing_traffic", Help: "Outgoing traffic in bits per second."}, []string{"domain"})
	c.BypassedPackets = *prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: namespace, Name: "bypassed_packets", Help: "Bypassed packets in packets per second."}, []string{"domain"})
	c.IncomingPackets = *prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: namespace, Name: "incoming_packets", Help: "Incoming packets in packets per second."}, []string{"domain"})
	c.OutgoingPackets = *prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: namespace, Name: "outgoing_packets", Help: "Outgoing packets in packets per second."}, []string{"domain"})
	c.RequestRate = *prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: namespace, Name: "request_rate", Help: "Request rate in requests per second."}, []string{"domain"})
	// Keep the historical label spelling for dashboard compatibility.
	c.SlowRequestsCount = *prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: namespace, Name: "slow_requests_count", Help: "Response rate above the specified duration threshold."}, []string{"domain", "treshold_seconds"})
	c.RequestsCount = *prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: namespace, Name: "requests_count_total", Help: "Request rate returned by the Curator API."}, []string{"domain"})
	c.ErrorsCount = *prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: namespace, Name: "errors_count", Help: "HTTP error rate by code."}, []string{"domain", "code"})
	c.BannedIPs = *prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: namespace, Name: "banned_ip_addresses_count", Help: "Number of IP addresses blocked by source."}, []string{"domain", "source"})
	c.BillableTraffic = *prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: namespace, Name: "billable_traffic", Help: "Billable traffic in megabits per second."}, []string{"domain"})
}
