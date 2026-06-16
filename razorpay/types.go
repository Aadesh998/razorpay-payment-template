package razorpay

type Interval string

const (
	IntervalMonthly   Interval = "monthly"
	IntervalQuarterly Interval = "quarterly"
	IntervalYearly    Interval = "yearly"
)

func (i Interval) Normalize() Interval {
	switch i {
	case IntervalQuarterly:
		return IntervalQuarterly
	case IntervalYearly:
		return IntervalYearly
	default:
		return IntervalMonthly
	}
}

type OrderRequest struct {
	Amount   int64             `json:"amount"`
	Currency string            `json:"currency"`
	Receipt  string            `json:"receipt"`
	Notes    map[string]string `json:"notes"`
}

type Order struct {
	ID         string `json:"id"`
	Amount     int64  `json:"amount"`
	AmountDue  int64  `json:"amount_due"`
	AmountPaid int64  `json:"amount_paid"`
	Currency   string `json:"currency"`
	Receipt    string `json:"receipt"`
	Status     string `json:"status"`
	CreatedAt  int64  `json:"created_at"`
}

type PaymentLinkRequest struct {
	Amount        int64             `json:"amount"`
	Currency      string            `json:"currency"`
	Description   string            `json:"description"`
	CustomerName  string            `json:"customer_name"`
	CustomerEmail string            `json:"customer_email"`
	CustomerPhone string            `json:"customer_phone"`
	NotifyEmail   bool              `json:"notify_email"`
	NotifySMS     bool              `json:"notify_sms"`
	Notes         map[string]string `json:"notes"`
}

type PaymentLink struct {
	ID       string `json:"id"`
	ShortURL string `json:"short_url"`
	Status   string `json:"status"`
}

type SubscriptionRequest struct {
	PlanID        string            `json:"plan_id"`
	Interval      Interval          `json:"interval"`
	CustomerEmail string            `json:"customer_email"`
	CustomerPhone string            `json:"customer_phone"`
	TotalCount    int               `json:"total_count"`
	Notes         map[string]string `json:"notes"`
}

type Subscription struct {
	ID             string `json:"id"`
	PlanID         string `json:"plan_id"`
	Status         string `json:"status"`
	ShortURL       string `json:"short_url"`
	CurrentStart   int64  `json:"current_start"`
	CurrentEnd     int64  `json:"current_end"`
	ChargeAt       int64  `json:"charge_at"`
	TotalCount     int    `json:"total_count"`
	PaidCount      int    `json:"paid_count"`
	RemainingCount int    `json:"remaining_count"`
	Message        string `json:"message,omitempty"`
	EffectiveAt    int64  `json:"effective_at,omitempty"`
}
