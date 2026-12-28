package observability

import (
	"strings"
	"testing"
	"time"
)

func TestPrometheusExpositionAndCSVFormulaSanitization(t *testing.T) {
	m := NewMetrics(time.Now().UTC().Add(-10 * time.Second))
	m.RecordGatewayRequest("openai_chat", 200, 1000, 400, 100, 250, 4500)
	m.RecordGatewayRequest("anthropic_messages", 429, 0, 0, 0, 0, 0)
	m.RecordAlert(true)
	m.RecordAlert(false)

	text := m.RenderPrometheus("sqlite", ChannelSnapshot{Healthy: 2, Degraded: 1, Disabled: 0})
	expected := []string{
		`norn_channels_total{status="healthy"} 2`,
		`norn_channels_total{status="degraded"} 1`,
		`norn_gateway_requests_total 2`,
		`norn_gateway_errors_total 1`,
		`norn_gateway_requests_by_protocol_total{protocol="openai_chat",status="200"} 1`,
		`norn_gateway_tokens_total{kind="cache_read"} 400`,
		`norn_gateway_spend_micros_total 4500`,
		`norn_alert_deliveries_total{result="success"} 1`,
		`norn_alert_deliveries_total{result="failure"} 1`,
	}
	for _, want := range expected {
		if !strings.Contains(text, want) {
			t.Fatalf("missing metric line %q in:\n%s", want, text)
		}
	}

	// CSV formula neutralization
	if got := SanitizeCSVCell("=CMD|' /C calc'!A0"); got != "'=CMD|' /C calc'!A0" {
		t.Fatalf("expected leading '=' neutralized, got %q", got)
	}
	if got := SanitizeCSVCell("+SUM(A1:A2)"); got != "'+SUM(A1:A2)" {
		t.Fatalf("expected leading '+' neutralized, got %q", got)
	}
	if got := SanitizeCSVCell("@evil"); got != "'@evil" {
		t.Fatalf("expected leading '@' neutralized, got %q", got)
	}
	if got := SanitizeCSVCell("claude-sonnet-4-6"); got != "claude-sonnet-4-6" {
		t.Fatalf("expected safe string untouched, got %q", got)
	}
}
