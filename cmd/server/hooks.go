package main

import (
	"context"
	"log"
	"os"

	"github.com/example/razorpay-template/razorpay"
)

type ExampleHooks struct {
	razorpay.NoopHooks
}

var planMap = map[string]string{
	"pro:monthly":   os.Getenv("RAZORPAY_PRO_MONTHLY_PLAN_ID"),
	"pro:quarterly": os.Getenv("RAZORPAY_PRO_QUARTERLY_PLAN_ID"),
	"pro:yearly":    os.Getenv("RAZORPAY_PRO_YEARLY_PLAN_ID"),
}

func (ExampleHooks) ResolvePlan(_ context.Context, planID string, interval razorpay.Interval) (string, error) {
	if rzpPlan, ok := planMap[planID+":"+string(interval)]; ok && rzpPlan != "" {
		return rzpPlan, nil
	}
	return "", razorpay.ErrPlanNotResolved
}

func (ExampleHooks) OnOrderCreated(_ context.Context, e razorpay.OrderCreated) error {
	log.Printf("[hook] order created: id=%s amount=%d %s link=%v notes=%v",
		e.OrderID, e.Amount, e.Currency, e.IsLink, e.Notes)
	return nil
}

func (ExampleHooks) OnSubscriptionCreated(_ context.Context, e razorpay.SubscriptionCreated) error {
	log.Printf("[hook] subscription created: id=%s plan=%s interval=%s notes=%v",
		e.SubscriptionID, e.RazorpayPlanID, e.Interval, e.Notes)
	return nil
}

func (ExampleHooks) OnPaymentCaptured(_ context.Context, e razorpay.PaymentCaptured) error {
	log.Printf("[hook] PAYMENT CAPTURED: payment=%s order=%s link=%s amount=%d %s notes=%v -- fulfil here",
		e.PaymentID, e.OrderID, e.PaymentLinkID, e.Amount, e.Currency, e.Notes)
	return nil
}

func (ExampleHooks) OnPaymentFailed(_ context.Context, e razorpay.PaymentFailed) error {
	log.Printf("[hook] payment failed: payment=%s order=%s err=%s (%s)",
		e.PaymentID, e.OrderID, e.ErrorDescription, e.ErrorCode)
	return nil
}

func (ExampleHooks) OnSubscriptionActivated(_ context.Context, e razorpay.SubscriptionEvent) error {
	log.Printf("[hook] subscription activated: id=%s notes=%v", e.SubscriptionID, e.Notes)
	return nil
}

func (ExampleHooks) OnSubscriptionCharged(_ context.Context, e razorpay.SubscriptionCharged) error {
	log.Printf("[hook] SUBSCRIPTION CHARGED: sub=%s payment=%s amount=%d %s interval=%s -- credit the period here",
		e.SubscriptionID, e.PaymentID, e.Amount, e.Currency, e.Interval)
	return nil
}

func (ExampleHooks) OnSubscriptionPaused(_ context.Context, e razorpay.SubscriptionEvent) error {
	log.Printf("[hook] subscription paused: id=%s", e.SubscriptionID)
	return nil
}

func (ExampleHooks) OnSubscriptionResumed(_ context.Context, e razorpay.SubscriptionEvent) error {
	log.Printf("[hook] subscription resumed: id=%s", e.SubscriptionID)
	return nil
}

func (ExampleHooks) OnSubscriptionCancelled(_ context.Context, e razorpay.SubscriptionEvent) error {
	log.Printf("[hook] subscription cancelled: id=%s", e.SubscriptionID)
	return nil
}
