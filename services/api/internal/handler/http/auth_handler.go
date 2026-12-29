package http

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"kizuna/api/internal/auth"
	"kizuna/api/internal/domain"
	"kizuna/api/internal/middleware"
)

// UserStore defines user lookup and upsert boundaries for the auth handler.
type UserStore interface {
	UpsertUserByKaelSubject(ctx context.Context, sub, email, name, avatarURL string) (*domain.User, error)
	GetUserByID(ctx context.Context, id string) (*domain.User, error)
}

// AuthHandler handles authentication routes: Kael OIDC, token refresh, cookie-only logout, and user inspection.
type AuthHandler struct {
	sessionMgr    *auth.SessionManager
	kaelClient    *auth.KaelClient
	userStore     UserStore
	signer        auth.Signer
	redirectURL   string
	allowedOrigin string
	secureCookie  bool
	trustProxy    bool
}

// SetTrustProxy configures whether forwarded IP headers (X-Forwarded-For / X-Real-IP) are trusted.
func (h *AuthHandler) SetTrustProxy(trust bool) {
	h.trustProxy = trust
}

// NewAuthHandler creates a new AuthHandler.
func NewAuthHandler(
	sessionMgr *auth.SessionManager,
	kaelClient *auth.KaelClient,
	userStore UserStore,
	signer auth.Signer,
	redirectURL string,
	allowedOrigin string,
	secureCookie bool,
) *AuthHandler {
	if redirectURL == "" {
		redirectURL = "/"
	}
	return &AuthHandler{
		sessionMgr:    sessionMgr,
		kaelClient:    kaelClient,
		userStore:     userStore,
		signer:        signer,
		redirectURL:   redirectURL,
		allowedOrigin: allowedOrigin,
		secureCookie:  secureCookie,
	}
}

// CSRFMiddleware returns the CSRF protection middleware configured for this auth handler's origin.
func (h *AuthHandler) CSRFMiddleware() func(http.Handler) http.Handler {
	return middleware.CSRFProtection(h.allowedOrigin)
}

// HandleLogin redirects the browser to Kael's /oidc/authorize endpoint with state, nonce, and PKCE S256 cookies.
func (h *AuthHandler) HandleLogin(w http.ResponseWriter, r *http.Request) {
	if !h.kaelClient.IsConfigured() {
		h.redirectLoginError(w, r, "auth_not_configured")
		return
	}

	state, err := auth.GenerateRandomToken(32)
	if err != nil {
		http.Error(w, "failed to generate oauth state", http.StatusInternalServerError)
		return
	}

	nonce, err := auth.GenerateRandomToken(32)
	if err != nil {
		http.Error(w, "failed to generate oauth nonce", http.StatusInternalServerError)
		return
	}

	verifier, challenge, err := auth.GeneratePKCE()
	if err != nil {
		http.Error(w, "failed to generate pkce challenge", http.StatusInternalServerError)
		return
	}

	// Store state, nonce, and verifier in temporary 10-minute HttpOnly cookies.
	h.setCookie(w, h.oauthCookieName("oauth_state"), state, "/", 600, http.SameSiteLaxMode)
	h.setCookie(w, h.oauthCookieName("oauth_nonce"), nonce, "/", 600, http.SameSiteLaxMode)
	h.setCookie(w, h.oauthCookieName("oauth_verifier"), verifier, "/", 600, http.SameSiteLaxMode)

	authURL := h.kaelClient.AuthURL(state, nonce, challenge)
	http.Redirect(w, r, authURL, http.StatusTemporaryRedirect)
}

// HandleCallback validates Kael callback errors, state, PKCE verifier, and nonce before exchanging
// the authorization code, verifies the RS256 ID token against Kael JWKS, provisions the user by sub,
// creates a Kizuna session, and sets authentication cookies.
func (h *AuthHandler) HandleCallback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	stateCookie, stateErr := h.getCookie(r, "oauth_state")
	nonceCookie, nonceErr := h.getCookie(r, "oauth_nonce")
	verifierCookie, verifierErr := h.getCookie(r, "oauth_verifier")

	// Always purge temporary OAuth cookies immediately.
	h.clearOAuthCookies(w)

	// Check provider error before reading code or calling /oidc/token.
	if oauthErr := strings.TrimSpace(r.URL.Query().Get("error")); oauthErr != "" {
		h.redirectLoginError(w, r, normalizeCallbackError(oauthErr))
		return
	}

	queryState := r.URL.Query().Get("state")
	if stateErr != nil || stateCookie.Value == "" || queryState == "" ||
		subtle.ConstantTimeCompare([]byte(stateCookie.Value), []byte(queryState)) != 1 {
		h.redirectLoginError(w, r, "invalid_state")
		return
	}

	if nonceErr != nil || nonceCookie.Value == "" {
		h.redirectLoginError(w, r, "invalid_state")
		return
	}

	if verifierErr != nil || verifierCookie.Value == "" {
		h.redirectLoginError(w, r, "invalid_state")
		return
	}

	code := r.URL.Query().Get("code")
	if code == "" {
		h.redirectLoginError(w, r, "invalid_state")
		return
	}

	kaelUser, err := h.kaelClient.ExchangeAndVerify(ctx, code, verifierCookie.Value, nonceCookie.Value)
	if err != nil {
		slog.Error("kael callback exchange failed", "error", err)
		switch {
		case errors.Is(err, auth.ErrEmailNotVerified):
			h.redirectLoginError(w, r, "unverified_email")
		case errors.Is(err, auth.ErrNonceMismatch):
			h.redirectLoginError(w, r, "invalid_state")
		case errors.Is(err, auth.ErrOAuthRateLimited):
			h.redirectLoginError(w, r, "rate_limited")
		case errors.Is(err, auth.ErrOAuthUnavailable):
			h.redirectLoginError(w, r, "temporarily_unavailable")
		default:
			h.redirectLoginError(w, r, "auth_failed")
		}
		return
	}

	// Provision or update user keyed on immutable Kael sub UUID.
	user, err := h.userStore.UpsertUserByKaelSubject(ctx, kaelUser.Sub, kaelUser.Email, kaelUser.Name, kaelUser.Picture)
	if err != nil {
		slog.Error("kael callback user upsert failed", "error", err)
		h.redirectLoginError(w, r, "auth_failed")
		return
	}

	ip := h.extractClientIP(r)
	ua := r.UserAgent()

	tokens, err := h.sessionMgr.CreateSession(ctx, user.ID, ua, ip)
	if err != nil {
		slog.Error("kael callback session creation failed", "error", err)
		h.redirectLoginError(w, r, "auth_failed")
		return
	}

	h.setAuthCookies(w, tokens)
	http.Redirect(w, r, h.redirectURL, http.StatusTemporaryRedirect)
}

// HandleRefresh rotates the refresh token and issues a new access token.
func (h *AuthHandler) HandleRefresh(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	cookie, err := h.getCookie(r, "refresh_token")
	if err != nil || cookie.Value == "" {
		http.Error(w, "missing refresh token cookie", http.StatusUnauthorized)
		return
	}

	tokens, err := h.sessionMgr.RotateSession(ctx, cookie.Value, r.UserAgent(), h.extractClientIP(r))
	if err != nil {
		if errors.Is(err, auth.ErrBreachDetected) {
			h.clearAuthCookies(w)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"error":   "security_breach",
				"message": "refresh token reuse detected; all sessions revoked",
			})
			return
		}
		if errors.Is(err, auth.ErrSessionRevoked) || errors.Is(err, auth.ErrSessionExpired) || errors.Is(err, auth.ErrSessionNotFound) {
			h.clearAuthCookies(w)
			http.Error(w, "session invalid or expired", http.StatusUnauthorized)
			return
		}
		http.Error(w, "failed to rotate session", http.StatusInternalServerError)
		return
	}

	h.setAuthCookies(w, tokens)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

// HandleLogout clears Kizuna's client auth cookies without revoking any session or calling Kael logout.
func (h *AuthHandler) HandleLogout(w http.ResponseWriter, r *http.Request) {
	h.clearAuthCookies(w)
	w.WriteHeader(http.StatusNoContent)
}

// HandleMe inspects the access token and returns the authenticated user's profile.
func (h *AuthHandler) HandleMe(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	tokenStr := ""
	if cookie, err := h.getCookie(r, "access_token"); err == nil && cookie.Value != "" {
		tokenStr = cookie.Value
	} else if authHeader := r.Header.Get("Authorization"); strings.HasPrefix(authHeader, "Bearer ") {
		tokenStr = strings.TrimPrefix(authHeader, "Bearer ")
	}

	if tokenStr == "" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	claims, err := h.signer.Verify(tokenStr)
	if err != nil {
		http.Error(w, "invalid or expired token", http.StatusUnauthorized)
		return
	}

	user, err := h.userStore.GetUserByID(ctx, claims.UserID)
	if err != nil {
		if errors.Is(err, domain.ErrUserNotFound) {
			http.Error(w, "user not found", http.StatusNotFound)
			return
		}
		http.Error(w, "failed to load user profile", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"user": user})
}

func (h *AuthHandler) redirectLoginError(w http.ResponseWriter, r *http.Request, code string) {
	base := strings.TrimRight(h.redirectURL, "/")
	if base == "" {
		base = ""
	}
	target := base + "/login?error=" + url.QueryEscape(code)
	http.Redirect(w, r, target, http.StatusTemporaryRedirect)
}

func normalizeCallbackError(code string) string {
	switch code {
	case "access_denied", "temporarily_unavailable", "rate_limited":
		return code
	default:
		return "auth_failed"
	}
}

func (h *AuthHandler) oauthCookieName(baseName string) string {
	if h.secureCookie {
		return "__Host-" + baseName
	}
	return baseName
}

func (h *AuthHandler) accessTokenCookieName() string {
	if h.secureCookie {
		return "__Host-access_token"
	}
	return "access_token"
}

func (h *AuthHandler) refreshTokenCookieName() string {
	if h.secureCookie {
		// RFC 6265bis: __Host- requires Path=/; use __Secure- so we can scope refresh tokens to /api/v1/auth.
		return "__Secure-refresh_token"
	}
	return "refresh_token"
}

func (h *AuthHandler) getCookie(r *http.Request, baseName string) (*http.Cookie, error) {
	// Try prefixed cookies first (__Secure- / __Host-), then non-prefixed fallback.
	if c, err := r.Cookie("__Secure-" + baseName); err == nil && c.Value != "" {
		return c, nil
	}
	if c, err := r.Cookie("__Host-" + baseName); err == nil && c.Value != "" {
		return c, nil
	}
	return r.Cookie(baseName)
}

func (h *AuthHandler) setAuthCookies(w http.ResponseWriter, tokens auth.AuthTokens) {
	// Access token: 15 minutes, available on all routes
	h.setCookie(w, h.accessTokenCookieName(), tokens.AccessToken, "/", 900, http.SameSiteLaxMode)
	// Refresh token: 30 days, scoped to /api/v1/auth (only update if non-empty to avoid clobbering during grace period)
	if tokens.RefreshToken != "" {
		h.setCookie(w, h.refreshTokenCookieName(), tokens.RefreshToken, "/api/v1/auth", 30*24*3600, http.SameSiteStrictMode)
	}
}

func (h *AuthHandler) clearOAuthCookies(w http.ResponseWriter) {
	h.clearCookie(w, "__Host-oauth_state", "/", http.SameSiteLaxMode)
	h.clearCookie(w, "oauth_state", "/", http.SameSiteLaxMode)
	h.clearCookie(w, "__Host-oauth_nonce", "/", http.SameSiteLaxMode)
	h.clearCookie(w, "oauth_nonce", "/", http.SameSiteLaxMode)
	h.clearCookie(w, "__Host-oauth_verifier", "/", http.SameSiteLaxMode)
	h.clearCookie(w, "oauth_verifier", "/", http.SameSiteLaxMode)
}

func (h *AuthHandler) clearAuthCookies(w http.ResponseWriter) {
	h.clearCookie(w, "__Host-access_token", "/", http.SameSiteLaxMode)
	h.clearCookie(w, "access_token", "/", http.SameSiteLaxMode)
	h.clearCookie(w, "__Secure-refresh_token", "/api/v1/auth", http.SameSiteStrictMode)
	h.clearCookie(w, "__Host-refresh_token", "/api/v1/auth", http.SameSiteStrictMode)
	h.clearCookie(w, "refresh_token", "/api/v1/auth", http.SameSiteStrictMode)
}

func (h *AuthHandler) setCookie(w http.ResponseWriter, name, value, path string, maxAge int, sameSite http.SameSite) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		MaxAge:   maxAge,
		Secure:   h.secureCookie,
		HttpOnly: true,
		SameSite: sameSite,
	})
}

func (h *AuthHandler) clearCookie(w http.ResponseWriter, name, path string, sameSite http.SameSite) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     path,
		MaxAge:   -1,
		Secure:   h.secureCookie,
		HttpOnly: true,
		SameSite: sameSite,
		Expires:  time.Unix(0, 0),
	})
}

func (h *AuthHandler) extractClientIP(r *http.Request) string {
	if h.trustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			ip := strings.TrimSpace(parts[0])
			if net.ParseIP(ip) != nil {
				return ip
			}
		}
		if xrip := r.Header.Get("X-Real-IP"); xrip != "" {
			ip := strings.TrimSpace(xrip)
			if net.ParseIP(ip) != nil {
				return ip
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && net.ParseIP(host) != nil {
		return host
	}
	if net.ParseIP(r.RemoteAddr) != nil {
		return r.RemoteAddr
	}
	return ""
}
