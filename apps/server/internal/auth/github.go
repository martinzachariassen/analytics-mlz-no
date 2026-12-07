package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// GitHub signs users in with a GitHub OAuth App.
// Create one at https://github.com/settings/developers with the callback URL
// <PUBLIC_URL>/api/auth/github/callback.
type GitHub struct {
	ClientID     string
	ClientSecret string

	// Endpoints; overridable in tests. Empty values use github.com.
	AuthURL  string
	TokenURL string
	APIURL   string
	Client   *http.Client
}

const (
	defaultAuthURL     = "https://github.com/login/oauth/authorize"
	defaultExchangeURL = "https://github.com/login/oauth/access_token"
	defaultAPIURL      = "https://api.github.com"
	apiVersion         = "2022-11-28"
	requestTimeout     = 10 * time.Second
	// maxResponseBytes bounds what is read from the provider.
	maxResponseBytes = 1 << 20
)

// Name implements Provider.
func (g *GitHub) Name() string { return "github" }

// AuthCodeURL implements Provider. No scope is requested: the public profile (id and
// login) is all that is read.
func (g *GitHub) AuthCodeURL(state, redirectURI, codeChallenge string) string {
	query := url.Values{
		"client_id":             {g.ClientID},
		"redirect_uri":          {redirectURI},
		"state":                 {state},
		"allow_signup":          {"false"},
		"code_challenge":        {codeChallenge},
		"code_challenge_method": {"S256"},
	}
	return orDefault(g.AuthURL, defaultAuthURL) + "?" + query.Encode()
}

// Identify implements Provider. The access token is used once and discarded.
func (g *GitHub) Identify(ctx context.Context, code, redirectURI, codeVerifier string) (Identity, error) {
	accessToken, err := g.exchangeCode(ctx, code, redirectURI, codeVerifier)
	if err != nil {
		return Identity{}, err
	}
	return g.fetchUser(ctx, accessToken)
}

func (g *GitHub) exchangeCode(ctx context.Context, code, redirectURI, codeVerifier string) (string, error) {
	form := url.Values{
		"client_id":     {g.ClientID},
		"client_secret": {g.ClientSecret},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"code_verifier": {codeVerifier},
	}
	tokenURL := orDefault(g.TokenURL, defaultExchangeURL)
	// Endpoints are fixed GitHub URLs; they are only overridden in tests.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode())) //nolint:gosec // G704: not user-controlled
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	var token struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	if err := g.do(req, &token); err != nil {
		return "", fmt.Errorf("token exchange: %w", err)
	}
	if token.AccessToken == "" {
		return "", fmt.Errorf("token exchange: %s %s", token.Error, token.Description)
	}
	return token.AccessToken, nil
}

func (g *GitHub) fetchUser(ctx context.Context, accessToken string) (Identity, error) {
	userURL := orDefault(g.APIURL, defaultAPIURL) + "/user"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, userURL, nil) //nolint:gosec // G704: not user-controlled
	if err != nil {
		return Identity{}, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", apiVersion)

	var user struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
	}
	if err := g.do(req, &user); err != nil {
		return Identity{}, fmt.Errorf("fetch user: %w", err)
	}
	if user.ID == 0 || user.Login == "" {
		return Identity{}, errors.New("fetch user: empty response")
	}
	return Identity{ID: strconv.FormatInt(user.ID, 10), Login: user.Login}, nil
}

func (g *GitHub) do(req *http.Request, v any) error {
	client := g.Client
	if client == nil {
		client = &http.Client{Timeout: requestTimeout}
	}
	resp, err := client.Do(req) //nolint:gosec // G704: request URLs are fixed GitHub endpoints
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %s", resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(v)
}

func orDefault(value, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}
