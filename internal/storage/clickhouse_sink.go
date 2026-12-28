package storage

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mixtusmax/norn-api/internal/domain"
)

const (
	clickHouseQueueCap    = 65536
	clickHouseBatchSize   = 5000
	clickHouseFlushPeriod = 1 * time.Second
)

// ClickHouseConfig configures the zero-dependency HTTP JSONEachRow + Gzip async log sink.
type ClickHouseConfig struct {
	Endpoint string
	Table    string
	User     string
	Password string
	Client   *http.Client
}

type chUsageRow struct {
	ID               string `json:"id"`
	CreatedAt        string `json:"created_at"`
	UserID           string `json:"user_id"`
	APIKeyID         string `json:"api_key_id"`
	APIKeyName       string `json:"api_key_name"`
	Model            string `json:"model"`
	ChannelID        string `json:"channel_id"`
	ChannelName      string `json:"channel_name"`
	InboundProtocol  string `json:"inbound_protocol"`
	StatusCode       int    `json:"status_code"`
	StatusLabel      string `json:"status_label"`
	Retried          uint8  `json:"retried"`
	TTFTMs           int    `json:"ttft_ms"`
	DurationMs       int    `json:"duration_ms"`
	InputTokens      int    `json:"input_tokens"`
	CacheReadTokens  int    `json:"cache_read_tokens"`
	CacheWriteTokens int    `json:"cache_write_tokens"`
	OutputTokens     int    `json:"output_tokens"`
	CostMicros       int64  `json:"cost_micros"`
	ErrorSummary     string `json:"error_summary"`
}

// ClickHouseSink asynchronously streams usage logs to ClickHouse using gzipped JSONEachRow HTTP batches.
// Enqueue is strictly non-blocking so an unreachable ClickHouse cluster never back-pressures the gateway.
type ClickHouseSink struct {
	insertURL string
	user      string
	password  string
	client    *http.Client

	queue    chan domain.UsageLog
	flushCh  chan chan struct{}
	stopCh   chan struct{}
	doneCh   chan struct{}
	stopOnce sync.Once

	flushedRows atomic.Int64
	droppedRows atomic.Int64
	failedPosts atomic.Int64
}

// NewClickHouseSink creates and starts a background ClickHouse batch flusher.
func NewClickHouseSink(cfg ClickHouseConfig) (*ClickHouseSink, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	if base == "" {
		return nil, fmt.Errorf("clickhouse endpoint is required")
	}
	table := sanitizeClickHouseIdent(cfg.Table)
	if table == "" {
		table = "norn_usage_logs"
	}
	q := url.Values{}
	q.Set("query", fmt.Sprintf("INSERT INTO %s FORMAT JSONEachRow", table))
	insertURL := base + "/?" + q.Encode()

	client := cfg.Client
	if client == nil {
		client = &http.Client{
			Timeout: 10 * time.Second,
			Transport: &http.Transport{
				MaxIdleConns:        16,
				MaxIdleConnsPerHost: 16,
				IdleConnTimeout:     60 * time.Second,
			},
		}
	}

	s := &ClickHouseSink{
		insertURL: insertURL,
		user:      cfg.User,
		password:  cfg.Password,
		client:    client,
		queue:     make(chan domain.UsageLog, clickHouseQueueCap),
		flushCh:   make(chan chan struct{}, 1),
		stopCh:    make(chan struct{}),
		doneCh:    make(chan struct{}),
	}
	go s.run()
	return s, nil
}

// Enqueue adds a log entry without blocking; drops cleanly with counter increment when queue is saturated.
func (s *ClickHouseSink) Enqueue(e domain.UsageLog) bool {
	select {
	case s.queue <- e:
		return true
	default:
		s.droppedRows.Add(1)
		return false
	}
}

// Flush synchronously waits until all currently queued rows have been posted.
func (s *ClickHouseSink) Flush(ctx context.Context) error {
	ack := make(chan struct{})
	select {
	case s.flushCh <- ack:
	case <-s.doneCh:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-ack:
		return nil
	case <-s.doneCh:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close gracefully drains all queued entries before returning.
func (s *ClickHouseSink) Close() error {
	s.stopOnce.Do(func() { close(s.stopCh) })
	<-s.doneCh
	return nil
}

func (s *ClickHouseSink) Stats() (flushed, dropped, failed int64) {
	return s.flushedRows.Load(), s.droppedRows.Load(), s.failedPosts.Load()
}

func (s *ClickHouseSink) run() {
	defer close(s.doneCh)
	buf := make([]domain.UsageLog, 0, clickHouseBatchSize)
	ticker := time.NewTicker(clickHouseFlushPeriod)
	defer ticker.Stop()

	drainAndPost := func() {
		for {
			select {
			case e := <-s.queue:
				buf = append(buf, e)
				if len(buf) >= clickHouseBatchSize {
					s.postBatch(buf)
					buf = buf[:0]
				}
			default:
				if len(buf) > 0 {
					s.postBatch(buf)
					buf = buf[:0]
				}
				return
			}
		}
	}

	for {
		select {
		case e := <-s.queue:
			buf = append(buf, e)
			if len(buf) >= clickHouseBatchSize {
				s.postBatch(buf)
				buf = buf[:0]
			}
		case <-ticker.C:
			if len(buf) > 0 {
				s.postBatch(buf)
				buf = buf[:0]
			}
		case ack := <-s.flushCh:
			drainAndPost()
			close(ack)
		case <-s.stopCh:
			drainAndPost()
			return
		}
	}
}

func (s *ClickHouseSink) postBatch(batch []domain.UsageLog) {
	var raw bytes.Buffer
	raw.Grow(len(batch) * 192)
	gz := gzip.NewWriter(&raw)
	enc := json.NewEncoder(gz)
	for _, e := range batch {
		ts := e.CreatedAt
		if ts.IsZero() {
			ts = time.Now().UTC()
		}
		var retried uint8
		if e.Retried {
			retried = 1
		}
		_ = enc.Encode(chUsageRow{
			ID:               e.ID,
			CreatedAt:        ts.UTC().Format("2006-01-02 15:04:05.000"),
			UserID:           e.UserID,
			APIKeyID:         e.APIKeyID,
			APIKeyName:       e.APIKeyName,
			Model:            e.Model,
			ChannelID:        e.ChannelID,
			ChannelName:      e.ChannelName,
			InboundProtocol:  string(e.InboundProtocol),
			StatusCode:       e.StatusCode,
			StatusLabel:      e.StatusLabel,
			Retried:          retried,
			TTFTMs:           e.TTFTMs,
			DurationMs:       e.DurationMs,
			InputTokens:      e.InputTokens,
			CacheReadTokens:  e.CacheReadTokens,
			CacheWriteTokens: e.CacheWriteTokens,
			OutputTokens:     e.OutputTokens,
			CostMicros:       e.CostMicros,
			ErrorSummary:     e.ErrorSummary,
		})
	}
	if err := gz.Close(); err != nil {
		s.failedPosts.Add(1)
		return
	}

	req, err := http.NewRequest(http.MethodPost, s.insertURL, &raw)
	if err != nil {
		s.failedPosts.Add(1)
		return
	}
	req.Header.Set("Content-Type", "application/x-ndjson")
	req.Header.Set("Content-Encoding", "gzip")
	if s.user != "" {
		req.Header.Set("X-ClickHouse-User", s.user)
	}
	if s.password != "" {
		req.Header.Set("X-ClickHouse-Key", s.password)
	}

	resp, err := s.client.Do(req)
	if err != nil {
		s.failedPosts.Add(1)
		log.Printf("clickhouse sink post error (%d rows): %v", len(batch), err)
		return
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode >= 300 {
		s.failedPosts.Add(1)
		log.Printf("clickhouse sink HTTP %d (%d rows)", resp.StatusCode, len(batch))
		return
	}
	s.flushedRows.Add(int64(len(batch)))
}

func sanitizeClickHouseIdent(raw string) string {
	var sb strings.Builder
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '.' {
			sb.WriteByte(c)
		}
	}
	return sb.String()
}
