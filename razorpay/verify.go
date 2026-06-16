package razorpay

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
)

func (c *Client) VerifyPaymentSignature(orderID, paymentID, signature string) error {
	if hmacEqualHex(c.cfg.KeySecret, orderID+"|"+paymentID, signature) {
		return nil
	}
	return ErrInvalidSignature
}

func (c *Client) VerifySubscriptionSignature(subscriptionID, paymentID, signature string) error {
	if hmacEqualHex(c.cfg.KeySecret, paymentID+"|"+subscriptionID, signature) {
		return nil
	}
	return ErrInvalidSignature
}

func hmacEqualHex(secret, message, signature string) bool {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(message))
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(signature))
}
