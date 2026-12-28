package cluster

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// startMockRESP2Server spins up a lightweight in-process RESP2 TCP server supporting
// PING, AUTH, SELECT, SET, INCRBY, PUBLISH, SUBSCRIBE, and our GCRA + Lease EVAL scripts.
func startMockRESP2Server(t *testing.T) (addr string, closeFn func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock redis: %v", err)
	}

	var (
		mu      sync.Mutex
		kv      = map[string]int64{}
		subs    = map[net.Conn]*bufio.Writer{}
		closing bool
	)

	readCmd := func(r *bufio.Reader) ([]string, error) {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "*") {
			return nil, fmt.Errorf("bad RESP array: %q", line)
		}
		n, err := strconv.Atoi(line[1:])
		if err != nil {
			return nil, err
		}
		args := make([]string, n)
		for i := 0; i < n; i++ {
			lenLine, err := r.ReadString('\n')
			if err != nil {
				return nil, err
			}
			l, err := strconv.Atoi(strings.TrimSpace(lenLine)[1:])
			if err != nil {
				return nil, err
			}
			buf := make([]byte, l+2)
			if _, err := io.ReadFull(r, buf); err != nil {
				return nil, err
			}
			args[i] = string(buf[:l])
		}
		return args, nil
	}

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer func() {
					mu.Lock()
					delete(subs, conn)
					mu.Unlock()
					_ = conn.Close()
				}()
				r := bufio.NewReader(conn)
				w := bufio.NewWriter(conn)
				for {
					args, err := readCmd(r)
					if err != nil || len(args) == 0 {
						return
					}
					cmd := strings.ToUpper(args[0])
					switch cmd {
					case "PING":
						_, _ = w.WriteString("+PONG\r\n")
					case "AUTH", "SELECT":
						_, _ = w.WriteString("+OK\r\n")
					case "SET":
						mu.Lock()
						val, _ := strconv.ParseInt(args[2], 10, 64)
						nx := len(args) >= 4 && strings.ToUpper(args[3]) == "NX"
						if _, exists := kv[args[1]]; !nx || !exists {
							kv[args[1]] = val
						}
						mu.Unlock()
						_, _ = w.WriteString("+OK\r\n")
					case "INCRBY":
						mu.Lock()
						d, _ := strconv.ParseInt(args[2], 10, 64)
						kv[args[1]] += d
						cur := kv[args[1]]
						mu.Unlock()
						_, _ = fmt.Fprintf(w, ":%d\r\n", cur)
					case "SUBSCRIBE":
						mu.Lock()
						_, _ = fmt.Fprintf(w, "*3\r\n$9\r\nsubscribe\r\n$%d\r\n%s\r\n:1\r\n", len(args[1]), args[1])
						_ = w.Flush()
						subs[conn] = w
						mu.Unlock()
						continue
					case "PUBLISH":
						ch, msg := args[1], args[2]
						mu.Lock()
						for _, sw := range subs {
							_, _ = fmt.Fprintf(sw, "*3\r\n$7\r\nmessage\r\n$%d\r\n%s\r\n$%d\r\n%s\r\n", len(ch), ch, len(msg), msg)
							_ = sw.Flush()
						}
						cnt := len(subs)
						mu.Unlock()
						_, _ = fmt.Fprintf(w, ":%d\r\n", cnt)
					case "EVAL":
						script := args[1]
						key := args[3]
						mu.Lock()
						if strings.Contains(script, "DECRBY") {
							want, _ := strconv.ParseInt(args[4], 10, 64)
							avail, ok := kv[key]
							if !ok {
								_, _ = w.WriteString(":-1\r\n")
							} else if avail <= 0 {
								_, _ = w.WriteString(":0\r\n")
							} else {
								grant := want
								if avail < grant {
									grant = avail
								}
								kv[key] -= grant
								_, _ = fmt.Fprintf(w, ":%d\r\n", grant)
							}
						} else {
							nowMs, _ := strconv.ParseInt(args[4], 10, 64)
							emission, _ := strconv.ParseInt(args[5], 10, 64)
							dvt, _ := strconv.ParseInt(args[6], 10, 64)
							tat := kv[key]
							if tat < nowMs {
								tat = nowMs
							}
							allowAt := tat - dvt
							if nowMs < allowAt {
								_, _ = fmt.Fprintf(w, "*2\r\n:0\r\n:%d\r\n", allowAt-nowMs)
							} else {
								kv[key] = tat + emission
								_, _ = w.WriteString("*2\r\n:1\r\n:0\r\n")
							}
						}
						mu.Unlock()
					default:
						_, _ = w.WriteString("-ERR unknown command\r\n")
					}
					_ = w.Flush()
				}
			}(c)
		}
	}()

	return ln.Addr().String(), func() {
		mu.Lock()
		closing = true
		_ = closing
		for c := range subs {
			_ = c.Close()
		}
		mu.Unlock()
		_ = ln.Close()
	}
}

func TestRedisCoordinatorPubSubGCRAAndQuotaLease(t *testing.T) {
	addr, stop := startMockRESP2Server(t)
	defer stop()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	rc, err := NewRedisCoordinator(ctx, "redis://:pass@"+addr+"/0")
	if err != nil {
		t.Fatalf("NewRedisCoordinator failed: %v", err)
	}
	defer rc.Close()

	// 1. Pub/Sub cross-node invalidation
	gotScope := make(chan string, 1)
	rc.SubscribeInvalidations(ctx, func(scope string) {
		select {
		case gotScope <- scope:
		default:
		}
	})
	time.Sleep(50 * time.Millisecond)
	if err := rc.PublishInvalidate(ctx, "keys"); err != nil {
		t.Fatalf("PublishInvalidate failed: %v", err)
	}
	select {
	case sc := <-gotScope:
		if sc != "keys" {
			t.Fatalf("expected invalidation scope 'keys', got %q", sc)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Pub/Sub invalidation")
	}

	// 2. Distributed Lua GCRA rate limiter (burst=2, rpm=60 -> 2 allowed immediately, 3rd denied)
	now := time.Now().UTC()
	for i := 0; i < 2; i++ {
		ok, _, err := rc.AllowGCRA(ctx, "k1", 60, 2, now)
		if err != nil || !ok {
			t.Fatalf("expected GCRA request %d allowed, got ok=%v err=%v", i, ok, err)
		}
	}
	ok, retryAfter, err := rc.AllowGCRA(ctx, "k1", 60, 2, now)
	if err != nil || ok || retryAfter <= 0 {
		t.Fatalf("expected 3rd GCRA request denied with positive retryAfter, got ok=%v retry=%v err=%v", ok, retryAfter, err)
	}

	// 3. Distributed Quota Lease (hydrate $1.50 -> lease $1.00 -> lease $0.50 -> 3rd gets 0 -> return $0.25 -> lease $0.25)
	if g, err := rc.AcquireLease(ctx, "usr_lease", 1_000_000); err != nil || g != -1 {
		t.Fatalf("expected cold wallet lease=-1, got %d err=%v", g, err)
	}
	if err := rc.HydrateWalletBalance(ctx, "usr_lease", 1_500_000); err != nil {
		t.Fatalf("HydrateWalletBalance failed: %v", err)
	}
	if g, err := rc.AcquireLease(ctx, "usr_lease", 1_000_000); err != nil || g != 1_000_000 {
		t.Fatalf("expected 1st lease=1000000, got %d err=%v", g, err)
	}
	if g, err := rc.AcquireLease(ctx, "usr_lease", 1_000_000); err != nil || g != 500_000 {
		t.Fatalf("expected 2nd partial lease=500000, got %d err=%v", g, err)
	}
	if g, err := rc.AcquireLease(ctx, "usr_lease", 1_000_000); err != nil || g != 0 {
		t.Fatalf("expected 3rd lease=0 (exhausted), got %d err=%v", g, err)
	}
	if err := rc.ReturnLease(ctx, "usr_lease", 250_000); err != nil {
		t.Fatalf("ReturnLease failed: %v", err)
	}
	if g, err := rc.AcquireLease(ctx, "usr_lease", 1_000_000); err != nil || g != 250_000 {
		t.Fatalf("expected re-leased 250000 after return, got %d err=%v", g, err)
	}
}
