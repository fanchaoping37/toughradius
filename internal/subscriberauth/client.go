// Package subscriberauth provides the user-system authentication API and its trusted service client.
package subscriberauth

import (
	"bytes"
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

const (
	// VerifyRoute is the API route relative to the versioned admin API group.
	VerifyRoute = "/internal/subscriber-auth/verify"
	// VerifyPath is the exact request path included in the service HMAC signature.
	VerifyPath = "/api/v1" + VerifyRoute
	// PasswordRoute updates a subscriber credential through the user-system boundary.
	PasswordRoute = "/internal/subscriber-auth/password"
	// PasswordPath is the exact password-update path included in the service HMAC signature.
	PasswordPath = "/api/v1" + PasswordRoute
)

var (
	// ErrRateLimited indicates that the user-system API rejected the request rate.
	ErrRateLimited = errors.New("subscriber authentication API rate limited")
)

// APIClient calls the user-system subscriber authentication API using its HMAC service identity.
type APIClient struct {
	endpoint string
	secret   string
	client   *http.Client
}

// NewAPIClient creates a bounded HTTP client for the local user-system authentication API.
func NewAPIClient(baseURL, secret string) (*APIClient, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	secret = strings.TrimSpace(secret)
	parsed, err := url.Parse(baseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.Path != "" && parsed.Path != "/" || parsed.User != nil {
		return nil, ErrUnavailable
	}
	if len([]byte(secret)) < 32 {
		return nil, ErrUnavailable
	}
	return &APIClient{
		endpoint: baseURL + VerifyPath,
		secret:   secret,
		client: &http.Client{
			Timeout: 5 * time.Second,
			Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true},
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

type verifyAPIRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type verifyAPIResponse struct {
	Data struct {
		Authenticated bool     `json:"authenticated"`
		Subject       Identity `json:"subject"`
	} `json:"data"`
	Error string `json:"error"`
}

// VerifyPassword asks the user-system API to verify credentials and returns only the minimum subscriber identity.
func (c *APIClient) VerifyPassword(ctx context.Context, username, password string) (Identity, error) {
	if c == nil || c.client == nil || username == "" || password == "" {
		return Identity{}, ErrUnavailable
	}
	body, err := json.Marshal(verifyAPIRequest{Username: username, Password: password})
	if err != nil {
		return Identity{}, ErrUnavailable
	}
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	signature := SignRequest(c.secret, http.MethodPost, VerifyPath, timestamp, body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return Identity{}, ErrUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-TR-Service-Timestamp", timestamp)
	req.Header.Set("X-TR-Service-Signature", signature)

	resp, err := c.client.Do(req)
	if err != nil {
		return Identity{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()

	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, 16385))
	if err != nil || len(responseBody) > 16384 {
		return Identity{}, ErrUnavailable
	}
	var payload verifyAPIResponse
	if err := json.Unmarshal(responseBody, &payload); err != nil {
		return Identity{}, ErrUnavailable
	}
	if resp.StatusCode == http.StatusUnauthorized && payload.Error == "LOGIN_FAILED" {
		return Identity{}, ErrInvalidCredentials
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return Identity{}, ErrRateLimited
	}
	if resp.StatusCode != http.StatusOK || !payload.Data.Authenticated {
		return Identity{}, ErrUnavailable
	}
	identity := payload.Data.Subject
	if identity.UserID <= 0 || identity.Username == "" || identity.Status != "enabled" {
		return Identity{}, ErrUnavailable
	}
	return identity, nil
}

type changePasswordAPIRequest struct {
	UserID int64 `json:"user_id,string"`
	CurrentPassword string `json:"current_password"`
	NewPassword string `json:"new_password"`
}
type changePasswordAPIResponse struct {
	Data struct { Changed bool `json:"changed"` } `json:"data"`
	Error string `json:"error"`
}

// ChangePassword delegates credential verification and mutation to the user-system API.
func (c *APIClient) ChangePassword(ctx context.Context, userID int64, currentPassword, newPassword string) error {
	if c == nil || c.client == nil || userID <= 0 || currentPassword == "" || newPassword == "" { return ErrUnavailable }
	body, err := json.Marshal(changePasswordAPIRequest{UserID:userID, CurrentPassword:currentPassword, NewPassword:newPassword})
	if err != nil { return ErrUnavailable }
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	signature := SignRequest(c.secret, http.MethodPost, PasswordPath, timestamp, body)
	endpoint := strings.TrimSuffix(c.endpoint, VerifyPath) + PasswordPath
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil { return ErrUnavailable }
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-TR-Service-Timestamp", timestamp)
	req.Header.Set("X-TR-Service-Signature", signature)
	resp, err := c.client.Do(req)
	if err != nil { return fmt.Errorf("%w: %v", ErrUnavailable, err) }
	defer func() { _ = resp.Body.Close() }()
	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, 16385))
	if err != nil || len(responseBody) > 16384 { return ErrUnavailable }
	var payload changePasswordAPIResponse
	if err := json.Unmarshal(responseBody, &payload); err != nil { return ErrUnavailable }
	if resp.StatusCode == http.StatusForbidden && payload.Error == "PASSWORD_MISMATCH" { return ErrPasswordMismatch }
	if resp.StatusCode == http.StatusBadRequest && payload.Error == "PASSWORD_UNCHANGED" { return ErrPasswordUnchanged }
	if resp.StatusCode == http.StatusConflict && payload.Error == "PASSWORD_CHANGED" { return ErrConcurrentPasswordChange }
	if resp.StatusCode == http.StatusTooManyRequests { return ErrRateLimited }
	if resp.StatusCode != http.StatusOK || !payload.Data.Changed { return ErrUnavailable }
	return nil
}
