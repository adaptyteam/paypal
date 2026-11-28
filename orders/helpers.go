package orders

// VaultID returns the vaulted payment token ID stored on the Order's payment
// source (checking PayPal Wallet, Card, Venmo, and Apple Pay vault attributes),
// or an empty string if no vaulted token ID is present.
func (o *Order) VaultID() string {
	if o == nil || o.PaymentSource == nil {
		return ""
	}
	ps := o.PaymentSource
	if ps.Paypal != nil && ps.Paypal.Attributes != nil && ps.Paypal.Attributes.Vault != nil && ps.Paypal.Attributes.Vault.ID != nil {
		return *ps.Paypal.Attributes.Vault.ID
	}
	if ps.Card != nil && ps.Card.Attributes != nil && ps.Card.Attributes.Vault != nil && ps.Card.Attributes.Vault.ID != nil {
		return *ps.Card.Attributes.Vault.ID
	}
	if ps.Venmo != nil && ps.Venmo.Attributes != nil && ps.Venmo.Attributes.Vault != nil && ps.Venmo.Attributes.Vault.ID != nil {
		return *ps.Venmo.Attributes.Vault.ID
	}
	if ps.ApplePay != nil {
		if ps.ApplePay.Attributes != nil && ps.ApplePay.Attributes.Vault != nil && ps.ApplePay.Attributes.Vault.ID != nil {
			return *ps.ApplePay.Attributes.Vault.ID
		}
		if ps.ApplePay.Card != nil && ps.ApplePay.Card.Attributes != nil && ps.ApplePay.Card.Attributes.Vault != nil && ps.ApplePay.Card.Attributes.Vault.ID != nil {
			return *ps.ApplePay.Card.Attributes.Vault.ID
		}
	}
	return ""
}
