package pocketbase

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/henrique/mia/internal/domain"
)

type pbAuthResponse struct {
	Token  string `json:"token"`
	Record struct {
		ID    string `json:"id"`
		Email string `json:"email"`
	} `json:"record"`
}

// ParseJWTExpiry extracts the exp claim from a JWT payload without verifying its signature.
func ParseJWTExpiry(token string) (time.Time, bool) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 || parts[1] == "" {
		return time.Time{}, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return time.Time{}, false
	}
	var claims struct {
		Exp int64 `json:"exp"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil || claims.Exp <= 0 {
		return time.Time{}, false
	}
	return time.Unix(claims.Exp, 0).UTC(), true
}

// AuthWithPassword authenticates against a PocketBase auth collection (e.g. "users" or "_superusers").
func (c *Client) AuthWithPassword(ctx context.Context, collection, email, password string) (domain.AuthSession, error) {
	email = strings.TrimSpace(email)
	if email == "" || password == "" {
		return domain.AuthSession{}, domain.NewUsageError("email and password are required")
	}

	var resp pbAuthResponse
	body := map[string]string{
		"identity": email,
		"password": password,
	}
	path := fmt.Sprintf("/api/collections/%s/auth-with-password", collection)
	if err := c.doJSON(ctx, http.MethodPost, path, nil, body, &resp, authModeNone, ""); err != nil {
		return domain.AuthSession{}, err
	}
	if resp.Token == "" {
		return domain.AuthSession{}, domain.NewAuthError("server returned empty auth token")
	}

	exp, _ := ParseJWTExpiry(resp.Token)
	return domain.AuthSession{
		Token:     resp.Token,
		UserID:    resp.Record.ID,
		Email:     resp.Record.Email,
		ExpiresAt: exp,
	}, nil
}

// AuthRefresh refreshes the current user JWT token via /api/collections/users/auth-refresh.
func (c *Client) AuthRefresh(ctx context.Context) (domain.AuthSession, error) {
	if c.token == "" {
		return domain.AuthSession{}, domain.NewAuthError(
			"not authenticated",
			"run 'mia auth login' or set MIA_TOKEN",
		)
	}
	var resp pbAuthResponse
	if err := c.doJSONWithRetry(ctx, http.MethodPost, "/api/collections/users/auth-refresh", nil, nil, &resp, authModeUser, "", false); err != nil {
		return domain.AuthSession{}, err
	}
	if resp.Token == "" {
		return domain.AuthSession{}, domain.NewAuthError("server returned empty refreshed token")
	}

	exp, _ := ParseJWTExpiry(resp.Token)
	session := domain.AuthSession{
		Token:     resp.Token,
		UserID:    resp.Record.ID,
		Email:     resp.Record.Email,
		ExpiresAt: exp,
	}
	c.token = session.Token
	return session, nil
}

// EnsureAuth guarantees the client holds a usable JWT token, refreshing config tokens
// close to expiry or performing headless re-login when MIA_EMAIL/MIA_PASSWORD are set.
func (c *Client) EnsureAuth(ctx context.Context) error {
	now := c.now()

	if c.token == "" {
		if c.hasEnvCredentials() {
			return c.loginWithEnvCredentials(ctx)
		}
		return domain.NewAuthError(
			"not authenticated",
			"run 'mia auth login', set MIA_TOKEN, or set MIA_EMAIL and MIA_PASSWORD",
		)
	}

	exp, hasExp := ParseJWTExpiry(c.token)
	if hasExp && !exp.After(now) {
		if c.hasEnvCredentials() {
			return c.loginWithEnvCredentials(ctx)
		}
		return domain.NewAuthError(
			fmt.Sprintf("auth token expired at %s", exp.Format(time.RFC3339)),
			"run 'mia auth login' again or set MIA_EMAIL and MIA_PASSWORD",
		)
	}

	// Automatically refresh config-stored JWTs approaching expiration.
	if c.tokenSource == "config" && hasExp && c.refreshWindow > 0 && exp.Sub(now) < c.refreshWindow {
		session, err := c.AuthRefresh(ctx)
		if err != nil {
			if c.hasEnvCredentials() {
				return c.loginWithEnvCredentials(ctx)
			}
			return err
		}
		if c.onTokenUpdate != nil {
			if err := c.onTokenUpdate(session); err != nil {
				return err
			}
		}
	}

	return nil
}

func (c *Client) loginWithEnvCredentials(ctx context.Context) error {
	session, err := c.AuthWithPassword(ctx, "users", c.envEmail, c.envPassword)
	if err != nil {
		return err
	}
	c.token = session.Token
	if c.tokenSource != "env" && c.onTokenUpdate != nil {
		if err := c.onTokenUpdate(session); err != nil {
			return err
		}
	}
	return nil
}
