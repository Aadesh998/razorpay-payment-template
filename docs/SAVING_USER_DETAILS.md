# Saving User / Payment Details

> **Is this a rare "10%" case?** No — this is the **core 90% case**. Persisting
> who paid, what they paid for, and the payment status is the whole point of a
> real integration. The `frontend/` package was optional; the `Hooks` interface
> below is mandatory for any production use. The shipped `ExampleHooks` only
> *logs* — you replace it with one that writes to your database.

---

## The big picture

There are **two moments** where data flows, and you hook both:

```
  CREATE TIME                              FULFILMENT TIME (webhook, server-to-server)
  ───────────                              ──────────────────────────────────────────
  You send `notes` with your ids   ──►     Razorpay echoes `notes` back to you
  Hooks.OnOrderCreated fires       ──►     Hooks.OnPaymentCaptured fires
  → save a PENDING row                     → mark row PAID / grant access
```

1. **`notes` carries your identifiers IN.** When creating an order or
   subscription, put your own ids (`user_id`, `email`, internal order id…) in the
   `notes` map. Razorpay stores them and returns them **verbatim in every
   webhook** — that's how you reconcile a payment back to a user.

2. **`Hooks` is where you save data OUT.** The `razorpay.Hooks` interface is the
   single integration point. Every method maps to a moment in the payment
   lifecycle. You implement it against your DB.

> **Source of truth = the webhook**, not the browser. `/api/payments/verify`
> confirms to the browser that a payment is genuine, but you should *grant value*
> (credit wallet, activate plan, mark order paid) in the webhook hooks, because
> they run server-to-server and Razorpay retries them until you return 200.

---

## Step 1 — Send your user ids in `notes`

`notes` is a `map[string]string`. Put anything you'll need later in it.

One-time order (`POST /api/payments/order`):
```json
{
  "amount": 499,
  "notes": {
    "user_id": "42",
    "email": "asha@example.com",
    "internal_order_id": "ord_abc123"
  }
}
```

Subscription (`POST /api/subscriptions`):
```json
{
  "plan_id": "pro",
  "interval": "monthly",
  "customer_email": "asha@example.com",
  "notes": { "user_id": "42" }
}
```

These come back to you in the hook events as `e.Notes["user_id"]`, etc.

---

## Step 2 — Implement `Hooks` against your database

Open `cmd/server/main.go`. The `ExampleHooks` struct is what you replace. The
pattern: embed `razorpay.NoopHooks` (so you only override what you need) and add
your DB handle.

```go
type AppHooks struct {
    razorpay.NoopHooks // do-nothing defaults for hooks you don't override
    db *sql.DB
}
```

Wire it in `main()`:
```go
db := openYourDB() // *sql.DB, gorm, sqlx, pgx pool... whatever you use
client := razorpay.New(cfg, AppHooks{db: db})
```

### 2a. Map your plan ids (required for subscriptions)

```go
func (h AppHooks) ResolvePlan(ctx context.Context, planID string, interval razorpay.Interval) (string, error) {
    // Look up YOUR "pro" + "monthly" -> Razorpay "plan_xxx" (from DB or config).
    var rzpPlanID string
    err := h.db.QueryRowContext(ctx,
        `SELECT razorpay_plan_id FROM plans WHERE internal_id=$1 AND interval=$2`,
        planID, string(interval),
    ).Scan(&rzpPlanID)
    if err != nil || rzpPlanID == "" {
        return "", razorpay.ErrPlanNotResolved
    }
    return rzpPlanID, nil
}
```

### 2b. Save a PENDING record at create time

```go
func (h AppHooks) OnOrderCreated(ctx context.Context, e razorpay.OrderCreated) error {
    _, err := h.db.ExecContext(ctx,
        `INSERT INTO payments (order_id, user_id, email, amount, currency, status)
         VALUES ($1, $2, $3, $4, $5, 'pending')
         ON CONFLICT (order_id) DO NOTHING`,
        e.OrderID,
        e.Notes["user_id"],     // <-- the id you sent in notes
        e.Notes["email"],
        e.Amount, e.Currency,
    )
    return err
}

func (h AppHooks) OnSubscriptionCreated(ctx context.Context, e razorpay.SubscriptionCreated) error {
    _, err := h.db.ExecContext(ctx,
        `INSERT INTO subscriptions (sub_id, user_id, plan_id, interval, status)
         VALUES ($1, $2, $3, $4, 'created')
         ON CONFLICT (sub_id) DO NOTHING`,
        e.SubscriptionID, e.Notes["user_id"], e.RazorpayPlanID, string(e.Interval),
    )
    return err
}
```

### 2c. Mark PAID / grant access at fulfilment time (the important one)

```go
func (h AppHooks) OnPaymentCaptured(ctx context.Context, e razorpay.PaymentCaptured) error {
    // IDEMPOTENT: Razorpay may deliver this event more than once.
    // Match on whichever id is set (OrderID for Checkout, PaymentLinkID for links).
    ref := e.OrderID
    if ref == "" {
        ref = e.PaymentLinkID
    }
    _, err := h.db.ExecContext(ctx,
        `UPDATE payments
            SET status='paid', payment_id=$1, paid_at=now()
          WHERE order_id=$2 AND status <> 'paid'`,  // <> 'paid' makes retries a no-op
        e.PaymentID, ref,
    )
    if err != nil {
        return err // returning an error => 500 => Razorpay retries
    }
    // ...now grant the actual value: credit wallet, unlock feature, send receipt.
    return nil
}

func (h AppHooks) OnSubscriptionCharged(ctx context.Context, e razorpay.SubscriptionCharged) error {
    // Fires on every renewal (including the first). Credit the new period here.
    _, err := h.db.ExecContext(ctx,
        `INSERT INTO subscription_charges (payment_id, sub_id, amount, currency)
         VALUES ($1, $2, $3, $4)
         ON CONFLICT (payment_id) DO NOTHING`,    // dedupe on payment_id
        e.PaymentID, e.SubscriptionID, e.Amount, e.Currency,
    )
    return err
}
```

### 2d. React to the rest of the lifecycle (optional but recommended)

```go
func (h AppHooks) OnPaymentFailed(ctx context.Context, e razorpay.PaymentFailed) error { /* mark failed */ }
func (h AppHooks) OnSubscriptionActivated(ctx context.Context, e razorpay.SubscriptionEvent) error { /* set active */ }
func (h AppHooks) OnSubscriptionPaused(ctx context.Context, e razorpay.SubscriptionEvent) error { /* set paused */ }
func (h AppHooks) OnSubscriptionResumed(ctx context.Context, e razorpay.SubscriptionEvent) error { /* set active */ }
func (h AppHooks) OnSubscriptionCancelled(ctx context.Context, e razorpay.SubscriptionEvent) error { /* set cancelled */ }
```

---

## Which hook fires when — quick reference

| Hook | When it fires | What to store |
|---|---|---|
| `ResolvePlan` | creating a subscription | (read-only) map plan id |
| `OnOrderCreated` | one-time order created | pending payment row |
| `OnSubscriptionCreated` | subscription created (not yet paid) | pending subscription row |
| `OnPaymentCaptured` | **payment succeeded** (order / link) | mark paid, **grant value** |
| `OnPaymentFailed` | payment failed | mark failed |
| `OnSubscriptionActivated` | first auth/charge done | set active |
| `OnSubscriptionCharged` | **every renewal** | credit the period, **grant value** |
| `OnSubscriptionPaused/Resumed/Cancelled` | lifecycle changes | update status |

Every event payload includes `e.Notes` — your identifiers, always available.

---

## Suggested minimal schema

```sql
CREATE TABLE payments (
    order_id    TEXT PRIMARY KEY,     -- order_xxx or plink_xxx
    payment_id  TEXT,                 -- pay_xxx (filled on capture)
    user_id     TEXT NOT NULL,        -- from notes
    email       TEXT,
    amount      BIGINT NOT NULL,      -- paise at capture time
    currency    TEXT NOT NULL,
    status      TEXT NOT NULL,        -- pending | paid | failed
    paid_at     TIMESTAMPTZ
);

CREATE TABLE subscriptions (
    sub_id      TEXT PRIMARY KEY,     -- sub_xxx
    user_id     TEXT NOT NULL,
    plan_id     TEXT NOT NULL,        -- razorpay plan_xxx
    interval    TEXT NOT NULL,
    status      TEXT NOT NULL         -- created | active | paused | cancelled
);

CREATE TABLE subscription_charges (
    payment_id  TEXT PRIMARY KEY,     -- pay_xxx, dedupe key for renewals
    sub_id      TEXT NOT NULL,
    amount      BIGINT NOT NULL,
    currency    TEXT NOT NULL,
    created_at  TIMESTAMPTZ DEFAULT now()
);
```

---

## Golden rules

1. **Idempotency is mandatory.** Webhooks can arrive more than once. Always
   dedupe on `order_id` / `payment_id` / `sub_id` (use `ON CONFLICT DO NOTHING`
   or a `WHERE status <> 'paid'` guard). A double-credit is a real bug here.
2. **Grant value only in webhook hooks**, never from the browser `/verify` call.
3. **Return an error to retry.** If a hook returns an error, the server responds
   non-2xx and Razorpay retries — good for transient DB failures. Don't return an
   error for "already processed"; that's a successful no-op (return `nil`).
4. **Stash everything you need in `notes`** at create time. It's the only data
   that round-trips back to you in the webhook.
5. **Set `RAZORPAY_WEBHOOK_SECRET`** and configure the webhook URL
   (`/api/webhooks/razorpay`) in the Razorpay Dashboard — no webhook, no fulfilment.
</content>
