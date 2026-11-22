package http

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"kizuna/api/internal/auth"
	"kizuna/api/internal/domain"
	"kizuna/api/internal/middleware"
)

// UserStore defines user lookup and upsert boundaries for the auth handler.
type UserStore interface {
	UpsertUserByEmail(ctx context.Context, email, name, avatarURL string) (*domain.User, error)
	GetUserByID(ctx context.Context, id string) (*domain.User, error)
}

// AuthHandler handles authentication routes: Google OAuth, token refresh, and user inspection.
type AuthHandler struct {
	sessionMgr    *auth.SessionManager
	googleClient  *auth.GoogleClient
	userStore     UserStore
	signer        auth.Signer
	redirectURL   string
	allowedOrigin string
	secureCookie  bool
}

// NewAuthHandler creates a new AuthHandler.
func NewAuthHandler(
	sessionMgr *auth.SessionManager,
	googleClient *auth.GoogleClient,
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
		googleClient:  googleClient,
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

// HandleGoogleLogin redirects the client to Google's consent screen with state and PKCE verifier cookies.
func (h *AuthHandler) HandleGoogleLogin(w http.ResponseWriter, r *http.Request) {
	state, err := auth.GenerateRandomToken(32)
	if err != nil {
		http.Error(w, "failed to generate oauth state", http.StatusInternalServerError)
		return
	}

	verifier, challenge, err := auth.GeneratePKCE()
	if err != nil {
		http.Error(w, "failed to generate pkce challenge", http.StatusInternalServerError)
		return
	}

	// Store state and verifier in temporary 5-minute cookies
	h.setCookie(w, h.oauthCookieName("oauth_state"), state, "/", 300, http.SameSiteLaxMode)
	h.setCookie(w, h.oauthCookieName("oauth_verifier"), verifier, "/", 300, http.SameSiteLaxMode)

	authURL := h.googleClient.AuthURL(state, challenge)
	http.Redirect(w, r, authURL, http.StatusTemporaryRedirect)
}

// HandleGoogleCallback processes the OAuth code redirect, verifies state & PKCE,
// auto-provisions the user, creates a session, and sets final authentication cookies.
func (h *AuthHandler) HandleGoogleCallback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	stateCookie, err := h.getCookie(r, "oauth_state")
	if err != nil || stateCookie.Value == "" || stateCookie.Value != r.URL.Query().Get("state") {
		http.Error(w, "invalid or expired oauth state", http.StatusBadRequest)
		return
	}

	verifierCookie, err := h.getCookie(r, "oauth_verifier")
	if err != nil || verifierCookie.Value == "" {
		http.Error(w, "missing pkce verifier", http.StatusBadRequest)
		return
	}

	// Purge temporary cookies
	h.clearCookie(w, "__Host-oauth_state", "/")
	h.clearCookie(w, "oauth_state", "/")
	h.clearCookie(w, "__Host-oauth_verifier", "/")
	h.clearCookie(w, "oauth_verifier", "/")

	code := r.URL.Query().Get("code")
	if code == "" {
		http.Error(w, "missing oauth authorization code", http.StatusBadRequest)
		return
	}

	googleUser, err := h.googleClient.ExchangeAndFetchUser(ctx, code, verifierCookie.Value)
	if err != nil {
		if errors.Is(err, auth.ErrEmailNotVerified) {
			http.Error(w, "unverified email accounts are not permitted", http.StatusForbidden)
			return
		}
		http.Error(w, "failed to authenticate with google", http.StatusUnauthorized)
		return
	}

	// Auto-provision user account (JIT)
	user, err := h.userStore.UpsertUserByEmail(ctx, googleUser.Email, googleUser.Name, googleUser.Picture)
	if err != nil {
		http.Error(w, "failed to provision user record", http.StatusInternalServerError)
		return
	}

	ip := extractClientIP(r)
	ua := r.UserAgent()

	tokens, err := h.sessionMgr.CreateSession(ctx, user.ID, ua, ip)
	if err != nil {
		http.Error(w, "failed to create user session", http.StatusInternalServerError)
		return
	}

	// Set hardened authentication cookies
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

	tokens, err := h.sessionMgr.RotateSession(ctx, cookie.Value, r.UserAgent(), extractClientIP(r))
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

// HandleLogout revokes the session in PostgreSQL and purges client cookies.
func (h *AuthHandler) HandleLogout(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	if cookie, err := h.getCookie(r, "refresh_token"); err == nil && cookie.Value != "" {
		_ = h.sessionMgr.RevokeSession(ctx, cookie.Value)
	}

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
		http.Error(w, "user not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"user": user})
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
		return "__Host-refresh_token"
	}
	return "refresh_token"
}

func (h *AuthHandler) getCookie(r *http.Request, baseName string) (*http.Cookie, error) {
	// Try prefixed cookie first, then non-prefixed fallback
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

func (h *AuthHandler) clearAuthCookies(w http.ResponseWriter) {
	h.clearCookie(w, "__Host-access_token", "/")
	h.clearCookie(w, "access_token", "/")
	h.clearCookie(w, "__Host-refresh_token", "/api/v1/auth")
	h.clearCookie(w, "refresh_token", "/api/v1/auth")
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

func (h *AuthHandler) clearCookie(w http.ResponseWriter, name, path string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     path,
		MaxAge:   -1,
		Secure:   h.secureCookie,
		HttpOnly: true,
		Expires:  time.Unix(0, 0),
	})
}

func extractClientIP(r *http.Request) string {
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
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && net.ParseIP(host) != nil {
		return host
	}
	if net.ParseIP(r.RemoteAddr) != nil {
		return r.RemoteAddr
	}
	return ""
}
