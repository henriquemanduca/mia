package pocketbase

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/henriquemanduca/mia/internal/domain"
)

type pbAuthResponse struct {
	Token  string `json:"token"`
	Record struct {
		ID    string `json:"id"`
		Email string `json:"email"`
	} `json:"record"`
}

// JWTClaims holds unverified claims extracted from a PocketBase auth JWT payload.
type JWTClaims struct {
	ID           string
	CollectionID string
	Type         string
	ExpiresAt    time.Time
	HasExp       bool
	Refreshable  *bool
}

// ParseJWTClaims extracts unverified claims from a JWT payload without verifying its signature.
func ParseJWTClaims(token string) (JWTClaims, bool) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 || parts[1] == "" {
		return JWTClaims{}, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return JWTClaims{}, false
	}
	var raw struct {
		ID           string `json:"id"`
		CollectionID string `json:"collectionId"`
		Type         string `json:"type"`
		Exp          int64  `json:"exp"`
		Refreshable  *bool  `json:"refreshable"`
	}
	if err := json.Unmarshal(payload, &raw); err != nil {
		return JWTClaims{}, false
	}
	claims := JWTClaims{
		ID:           raw.ID,
		CollectionID: raw.CollectionID,
		Type:         raw.Type,
		Refreshable:  raw.Refreshable,
	}
	if raw.Exp > 0 {
		claims.HasExp = true
		claims.ExpiresAt = time.Unix(raw.Exp, 0).UTC()
	}
	return claims, true
}

// ParseJWTExpiry extracts the exp claim from a JWT payload without verifying its signature.
func ParseJWTExpiry(token string) (time.Time, bool) {
	claims, ok := ParseJWTClaims(token)
	if !ok || !claims.HasExp {
		return time.Time{}, false
	}
	return claims.ExpiresAt, true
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
	path := fmt.Sprintf("/api/collections/%s/auth-with-password", url.PathEscape(collection))
	if err := c.doJSON(ctx, http.MethodPost, path, nil, body, &resp, authModeLogin, ""); err != nil {
		if collection == "_superusers" {
			if appErr, ok := domain.AsAppError(err); ok && appErr.ExitCode == domain.ExitAuth && appErr.Hint == "check email and password" {
				return domain.AuthSession{}, appErr.WithHint("check superuser email and password")
			}
		}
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

// AuthRefresh refreshes the current auth JWT token via /api/collections/{collection}/auth-refresh.
// It uses the collectionId claim from the JWT when present, falling back to "users".
func (c *Client) AuthRefresh(ctx context.Context) (domain.AuthSession, error) {
	if c.token == "" {
		return domain.AuthSession{}, domain.NewAuthError(
			"not authenticated",
			"run 'mia auth login' or set MIA_TOKEN",
		)
	}
	collection := "users"
	if claims, ok := ParseJWTClaims(c.token); ok && strings.TrimSpace(claims.CollectionID) != "" {
		collection = strings.TrimSpace(claims.CollectionID)
	}
	path := fmt.Sprintf("/api/collections/%s/auth-refresh", url.PathEscape(collection))
	var resp pbAuthResponse
	if err := c.doJSONWithRetry(ctx, http.MethodPost, path, nil, nil, &resp, authModeUser, "", false); err != nil {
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

	claims, _ := ParseJWTClaims(c.token)
	if claims.HasExp && !claims.ExpiresAt.After(now) {
		if c.hasEnvCredentials() {
			return c.loginWithEnvCredentials(ctx)
		}
		return domain.NewAuthError(
			fmt.Sprintf("auth token expired at %s", claims.ExpiresAt.Format(time.RFC3339)),
			"run 'mia auth login' again or set MIA_EMAIL and MIA_PASSWORD",
		)
	}

	// Automatically refresh refreshable config-stored JWTs approaching expiration.
	isRefreshable := claims.Refreshable == nil || *claims.Refreshable
	if c.tokenSource == "config" && isRefreshable && claims.HasExp && c.refreshWindow > 0 && claims.ExpiresAt.Sub(now) < c.refreshWindow {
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
