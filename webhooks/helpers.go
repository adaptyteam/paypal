package webhooks

// IsSuccess reports whether PayPal confirmed the webhook signature as valid
// (verification_status == "SUCCESS").
func (r *VerifyWebhookSignatureResponse) IsSuccess() bool {
	return r != nil && r.VerificationStatus == VerifyWebhookSignatureResponseVerificationStatusSUCCESS
}
