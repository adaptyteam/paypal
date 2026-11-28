package paypal

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ErrorLink represents a HATEOAS link inside PayPal error responses.
type ErrorLink struct {
	Href        string `json:"href,omitempty"`
	Rel         string `json:"rel,omitempty"`
	Method      string `json:"method,omitempty"`
	Description string `json:"description,omitempty"`
	EncType     string `json:"encType,omitempty"`
}

// ErrorResponseDetail represents an individual error detail item returned by
// PayPal v1 or v2 REST APIs.
type ErrorResponseDetail struct {
	Field       string      `json:"field,omitempty"`
	Value       string      `json:"value,omitempty"`
	Location    string      `json:"location,omitempty"`
	Issue       string      `json:"issue,omitempty"`
	Name        string      `json:"name,omitempty"`
	Message     string      `json:"message,omitempty"`
	Description string      `json:"description,omitempty"`
	Link        []ErrorLink `json:"link,omitempty"`  // PayPal v1 (e.g. Payouts)
	Links       []ErrorLink `json:"links,omitempty"` // PayPal v2 (e.g. Orders, Payments)
}

// ErrorResponse represents an error returned by the PayPal REST API.
// Doc: https://developer.paypal.com/api/rest/responses/#error-responses
type ErrorResponse struct {
	Response        *http.Response        `json:"-"`
	StatusCode      int                   `json:"-"`
	RawBody         []byte                `json:"-"`
	Name            string                `json:"name,omitempty"`
	DebugID         string                `json:"debug_id,omitempty"`
	Message         string                `json:"message,omitempty"`
	InformationLink string                `json:"information_link,omitempty"`
	Links           []ErrorLink           `json:"links,omitempty"`
	Details         []ErrorResponseDetail `json:"details,omitempty"`
}

// Error implements the error interface without panicking when r, Response, or
// Request is nil, and preserves StatusCode/RawBody for non-JSON HTTP errors.
func (r *ErrorResponse) Error() string {
	if r == nil {
		return "<nil>"
	}
	status := r.StatusCode
	var method, reqURL string
	if r.Response != nil {
		if status == 0 {
			status = r.Response.StatusCode
		}
		if r.Response.Request != nil {
			method = r.Response.Request.Method
			if r.Response.Request.URL != nil {
				reqURL = r.Response.Request.URL.String()
			}
		}
	}

	msg := r.Message
	if msg == "" && r.Name != "" {
		msg = r.Name
	}
	if msg == "" && len(r.RawBody) > 0 {
		body := string(r.RawBody)
		if len(body) > 256 {
			body = body[:256] + "..."
		}
		msg = body
	}

	prefix := "paypal"
	if method != "" || reqURL != "" {
		prefix = fmt.Sprintf("%s %s", method, reqURL)
	}

	var base string
	if r.DebugID != "" {
		base = fmt.Sprintf("%s: %d %s (debug_id=%s)", prefix, status, msg, r.DebugID)
	} else {
		base = fmt.Sprintf("%s: %d %s", prefix, status, msg)
	}
	if len(r.Details) > 0 {
		return fmt.Sprintf("%s, %+v", base, r.Details)
	}
	return base
}

// HasIssue reports whether any detail in the error response matches the given
// PayPal issue code (for example, "INSTRUMENT_DECLINED" or "NOT_AUTHORIZED").
func (r *ErrorResponse) HasIssue(issue string) bool {
	if r == nil || issue == "" {
		return false
	}
	for _, d := range r.Details {
		if d.Issue == issue {
			return true
		}
	}
	return false
}

// IsRetryable reports whether the HTTP error represents a transient server or
// rate-limit condition (408, 429, 500, 502, 503, 504). Callers should only
// retry mutating requests (POST/PUT/PATCH) when an idempotency key
// (WithRequestID) was supplied.
func (r *ErrorResponse) IsRetryable() bool {
	if r == nil {
		return false
	}
	status := r.StatusCode
	if status == 0 && r.Response != nil {
		status = r.Response.StatusCode
	}
	switch status {
	case http.StatusRequestTimeout,
		http.StatusTooManyRequests,
		http.StatusInternalServerError,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

// RetryAfter parses the Retry-After HTTP response header (either delay-seconds
// or an HTTP-date per RFC 9110) and returns the suggested wait duration, or 0
// if absent, invalid, or in the past.
func (r *ErrorResponse) RetryAfter() time.Duration {
	if r == nil || r.Response == nil {
		return 0
	}
	raw := strings.TrimSpace(r.Response.Header.Get("Retry-After"))
	if raw == "" {
		return 0
	}
	if secs, err := strconv.Atoi(raw); err == nil {
		if secs <= 0 {
			return 0
		}
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(raw); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}
	return 0
}
