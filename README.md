# Go Client for PayPal REST APIs (v5)

A zero-dependency Go 1.26 client for PayPal's REST APIs. Request and response
types are generated directly from PayPal's official OpenAPI specifications into
per-API subpackages (`orders`, `payments`, `subscriptions`, `products`,
`invoicing`, `payouts`, `webhooks`, `webprofiles`, `transactions`, `vault`),
while the root `paypal` package provides the OAuth2-authenticated `Client`,
per-call `CallOption` headers, and typed domain methods.

## Installation

```bash
go get github.com/adaptyteam/paypal/v5
```

Requires Go 1.26+ (uses native `new(expr)` for optional pointer fields).

## Usage

```go
import (
	"context"
	"log"

	"github.com/adaptyteam/paypal/v5"
	"github.com/adaptyteam/paypal/v5/orders"
)

func main() {
	ctx := context.Background()

	c, err := paypal.NewClient("clientID", "secret", paypal.APIBaseSandBox)
	if err != nil {
		log.Fatal(err)
	}

	// Create an order with PayPal Vault persistency and idempotency key
	order, err := c.CreateOrder(ctx, orders.OrderRequest{
		Intent: orders.CheckoutPaymentIntentCAPTURE,
		PurchaseUnits: []orders.PurchaseUnitRequest{
			{
				Amount: orders.AmountWithBreakdown{
					CurrencyCode: "USD",
					Value:        "19.99",
				},
			},
		},
		PaymentSource: &orders.PaymentSource{
			Paypal: &orders.PaypalWallet{
				Attributes: &orders.PaypalWalletAttributes{
					Vault: &orders.VaultPaypalWalletBase{
						StoreInVault: new(orders.StoreInVaultInstructionONSUCCESS),
						UsageType:    orders.VaultPaypalWalletBaseUsageTypeMERCHANT,
					},
				},
				ExperienceContext: &orders.PaypalWalletExperienceContext{
					ReturnURL: new("https://example.com/return"),
					CancelURL: new("https://example.com/cancel"),
				},
			},
		},
	}, paypal.WithRequestID("order-req-123"))
	if err != nil {
		log.Fatal(err)
	}
	log.Println("Created order:", *order.ID)
}
```

### Client Configuration, Observability & Per-call Options (`CallOption`)

`Client` is safe for concurrent use (`DefaultHTTPTimeout` is 30s). Configure client-level behavior with `ClientOption`s passed to `NewClient` (`WithHTTPClient`, `WithTransport` — preserves `DefaultHTTPTimeout`, `WithTimeout`, `WithReturnRepresentation`, `WithAccessToken`, `WithLog`) or via thread-safe `Set*` methods.

Every domain method attaches a low-cardinality `paypal.Operation` (`Name`, `Method`, `RouteTemplate`) to the outgoing `req.Context()`—read it via `paypal.OperationFromContext(req.Context())` inside any `http.RoundTripper` for Prometheus/OpenTelemetry metrics or structured logging. `SetLog`/`WithLog` are intended for local/sandbox debugging only (auth headers are redacted and OAuth bodies omitted, but API bodies can contain buyer PII).

Every domain method accepts trailing `paypal.CallOption` arguments without mutating shared `Client` state:

- `paypal.WithRequestID(id)` — `PayPal-Request-Id` idempotency header
- `paypal.WithPreferRepresentation()` / `paypal.WithPreferMinimal()` — `Prefer` header
- `paypal.WithPartnerAttributionID(id)` — `PayPal-Partner-Attribution-Id`
- `paypal.WithAuthAssertion(jwt)` — `PayPal-Auth-Assertion`
- `paypal.WithMockResponse(code)` — `PayPal-Mock-Response` (sandbox negative testing)
- `paypal.WithHeader(key, value)` — custom HTTP header
- `paypal.WithRequestModifier(fn)` — custom `*http.Request` mutator
- `paypal.WithResponseMeta(&meta)` — capture `StatusCode`, `Paypal-Debug-Id`, and `Header` (including on 2xx calls)

Error responses (`*paypal.ErrorResponse`) expose `DebugID` (with `Paypal-Debug-Id` header fallback), `HasIssue(code)`, `IsRetryable()`, and `RetryAfter()`.

### Typed Webhook Verification & Decoding

`VerifyWebhook` verifies the signature, fails with `paypal.ErrWebhookSignatureInvalid` unless PayPal responds with `SUCCESS`, and parses the raw payload into `*paypal.RawWebhookEvent` in one call. Decode `Resource` directly into the matching subpackage type without lossy `map[string]any` round-trips:

```go
ev, err := c.VerifyWebhook(ctx, rawBody, r.Header, webhookID)
if err != nil {
	return err // errors.Is(err, paypal.ErrWebhookSignatureInvalid) on failed signature
}
switch ev.EventType {
case paypal.EventPaymentCaptureCompleted:
	capture, err := paypal.DecodeWebhookResource[payments.Capture2](ev)
	// ...
case paypal.EventBillingSubscriptionActivated:
	sub, err := paypal.DecodeWebhookResource[subscriptions.Subscription](ev)
	// ...
}
```

### Covered APIs

| Subpackage | OpenAPI Spec | Domain File |
|---|---|---|
| `paypal/orders` | `checkout_orders_v2.json` | `orders.go` |
| `paypal/payments` | `payments_payment_v2.json` | `payments.go` |
| `paypal/subscriptions` | `billing_subscriptions_v1.json` | `subscriptions.go` |
| `paypal/products` | `catalogs_products_v1.json` | `products.go` |
| `paypal/invoicing` | `invoicing_v2.json` | `invoicing.go` |
| `paypal/payouts` | `payments_payouts_batch_v1.json` | `payouts.go` |
| `paypal/webhooks` | `notifications_webhooks_v1.json` | `webhooks.go` |
| `paypal/webprofiles` | `payment-experience_web_experience_profiles_v1.json` | `webprofiles.go` |
| `paypal/transactions` | `reporting_transactions_v1.json` | `transactions.go` |
| `paypal/vault` | `vault_payment_tokens_v3.json` | `vault.go` |
| *(hand-written)* | *(no PayPal spec)* | `identity.go` |

### Timestamps

All generated date-time fields are strings so PayPal's non-standard colonless timezone offsets (`+0000`) never break JSON decoding. Use `paypal.ParsePayPalTime` and `paypal.FormatPayPalTime` when converting to/from `time.Time`.

### Missing Endpoints

For endpoints not wrapped by a convenience method, use `c.NewRequest` and `c.SendWithAuth` directly.

## Regenerating Types & Running Tests

```bash
# Run build, vet, and race-enabled offline tests
mask check

# Regenerate all per-API types_gen.go from openapi/*.json
mask generate

# Refresh verbatim specs from upstream, regenerate, and check
PAYPAL_SPEC_REF=<commit-sha> mask openapi
```

`oapi-codegen`, `staticcheck`, and `unparam` are pinned separately in `tools.mod`/`tools.sum` (`go tool -modfile=tools.mod ...`), keeping `go.mod` completely dependency-free.
