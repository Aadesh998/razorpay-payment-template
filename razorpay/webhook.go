package razorpay

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

type webhookPayload struct {
	Event   string `json:"event"`
	Payload struct {
		Subscription struct {
			Entity map[string]interface{} `json:"entity"`
		} `json:"subscription"`
		Payment struct {
			Entity map[string]interface{} `json:"entity"`
		} `json:"payment"`
		Order struct {
			Entity map[string]interface{} `json:"entity"`
		} `json:"order"`
		PaymentLink struct {
			Entity map[string]interface{} `json:"entity"`
		} `json:"payment_link"`
	} `json:"payload"`
}

func (c *Client) VerifyWebhookSignature(body []byte, signature string) error {
	if c.cfg.WebhookSecret == "" {
		return fmt.Errorf("razorpay: webhook secret not configured")
	}
	if hmacEqualHex(c.cfg.WebhookSecret, string(body), signature) {
		return nil
	}
	return ErrInvalidSignature
}

func (c *Client) HandleWebhook(ctx context.Context, body []byte, signature string) error {
	if err := c.VerifyWebhookSignature(body, signature); err != nil {
		return err
	}

	var p webhookPayload
	if err := json.Unmarshal(body, &p); err != nil {
		return fmt.Errorf("razorpay: parse webhook: %w", err)
	}

	switch p.Event {
	case "payment.captured", "order.paid", "payment_link.paid":
		return c.hooks.OnPaymentCaptured(ctx, buildPaymentCaptured(p))

	case "payment.failed":
		return c.hooks.OnPaymentFailed(ctx, buildPaymentFailed(p))

	case "subscription.authenticated", "subscription.activated":
		return c.hooks.OnSubscriptionActivated(ctx, buildSubscriptionEvent(p))

	case "subscription.charged":
		return c.hooks.OnSubscriptionCharged(ctx, buildSubscriptionCharged(p))

	case "subscription.paused", "subscription.halted":
		return c.hooks.OnSubscriptionPaused(ctx, buildSubscriptionEvent(p))

	case "subscription.resumed":
		return c.hooks.OnSubscriptionResumed(ctx, buildSubscriptionEvent(p))

	case "subscription.cancelled", "subscription.completed", "subscription.expired":
		return c.hooks.OnSubscriptionCancelled(ctx, buildSubscriptionEvent(p))

	default:
		return nil
	}
}

func buildPaymentCaptured(p webhookPayload) PaymentCaptured {
	pay := p.Payload.Payment.Entity
	link := p.Payload.PaymentLink.Entity
	order := p.Payload.Order.Entity

	e := PaymentCaptured{Event: p.Event}
	e.PaymentID, _ = pay["id"].(string)
	e.OrderID, _ = pay["order_id"].(string)
	e.PaymentLinkID, _ = pay["payment_link_id"].(string)
	e.Amount = asInt64(pay["amount"])
	e.Currency, _ = pay["currency"].(string)
	e.Notes = extractNotes(pay)

	if e.PaymentLinkID == "" {
		if id, ok := link["id"].(string); ok {
			e.PaymentLinkID = id
		}
	}
	if e.OrderID == "" {
		if id, ok := order["id"].(string); ok {
			e.OrderID = id
		}
	}
	if len(e.Notes) == 0 {
		if n := extractNotes(link); len(n) > 0 {
			e.Notes = n
		} else if n := extractNotes(order); len(n) > 0 {
			e.Notes = n
		}
	}
	return e
}

func buildPaymentFailed(p webhookPayload) PaymentFailed {
	pay := p.Payload.Payment.Entity
	e := PaymentFailed{}
	e.PaymentID, _ = pay["id"].(string)
	e.OrderID, _ = pay["order_id"].(string)
	e.ErrorCode, _ = pay["error_code"].(string)
	e.ErrorDescription, _ = pay["error_description"].(string)
	e.Notes = extractNotes(pay)
	return e
}

func buildSubscriptionEvent(p webhookPayload) SubscriptionEvent {
	sub := p.Payload.Subscription.Entity
	e := SubscriptionEvent{Event: p.Event}
	e.SubscriptionID, _ = sub["id"].(string)
	e.RazorpayPlanID, _ = sub["plan_id"].(string)
	e.Notes = extractNotes(sub)
	e.Interval = intervalFromNotes(e.Notes)
	return e
}

func buildSubscriptionCharged(p webhookPayload) SubscriptionCharged {
	sub := p.Payload.Subscription.Entity
	pay := p.Payload.Payment.Entity

	e := SubscriptionCharged{}
	e.SubscriptionID, _ = sub["id"].(string)
	e.RazorpayPlanID, _ = sub["plan_id"].(string)
	e.PaymentID, _ = pay["id"].(string)
	e.Amount = asInt64(pay["amount"])
	e.Currency, _ = pay["currency"].(string)
	e.Notes = extractNotes(sub)
	if len(e.Notes) == 0 {
		e.Notes = extractNotes(pay)
	}
	e.Interval = intervalFromNotes(e.Notes)
	return e
}

func extractNotes(entity map[string]interface{}) map[string]string {
	raw, ok := entity["notes"].(map[string]interface{})
	if !ok || len(raw) == 0 {
		return nil
	}
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		switch s := v.(type) {
		case string:
			out[k] = s
		default:
			out[k] = fmt.Sprintf("%v", v)
		}
	}
	return out
}

func intervalFromNotes(notes map[string]string) Interval {
	if notes == nil {
		return IntervalMonthly
	}
	return Interval(strings.ToLower(strings.TrimSpace(notes["interval"]))).Normalize()
}
