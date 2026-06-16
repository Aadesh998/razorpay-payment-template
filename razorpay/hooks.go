package razorpay

import "context"

type Hooks interface {
	ResolvePlan(ctx context.Context, planID string, interval Interval) (razorpayPlanID string, err error)
	OnOrderCreated(ctx context.Context, e OrderCreated) error
	OnSubscriptionCreated(ctx context.Context, e SubscriptionCreated) error
	OnPaymentCaptured(ctx context.Context, e PaymentCaptured) error
	OnPaymentFailed(ctx context.Context, e PaymentFailed) error
	OnSubscriptionActivated(ctx context.Context, e SubscriptionEvent) error
	OnSubscriptionCharged(ctx context.Context, e SubscriptionCharged) error
	OnSubscriptionPaused(ctx context.Context, e SubscriptionEvent) error
	OnSubscriptionResumed(ctx context.Context, e SubscriptionEvent) error
	OnSubscriptionCancelled(ctx context.Context, e SubscriptionEvent) error
}

type OrderCreated struct {
	OrderID  string
	Amount   int64
	Currency string
	Notes    map[string]string
	IsLink   bool
}

type SubscriptionCreated struct {
	SubscriptionID string
	RazorpayPlanID string
	Interval       Interval
	Notes          map[string]string
}

type PaymentCaptured struct {
	Event         string
	PaymentID     string
	OrderID       string
	PaymentLinkID string
	Amount        int64
	Currency      string
	Notes         map[string]string
}

type PaymentFailed struct {
	PaymentID        string
	OrderID          string
	ErrorCode        string
	ErrorDescription string
	Notes            map[string]string
}

type SubscriptionEvent struct {
	Event          string
	SubscriptionID string
	RazorpayPlanID string
	Interval       Interval
	Notes          map[string]string
}

type SubscriptionCharged struct {
	SubscriptionID string
	RazorpayPlanID string
	PaymentID      string
	Amount         int64
	Currency       string
	Interval       Interval
	Notes          map[string]string
}

type NoopHooks struct{}

func (NoopHooks) ResolvePlan(context.Context, string, Interval) (string, error) {
	return "", ErrPlanNotResolved
}
func (NoopHooks) OnOrderCreated(context.Context, OrderCreated) error               { return nil }
func (NoopHooks) OnSubscriptionCreated(context.Context, SubscriptionCreated) error { return nil }
func (NoopHooks) OnPaymentCaptured(context.Context, PaymentCaptured) error         { return nil }
func (NoopHooks) OnPaymentFailed(context.Context, PaymentFailed) error             { return nil }
func (NoopHooks) OnSubscriptionActivated(context.Context, SubscriptionEvent) error { return nil }
func (NoopHooks) OnSubscriptionCharged(context.Context, SubscriptionCharged) error { return nil }
func (NoopHooks) OnSubscriptionPaused(context.Context, SubscriptionEvent) error    { return nil }
func (NoopHooks) OnSubscriptionResumed(context.Context, SubscriptionEvent) error   { return nil }
func (NoopHooks) OnSubscriptionCancelled(context.Context, SubscriptionEvent) error { return nil }
