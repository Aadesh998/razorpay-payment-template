package razorpay

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

func (c *Client) CreateOrder(ctx context.Context, req OrderRequest) (*Order, error) {
	currency := req.Currency
	if currency == "" {
		currency = c.cfg.Currency
	}

	receipt := req.Receipt
	if receipt == "" {
		receipt = fmt.Sprintf("rcpt_%d", time.Now().UTC().Unix())
	}

	data := map[string]interface{}{
		"amount":   toSmallestUnit(req.Amount, currency),
		"currency": currency,
		"receipt":  receipt,
		"notes":    toNotes(req.Notes),
	}

	raw, err := c.api.Order.Create(data, nil)
	if err != nil {
		return nil, fmt.Errorf("razorpay: create order: %w", err)
	}

	order, err := decodeOrder(raw)
	if err != nil {
		return nil, err
	}

	if err := c.hooks.OnOrderCreated(ctx, OrderCreated{
		OrderID:  order.ID,
		Amount:   req.Amount,
		Currency: currency,
		Notes:    req.Notes,
		IsLink:   false,
	}); err != nil {
		return nil, fmt.Errorf("razorpay: OnOrderCreated hook: %w", err)
	}

	return order, nil
}

func (c *Client) CreatePaymentLink(ctx context.Context, req PaymentLinkRequest) (*PaymentLink, error) {
	currency := req.Currency
	if currency == "" {
		currency = c.cfg.Currency
	}

	data := map[string]interface{}{
		"amount":         toSmallestUnit(req.Amount, currency),
		"currency":       currency,
		"accept_partial": false,
		"description":    req.Description,
		"customer": map[string]interface{}{
			"name":    req.CustomerName,
			"email":   req.CustomerEmail,
			"contact": req.CustomerPhone,
		},
		"notify": map[string]interface{}{
			"email": req.NotifyEmail,
			"sms":   req.NotifySMS,
		},
		"reminder_enable": true,
		"notes":           toNotes(req.Notes),
	}
	if c.cfg.FrontendURL != "" {
		data["callback_url"] = c.cfg.FrontendURL
		data["callback_method"] = "get"
	}

	raw, err := c.api.PaymentLink.Create(data, nil)
	if err != nil {
		return nil, fmt.Errorf("razorpay: create payment link: %w", err)
	}

	link := &PaymentLink{}
	if err := remarshal(raw, link); err != nil {
		return nil, err
	}

	if err := c.hooks.OnOrderCreated(ctx, OrderCreated{
		OrderID:  link.ID,
		Amount:   req.Amount,
		Currency: currency,
		Notes:    req.Notes,
		IsLink:   true,
	}); err != nil {
		return nil, fmt.Errorf("razorpay: OnOrderCreated hook: %w", err)
	}

	return link, nil
}

func decodeOrder(raw map[string]interface{}) (*Order, error) {
	o := &Order{}
	if err := remarshal(raw, o); err != nil {
		return nil, err
	}
	return o, nil
}

func remarshal(raw map[string]interface{}, out interface{}) error {
	b, err := json.Marshal(raw)
	if err != nil {
		return fmt.Errorf("razorpay: marshal response: %w", err)
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("razorpay: decode response: %w", err)
	}
	return nil
}

func toNotes(notes map[string]string) map[string]interface{} {
	out := make(map[string]interface{}, len(notes))
	for k, v := range notes {
		out[k] = v
	}
	return out
}
