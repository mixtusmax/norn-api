package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mixtusmax/norn-api/internal/config"
	"github.com/mixtusmax/norn-api/internal/server"
	"github.com/mixtusmax/norn-api/internal/storage"
)

func main() {
	concurrency := flag.Int("c", 100, "concurrency workers")
	totalReqs := flag.Int("n", 5000, "total requests")
	stream := flag.Bool("stream", false, "SSE streaming mode")
	capped := flag.Bool("capped", false, "use hard-capped API key ($10000 cap)")
	numChannels := flag.Int("channels", 1, "number of provisioned upstream channels")
	slowMs := flag.Int("slow-ms", 0, "simulate slow upstream SSE stream duration in ms (for long-connection memory profiling)")
	promptKB := flag.Int("prompt-kb", 0, "pad prompt payload size in KiB to verify zero-retention SSE heap diet")
	flag.Parse()

	// 1. Ultra-fast mock upstream (keep-alive enabled, minimal allocs)
	upMux := http.NewServeMux()
	nonStreamResp := []byte(`{"id":"chatcmpl_bench","object":"chat.completion","model":"gpt-5.2-codex","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":120,"completion_tokens":30,"prompt_tokens_details":{"cached_tokens":60}}}`)
	sseResp := []byte("data: {\"id\":\"chatcmpl_b\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hello \"}}]}\n\ndata: {\"id\":\"chatcmpl_b\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"world\"}}],\"usage\":{\"prompt_tokens\":120,\"completion_tokens\":30,\"prompt_tokens_details\":{\"cached_tokens\":60}}}\n\ndata: [DONE]\n\n")

	upMux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_ = r.Body.Close()
		if *stream {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			if *slowMs > 0 {
				fl, _ := w.(http.Flusher)
				_, _ = w.Write([]byte("data: {\"id\":\"chatcmpl_b\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hello \"}}]}\n\n"))
				if fl != nil {
					fl.Flush()
				}
				time.Sleep(time.Duration(*slowMs) * time.Millisecond)
				_, _ = w.Write([]byte("data: {\"id\":\"chatcmpl_b\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"world\"}}],\"usage\":{\"prompt_tokens\":120,\"completion_tokens\":30}}\n\ndata: [DONE]\n\n"))
				if fl != nil {
					fl.Flush()
				}
				return
			}
			_, _ = w.Write(sseResp)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(nonStreamResp)
	})
	upLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	upSrv := &http.Server{Handler: upMux}
	go func() { _ = upSrv.Serve(upLn) }()
	defer upSrv.Close()
	upURL := "http://" + upLn.Addr().String()

	// 2. Real Norn API Server over disk SQLite WAL (exact production config)
	tmpDir, err := os.MkdirTemp("", "norn-bench-*")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(tmpDir)

	cfg := config.Config{
		Addr:                  "127.0.0.1:0",
		PublicOrigin:          "http://127.0.0.1",
		SiteName:              "Norn Bench",
		Env:                   "production",
		DataFile:              filepath.Join(tmpDir, "bench.db"),
		MasterKey:             "bench-master-key-32-bytes-secure!",
		AllowPrivateUpstreams: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")},
		FailoverBudget:        1,
		StickyWindowSec:       900,
		MaxBodyBytes:          10 << 20,
		MetricsToken:          "bench-metrics",
	}
	st, err := storage.Open(context.Background(), cfg)
	if err != nil {
		panic(err)
	}
	defer st.Close()
	handler, err := server.New(cfg, st)
	if err != nil {
		panic(err)
	}
	gwLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	gwSrv := &http.Server{Handler: handler}
	go func() { _ = gwSrv.Serve(gwLn) }()
	defer gwSrv.Close()
	gwURL := "http://" + gwLn.Addr().String()

	// 3. Provision root admin, channel, and high-RPM API key
	jar, _ := cookiejar.New(nil)
	adminHTTP := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	postJSON := func(path, body string) []byte {
		resp, err := adminHTTP.Post(gwURL+path, "application/json", bytes.NewBufferString(body))
		if err != nil {
			panic(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode >= 300 {
			panic(fmt.Sprintf("%s -> HTTP %d: %s", path, resp.StatusCode, string(b)))
		}
		return b
	}
	postJSON("/api/v1/auth/setup", `{"username":"benchadmin","email":"bench@norn.dev","password":"StrongPassword123!","site_name":"Norn Bench"}`)
	postJSON("/api/v1/channels", fmt.Sprintf(`{"name":"fast-up-0","provider":"openai","protocol":"openai_chat","base_url":"%s","api_key":"sk-up-bench","groups":["enterprise","default"],"models":["gpt-5.2-codex"],"status":"healthy","priority":100,"weight":100}`, upURL))
	for i := 1; i < *numChannels; i++ {
		postJSON("/api/v1/channels", fmt.Sprintf(`{"name":"extra-ch-%d","provider":"openai","protocol":"openai_chat","base_url":"%s","api_key":"sk-up-bench-%d","groups":["group-%d"],"models":["model-%d"],"status":"healthy","priority":10,"weight":100}`, i, upURL, i, i%20, i))
	}
	capUSD := 0
	if *capped {
		capUSD = 10000
	}
	keyRaw := postJSON("/api/v1/keys", fmt.Sprintf(`{"name":"bench-key","tenant_group":"enterprise","allowed_models":["*"],"cap_usd":%d,"rpm_limit":10000000}`, capUSD))
	var kOut struct {
		RawSecret string `json:"raw_secret"`
	}
	_ = json.Unmarshal(keyRaw, &kOut)

	// 4. Fire high-concurrency load with pooled HTTP transport
	tr := &http.Transport{
		MaxIdleConns:        *concurrency * 2,
		MaxIdleConnsPerHost: *concurrency * 2,
		MaxConnsPerHost:     *concurrency * 2,
		IdleConnTimeout:     60 * time.Second,
	}
	client := &http.Client{Transport: tr, Timeout: 30 * time.Second}

	msgText := "ping"
	if *promptKB > 0 {
		msgText = strings.Repeat("a", *promptKB*1024)
	}
	payload := []byte(fmt.Sprintf(`{"model":"gpt-5.2-codex","messages":[{"role":"user","content":"%s"}]}`, msgText))
	if *stream {
		payload = []byte(fmt.Sprintf(`{"model":"gpt-5.2-codex","stream":true,"messages":[{"role":"user","content":"%s"}]}`, msgText))
	}

	// Warmup 50 reqs (skip slow sleep warmup if slow-ms > 0)
	warmCount := 50
	if *slowMs > 0 {
		warmCount = 2
	}
	for i := 0; i < warmCount; i++ {
		req, _ := http.NewRequest(http.MethodPost, gwURL+"/v1/chat/completions", bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+kOut.RawSecret)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
		}
	}

	var peakHeapBytes atomic.Uint64
	var peakGoroutines atomic.Int64
	memStop := make(chan struct{})
	if *slowMs > 0 {
		runtime.GC()
		go func() {
			tk := time.NewTicker(100 * time.Millisecond)
			defer tk.Stop()
			for {
				select {
				case <-memStop:
					return
				case <-tk.C:
					var ms runtime.MemStats
					runtime.ReadMemStats(&ms)
					for {
						cur := peakHeapBytes.Load()
						if ms.HeapAlloc <= cur || peakHeapBytes.CompareAndSwap(cur, ms.HeapAlloc) {
							break
						}
					}
					g := int64(runtime.NumGoroutine())
					for {
						cur := peakGoroutines.Load()
						if g <= cur || peakGoroutines.CompareAndSwap(cur, g) {
							break
						}
					}
				}
			}
		}()
	}

	latencies := make([]int64, *totalReqs)
	var (
		okCount, errCount, status5xx, status4xx atomic.Int64
		idxCounter                              atomic.Int64
		wg                                      sync.WaitGroup
	)

	start := time.Now()
	for w := 0; w < *concurrency; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(idxCounter.Add(1) - 1)
				if i >= *totalReqs {
					return
				}
				t0 := time.Now()
				req, _ := http.NewRequest(http.MethodPost, gwURL+"/v1/chat/completions", bytes.NewReader(payload))
				req.Header.Set("Authorization", "Bearer "+kOut.RawSecret)
				req.Header.Set("Content-Type", "application/json")
				resp, err := client.Do(req)
				if err != nil {
					errCount.Add(1)
					latencies[i] = time.Since(t0).Microseconds()
					continue
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
				latencies[i] = time.Since(t0).Microseconds()
				switch {
				case resp.StatusCode == http.StatusOK:
					okCount.Add(1)
				case resp.StatusCode >= 500:
					status5xx.Add(1)
				default:
					status4xx.Add(1)
				}
			}
		}()
	}
	wg.Wait()
	elapsed := time.Since(start)
	close(memStop)

	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	pct := func(p float64) float64 {
		idx := int(float64(len(latencies)-1) * p)
		return float64(latencies[idx]) / 1000.0
	}

	rps := float64(*totalReqs) / elapsed.Seconds()
	mode := "json"
	if *stream {
		mode = "sse"
	}
	if *capped {
		mode += "+cap"
	}
	fmt.Printf("MODE=%-8s CH=%-3d C=%-4d N=%-5d | RPS=%8.1f | OK=%d ERR=%d 4xx=%d 5xx=%d | p50=%6.2fms p95=%6.2fms p99=%6.2fms max=%7.2fms | elapsed=%v\n",
		mode, *numChannels, *concurrency, *totalReqs, rps, okCount.Load(), errCount.Load(), status4xx.Load(), status5xx.Load(),
		pct(0.50), pct(0.95), pct(0.99), pct(1.0), elapsed.Round(time.Millisecond))

	// Verify 100% strongly-consistent persistence after batch flush
	stats, err := st.GetOverviewStats(context.Background(), time.Now().UTC().Add(-1*time.Hour))
	if err != nil || stats.Requests24h < int(okCount.Load()) {
		fmt.Fprintf(os.Stderr, "PERSISTENCE CHECK FAILED: expected >= %d persisted logs, got %d (err=%v)\n", okCount.Load(), stats.Requests24h, err)
		os.Exit(1)
	}
	users, _ := st.ListUsers(context.Background())
	if len(users) > 0 && users[0].SpentMicros == 0 {
		fmt.Fprintf(os.Stderr, "SETTLEMENT CHECK FAILED: expected non-zero spent_micros after %d requests\n", okCount.Load())
		os.Exit(1)
	}
	fmt.Printf("  └─ verified persisted_logs=%d spent=$%.4f remaining_balance=$%.4f\n",
		stats.Requests24h, users[0].SpentUSD, users[0].BalanceUSD)
	if *slowMs > 0 {
		peakMB := float64(peakHeapBytes.Load()) / (1024 * 1024)
		kbPerStream := float64(peakHeapBytes.Load()) / 1024.0 / float64(*concurrency)
		fmt.Printf("  └─ long-SSE profile: peak_heap=%.1fMB (~%.1f KB/concurrent-stream, incl. client+mock+gateway) peak_goroutines=%d prompt=%dKB slow=%dms\n",
			peakMB, kbPerStream, peakGoroutines.Load(), *promptKB, *slowMs)
	}
}
