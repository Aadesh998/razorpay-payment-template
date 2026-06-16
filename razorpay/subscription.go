package razorpay

import (
	"context"
	"fmt"
	"strings"
	"time"
)

func (c *Client) CreateSubscription(ctx context.Context, req SubscriptionRequest) (*Subscription, error) {
	interval := req.Interval.Normalize()

	planID, err := c.hooks.ResolvePlan(ctx, req.PlanID, interval)
	if err != nil {
		return nil, err
	}
	if planID == "" {
		return nil, ErrPlanNotResolved
	}

	totalCount := req.TotalCount
	if totalCount <= 0 {
		totalCount = defaultTotalCount(interval)
	}

	notes := toNotes(req.Notes)
	notes["interval"] = string(interval)

	data := map[string]interface{}{
		"plan_id":         planID,
		"total_count":     totalCount,
		"quantity":        1,
		"customer_notify": 1,
		"notes":           notes,
	}
	if req.CustomerEmail != "" || req.CustomerPhone != "" {
		data["notify_info"] = map[string]interface{}{
			"notify_email": req.CustomerEmail,
			"notify_phone": req.CustomerPhone,
		}
	}

	raw, err := c.api.Subscription.Create(data, nil)
	if err != nil {
		return nil, fmt.Errorf("razorpay: create subscription: %w", err)
	}

	sub := parseSubscription(raw)
	if sub.ID == "" {
		return nil, fmt.Errorf("razorpay: empty subscription id in response")
	}

	if err := c.hooks.OnSubscriptionCreated(ctx, SubscriptionCreated{
		SubscriptionID: sub.ID,
		RazorpayPlanID: planID,
		Interval:       interval,
		Notes:          req.Notes,
	}); err != nil {
		return nil, fmt.Errorf("razorpay: OnSubscriptionCreated hook: %w", err)
	}

	return sub, nil
}

func (c *Client) FetchSubscription(subscriptionID string) (*Subscription, error) {
	raw, err := c.api.Subscription.Fetch(subscriptionID, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("razorpay: fetch subscription: %w", err)
	}
	return parseSubscription(raw), nil
}

func (c *Client) CancelSubscription(subscriptionID string, cancelAtCycleEnd bool) (*Subscription, error) {
	params := map[string]interface{}{}
	if cancelAtCycleEnd {
		params["cancel_at_cycle_end"] = 1
	}

	raw, err := c.api.Subscription.Cancel(subscriptionID, params, nil)
	if err != nil {
		return nil, fmt.Errorf("razorpay: cancel subscription: %w", err)
	}
	return parseSubscription(raw), nil
}

func (c *Client) PauseSubscription(subscriptionID string) (*Subscription, error) {
	params := map[string]interface{}{"pause_initiated_by": "customer"}
	raw, err := c.api.Subscription.Pause(subscriptionID, params, nil)
	if err != nil {
		return nil, fmt.Errorf("razorpay: pause subscription: %w", err)
	}
	return parseSubscription(raw), nil
}

func (c *Client) ResumeSubscription(subscriptionID string) (*Subscription, error) {
	params := map[string]interface{}{"resume_at": "now"}
	raw, err := c.api.Subscription.Resume(subscriptionID, params, nil)
	if err != nil {
		return nil, fmt.Errorf("razorpay: resume subscription: %w", err)
	}
	return parseSubscription(raw), nil
}

func (c *Client) ChangePlan(ctx context.Context, subscriptionID, newPlanID string, interval Interval) (*Subscription, error) {
	razorpayPlanID, err := c.hooks.ResolvePlan(ctx, newPlanID, interval.Normalize())
	if err != nil {
		return nil, err
	}
	if razorpayPlanID == "" {
		return nil, ErrPlanNotResolved
	}

	params := map[string]interface{}{
		"plan_id":            razorpayPlanID,
		"schedule_change_at": "cycle_end",
		"customer_notify":    1,
	}

	raw, err := c.api.Subscription.Update(subscriptionID, params, nil)
	if err != nil {
		if strings.Contains(err.Error(), "Only offers can be updated") {
			return nil, fmt.Errorf("razorpay: plan change not allowed for this mandate (domestic card); cancel and re-subscribe instead: %w", err)
		}
		return nil, fmt.Errorf("razorpay: change plan: %w", err)
	}

	sub := parseSubscription(raw)
	sub.EffectiveAt = sub.CurrentEnd
	if sub.CurrentEnd > 0 {
		sub.Message = fmt.Sprintf("Plan change scheduled. New plan takes effect on %s.",
			time.Unix(sub.CurrentEnd, 0).UTC().Format("2 Jan 2006"))
	} else {
		sub.Message = "Plan change scheduled for the end of the current billing cycle."
	}
	return sub, nil
}

func parseSubscription(raw map[string]interface{}) *Subscription {
	s := &Subscription{}
	s.ID, _ = raw["id"].(string)
	s.PlanID, _ = raw["plan_id"].(string)
	s.Status, _ = raw["status"].(string)
	s.ShortURL, _ = raw["short_url"].(string)
	s.CurrentStart = asInt64(raw["current_start"])
	s.CurrentEnd = asInt64(raw["current_end"])
	s.ChargeAt = asInt64(raw["charge_at"])
	s.TotalCount = int(asInt64(raw["total_count"]))
	s.PaidCount = int(asInt64(raw["paid_count"]))
	s.RemainingCount = int(asInt64(raw["remaining_count"]))
	return s
}

func asInt64(v interface{}) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	default:
		return 0
	}
}
