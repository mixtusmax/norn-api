package cluster

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const invalidateChannel = "norn:invalidate"

// Atomic single-RTT Redis Lua GCRA rate limiter (matches local GCRA semantics without fixed-window 2x bursts).
// KEYS[1]=key, ARGV[1]=now_ms, ARGV[2]=emission_interval_ms, ARGV[3]=delay_variation_tolerance_ms, ARGV[4]=ttl_sec
// Returns {allowed (1|0), retry_after_ms}
const luaGCRAScript = `
local now = tonumber(ARGV[1])
local emission = tonumber(ARGV[2])
local dvt = tonumber(ARGV[3])
local ttl = tonumber(ARGV[4])
local tat = tonumber(redis.call('GET', KEYS[1]))
if not tat or tat < now then
  tat = now
end
local allow_at = tat - dvt
if now < allow_at then
  return {0, allow_at - now}
end
local new_tat = tat + emission
redis.call('SET', KEYS[1], tostring(new_tat), 'EX', ttl)
return {1, 0}
`

// Atomic Redis Lua quota lease acquisition: leases up to ARGV[1] micros from KEYS[1] (user wallet balance key)
// so high-RPM nodes deduct locally at 50ns and only touch Redis once per lease batch (50x-100x lower Redis QPS).
// Returns granted_micros (>= 0), or -1 if key is not hydrated in Redis yet.
const luaAcquireLeaseScript = `
local raw = redis.call('GET', KEYS[1])
if not raw then
  return -1
end
local avail = tonumber(raw)
local want = tonumber(ARGV[1])
if not avail or avail <= 0 then
  return 0
end
local grant = want
if avail < grant then
  grant = avail
end
redis.call('DECRBY', KEYS[1], grant)
return grant
`

// RedisCoordinator is a zero-dependency RESP2 coordinator for multi-node Norn API clusters
// providing Pub/Sub L1 cache invalidation, single-RTT Lua GCRA rate limiting, and Quota Leases.
type RedisCoordinator struct {
	addr     string
	username string
	password string
	db       int
	useTLS   bool

	poolMu sync.Mutex
	pool   []*respConn
	closed bool
}

type respConn struct {
	c net.Conn
	r *bufio.Reader
	w *bufio.Writer
}

// NewRedisCoordinator parses redis:// or rediss:// URL and verifies connectivity via PING.
func NewRedisCoordinator(ctx context.Context, rawURL string) (*RedisCoordinator, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("parse redis url: %w", err)
	}
	if u.Scheme != "redis" && u.Scheme != "rediss" {
		return nil, fmt.Errorf("unsupported redis scheme %q", u.Scheme)
	}
	addr := u.Host
	if !strings.Contains(addr, ":") {
		addr += ":6379"
	}
	var user, pass string
	if u.User != nil {
		user = u.User.Username()
		pass, _ = u.User.Password()
	}
	db := 0
	if p := strings.TrimPrefix(u.Path, "/"); p != "" {
		if n, err := strconv.Atoi(p); err == nil && n >= 0 {
			db = n
		}
	}

	rc := &RedisCoordinator{
		addr:     addr,
		username: user,
		password: pass,
		db:       db,
		useTLS:   u.Scheme == "rediss",
	}
	if err := rc.Ping(ctx); err != nil {
		return nil, err
	}
	return rc, nil
}

func (rc *RedisCoordinator) dial(ctx context.Context) (*respConn, error) {
	d := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	var (
		c   net.Conn
		err error
	)
	if rc.useTLS {
		c, err = (&tls.Dialer{NetDialer: d, Config: &tls.Config{MinVersion: tls.VersionTLS12}}).DialContext(ctx, "tcp", rc.addr)
	} else {
		c, err = d.DialContext(ctx, "tcp", rc.addr)
	}
	if err != nil {
		return nil, err
	}
	conn := &respConn{c: c, r: bufio.NewReaderSize(c, 8192), w: bufio.NewWriterSize(c, 4096)}
	if rc.password != "" {
		var authErr error
		if rc.username != "" {
			_, authErr = conn.do(ctx, "AUTH", rc.username, rc.password)
		} else {
			_, authErr = conn.do(ctx, "AUTH", rc.password)
		}
		if authErr != nil {
			_ = c.Close()
			return nil, authErr
		}
	}
	if rc.db > 0 {
		if _, err := conn.do(ctx, "SELECT", strconv.Itoa(rc.db)); err != nil {
			_ = c.Close()
			return nil, err
		}
	}
	return conn, nil
}

func (rc *RedisCoordinator) getConn(ctx context.Context) (*respConn, error) {
	rc.poolMu.Lock()
	if rc.closed {
		rc.poolMu.Unlock()
		return nil, errors.New("redis coordinator closed")
	}
	if n := len(rc.pool); n > 0 {
		conn := rc.pool[n-1]
		rc.pool = rc.pool[:n-1]
		rc.poolMu.Unlock()
		return conn, nil
	}
	rc.poolMu.Unlock()
	return rc.dial(ctx)
}

func (rc *RedisCoordinator) putConn(conn *respConn, bad bool) {
	if bad || conn == nil {
		if conn != nil {
			_ = conn.c.Close()
		}
		return
	}
	rc.poolMu.Lock()
	if rc.closed || len(rc.pool) >= 64 {
		rc.poolMu.Unlock()
		_ = conn.c.Close()
		return
	}
	rc.pool = append(rc.pool, conn)
	rc.poolMu.Unlock()
}

func (rc *RedisCoordinator) do(ctx context.Context, args ...string) (any, error) {
	conn, err := rc.getConn(ctx)
	if err != nil {
		return nil, err
	}
	val, err := conn.do(ctx, args...)
	rc.putConn(conn, err != nil)
	return val, err
}

func (rc *RedisCoordinator) Ping(ctx context.Context) error {
	_, err := rc.do(ctx, "PING")
	return err
}

// Close shuts down idle pooled Redis connections.
func (rc *RedisCoordinator) Close() error {
	rc.poolMu.Lock()
	rc.closed = true
	conns := rc.pool
	rc.pool = nil
	rc.poolMu.Unlock()
	for _, c := range conns {
		_ = c.c.Close()
	}
	return nil
}

// PublishInvalidate broadcasts a cache invalidation scope ("keys", "channels", "settings", "models") across all nodes.
func (rc *RedisCoordinator) PublishInvalidate(ctx context.Context, scope string) error {
	if rc == nil || scope == "" {
		return nil
	}
	_, err := rc.do(ctx, "PUBLISH", invalidateChannel, scope)
	return err
}

// SubscribeInvalidations listens on a dedicated reconnect-safe Pub/Sub socket and invokes onScope for each broadcast.
func (rc *RedisCoordinator) SubscribeInvalidations(ctx context.Context, onScope func(scope string)) {
	if rc == nil || onScope == nil {
		return
	}
	go func() {
		backoff := 100 * time.Millisecond
		for ctx.Err() == nil {
			conn, err := rc.dial(ctx)
			if err != nil {
				select {
				case <-ctx.Done():
					return
				case <-time.After(backoff):
					if backoff < 2*time.Second {
						backoff *= 2
					}
					continue
				}
			}
			backoff = 100 * time.Millisecond
			if err := conn.writeCmd("SUBSCRIBE", invalidateChannel); err != nil {
				_ = conn.c.Close()
				continue
			}

			// Close conn promptly when ctx cancels so blocked Read unblocks immediately
			stopClose := context.AfterFunc(ctx, func() { _ = conn.c.Close() })
			for {
				v, err := conn.readReply()
				if err != nil {
					break
				}
				arr, ok := v.([]any)
				if ok && len(arr) >= 3 && asStr(arr[0]) == "message" {
					if scope := asStr(arr[2]); scope != "" {
						onScope(scope)
					}
				}
			}
			stopClose()
			_ = conn.c.Close()
		}
	}()
}

// AllowGCRA executes an atomic single-RTT GCRA check in Redis.
func (rc *RedisCoordinator) AllowGCRA(ctx context.Context, key string, rpm int, burst int, now time.Time) (bool, time.Duration, error) {
	if rpm <= 0 {
		return true, 0, nil
	}
	if burst < 1 {
		burst = 1
	}
	emissionMs := int64(time.Minute/time.Millisecond) / int64(rpm)
	if emissionMs < 1 {
		emissionMs = 1
	}
	dvtMs := emissionMs * int64(burst-1)
	ttlSec := int64(120)
	v, err := rc.do(ctx, "EVAL", luaGCRAScript, "1", "norn:rl:"+key,
		strconv.FormatInt(now.UnixMilli(), 10),
		strconv.FormatInt(emissionMs, 10),
		strconv.FormatInt(dvtMs, 10),
		strconv.FormatInt(ttlSec, 10),
	)
	if err != nil {
		return false, 0, err
	}
	arr, ok := v.([]any)
	if !ok || len(arr) < 2 {
		return false, 0, errors.New("unexpected redis GCRA reply")
	}
	allowed := asInt64(arr[0]) == 1
	retryMs := asInt64(arr[1])
	return allowed, time.Duration(retryMs) * time.Millisecond, nil
}

// HydrateWalletBalance seeds a user's wallet balance key if not already present (SET NX).
func (rc *RedisCoordinator) HydrateWalletBalance(ctx context.Context, userID string, balanceMicros int64) error {
	_, err := rc.do(ctx, "SET", "norn:wallet:"+userID, strconv.FormatInt(balanceMicros, 10), "NX", "EX", "3600")
	return err
}

// AcquireLease atomically leases up to wantMicros from a user's shared Redis wallet counter.
// Returns granted micros (>=0), or -1 if the wallet key is not yet hydrated in Redis.
func (rc *RedisCoordinator) AcquireLease(ctx context.Context, userID string, wantMicros int64) (int64, error) {
	v, err := rc.do(ctx, "EVAL", luaAcquireLeaseScript, "1", "norn:wallet:"+userID, strconv.FormatInt(wantMicros, 10))
	if err != nil {
		return 0, err
	}
	return asInt64(v), nil
}

// ReturnLease returns unused leased micros (or applies a top-up credit) back to the shared Redis wallet counter.
func (rc *RedisCoordinator) ReturnLease(ctx context.Context, userID string, deltaMicros int64) error {
	if deltaMicros == 0 {
		return nil
	}
	_, err := rc.do(ctx, "INCRBY", "norn:wallet:"+userID, strconv.FormatInt(deltaMicros, 10))
	return err
}

// ── Minimal RESP2 Wire Codec ─────────────────────────────────────────────────

func (c *respConn) do(ctx context.Context, args ...string) (any, error) {
	if dl, ok := ctx.Deadline(); ok {
		_ = c.c.SetDeadline(dl)
	} else {
		_ = c.c.SetDeadline(time.Now().Add(3 * time.Second))
	}
	if err := c.writeCmd(args...); err != nil {
		return nil, err
	}
	return c.readReply()
}

func (c *respConn) writeCmd(args ...string) error {
	if _, err := fmt.Fprintf(c.w, "*%d\r\n", len(args)); err != nil {
		return err
	}
	for _, a := range args {
		if _, err := fmt.Fprintf(c.w, "$%d\r\n%s\r\n", len(a), a); err != nil {
			return err
		}
	}
	return c.w.Flush()
}

func (c *respConn) readReply() (any, error) {
	line, err := c.r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	if len(line) == 0 {
		return nil, errors.New("empty RESP reply")
	}
	switch line[0] {
	case '+':
		return line[1:], nil
	case '-':
		return nil, errors.New("redis error: " + line[1:])
	case ':':
		return strconv.ParseInt(line[1:], 10, 64)
	case '$':
		n, err := strconv.Atoi(line[1:])
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, nil
		}
		buf := make([]byte, n+2)
		if _, err := io.ReadFull(c.r, buf); err != nil {
			return nil, err
		}
		return string(buf[:n]), nil
	case '*':
		n, err := strconv.Atoi(line[1:])
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, nil
		}
		arr := make([]any, n)
		for i := 0; i < n; i++ {
			arr[i], err = c.readReply()
			if err != nil {
				return nil, err
			}
		}
		return arr, nil
	default:
		return nil, fmt.Errorf("unexpected RESP prefix %q", line[0])
	}
}

func asStr(v any) string {
	s, _ := v.(string)
	return s
}

func asInt64(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	default:
		return 0
	}
}
