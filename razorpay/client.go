package razorpay

import (
	"errors"

	rzp "github.com/razorpay/razorpay-go"
)

var (
	ErrPlanNotResolved  = errors.New("razorpay: plan could not be resolved")
	ErrInvalidSignature = errors.New("razorpay: invalid signature")
)

type Client struct {
	cfg   Config
	api   *rzp.Client
	hooks Hooks
}

func New(cfg Config, hooks Hooks) *Client {
	if hooks == nil {
		hooks = NoopHooks{}
	}
	return &Client{
		cfg:   cfg,
		api:   rzp.NewClient(cfg.KeyID, cfg.KeySecret),
		hooks: hooks,
	}
}

func (c *Client) KeyID() string { return c.cfg.KeyID }

func defaultTotalCount(interval Interval) int {
	switch interval {
	case IntervalYearly:
		return 10
	case IntervalQuarterly:
		return 40
	default:
		return 120
	}
}
