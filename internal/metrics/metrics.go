// Package metrics owns process-local monitoring. Business packages depend on this
// package; it deliberately imports no configuration, provider, cache or HTTP framework.
package metrics

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// The registry and start time are initialized once per process, never per server
// or scrape. They are neither persisted nor registered with the default registry.
var global = newMonitor(time.Now())

type monitor struct {
	registry       *prometheus.Registry
	startedAt      time.Time
	httpRequests   *prometheus.CounterVec
	httpDuration   *prometheus.HistogramVec
	upstream       *prometheus.CounterVec
	upstreamTime   *prometheus.HistogramVec
	characters     *prometheus.CounterVec
	lastSuccess    *prometheus.GaugeVec
	cacheEnabled   *prometheus.GaugeVec
	cacheLookups   *prometheus.CounterVec
	shared         *prometheus.CounterVec
	circuitOpen    *prometheus.GaugeVec
	probing        *prometheus.GaugeVec
	nextProbe      *prometheus.GaugeVec
	probes         *prometheus.CounterVec
	fallbacks      *prometheus.CounterVec
	invalidResults *prometheus.CounterVec
}

func newMonitor(started time.Time) *monitor {
	counter := func(name, help string, labels ...string) *prometheus.CounterVec {
		return prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: "translation", Name: name, Help: help}, labels)
	}
	gauge := func(name, help string) *prometheus.GaugeVec {
		return prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: "translation", Name: name, Help: help}, []string{"service"})
	}
	m := &monitor{
		registry: prometheus.NewRegistry(), startedAt: started,
		httpRequests:   counter("http_requests_total", "Completed application HTTP requests, excluding metrics and health checks.", "route", "method", "code"),
		httpDuration:   prometheus.NewHistogramVec(prometheus.HistogramOpts{Namespace: "translation", Name: "http_request_duration_seconds", Help: "Application HTTP request duration.", Buckets: prometheus.DefBuckets}, []string{"route", "method"}),
		upstream:       counter("upstream_requests_total", "Completed upstream attempts including provider errors; cache hits and queue cancellations are excluded.", "service", "outcome"),
		upstreamTime:   prometheus.NewHistogramVec(prometheus.HistogramOpts{Namespace: "translation", Name: "upstream_request_duration_seconds", Help: "Upstream attempt duration including response parsing, excluding throttle and retry waits.", Buckets: prometheus.DefBuckets}, []string{"service"}),
		characters:     counter("upstream_characters_total", "Unicode characters submitted on upstream attempts, including failures and retries; not official billing.", "service"),
		lastSuccess:    gauge("upstream_last_success_timestamp_seconds", "Unix timestamp of the last successful provider response; does not imply batch validity."),
		cacheEnabled:   gauge("cache_enabled", "Whether the service has an enabled Redis cache decorator (1 or 0)."),
		cacheLookups:   counter("cache_lookups_total", "Logical Redis translation lookups; errors and invalid entries count as misses.", "service", "mode", "outcome"),
		shared:         counter("shared_results_total", "Completed in-flight result reuses, including shared errors; excludes canceled waiters and Redis hits.", "service", "layer"),
		circuitOpen:    gauge("quota_circuit_open", "Whether the service's monthly quota circuit is open (1 or 0)."),
		probing:        gauge("quota_probe_in_progress", "Whether a real request is probing the service (1 or 0)."),
		nextProbe:      gauge("quota_next_probe_timestamp_seconds", "Earliest Unix time for a real request to probe; zero means no open circuit."),
		probes:         counter("quota_probes_total", "Completed monthly probes, counted after translation result validation.", "service", "outcome"),
		fallbacks:      counter("fallback_total", "Requests advanced past a tier, including bypasses of open quota circuits.", "service", "reason"),
		invalidResults: counter("invalid_results_total", "Rejected provider batch results (count mismatch, empty or invalid translation).", "service"),
	}
	m.registry.MustRegister(
		collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "translation_service_online", Help: "The running application can expose metrics; use scrape up to detect offline targets."}, func() float64 { return 1 }),
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "translation_uptime_seconds", Help: "Time since this process initialized monitoring; resets on restart."}, func() float64 { return time.Since(m.startedAt).Seconds() }),
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "translation_process_start_time_seconds", Help: "Unix time when this process initialized monitoring."}, func() float64 { return float64(m.startedAt.UnixNano()) / 1e9 }),
		m.httpRequests, m.httpDuration, m.upstream, m.upstreamTime, m.characters, m.lastSuccess,
		m.cacheEnabled, m.cacheLookups, m.shared, m.circuitOpen, m.probing, m.nextProbe, m.probes, m.fallbacks, m.invalidResults,
	)
	return m
}

// ServiceName resolves the actual provider/model tier through optional structural
// capability. Providers own model mapping; request model strings are never labels.
func ServiceName(service any, model string) string {
	if named, ok := service.(interface{ MetricsService(string) string }); ok {
		return named.MetricsService(model)
	}
	if named, ok := service.(interface{ GetName() string }); ok {
		return strings.ToLower(named.GetName())
	}
	return "unknown"
}

func Handler() http.Handler {
	return promhttp.HandlerFor(global.registry, promhttp.HandlerOpts{})
}

func UptimeSeconds() float64 { return time.Since(global.startedAt).Seconds() }

func ObserveHTTP(route, method string, code int, elapsed time.Duration) {
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodOptions, http.MethodHead, http.MethodPut, http.MethodDelete, http.MethodPatch:
	default:
		method = "other"
	}
	global.httpRequests.WithLabelValues(route, method, strconv.Itoa(code)).Inc()
	global.httpDuration.WithLabelValues(route, method).Observe(elapsed.Seconds())
}

// UpstreamCall starts only immediately before client.Do. Finish is a no-op for
// input errors or cancellation while waiting for the provider's request gate.
// A call is owned by one goroutine; create one for each actual retry attempt.
type UpstreamCall struct {
	service string
	chars   int
	started time.Time
}

func NewUpstreamCall(service string, characters int) *UpstreamCall {
	return &UpstreamCall{service: service, chars: characters}
}

func (c *UpstreamCall) Start() {
	c.started = time.Now()
	global.characters.WithLabelValues(c.service).Add(float64(c.chars))
}

func (c *UpstreamCall) Finish(err error) {
	if c.started.IsZero() {
		return
	}
	outcome := "success"
	if err != nil {
		outcome = "error"
	} else {
		global.lastSuccess.WithLabelValues(c.service).SetToCurrentTime()
	}
	global.upstream.WithLabelValues(c.service, outcome).Inc()
	global.upstreamTime.WithLabelValues(c.service).Observe(time.Since(c.started).Seconds())
}

func SetCacheEnabled(service string, enabled bool) {
	global.cacheEnabled.WithLabelValues(service).Set(flag(enabled))
}

func ObserveCache(service, mode string, hit bool) {
	SetCacheEnabled(service, true)
	outcome := "miss"
	if hit {
		outcome = "hit"
	}
	global.cacheLookups.WithLabelValues(service, mode, outcome).Inc()
}

func ObserveShared(service, layer string) {
	global.shared.WithLabelValues(service, layer).Inc()
}

// SetCircuit must be called while the owner's circuit lock is held, keeping
// concurrent state transitions in the same order as their published gauges.
func SetCircuit(service string, open, probing bool, next time.Time) {
	global.circuitOpen.WithLabelValues(service).Set(flag(open))
	global.probing.WithLabelValues(service).Set(flag(probing))
	seconds := float64(0)
	if open && !next.IsZero() {
		seconds = float64(next.Unix())
	}
	global.nextProbe.WithLabelValues(service).Set(seconds)
}

func ObserveProbe(service, outcome string)   { global.probes.WithLabelValues(service, outcome).Inc() }
func ObserveFallback(service, reason string) { global.fallbacks.WithLabelValues(service, reason).Inc() }
func ObserveInvalidResult(service string)    { global.invalidResults.WithLabelValues(service).Inc() }

func flag(value bool) float64 {
	if value {
		return 1
	}
	return 0
}
