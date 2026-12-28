package storage

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mixtusmax/norn-api/internal/domain"
)

func TestClickHouseSinkGzipJSONEachRowBatchAndDrain(t *testing.T) {
	var (
		mu       sync.Mutex
		rows     []chUsageRow
		sawQuery string
		sawUser  string
		sawKey   string
		sawGzip  bool
	)
	mockCH := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		sawQuery = r.URL.Query().Get("query")
		sawUser = r.Header.Get("X-ClickHouse-User")
		sawKey = r.Header.Get("X-ClickHouse-Key")
		sawGzip = r.Header.Get("Content-Encoding") == "gzip"
		mu.Unlock()

		gz, err := gzip.NewReader(r.Body)
		if err != nil {
			t.Errorf("gzip reader failed: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer gz.Close()

		sc := bufio.NewScanner(gz)
		for sc.Scan() {
			var row chUsageRow
			if err := json.Unmarshal(sc.Bytes(), &row); err != nil {
				t.Errorf("json row decode failed: %v", err)
				continue
			}
			mu.Lock()
			rows = append(rows, row)
			mu.Unlock()
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer mockCH.Close()

	sink, err := NewClickHouseSink(ClickHouseConfig{
		Endpoint: mockCH.URL,
		Table:    "norn_usage_logs",
		User:     "ingest",
		Password: "secret",
		Client:   mockCH.Client(),
	})
	if err != nil {
		t.Fatalf("NewClickHouseSink failed: %v", err)
	}

	for i := 0; i < 25; i++ {
		if !sink.Enqueue(domain.UsageLog{
			ID:              "req_ch",
			CreatedAt:       time.Now().UTC(),
			UserID:          "usr_1",
			APIKeyID:        "key_1",
			Model:           "claude-sonnet-4-6",
			InboundProtocol: domain.ProtocolOpenAIChat,
			StatusCode:      200,
			InputTokens:     100,
			OutputTokens:    50,
			CostMicros:      1050,
		}) {
			t.Fatalf("enqueue failed unexpectedly at %d", i)
		}
	}

	if err := sink.Flush(context.Background()); err != nil {
		t.Fatalf("Flush failed: %v", err)
	}
	if err := sink.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	flushed, dropped, failed := sink.Stats()
	if flushed != 25 || dropped != 0 || failed != 0 {
		t.Fatalf("unexpected sink stats: flushed=%d dropped=%d failed=%d", flushed, dropped, failed)
	}
	mu.Lock()
	defer mu.Unlock()
	if !sawGzip || sawUser != "ingest" || sawKey != "secret" || !strings.Contains(sawQuery, "INSERT INTO norn_usage_logs FORMAT JSONEachRow") {
		t.Fatalf("unexpected ClickHouse request metadata: gzip=%v user=%q key=%q query=%q", sawGzip, sawUser, sawKey, sawQuery)
	}
	if len(rows) != 25 || rows[0].Model != "claude-sonnet-4-6" || rows[0].CostMicros != 1050 {
		t.Fatalf("unexpected decoded rows: len=%d first=%+v", len(rows), rows[0])
	}
}
