package paypal

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strconv"
)

// flexBool unmarshals both JSON booleans (true/false) and quoted string
// booleans ("true"/"false"), matching PayPal's OIDC schema variations.
type flexBool bool

func (b *flexBool) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		*b = false
		return nil
	}
	var native bool
	if err := json.Unmarshal(trimmed, &native); err == nil {
		*b = flexBool(native)
		return nil
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err != nil {
		return err
	}
	parsed, err := strconv.ParseBool(s)
	if err != nil {
		return err
	}
	*b = flexBool(parsed)
	return nil
}

// UserInfoAddress represents the address returned by the OpenID Connect
// userinfo endpoint (no public PayPal OpenAPI specification exists for this API).
type UserInfoAddress struct {
	StreetAddress string `json:"street_address,omitempty"`
	Locality      string `json:"locality,omitempty"`
	Region        string `json:"region,omitempty"`
	PostalCode    string `json:"postal_code,omitempty"`
	Country       string `json:"country,omitempty"`
	Line1         string `json:"line1,omitempty"`
	Line2         string `json:"line2,omitempty"`
	City          string `json:"city,omitempty"`
	State         string `json:"state,omitempty"`
	CountryCode   string `json:"country_code,omitempty"`
	Phone         string `json:"phone,omitempty"`
}

// UserInfo represents PayPal OpenID Connect user profile attributes.
type UserInfo struct {
	ID              string           `json:"user_id"`
	Name            string           `json:"name"`
	GivenName       string           `json:"given_name"`
	FamilyName      string           `json:"family_name"`
	Email           string           `json:"email"`
	Verified        bool             `json:"verified,omitempty"`
	Gender          string           `json:"gender,omitempty"`
	BirthDate       string           `json:"birthdate,omitempty"`
	ZoneInfo        string           `json:"zoneinfo,omitempty"`
	Locale          string           `json:"locale,omitempty"`
	Phone           string           `json:"phone_number,omitempty"`
	Address         *UserInfoAddress `json:"address,omitempty"`
	VerifiedAccount bool             `json:"verified_account,omitempty"`
	AccountType     string           `json:"account_type,omitempty"`
	AgeRange        string           `json:"age_range,omitempty"`
	PayerID         string           `json:"payer_id,omitempty"`
}

// UnmarshalJSON decodes UserInfo while accepting either JSON booleans or
// quoted boolean strings for verified and verified_account.
func (u *UserInfo) UnmarshalJSON(data []byte) error {
	type userInfoAlias UserInfo
	aux := struct {
		*userInfoAlias
		Verified        flexBool `json:"verified,omitempty"`
		VerifiedAccount flexBool `json:"verified_account,omitempty"`
	}{
		userInfoAlias: (*userInfoAlias)(u),
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	u.Verified = bool(aux.Verified)
	u.VerifiedAccount = bool(aux.VerifiedAccount)
	return nil
}

// GetUserInfo retrieves OpenID Connect user profile attributes for the given schema.
// Endpoint: GET /v1/identity/openidconnect/userinfo?schema=<schema>
func (c *Client) GetUserInfo(ctx context.Context, schema string, opts ...CallOption) (*UserInfo, error) {
	out := &UserInfo{}
	params := struct {
		Schema string `form:"schema,omitempty"`
	}{Schema: schema}
	if err := c.do(ctx, "GetUserInfo", http.MethodGet, "/v1/identity/openidconnect/userinfo", nil, params, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}
