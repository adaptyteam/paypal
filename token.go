package paypal

import (
	"bytes"
	"encoding/json"
	"time"
)

// ExpirationTime represents an OAuth2 token lifetime in seconds as returned by
// PayPal's /v1/oauth2/token endpoint (accepting either a JSON number or a
// quoted numeric string).
type ExpirationTime int64

// TokenResponse represents the OAuth2 /v1/oauth2/token API response.
type TokenResponse struct {
	RefreshToken string         `json:"refresh_token"`
	Token        string         `json:"access_token"`
	Type         string         `json:"token_type"`
	ExpiresIn    ExpirationTime `json:"expires_in"`
	Scope        string         `json:"scope,omitempty"`
	AppID        string         `json:"app_id,omitempty"`
	Nonce        string         `json:"nonce,omitempty"`
}

// UnmarshalJSON decodes a JSON number, quoted numeric string, or null into ExpirationTime.
func (e *ExpirationTime) UnmarshalJSON(b []byte) error {
	trimmed := bytes.TrimSpace(b)
	if bytes.Equal(trimmed, []byte("null")) {
		*e = 0
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(trimmed, &n); err != nil {
		return err
	}
	i, err := n.Int64()
	if err != nil {
		return err
	}
	*e = ExpirationTime(i)
	return nil
}

// ToDuration converts ExpirationTime to time.Duration.
func (e ExpirationTime) ToDuration() time.Duration {
	return time.Duration(e) * time.Second
}
