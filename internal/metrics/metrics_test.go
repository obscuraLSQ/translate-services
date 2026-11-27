package metrics

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

func gatheredValue(t *testing.T, m *monitor, name string, labels map[string]string) float64 {
	t.Helper()
	families, err := m.registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, family := range families {
		if family.GetName() != name {
			continue
		}
		for _, metric := range family.Metric {
			if len(metric.Label) != len(labels) {
				continue
			}
			match := true
			for _, label := range metric.Label {
				if value, ok := labels[label.GetName()]; !ok || value != label.GetValue() {
					match = false
				}
			}
			if match {
				if metric.Counter != nil {
					return metric.Counter.GetValue()
				}
				return metric.GetGauge().GetValue()
			}
		}
	}
	return 0
}

func TestIndependentRegistryAndProcessClock(t *testing.T) {
	previous := newMonitor(time.Now().Add(-time.Minute))
	fresh := newMonitor(time.Now())
	if got := gatheredValue(t, previous, "translation_uptime_seconds", nil); got < 60 {
		t.Fatalf("previous uptime=%v", got)
	}
	if got := gatheredValue(t, fresh, "translation_uptime_seconds", nil); got < 0 || got >= 5 {
		t.Fatalf("fresh uptime=%v", got)
	}
	if got := gatheredValue(t, fresh, "translation_service_online", nil); got != 1 {
		t.Fatalf("online=%v", got)
	}
	// Repeated handlers share one registry instead of re-registering collectors.
	for range 2 {
		w := httptest.NewRecorder()
		Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), "translation_uptime_seconds ") || strings.Contains(w.Body.String(), "deeplx_requests_total") {
			t.Fatalf("invalid metrics response: status=%d", w.Code)
		}
	}
}

func TestUpstreamCountsOnlySentAttempts(t *testing.T) {
	const service = "unit_upstream"
	labels := map[string]string{"service": service, "outcome": "error"}
	before := gatheredValue(t, global, "translation_upstream_requests_total", labels)
	beforeChars := gatheredValue(t, global, "translation_upstream_characters_total", map[string]string{"service": service})
	canceledInQueue := NewUpstreamCall(service, 50)
	canceledInQueue.Finish(errors.New("canceled before send"))
	if got := gatheredValue(t, global, "translation_upstream_requests_total", labels); got != before {
		t.Fatalf("unsent attempt counted: %v", got-before)
	}
	call := NewUpstreamCall(service, 7)
	call.Start()
	call.Finish(errors.New("provider error"))
	if got := gatheredValue(t, global, "translation_upstream_requests_total", labels); got != before+1 {
		t.Fatalf("attempts delta=%v", got-before)
	}
	if got := gatheredValue(t, global, "translation_upstream_characters_total", map[string]string{"service": service}); got != beforeChars+7 {
		t.Fatalf("submitted characters delta=%v", got-beforeChars)
	}
}

func TestConcurrentCountersAndCircuitState(t *testing.T) {
	const service = "unit_concurrent"
	before := gatheredValue(t, global, "translation_cache_lookups_total", map[string]string{"service": service, "mode": "batch", "outcome": "hit"})
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() { ObserveCache(service, "batch", true) })
	}
	wg.Wait()
	if got := gatheredValue(t, global, "translation_cache_lookups_total", map[string]string{"service": service, "mode": "batch", "outcome": "hit"}); got != before+32 {
		t.Fatalf("cache hits delta=%v", got-before)
	}
	next := time.Now().Add(time.Hour)
	SetCircuit(service, true, true, next)
	labels := map[string]string{"service": service}
	if gatheredValue(t, global, "translation_quota_circuit_open", labels) != 1 || gatheredValue(t, global, "translation_quota_probe_in_progress", labels) != 1 || gatheredValue(t, global, "translation_quota_next_probe_timestamp_seconds", labels) != float64(next.Unix()) {
		t.Fatal("open circuit metrics disagree with owner state")
	}
	SetCircuit(service, false, false, time.Time{})
	if gatheredValue(t, global, "translation_quota_circuit_open", labels) != 0 || gatheredValue(t, global, "translation_quota_next_probe_timestamp_seconds", labels) != 0 {
		t.Fatal("recovered circuit retained old gauges")
	}
}

func TestProcessMetricsRestart(t *testing.T) {
	const marker = "TRANSLATION_METRICS_TEST_CHILD"
	if os.Getenv(marker) == "1" {
		_ = json.NewEncoder(os.Stdout).Encode(map[string]float64{
			"uptime":   UptimeSeconds(),
			"online":   gatheredValue(t, global, "translation_service_online", nil),
			"requests": gatheredValue(t, global, "translation_fallback_total", map[string]string{"service": "restart", "reason": "transient"}),
		})
		os.Exit(0)
	}
	ObserveFallback("restart", "transient")
	for range 2 {
		cmd := exec.Command(os.Args[0], "-test.run=^TestProcessMetricsRestart$")
		cmd.Env = append(os.Environ(), marker+"=1")
		data, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("child process: %v: %s", err, data)
		}
		var state map[string]float64
		if err := json.Unmarshal(data, &state); err != nil {
			t.Fatalf("child metrics: %v: %s", err, data)
		}
		if state["uptime"] < 0 || state["uptime"] >= 5 || state["online"] != 1 || state["requests"] != 0 {
			t.Fatalf("new process inherited monitoring state: %v", state)
		}
	}
}
