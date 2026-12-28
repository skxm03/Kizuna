package auth

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

var (
	ErrOAuthExchangeFailed = errors.New("oauth code exchange failed")
	ErrOAuthRateLimited    = errors.New("oauth provider rate limited")
	ErrOAuthUnavailable    = errors.New("oauth provider temporarily unavailable")
	ErrInvalidIDToken      = errors.New("invalid kael id token")
	ErrNonceMismatch       = errors.New("kael id token nonce mismatch")
	ErrEmailNotVerified    = errors.New("kael account email is not verified")
	ErrUserInfoFailed      = errors.New("failed to retrieve user info from kael")
)

const (
	DefaultKaelIssuer = "https://api.kael.devclubxnst.com"

	defaultJWKSCacheTTL        = 5 * time.Minute
	defaultJWKSRefreshCooldown = 10 * time.Second
	defaultClockSkew           = 60 * time.Second
	maxOAuthResponseBytes      = 1 << 20 // 1 MiB
)

// KaelUser holds verified identity claims from a Kael OIDC ID token (and optional UserInfo).
type KaelUser struct {
	Sub           string `json:"sub"`
	SID           string `json:"sid"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
	Picture       string `json:"picture"`
}

// KaelConfig holds confidential OIDC client configuration for Kael.
type KaelConfig struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	RedirectURI  string
	AuthURL      string
	TokenURL     string
	UserInfoURL  string
	JWKSURL      string
}

// KaelClient handles OIDC Authorization Code + PKCE S256 + state + nonce + RS256 JWKS verification with Kael.
type KaelClient struct {
	cfg        KaelConfig
	issuer     string
	httpClient *http.Client
	nowFunc    func() time.Time

	jwksMu           sync.RWMutex
	jwksKeys         map[string]*rsa.PublicKey
	jwksExpiresAt    time.Time
	lastForceRefresh time.Time
}

// NewKaelClient creates a KaelClient deriving OIDC endpoints from Issuer when not overridden.
func NewKaelClient(cfg KaelConfig, opts ...func(*KaelClient)) *KaelClient {
	issuer := strings.TrimRight(strings.TrimSpace(cfg.Issuer), "/")
	if issuer == "" {
		issuer = DefaultKaelIssuer
	}
	if cfg.AuthURL == "" {
		cfg.AuthURL = issuer + "/oidc/authorize"
	}
	if cfg.TokenURL == "" {
		cfg.TokenURL = issuer + "/oidc/token"
	}
	if cfg.UserInfoURL == "" {
		cfg.UserInfoURL = issuer + "/oidc/userinfo"
	}
	if cfg.JWKSURL == "" {
		cfg.JWKSURL = issuer + "/.well-known/jwks.json"
	}
	cfg.Issuer = issuer

	kc := &KaelClient{
		cfg:    cfg,
		issuer: issuer,
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
		nowFunc:  time.Now,
		jwksKeys: make(map[string]*rsa.PublicKey),
	}
	for _, opt := range opts {
		opt(kc)
	}
	return kc
}

// WithHTTPClient overrides the underlying http.Client (used in tests).
func WithHTTPClient(client *http.Client) func(*KaelClient) {
	return func(kc *KaelClient) {
		if client != nil {
			kc.httpClient = client
		}
	}
}

// WithClock overrides the clock used for JWT exp/iat verification (used in tests).
func WithClock(now func() time.Time) func(*KaelClient) {
	return func(kc *KaelClient) {
		if now != nil {
			kc.nowFunc = now
		}
	}
}

// GeneratePKCE generates an RFC 7636 code verifier and its S256 code challenge.
func GeneratePKCE() (verifier, challenge string, err error) {
	verifier, err = GenerateRandomToken(32)
	if err != nil {
		return "", "", fmt.Errorf("failed to generate verifier: %w", err)
	}
	challenge = ComputeS256Challenge(verifier)
	return verifier, challenge, nil
}

// ComputeS256Challenge returns the base64url-nopad SHA256 digest of verifier.
func ComputeS256Challenge(verifier string) string {
	h := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

// IsConfigured reports whether the required confidential client credentials are present.
func (c *KaelClient) IsConfigured() bool {
	return strings.TrimSpace(c.cfg.ClientID) != "" &&
		strings.TrimSpace(c.cfg.ClientSecret) != "" &&
		strings.TrimSpace(c.cfg.RedirectURI) != ""
}

// AuthURL builds Kael's /oidc/authorize redirect URL with mandatory PKCE S256, state, and nonce.
func (c *KaelClient) AuthURL(state, nonce, challenge string) string {
	params := url.Values{
		"client_id":             {c.cfg.ClientID},
		"redirect_uri":          {c.cfg.RedirectURI},
		"response_type":         {"code"},
		"scope":                 {"openid profile email"},
		"state":                 {state},
		"nonce":                 {nonce},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}
	return c.cfg.AuthURL + "?" + params.Encode()
}

// ExchangeAndVerify exchanges the authorization code with PKCE verifier and client_secret,
// cryptographically verifies the RS256 ID token against Kael's JWKS (enforcing typ="JWT",
// iss, aud, exp, iat, and nonce), and asserts email_verified is true.
func (c *KaelClient) ExchangeAndVerify(ctx context.Context, code, verifier, expectedNonce string) (*KaelUser, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {c.cfg.RedirectURI},
		"client_id":     {c.cfg.ClientID},
		"client_secret": {c.cfg.ClientSecret},
		"code_verifier": {verifier},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("failed to create token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrOAuthExchangeFailed, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxOAuthResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("%w: failed reading token response: %v", ErrOAuthExchangeFailed, err)
	}

	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, fmt.Errorf("%w: status 429", ErrOAuthRateLimited)
	}
	if resp.StatusCode == http.StatusServiceUnavailable {
		return nil, fmt.Errorf("%w: status 503", ErrOAuthUnavailable)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: status %d body %s", ErrOAuthExchangeFailed, resp.StatusCode, string(body))
	}

	var tokenResp struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		IDToken     string `json:"id_token"`
	}
	if err := json.Unmarshal(body, &tokenResp); err != nil {
		return nil, fmt.Errorf("failed to decode token response: %w", err)
	}
	if strings.TrimSpace(tokenResp.IDToken) == "" {
		return nil, fmt.Errorf("%w: missing id_token", ErrInvalidIDToken)
	}

	user, err := c.VerifyIDToken(ctx, tokenResp.IDToken, expectedNonce)
	if err != nil {
		return nil, err
	}

	// Fallback to /oidc/userinfo only if email claim was omitted from id_token.
	if user.Email == "" && tokenResp.AccessToken != "" {
		ui, uiErr := c.fetchUserInfo(ctx, tokenResp.AccessToken)
		if uiErr != nil {
			return nil, uiErr
		}
		if ui.Sub != "" && ui.Sub != user.Sub {
			return nil, fmt.Errorf("%w: userinfo subject mismatch", ErrInvalidIDToken)
		}
		user.Email = ui.Email
		user.EmailVerified = ui.EmailVerified
		if user.Name == "" {
			user.Name = ui.Name
		}
		if user.Picture == "" {
			user.Picture = ui.Picture
		}
	}

	if !user.EmailVerified || strings.TrimSpace(user.Email) == "" {
		return nil, ErrEmailNotVerified
	}

	user.Email = strings.TrimSpace(user.Email)
	user.Name = strings.TrimSpace(user.Name)
	if user.Name == "" {
		if local, _, ok := strings.Cut(user.Email, "@"); ok && local != "" {
			user.Name = local
		} else {
			user.Name = "DevClub Member"
		}
	}

	return user, nil
}

type audienceClaim []string

func (a *audienceClaim) UnmarshalJSON(data []byte) error {
	var single string
	if err := json.Unmarshal(data, &single); err == nil {
		*a = []string{single}
		return nil
	}
	var multi []string
	if err := json.Unmarshal(data, &multi); err == nil {
		*a = multi
		return nil
	}
	return fmt.Errorf("invalid aud claim")
}

func (a audienceClaim) contains(target string) bool {
	for _, v := range a {
		if v == target {
			return true
		}
	}
	return false
}

// VerifyIDToken validates a Kael RS256 OIDC ID token using Kael's JWKS.
func (c *KaelClient) VerifyIDToken(ctx context.Context, rawToken, expectedNonce string) (*KaelUser, error) {
	parts := strings.Split(rawToken, ".")
	if len(parts) != 3 {
		return nil, fmt.Errorf("%w: malformed jwt", ErrInvalidIDToken)
	}

	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, fmt.Errorf("%w: invalid header encoding", ErrInvalidIDToken)
	}
	var header struct {
		Alg string `json:"alg"`
		Typ string `json:"typ"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return nil, fmt.Errorf("%w: invalid header json", ErrInvalidIDToken)
	}
	if header.Alg != "RS256" {
		return nil, fmt.Errorf("%w: unsupported alg %q", ErrInvalidIDToken, header.Alg)
	}
	if header.Typ != "JWT" {
		return nil, fmt.Errorf("%w: invalid typ %q", ErrInvalidIDToken, header.Typ)
	}
	if header.Kid == "" {
		return nil, fmt.Errorf("%w: missing kid", ErrInvalidIDToken)
	}

	pubKey, err := c.getPublicKey(ctx, header.Kid)
	if err != nil {
		return nil, err
	}

	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, fmt.Errorf("%w: invalid signature encoding", ErrInvalidIDToken)
	}

	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(pubKey, crypto.SHA256, digest[:], sigBytes); err != nil {
		return nil, fmt.Errorf("%w: signature verification failed", ErrInvalidIDToken)
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("%w: invalid payload encoding", ErrInvalidIDToken)
	}

	var claims struct {
		Iss           string        `json:"iss"`
		Sub           string        `json:"sub"`
		Aud           audienceClaim `json:"aud"`
		Exp           int64         `json:"exp"`
		Iat           int64         `json:"iat"`
		Nonce         string        `json:"nonce"`
		SID           string        `json:"sid"`
		Email         string        `json:"email"`
		EmailVerified bool          `json:"email_verified"`
		Name          string        `json:"name"`
		Picture       string        `json:"picture"`
	}
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return nil, fmt.Errorf("%w: invalid payload json", ErrInvalidIDToken)
	}

	if strings.TrimRight(claims.Iss, "/") != c.issuer {
		return nil, fmt.Errorf("%w: issuer mismatch", ErrInvalidIDToken)
	}
	if !claims.Aud.contains(c.cfg.ClientID) {
		return nil, fmt.Errorf("%w: audience mismatch", ErrInvalidIDToken)
	}
	if strings.TrimSpace(claims.Sub) == "" {
		return nil, fmt.Errorf("%w: missing sub", ErrInvalidIDToken)
	}

	now := c.nowFunc().Unix()
	skew := int64(defaultClockSkew.Seconds())
	if claims.Exp == 0 || now-skew >= claims.Exp {
		return nil, fmt.Errorf("%w: token expired", ErrInvalidIDToken)
	}
	if claims.Iat > 0 && claims.Iat > now+skew {
		return nil, fmt.Errorf("%w: token issued in the future", ErrInvalidIDToken)
	}

	if expectedNonce == "" || subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(expectedNonce)) != 1 {
		return nil, ErrNonceMismatch
	}

	return &KaelUser{
		Sub:           claims.Sub,
		SID:           claims.SID,
		Email:         claims.Email,
		EmailVerified: claims.EmailVerified,
		Name:          claims.Name,
		Picture:       claims.Picture,
	}, nil
}

func (c *KaelClient) getPublicKey(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	now := c.nowFunc()

	c.jwksMu.RLock()
	if now.Before(c.jwksExpiresAt) {
		if k, ok := c.jwksKeys[kid]; ok {
			c.jwksMu.RUnlock()
			return k, nil
		}
	}
	canForceRefresh := now.Sub(c.lastForceRefresh) >= defaultJWKSRefreshCooldown || len(c.jwksKeys) == 0 || !now.Before(c.jwksExpiresAt)
	c.jwksMu.RUnlock()

	if !canForceRefresh {
		return nil, fmt.Errorf("%w: unknown kid %q", ErrInvalidIDToken, kid)
	}

	keys, err := c.fetchJWKS(ctx)
	if err != nil {
		return nil, err
	}

	c.jwksMu.Lock()
	c.jwksKeys = keys
	c.jwksExpiresAt = c.nowFunc().Add(defaultJWKSCacheTTL)
	c.lastForceRefresh = c.nowFunc()
	key, ok := c.jwksKeys[kid]
	c.jwksMu.Unlock()

	if !ok {
		return nil, fmt.Errorf("%w: unknown kid %q", ErrInvalidIDToken, kid)
	}
	return key, nil
}

func (c *KaelClient) fetchJWKS(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.JWKSURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create jwks request: %w", err)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: failed to fetch jwks: %v", ErrOAuthUnavailable, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, fmt.Errorf("%w: jwks status 429", ErrOAuthRateLimited)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: jwks status %d", ErrOAuthUnavailable, resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxOAuthResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("%w: failed reading jwks: %v", ErrOAuthUnavailable, err)
	}

	var jwks struct {
		Keys []struct {
			Kty string `json:"kty"`
			Use string `json:"use"`
			Alg string `json:"alg"`
			Kid string `json:"kid"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.Unmarshal(body, &jwks); err != nil {
		return nil, fmt.Errorf("%w: invalid jwks json", ErrInvalidIDToken)
	}

	keys := make(map[string]*rsa.PublicKey, len(jwks.Keys))
	for _, k := range jwks.Keys {
		if k.Kty != "RSA" || k.Kid == "" {
			continue
		}
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		if k.Alg != "" && k.Alg != "RS256" {
			continue
		}
		pub, err := parseRSAPublicKey(k.N, k.E)
		if err != nil {
			continue
		}
		keys[k.Kid] = pub
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("%w: no valid rs256 keys in jwks", ErrInvalidIDToken)
	}
	return keys, nil
}

func parseRSAPublicKey(nB64, eB64 string) (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(nB64)
	if err != nil || len(nBytes) < 256 { // require >= 2048-bit RSA modulus
		return nil, fmt.Errorf("invalid rsa modulus")
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(eB64)
	if err != nil || len(eBytes) == 0 || len(eBytes) > 8 {
		return nil, fmt.Errorf("invalid rsa exponent")
	}
	var eInt int
	for _, b := range eBytes {
		eInt = (eInt << 8) | int(b)
	}
	if eInt < 3 || eInt%2 == 0 {
		return nil, fmt.Errorf("invalid rsa exponent value")
	}
	return &rsa.PublicKey{
		N: new(big.Int).SetBytes(nBytes),
		E: eInt,
	}, nil
}

func (c *KaelClient) fetchUserInfo(ctx context.Context, accessToken string) (*KaelUser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.UserInfoURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create userinfo request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUserInfoFailed, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: status %d", ErrUserInfoFailed, resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxOAuthResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUserInfoFailed, err)
	}
	var user KaelUser
	if err := json.Unmarshal(body, &user); err != nil {
		return nil, fmt.Errorf("failed to decode userinfo: %w", err)
	}
	return &user, nil
}
