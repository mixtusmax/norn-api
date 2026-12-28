package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/mixtusmax/norn-api/internal/domain"
	"github.com/mixtusmax/norn-api/internal/security"
	"github.com/mixtusmax/norn-api/internal/storage"
)

const oauthStateCookieName = "norn_oauth_state"

type oauthProviderConfig struct {
	ID           string
	Label        string
	ClientID     string
	ClientSecret string
	AuthURL      string
	TokenURL     string
	UserInfoURL  string
	Scopes       string
}

type oauthStatePayload struct {
	Provider string `json:"p"`
	State    string `json:"s"`
	Verifier string `json:"v"`
	Exp      int64  `json:"e"`
}

type oauthUserProfile struct {
	Subject       string
	Email         string
	EmailVerified bool
	Username      string
}

func (s *Server) oauthProvider(id string) (oauthProviderConfig, bool) {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "github":
		if s.cfg.OAuthGitHubClientID == "" || s.cfg.OAuthGitHubClientSecret == "" {
			return oauthProviderConfig{}, false
		}
		return oauthProviderConfig{
			ID:           "github",
			Label:        "GitHub",
			ClientID:     s.cfg.OAuthGitHubClientID,
			ClientSecret: s.cfg.OAuthGitHubClientSecret,
			AuthURL:      s.cfg.OAuthGitHubAuthURL,
			TokenURL:     s.cfg.OAuthGitHubTokenURL,
			UserInfoURL:  s.cfg.OAuthGitHubAPIURL + "/user",
			Scopes:       "read:user user:email",
		}, true

	case "google":
		if s.cfg.OAuthGoogleClientID == "" || s.cfg.OAuthGoogleClientSecret == "" {
			return oauthProviderConfig{}, false
		}
		return oauthProviderConfig{
			ID:           "google",
			Label:        "Google",
			ClientID:     s.cfg.OAuthGoogleClientID,
			ClientSecret: s.cfg.OAuthGoogleClientSecret,
			AuthURL:      s.cfg.OAuthGoogleAuthURL,
			TokenURL:     s.cfg.OAuthGoogleTokenURL,
			UserInfoURL:  s.cfg.OAuthGoogleUserInfoURL,
			Scopes:       "openid email profile",
		}, true

	case "oidc":
		if s.cfg.OIDCClientID == "" || s.cfg.OIDCClientSecret == "" || s.cfg.OIDCAuthURL == "" || s.cfg.OIDCTokenURL == "" || s.cfg.OIDCUserInfoURL == "" {
			return oauthProviderConfig{}, false
		}
		return oauthProviderConfig{
			ID:           "oidc",
			Label:        s.cfg.OIDCName,
			ClientID:     s.cfg.OIDCClientID,
			ClientSecret: s.cfg.OIDCClientSecret,
			AuthURL:      s.cfg.OIDCAuthURL,
			TokenURL:     s.cfg.OIDCTokenURL,
			UserInfoURL:  s.cfg.OIDCUserInfoURL,
			Scopes:       "openid email profile",
		}, true
	}
	return oauthProviderConfig{}, false
}

func (s *Server) configuredOAuthProviders() []map[string]string {
	out := make([]map[string]string, 0, 3)
	for _, id := range []string{"github", "google", "oidc"} {
		if p, ok := s.oauthProvider(id); ok {
			out = append(out, map[string]string{"id": p.ID, "label": p.Label})
		}
	}
	return out
}

func (s *Server) handleOAuthRoute(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/auth/oauth/"), "/")
	parts := strings.Split(rest, "/")
	if len(parts) != 2 {
		writeError(w, http.StatusNotFound, "invalid oauth path")
		return
	}
	prov, ok := s.oauthProvider(parts[0])
	if !ok {
		writeError(w, http.StatusNotFound, "oauth provider is not configured")
		return
	}

	switch parts[1] {
	case "start":
		s.handleOAuthStart(w, r, prov)
	case "callback":
		s.handleOAuthCallback(w, r, prov)
	default:
		writeError(w, http.StatusNotFound, "unknown oauth action")
	}
}

func (s *Server) oauthRedirectURI(r *http.Request, provID string) string {
	ws, _ := s.store.GetSettings(r.Context())
	origin := strings.TrimRight(ws.PublicOrigin, "/")
	if origin == "" {
		origin = strings.TrimRight(s.cfg.PublicOrigin, "/")
	}
	return fmt.Sprintf("%s/api/v1/auth/oauth/%s/callback", origin, provID)
}

func (s *Server) handleOAuthStart(w http.ResponseWriter, r *http.Request, prov oauthProviderConfig) {
	verifier, challenge, err := security.GeneratePKCE()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate PKCE challenge")
		return
	}
	state := security.GenerateID("st")
	stBytes, _ := json.Marshal(oauthStatePayload{
		Provider: prov.ID,
		State:    state,
		Verifier: verifier,
		Exp:      time.Now().UTC().Add(10 * time.Minute).Unix(),
	})
	encState, err := s.box.Encrypt(string(stBytes))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to protect oauth state")
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookieName,
		Value:    encState,
		Path:     "/api/v1/auth/oauth/",
		MaxAge:   600,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS(r, s.cfg.PublicOrigin),
	})

	authU, err := url.Parse(prov.AuthURL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "invalid provider auth URL")
		return
	}
	q := authU.Query()
	q.Set("client_id", prov.ClientID)
	q.Set("redirect_uri", s.oauthRedirectURI(r, prov.ID))
	q.Set("response_type", "code")
	q.Set("scope", prov.Scopes)
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	authU.RawQuery = q.Encode()

	http.Redirect(w, r, authU.String(), http.StatusFound)
}

func (s *Server) handleOAuthCallback(w http.ResponseWriter, r *http.Request, prov oauthProviderConfig) {
	// Always clear state cookie on callback
	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookieName,
		Value:    "",
		Path:     "/api/v1/auth/oauth/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS(r, s.cfg.PublicOrigin),
	})

	stateCookie, err := r.Cookie(oauthStateCookieName)
	if err != nil || stateCookie.Value == "" {
		writeError(w, http.StatusBadRequest, "missing OAuth anti-CSRF state cookie")
		return
	}
	decState, err := s.box.Decrypt(stateCookie.Value)
	if err != nil {
		writeError(w, http.StatusBadRequest, "corrupted OAuth state cookie")
		return
	}
	var st oauthStatePayload
	if err := json.Unmarshal([]byte(decState), &st); err != nil {
		writeError(w, http.StatusBadRequest, "invalid OAuth state payload")
		return
	}
	if time.Now().UTC().Unix() > st.Exp || st.Provider != prov.ID {
		writeError(w, http.StatusBadRequest, "expired or mismatched OAuth state")
		return
	}
	paramState := strings.TrimSpace(r.URL.Query().Get("state"))
	if paramState == "" || subtle.ConstantTimeCompare([]byte(paramState), []byte(st.State)) != 1 {
		writeError(w, http.StatusForbidden, "OAuth CSRF state mismatch")
		return
	}
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	if code == "" {
		writeError(w, http.StatusBadRequest, "missing authorization code")
		return
	}

	accessToken, err := s.exchangeOAuthCode(r.Context(), prov, code, st.Verifier, s.oauthRedirectURI(r, prov.ID))
	if err != nil {
		writeError(w, http.StatusBadGateway, "OAuth token exchange failed: "+err.Error())
		return
	}
	prof, err := s.fetchOAuthProfile(r.Context(), prov, accessToken)
	if err != nil || prof.Subject == "" {
		writeError(w, http.StatusBadGateway, "OAuth userinfo lookup failed")
		return
	}

	user, err := s.resolveOrProvisionOAuthUser(r.Context(), prov.ID, prof)
	if err != nil {
		if errors.Is(err, errAccountSuspended) {
			writeError(w, http.StatusForbidden, "account is suspended")
			return
		}
		if errors.Is(err, errRegistrationClosed) {
			writeError(w, http.StatusForbidden, "no existing account matched and self-registration is disabled")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to complete OAuth sign-in")
		return
	}

	if err := s.issueSessionCookie(w, r, user.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to issue session")
		return
	}
	_ = s.store.TouchUserLastSeen(r.Context(), user.ID)
	s.recordAudit(r.Context(), user, "auth", "oauth_login_success",
		fmt.Sprintf("Signed in via OAuth (%s)", prov.ID), clientIP(r))
	http.Redirect(w, r, "/", http.StatusFound)
}

var (
	errAccountSuspended   = errors.New("account suspended")
	errRegistrationClosed = errors.New("self registration closed")
)

func (s *Server) exchangeOAuthCode(ctx context.Context, prov oauthProviderConfig, code, verifier, redirectURI string) (string, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("client_id", prov.ClientID)
	form.Set("client_secret", prov.ClientSecret)
	form.Set("code_verifier", verifier)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, prov.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := s.probeHTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.AccessToken == "" {
		return "", errors.New("missing access_token in response")
	}
	return out.AccessToken, nil
}

func (s *Server) fetchOAuthProfile(ctx context.Context, prov oauthProviderConfig, accessToken string) (oauthUserProfile, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, prov.UserInfoURL, nil)
	if err != nil {
		return oauthUserProfile{}, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "norn-api-oauth/1.0")
	resp, err := s.probeHTTP.Do(req)
	if err != nil {
		return oauthUserProfile{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		return oauthUserProfile{}, fmt.Errorf("userinfo HTTP %d", resp.StatusCode)
	}

	if prov.ID == "github" {
		var gh struct {
			ID    int64  `json:"id"`
			Login string `json:"login"`
			Email string `json:"email"`
		}
		if err := json.Unmarshal(raw, &gh); err != nil || gh.ID == 0 {
			return oauthUserProfile{}, errors.New("invalid github user profile")
		}
		return oauthUserProfile{
			Subject:       strconv.FormatInt(gh.ID, 10),
			Email:         strings.ToLower(strings.TrimSpace(gh.Email)),
			EmailVerified: gh.Email != "",
			Username:      strings.ToLower(strings.TrimSpace(gh.Login)),
		}, nil
	}

	var oidc struct {
		Sub               string `json:"sub"`
		Email             string `json:"email"`
		EmailVerified     bool   `json:"email_verified"`
		PreferredUsername string `json:"preferred_username"`
		Name              string `json:"name"`
	}
	if err := json.Unmarshal(raw, &oidc); err != nil || oidc.Sub == "" {
		return oauthUserProfile{}, errors.New("invalid oidc userinfo response")
	}
	uname := oidc.PreferredUsername
	if uname == "" {
		uname = strings.Split(oidc.Email, "@")[0]
	}
	return oauthUserProfile{
		Subject:       oidc.Sub,
		Email:         strings.ToLower(strings.TrimSpace(oidc.Email)),
		EmailVerified: oidc.EmailVerified,
		Username:      strings.ToLower(strings.TrimSpace(uname)),
	}, nil
}

func (s *Server) resolveOrProvisionOAuthUser(ctx context.Context, provider string, prof oauthUserProfile) (domain.User, error) {
	// 1. Existing bound OAuth identity
	if u, err := s.store.FindUserByOAuthIdentity(ctx, provider, prof.Subject); err == nil {
		if !u.Active {
			return domain.User{}, errAccountSuspended
		}
		return u, nil
	}

	// 2. Match existing active user by verified email
	if prof.Email != "" && prof.EmailVerified {
		if u, err := s.store.GetUserByLogin(ctx, prof.Email); err == nil {
			if !u.Active {
				return domain.User{}, errAccountSuspended
			}
			_ = s.store.BindOAuthIdentity(ctx, domain.OAuthIdentity{
				Provider: provider, ProviderSubject: prof.Subject, UserID: u.ID, Email: prof.Email,
			})
			return u, nil
		}
	}

	// 3. Provision new developer user if self-registration is open (and not invite-gated)
	ws, err := s.store.GetSettings(ctx)
	if err != nil || !ws.AllowSelfRegistration || ws.RequireInviteCode {
		return domain.User{}, errRegistrationClosed
	}

	baseUname := sanitizeOAuthUsername(prof.Username)
	email := prof.Email
	if email == "" {
		email = baseUname + "@" + provider + ".oauth.local"
	}
	// Generate random high-entropy unguessable password hash so password login stays disabled until user sets one
	randPass := security.GenerateID("oauth") + security.GenerateID("pw")
	passHash, err := security.HashPassword(randPass)
	if err != nil {
		return domain.User{}, err
	}

	candName := baseUname
	var created domain.User
	for attempt := 0; attempt < 5; attempt++ {
		if attempt > 0 {
			candName = fmt.Sprintf("%s_%s", baseUname, security.GenerateID("u")[2:6])
		}
		u, _, regErr := s.store.RegisterUserWithInvite(ctx, domain.User{
			ID:           security.GenerateID("usr"),
			Username:     candName,
			Email:        email,
			TenantGroup:  "default",
			PasswordHash: passHash,
		}, "", domain.USDToMicros(ws.SignupBonusUSD), 0)
		if regErr == nil {
			created = u
			break
		}
		if !errors.Is(regErr, storage.ErrAlreadyExists) {
			return domain.User{}, regErr
		}
	}
	if created.ID == "" {
		return domain.User{}, errors.New("could not allocate unique oauth username")
	}
	_ = s.store.BindOAuthIdentity(ctx, domain.OAuthIdentity{
		Provider: provider, ProviderSubject: prof.Subject, UserID: created.ID, Email: email,
	})
	return created, nil
}

func sanitizeOAuthUsername(raw string) string {
	var b strings.Builder
	for i := 0; i < len(raw) && b.Len() < 32; i++ {
		c := raw[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			b.WriteByte(c)
		}
	}
	if b.Len() < 3 {
		return "user_" + security.GenerateID("o")[2:6]
	}
	return b.String()
}
