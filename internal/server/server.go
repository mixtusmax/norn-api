package server

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mixtusmax/norn-api/internal/cluster"
	"github.com/mixtusmax/norn-api/internal/config"
	"github.com/mixtusmax/norn-api/internal/observability"
	"github.com/mixtusmax/norn-api/internal/router"
	"github.com/mixtusmax/norn-api/internal/security"
	"github.com/mixtusmax/norn-api/internal/storage"
	"github.com/mixtusmax/norn-api/internal/version"
)

const sessionCookieName = "norn_session"

// Server wires Norn API's multi-protocol gateway, authenticated console API, and SPA host.
type Server struct {
	cfg          config.Config
	store        storage.Store
	box          *security.SecretBox
	limiter        *security.GCRALimiter
	coord          *cluster.RedisCoordinator
	loadTracker    *router.LoadTracker
	metrics        *observability.Metrics
	upstreamHTTP *http.Client
	probeHTTP    *http.Client
	startedAt      time.Time
	lowBalMu       sync.Mutex
	lowBalSent     map[string]time.Time
	healthWriteMu  sync.Mutex
	healthLastSync map[string]time.Time
	decryptCache   sync.Map
	inFlight       atomic.Int64
	lastMemCheckNS atomic.Int64
	lastHeapMB     atomic.Uint64
	mux            *http.ServeMux
}

// New constructs a hardened HTTP Server ready to serve gateway & console traffic.
func New(cfg config.Config, store storage.Store) (*Server, error) {
	box, err := security.NewSecretBox(cfg.MasterKey)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	headerTimeout := time.Duration(cfg.UpstreamHeaderTimeoutSec) * time.Second
	if cfg.UpstreamHeaderTimeoutSec == 0 {
		headerTimeout = 120 * time.Second
	}
	var coord *cluster.RedisCoordinator
	if cp, ok := store.(interface{ Coordinator() *cluster.RedisCoordinator }); ok {
		coord = cp.Coordinator()
	}
	s := &Server{
		cfg:            cfg,
		store:          store,
		box:            box,
		limiter:        security.NewGCRALimiter(),
		coord:          coord,
		loadTracker:    router.NewLoadTracker(),
		metrics:        observability.NewMetrics(now),
		upstreamHTTP:   security.NewSSRFProtectedClientWithHeaderTimeout(cfg.AllowPrivateUpstreams, 0, headerTimeout),
		probeHTTP:      security.NewSSRFProtectedClientWithHeaderTimeout(cfg.AllowPrivateUpstreams, 10*time.Second, 10*time.Second),
		startedAt:      now,
		lowBalSent:     make(map[string]time.Time),
		healthLastSync: make(map[string]time.Time),
		mux:            http.NewServeMux(),
	}
	s.registerRoutes()
	return s, nil
}

// tryAdmitGateway enforces lock-free in-flight concurrency caps and periodic heap watermark shedding (503).
func (s *Server) tryAdmitGateway(w http.ResponseWriter, r *http.Request) (release func(), ok bool) {
	cur := s.inFlight.Add(1)
	if s.cfg.MaxInFlight > 0 && cur > int64(s.cfg.MaxInFlight) {
		s.inFlight.Add(-1)
		s.writeOverloaded(w, r)
		return nil, false
	}
	if s.cfg.MaxHeapMB > 0 {
		nowNS := time.Now().UnixNano()
		last := s.lastMemCheckNS.Load()
		if nowNS-last >= int64(500*time.Millisecond) && s.lastMemCheckNS.CompareAndSwap(last, nowNS) {
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms)
			s.lastHeapMB.Store(ms.HeapAlloc >> 20)
		}
		if s.lastHeapMB.Load() >= uint64(s.cfg.MaxHeapMB) {
			s.inFlight.Add(-1)
			s.writeOverloaded(w, r)
			return nil, false
		}
	}
	return func() { s.inFlight.Add(-1) }, true
}

func (s *Server) writeOverloaded(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Retry-After", "1")
	if strings.HasPrefix(r.URL.Path, "/v1/messages") {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"type": "error",
			"error": map[string]any{
				"type":    "overloaded_error",
				"message": "gateway overloaded, please retry",
			},
		})
		return
	}
	writeError(w, http.StatusServiceUnavailable, "gateway overloaded, please retry")
}

// checkTierOverload enforces priority-tiered load shedding when NORN_MAX_INFLIGHT is configured:
// >80% sheds default/free traffic, >90% sheds pro traffic, reserving the final 10% lane for enterprise.
func (s *Server) checkTierOverload(w http.ResponseWriter, r *http.Request, tenantGroup string) bool {
	if s.cfg.MaxInFlight <= 0 {
		return true
	}
	cur := s.inFlight.Load()
	pct := cur * 100 / int64(s.cfg.MaxInFlight)
	switch strings.ToLower(strings.TrimSpace(tenantGroup)) {
	case "enterprise":
		return true
	case "pro":
		if pct > 90 {
			s.writeOverloaded(w, r)
			return false
		}
		return true
	default:
		if pct > 80 {
			s.writeOverloaded(w, r)
			return false
		}
		return true
	}
}

// decryptChannelKey caches AES-256-GCM decryptions keyed by ciphertext (each rotation uses a fresh random 96-bit nonce).
func (s *Server) decryptChannelKey(encryptedKey string) (string, error) {
	if v, ok := s.decryptCache.Load(encryptedKey); ok {
		return v.(string), nil
	}
	plain, err := s.box.Decrypt(encryptedKey)
	if err != nil {
		return "", err
	}
	s.decryptCache.Store(encryptedKey, plain)
	return plain, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("panic recovered on %s %s: %v", r.Method, r.URL.Path, rec)
			writeError(w, http.StatusInternalServerError, "internal server error")
		}
	}()
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
	if !strings.HasPrefix(r.URL.Path, "/v1/") && !strings.HasPrefix(r.URL.Path, "/v1beta/") {
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; font-src 'self' https://fonts.gstatic.com; img-src 'self' data:; connect-src 'self'")
	}

	// Same-origin CSRF verification for state-changing console API requests (signed payment webhooks use HMAC, not cookies)
	if strings.HasPrefix(r.URL.Path, "/api/v1/") && !strings.HasPrefix(r.URL.Path, "/api/v1/billing/webhook/") && isMutatingMethod(r.Method) {
		if !s.checkSameOrigin(r) {
			writeError(w, http.StatusForbidden, "cross-origin state-changing request rejected")
			return
		}
	}

	if s.cfg.MaxBodyBytes > 0 && r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxBodyBytes)
	}
	if len(s.cfg.TrustedProxies) > 0 {
		r = r.WithContext(context.WithValue(r.Context(), ctxClientIPKey, s.resolveClientIP(r)))
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) registerRoutes() {
	// Public Health, Model Plaza, Provider Catalog & Authenticated Prometheus Telemetry
	s.mux.HandleFunc("/healthz", s.handleHealth)
	s.mux.HandleFunc("/metrics", s.handleMetrics)
	s.mux.HandleFunc("/api/v1/plaza", s.handlePublicPlaza)
	s.mux.HandleFunc("/api/v1/providers", s.handleProvidersCatalog)

	// Multi-Protocol AI Gateway
	s.mux.HandleFunc("/v1/models", s.handleGatewayModels)
	s.mux.HandleFunc("/v1/chat/completions", s.handleGatewayChat)
	s.mux.HandleFunc("/v1/responses", s.handleGatewayResponses)
	s.mux.HandleFunc("/v1/messages", s.handleGatewayMessages)
	s.mux.HandleFunc("/v1/embeddings", s.handleGatewayEmbeddings)
	s.mux.HandleFunc("/v1beta/models/", s.handleGatewayGemini)

	// Auth, One-Time Setup, Self-Registration & OAuth2/OIDC SSO
	s.mux.HandleFunc("/api/v1/auth/setup/status", s.handleSetupStatus)
	s.mux.HandleFunc("/api/v1/auth/setup", s.handleSetup)
	s.mux.HandleFunc("/api/v1/auth/register", s.handleRegister)
	s.mux.HandleFunc("/api/v1/auth/oauth/", s.handleOAuthRoute)
	s.mux.HandleFunc("/api/v1/auth/login", s.handleLogin)
	s.mux.HandleFunc("/api/v1/auth/logout", s.handleLogout)
	s.mux.HandleFunc("/api/v1/auth/me", s.requireAuth(s.handleMe))

	// Authenticated Console Management API
	s.mux.HandleFunc("/api/v1/overview", s.requireAuth(s.handleOverview))
	s.mux.HandleFunc("/api/v1/analytics", s.requireAuth(s.handleAnalytics))
	s.mux.HandleFunc("/api/v1/models", s.requireAuth(s.handleModelsF004))
	s.mux.HandleFunc("/api/v1/models/", s.requireAdmin(s.handleModelByID))
	s.mux.HandleFunc("/api/v1/channels", s.requireAdmin(s.handleChannels))
	s.mux.HandleFunc("/api/v1/channels/probe-all", s.requireAdmin(s.handleProbeAllChannels))
	s.mux.HandleFunc("/api/v1/channels/", s.requireAdmin(s.handleChannelByID))
	s.mux.HandleFunc("/api/v1/keys", s.requireAuth(s.handleAPIKeys))
	s.mux.HandleFunc("/api/v1/keys/", s.requireAuth(s.handleAPIKeyByID))
	s.mux.HandleFunc("/api/v1/logs", s.requireAuth(s.handleLogs))
	s.mux.HandleFunc("/api/v1/logs/export", s.requireAuth(s.handleLogsExport))
	s.mux.HandleFunc("/api/v1/playground/invoke", s.requireAuth(s.handlePlaygroundInvoke))
	s.mux.HandleFunc("/api/v1/settings", s.requireAdmin(s.handleSettings))

	// Feature 002 & 004: Users, Wallet, Vouchers, Security/TOTP, Alerts & System Telemetry
	s.mux.HandleFunc("/api/v1/users", s.requireAdmin(s.handleUsers))
	s.mux.HandleFunc("/api/v1/users/", s.requireAdmin(s.handleUserByID))
	s.mux.HandleFunc("/api/v1/wallet", s.requireAuth(s.handleWallet))
	s.mux.HandleFunc("/api/v1/wallet/redeem", s.requireAuth(s.handleWalletRedeem))
	s.mux.HandleFunc("/api/v1/wallet/export", s.requireAuth(s.handleWalletExport))
	s.mux.HandleFunc("/api/v1/vouchers", s.requireAdmin(s.handleVouchers))
	s.mux.HandleFunc("/api/v1/vouchers/", s.requireAdmin(s.handleVoucherByCode))
	s.mux.HandleFunc("/api/v1/security", s.requireAuth(s.handleSecurityOverview))
	s.mux.HandleFunc("/api/v1/security/totp/enroll", s.requireAuth(s.handleTOTPEnroll))
	s.mux.HandleFunc("/api/v1/security/totp/verify", s.requireAuth(s.handleTOTPVerify))
	s.mux.HandleFunc("/api/v1/security/totp/disable", s.requireAuth(s.handleTOTPDisable))
	s.mux.HandleFunc("/api/v1/security/sessions/", s.requireAuth(s.handleSecuritySessionByID))
	s.mux.HandleFunc("/api/v1/alerts/test", s.requireAdmin(s.handleAlertsTest))
	s.mux.HandleFunc("/api/v1/alerts/history", s.requireAdmin(s.handleAlertsHistory))
	s.mux.HandleFunc("/api/v1/system", s.requireAdmin(s.handleSystem))

	// Feature 005: Invite Codes & Online Billing Checkout / Signed Webhooks
	s.mux.HandleFunc("/api/v1/invites", s.requireAuth(s.handleInvites))
	s.mux.HandleFunc("/api/v1/invites/", s.requireAuth(s.handleInviteByCode))
	s.mux.HandleFunc("/api/v1/billing/orders", s.requireAuth(s.handleBillingOrders))
	s.mux.HandleFunc("/api/v1/billing/checkout", s.requireAuth(s.handleBillingCheckout))
	s.mux.HandleFunc("/api/v1/billing/webhook/stripe", s.handleStripeWebhook)
	s.mux.HandleFunc("/api/v1/billing/webhook/custom", s.handleCustomPaymentWebhook)

	// SPA Static Frontend
	s.mux.HandleFunc("/", s.handleSPA)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	dbStatus := "ok"
	if err := s.store.Ping(r.Context()); err != nil {
		dbStatus = "error"
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "degraded", "db": dbStatus})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "ok",
		"service":        "norn-api",
		"version":        version.Version,
		"commit":         version.Commit,
		"db":             dbStatus,
		"dialect":        s.store.Dialect(),
		"uptime_seconds": int(time.Since(s.startedAt).Seconds()),
	})
}

func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/v1/") || strings.HasPrefix(r.URL.Path, "/v1beta/") {
		writeError(w, http.StatusNotFound, "endpoint not found")
		return
	}
	if s.cfg.WebDir != "" {
		clean := filepath.Clean(strings.TrimPrefix(r.URL.Path, "/"))
		if !strings.HasPrefix(clean, "..") {
			target := filepath.Join(s.cfg.WebDir, clean)
			if info, err := os.Stat(target); err == nil && !info.IsDir() {
				if strings.HasPrefix(clean, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				http.ServeFile(w, r, target)
				return
			}
		}
		index := filepath.Join(s.cfg.WebDir, "index.html")
		if _, err := os.Stat(index); err == nil {
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFile(w, r, index)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":   s.cfg.SiteName,
		"status": "running",
		"health": "/healthz",
	})
}

func (s *Server) checkSameOrigin(r *http.Request) bool {
	if sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); sfs != "" {
		if sfs == "cross-site" {
			return false
		}
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true // non-browser clients (curl/tests)
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	if pub, err := url.Parse(s.cfg.PublicOrigin); err == nil && strings.EqualFold(u.Host, pub.Host) {
		return true
	}
	return false
}

func isMutatingMethod(m string) bool {
	return m == http.MethodPost || m == http.MethodPut || m == http.MethodPatch || m == http.MethodDelete
}

func writeJSON(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{
		"error": map[string]any{
			"message": msg,
			"code":    code,
		},
	})
}
