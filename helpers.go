package paypal

import (
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"
)

var paypalTimeLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02T15:04:05.999999999Z0700",
	"2006-01-02T15:04:05Z0700",
}

// ParsePayPalTime parses a PayPal timestamp string into time.Time.
// It accepts both standard RFC3339 timestamps and PayPal's colonless timezone
// offset format (e.g. "2024-03-15T10:00:00+0000").
func ParsePayPalTime(s *string) (time.Time, error) {
	if s == nil || *s == "" {
		return time.Time{}, errors.New("paypal: empty timestamp")
	}
	raw := *s
	for _, layout := range paypalTimeLayouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("paypal: cannot parse timestamp %q", raw)
}

// FormatPayPalTime formats t in PayPal's UTC RFC3339 timestamp representation
// ("2006-01-02T15:04:05Z").
func FormatPayPalTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// requireID validates that a required URL path identifier is non-empty and
// cannot traverse path segments ("." / ".." survive url.PathEscape unchanged),
// so domain methods fail fast instead of issuing malformed requests or hitting
// collection endpoints (e.g. GET /v1/billing/plans/ on empty planID).
func requireID(name, value string) error {
	if strings.TrimSpace(value) == "" || value == "." || value == ".." {
		return fmt.Errorf("paypal: %s is required and must be a valid identifier", name)
	}
	return nil
}

// expandRouteTemplate substitutes `{param}` placeholders in an OpenAPI path
// template with validated, URL-path-escaped values from args.
func expandRouteTemplate(routeTemplate string, args []string) (string, error) {
	if !strings.ContainsRune(routeTemplate, '{') {
		if len(args) != 0 {
			return "", fmt.Errorf("paypal: unexpected path arguments for route %s", routeTemplate)
		}
		return routeTemplate, nil
	}

	var b strings.Builder
	b.Grow(len(routeTemplate) + 16)
	rest := routeTemplate
	argIdx := 0
	for {
		open := strings.IndexByte(rest, '{')
		if open < 0 {
			b.WriteString(rest)
			break
		}
		b.WriteString(rest[:open])
		rest = rest[open+1:]
		closeIdx := strings.IndexByte(rest, '}')
		if closeIdx < 0 {
			return "", fmt.Errorf("paypal: malformed route template %q", routeTemplate)
		}
		paramName := rest[:closeIdx]
		rest = rest[closeIdx+1:]

		if argIdx >= len(args) {
			return "", fmt.Errorf("paypal: missing path argument for %s in route %s", paramName, routeTemplate)
		}
		val := args[argIdx]
		argIdx++
		if err := requireID(paramName, val); err != nil {
			return "", err
		}
		b.WriteString(url.PathEscape(val))
	}
	if argIdx != len(args) {
		return "", fmt.Errorf("paypal: too many path arguments for route %s", routeTemplate)
	}
	return b.String(), nil
}

// isNilPayload returns true if v is untyped nil or a typed nil pointer,
// interface, map, or slice.
func isNilPayload(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice:
		return rv.IsNil()
	default:
		return false
	}
}

// encodeQueryParams converts any generated *Params struct (or struct value)
// whose exported fields carry `form:"name[,omitempty]"` tags into url.Values.
func encodeQueryParams(params any) url.Values {
	if isNilPayload(params) {
		return nil
	}
	rv := reflect.ValueOf(params)
	if rv.Kind() == reflect.Pointer {
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return nil
	}

	values := url.Values{}
	rt := rv.Type()
	for i := range rt.NumField() {
		field := rt.Field(i)
		if !field.IsExported() {
			continue
		}
		tag := field.Tag.Get("form")
		if tag == "" || tag == "-" {
			continue
		}
		name, rest, _ := strings.Cut(tag, ",")
		if name == "" {
			continue
		}
		omitEmpty := strings.Contains(rest, "omitempty")

		fv := rv.Field(i)
		if fv.Kind() == reflect.Pointer {
			if fv.IsNil() {
				continue
			}
			fv = fv.Elem()
		} else if omitEmpty && fv.IsZero() {
			continue
		}

		if s, ok := formatQueryScalar(fv); ok {
			values.Add(name, s)
		}
	}
	return values
}

func formatQueryScalar(v reflect.Value) (string, bool) {
	switch v.Kind() {
	case reflect.String:
		return v.String(), true
	case reflect.Bool:
		return strconv.FormatBool(v.Bool()), true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(v.Uint(), 10), true
	case reflect.Float32:
		return strconv.FormatFloat(v.Float(), 'f', -1, 32), true
	case reflect.Float64:
		return strconv.FormatFloat(v.Float(), 'f', -1, 64), true
	default:
		return "", false
	}
}
