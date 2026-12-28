package observability

import (
	"fmt"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mixtusmax/norn-api/internal/version"
)

// Metrics maintains thread-safe Prometheus counters for Norn API with zero external dependencies.
type Metrics struct {
	startedAt time.Time

	totalRequests    atomic.Int64
	totalErrors      atomic.Int64
	inputTokens      atomic.Int64
	cacheReadTokens  atomic.Int64
	cacheWriteTokens atomic.Int64
	outputTokens     atomic.Int64
	spendMicros      atomic.Int64
	alertsSent       atomic.Int64
	alertsFailed     atomic.Int64

	mu       sync.RWMutex
	byKey    map[reqKey]int64
}

type reqKey struct {
	protocol string
	status   int
}

// ChannelSnapshot captures current DB channel counts for gauge exposition.
type ChannelSnapshot struct {
	Healthy  int
	Degraded int
	Disabled int
}

func NewMetrics(startedAt time.Time) *Metrics {
	return &Metrics{
		startedAt: startedAt,
		byKey:     make(map[reqKey]int64),
	}
}

// RecordGatewayRequest updates thread-safe counters after any chat, messages, responses, gemini, or embeddings call.
func (m *Metrics) RecordGatewayRequest(protocol string, statusCode int, inTok, cacheRead, cacheWrite, outTok int, costMicros int64) {
	m.totalRequests.Add(1)
	if statusCode >= 400 {
		m.totalErrors.Add(1)
	}
	if inTok > 0 {
		m.inputTokens.Add(int64(inTok))
	}
	if cacheRead > 0 {
		m.cacheReadTokens.Add(int64(cacheRead))
	}
	if cacheWrite > 0 {
		m.cacheWriteTokens.Add(int64(cacheWrite))
	}
	if outTok > 0 {
		m.outputTokens.Add(int64(outTok))
	}
	if costMicros > 0 {
		m.spendMicros.Add(costMicros)
	}

	k := reqKey{protocol: protocol, status: statusCode}
	m.mu.Lock()
	m.byKey[k]++
	m.mu.Unlock()
}

// RecordAlert increments outbound alert delivery counters.
func (m *Metrics) RecordAlert(success bool) {
	if success {
		m.alertsSent.Add(1)
	} else {
		m.alertsFailed.Add(1)
	}
}

// RenderPrometheus renders Prometheus exposition format 0.0.4.
func (m *Metrics) RenderPrometheus(dialect string, ch ChannelSnapshot) string {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	var sb strings.Builder
	sb.WriteString("# HELP norn_uptime_seconds Process uptime in seconds.\n")
	sb.WriteString("# TYPE norn_uptime_seconds gauge\n")
	fmt.Fprintf(&sb, "norn_uptime_seconds %.0f\n", time.Since(m.startedAt).Seconds())

	sb.WriteString("# HELP norn_goroutines Active Go goroutines.\n")
	sb.WriteString("# TYPE norn_goroutines gauge\n")
	fmt.Fprintf(&sb, "norn_goroutines %d\n", runtime.NumGoroutine())

	sb.WriteString("# HELP norn_heap_alloc_bytes Current allocated heap bytes.\n")
	sb.WriteString("# TYPE norn_heap_alloc_bytes gauge\n")
	fmt.Fprintf(&sb, "norn_heap_alloc_bytes %d\n", ms.Alloc)

	sb.WriteString("# HELP norn_build_info Build and storage dialect metadata.\n")
	sb.WriteString("# TYPE norn_build_info gauge\n")
	fmt.Fprintf(&sb, "norn_build_info{version=\"%s\",go_version=\"%s\",dialect=\"%s\"} 1\n",
		escLabel(version.Version), escLabel(runtime.Version()), escLabel(dialect))

	sb.WriteString("# HELP norn_channels_total Upstream channels grouped by health state.\n")
	sb.WriteString("# TYPE norn_channels_total gauge\n")
	fmt.Fprintf(&sb, "norn_channels_total{status=\"healthy\"} %d\n", ch.Healthy)
	fmt.Fprintf(&sb, "norn_channels_total{status=\"degraded\"} %d\n", ch.Degraded)
	fmt.Fprintf(&sb, "norn_channels_total{status=\"disabled\"} %d\n", ch.Disabled)

	sb.WriteString("# HELP norn_gateway_requests_total Total routed gateway requests.\n")
	sb.WriteString("# TYPE norn_gateway_requests_total counter\n")
	fmt.Fprintf(&sb, "norn_gateway_requests_total %d\n", m.totalRequests.Load())

	sb.WriteString("# HELP norn_gateway_errors_total Total gateway HTTP 4xx/5xx responses.\n")
	sb.WriteString("# TYPE norn_gateway_errors_total counter\n")
	fmt.Fprintf(&sb, "norn_gateway_errors_total %d\n", m.totalErrors.Load())

	m.mu.RLock()
	keys := make([]reqKey, 0, len(m.byKey))
	for k := range m.byKey {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].protocol != keys[j].protocol {
			return keys[i].protocol < keys[j].protocol
		}
		return keys[i].status < keys[j].status
	})
	if len(keys) > 0 {
		sb.WriteString("# HELP norn_gateway_requests_by_protocol_total Gateway requests by inbound protocol and HTTP status.\n")
		sb.WriteString("# TYPE norn_gateway_requests_by_protocol_total counter\n")
		for _, k := range keys {
			fmt.Fprintf(&sb, "norn_gateway_requests_by_protocol_total{protocol=\"%s\",status=\"%d\"} %d\n",
				escLabel(k.protocol), k.status, m.byKey[k])
		}
	}
	m.mu.RUnlock()

	sb.WriteString("# HELP norn_gateway_tokens_total Total tokens processed by type.\n")
	sb.WriteString("# TYPE norn_gateway_tokens_total counter\n")
	fmt.Fprintf(&sb, "norn_gateway_tokens_total{kind=\"input\"} %d\n", m.inputTokens.Load())
	fmt.Fprintf(&sb, "norn_gateway_tokens_total{kind=\"cache_read\"} %d\n", m.cacheReadTokens.Load())
	fmt.Fprintf(&sb, "norn_gateway_tokens_total{kind=\"cache_write\"} %d\n", m.cacheWriteTokens.Load())
	fmt.Fprintf(&sb, "norn_gateway_tokens_total{kind=\"output\"} %d\n", m.outputTokens.Load())

	sb.WriteString("# HELP norn_gateway_spend_micros_total Cumulative settled gateway spend in micro-USD.\n")
	sb.WriteString("# TYPE norn_gateway_spend_micros_total counter\n")
	fmt.Fprintf(&sb, "norn_gateway_spend_micros_total %d\n", m.spendMicros.Load())

	sb.WriteString("# HELP norn_alert_deliveries_total Alert webhook delivery attempts by result.\n")
	sb.WriteString("# TYPE norn_alert_deliveries_total counter\n")
	fmt.Fprintf(&sb, "norn_alert_deliveries_total{result=\"success\"} %d\n", m.alertsSent.Load())
	fmt.Fprintf(&sb, "norn_alert_deliveries_total{result=\"failure\"} %d\n", m.alertsFailed.Load())

	return sb.String()
}

func escLabel(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, `"`, `\"`)
	v = strings.ReplaceAll(v, "\n", `\n`)
	return v
}

// SanitizeCSVCell neutralizes spreadsheet formula injection (Excel/Sheets DDE) by prefixing dangerous leading bytes.
func SanitizeCSVCell(s string) string {
	if s == "" {
		return ""
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	default:
		return s
	}
}
