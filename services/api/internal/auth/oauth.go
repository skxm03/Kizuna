package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	ErrOAuthExchangeFailed = errors.New("oauth code exchange failed")
	ErrEmailNotVerified    = errors.New("google account email is not verified")
	ErrUserInfoFailed      = errors.New("failed to retrieve user info from google")
)

const (
	defaultGoogleAuthURL     = "https://accounts.google.com/o/oauth2/v2/auth"
	defaultGoogleTokenURL    = "https://oauth2.googleapis.com/token"
	defaultGoogleUserInfoURL = "https://openidconnect.googleapis.com/v1/userinfo"
)

// GoogleUser holds verified claims returned by Google OpenID UserInfo.
type GoogleUser struct {
	ID            string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
	Picture       string `json:"picture"`
}

// GoogleConfig holds OAuth 2.0 configuration for Google.
type GoogleConfig struct {
	ClientID     string
	ClientSecret string
	RedirectURI  string
	AuthURL      string
	TokenURL     string
	UserInfoURL  string
}

// GoogleClient handles OAuth 2.0 PKCE flow with Google.
type GoogleClient struct {
	cfg        GoogleConfig
	httpClient *http.Client
}

// NewGoogleClient creates a new GoogleClient with defaults.
func NewGoogleClient(cfg GoogleConfig, opts ...func(*GoogleClient)) *GoogleClient {
	if cfg.AuthURL == "" {
		cfg.AuthURL = defaultGoogleAuthURL
	}
	if cfg.TokenURL == "" {
		cfg.TokenURL = defaultGoogleTokenURL
	}
	if cfg.UserInfoURL == "" {
		cfg.UserInfoURL = defaultGoogleUserInfoURL
	}
	gc := &GoogleClient{
		cfg: cfg,
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
	for _, opt := range opts {
		opt(gc)
	}
	return gc
}

// WithHTTPClient allows passing a custom http.Client (e.g. for testing with an in-memory transport).
func WithHTTPClient(client *http.Client) func(*GoogleClient) {
	return func(gc *GoogleClient) {
		if client != nil {
			gc.httpClient = client
		}
	}
}

// GeneratePKCE generates a code verifier and its S256 code challenge.
func GeneratePKCE() (verifier, challenge string, err error) {
	// RFC 7636: verifier is 43-128 chars. 32 raw bytes URL-encoded gives 43 chars.
	verifier, err = GenerateRandomToken(32)
	if err != nil {
		return "", "", fmt.Errorf("failed to generate verifier: %w", err)
	}
	challenge = ComputeS256Challenge(verifier)
	return verifier, challenge, nil
}

// ComputeS256Challenge returns the base64url-nopad SHA256 hash of the verifier.
func ComputeS256Challenge(verifier string) string {
	h := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

// AuthURL returns the URL to redirect the user to for Google authorization.
func (c *GoogleClient) AuthURL(state, challenge string) string {
	params := url.Values{
		"client_id":             {c.cfg.ClientID},
		"redirect_uri":          {c.cfg.RedirectURI},
		"response_type":         {"code"},
		"scope":                 {"openid email profile"},
		"state":                 {state},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"access_type":           {"online"},
		"prompt":                {"select_account"},
	}
	return c.cfg.AuthURL + "?" + params.Encode()
}

// ExchangeAndFetchUser exchanges the code with the PKCE verifier, calls UserInfo,
// and asserts that email_verified is true.
func (c *GoogleClient) ExchangeAndFetchUser(ctx context.Context, code, verifier string) (*GoogleUser, error) {
	data := url.Values{
		"code":          {code},
		"client_id":     {c.cfg.ClientID},
		"client_secret": {c.cfg.ClientSecret},
		"redirect_uri":  {c.cfg.RedirectURI},
		"grant_type":    {"authorization_code"},
		"code_verifier": {verifier},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.TokenURL, strings.NewReader(data.Encode()))
	if err != nil {
		return nil, fmt.Errorf("failed to create token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrOAuthExchangeFailed, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("%w: status %d body %s", ErrOAuthExchangeFailed, resp.StatusCode, string(body))
	}

	var tokenResp struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tokenResp); err != nil {
		return nil, fmt.Errorf("failed to decode token response: %w", err)
	}

	// Fetch UserInfo with access token
	userReq, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.UserInfoURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create userinfo request: %w", err)
	}
	userReq.Header.Set("Authorization", "Bearer "+tokenResp.AccessToken)

	userResp, err := c.httpClient.Do(userReq)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUserInfoFailed, err)
	}
	defer userResp.Body.Close()

	if userResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: status %d", ErrUserInfoFailed, userResp.StatusCode)
	}

	var googleUser GoogleUser
	if err := json.NewDecoder(userResp.Body).Decode(&googleUser); err != nil {
		return nil, fmt.Errorf("failed to decode userinfo: %w", err)
	}

	if !googleUser.EmailVerified {
		return nil, ErrEmailNotVerified
	}

	return &googleUser, nil
}
