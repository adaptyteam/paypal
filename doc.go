/*
Package paypal provides a Go client for the PayPal REST APIs
(https://developer.paypal.com/api/rest/).

Request and response schemas are generated directly from PayPal's official
OpenAPI specifications into per-API subpackages (orders, payments,
subscriptions, products, invoicing, payouts, webhooks, webprofiles,
transactions, vault). The root paypal package provides the OAuth2-authenticated
Client, per-call CallOption helpers, and typed domain methods:

	c, err := paypal.NewClient(clientID, secret, paypal.APIBaseSandBox)
	if err != nil {
		log.Fatal(err)
	}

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
	}, paypal.WithRequestID("order-123"))
*/
package paypal
