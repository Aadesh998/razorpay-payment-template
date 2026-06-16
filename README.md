# Razorpay Payment Template (Go + React/TypeScript)

A **drop-in, reusable Razorpay integration** for one-time payments **and**
subscriptions. The backend is a dependency-light Go package (only the official
`razorpay-go` SDK); the frontend is a framework-agnostic React/TypeScript SDK
that works with **Create React App, Vite, and Next.js**.

The whole thing is driven by a single **`Hooks` interface** — the package handles
everything Razorpay-specific (orders, subscriptions, signature verification,
webhooks) and calls your code wherever your app needs to do something (resolve a
plan, fulfil a payment, credit a user). There is **no database, no pricing
table, and no business logic** baked in, so you can copy it into any project.

```
razorpay-template/
├── razorpay/          # core Go package (copy this into any Go backend)
│   ├── config.go      # Config + LoadConfigFromEnv
│   ├── client.go      # Client constructor + shared errors
│   ├── types.go       # request/response types
│   ├── hooks.go       # ← THE integration point (Hooks + NoopHooks)
│   ├── onetime.go     # CreateOrder, CreatePaymentLink
│   ├── verify.go      # signature verification
│   ├── subscription.go# create / cancel / pause / resume / change-plan / fetch
│   ├── webhook.go     # signature check + event dispatch to Hooks
│   └── amount.go      # major→smallest unit conversion
├── transport/http.go  # net/http handlers + RegisterRoutes (framework-agnostic)
├── cmd/server/main.go # runnable example wiring an in-memory Hooks impl
├── frontend/          # React + TypeScript SDK
│   └── src/
│       ├── RazorpayProvider.tsx
│       ├── useRazorpayCheckout.ts       # one-time
│       ├── useRazorpaySubscription.ts   # subscriptions
│       └── components/{CheckoutButton,SubscribeButton}.tsx
├── .env.example
└── go.mod
```

---

## 1. How payments flow

### One-time payment
```
React: pay()                Go backend                         Razorpay
  │  POST /api/payments/order ─────────────► CreateOrder ─────► Orders API
  │  ◄──────────── { order, key_id } ◄────── OnOrderCreated (hook: persist pending)
  │  open Checkout(order.id, key_id)
  │  ── user pays in modal ──────────────────────────────────► 
  │  ◄── { payment_id, order_id, signature }
  │  POST /api/payments/verify ───────────► VerifyPaymentSignature (HMAC)
  │  ◄──────────── { verified: true }
  │
  └─ meanwhile, Razorpay → POST /api/webhooks/razorpay → HandleWebhook
                                              └► OnPaymentCaptured (hook: FULFIL)
```
**Fulfilment happens in the webhook, not the verify call.** The verify endpoint
only confirms to the browser that the payment is genuine. The webhook is the
source of truth and is retried by Razorpay until you return 200 — so make your
hooks idempotent.

### Subscription
```
React: subscribe()          Go backend                         Razorpay
  │  POST /api/subscriptions ──────────────► CreateSubscription
  │                                          ├─ ResolvePlan(planId, interval) (hook)
  │                                          └─ OnSubscriptionCreated (hook: persist)
  │  ◄────── { subscription, key_id }
  │  open Checkout(subscription_id)  OR  redirect to subscription.short_url
  │  ── user authorizes mandate ─────────────────────────────►
  │
  └─ Razorpay → webhooks → subscription.activated / .charged / .cancelled …
                            └► OnSubscriptionActivated / Charged / … (hooks: FULFIL)
```

---

## 2. Backend setup

### Install
Copy the `razorpay/` (and optionally `transport/`) directories into your module,
or run this template standalone:

```bash
cp .env.example .env     # fill in your keys
go mod tidy
go run ./cmd/server      # listens on :8080
```

### Configure
Set the env vars from `.env.example`:

| Variable | Purpose |
|---|---|
| `RAZORPAY_KEY_ID` | API key id (Dashboard → Settings → API Keys) |
| `RAZORPAY_KEY_SECRET` | API key secret |
| `RAZORPAY_WEBHOOK_SECRET` | Webhook signing secret (Settings → Webhooks) |
| `RAZORPAY_CURRENCY` | Default currency for orders (default `INR`) |
| `FRONTEND_URL` | Redirect target for hosted Payment Links / subscriptions |

### Implement the `Hooks` interface — the only thing you must write

```go
type MyHooks struct {
    razorpay.NoopHooks // inherit no-op defaults; override what you need
    db *sql.DB
}

// 1) Map your plans to Razorpay plan ids.
func (h MyHooks) ResolvePlan(ctx context.Context, planID string, interval razorpay.Interval) (string, error) {
    var rzpPlan string
    err := h.db.QueryRowContext(ctx,
        "SELECT razorpay_plan_id FROM plans WHERE code=$1 AND interval=$2",
        planID, interval).Scan(&rzpPlan)
    if err != nil || rzpPlan == "" {
        return "", razorpay.ErrPlanNotResolved
    }
    return rzpPlan, nil
}

// 2) Persist the pending order so you can reconcile it later.
func (h MyHooks) OnOrderCreated(ctx context.Context, e razorpay.OrderCreated) error {
    _, err := h.db.ExecContext(ctx,
        "INSERT INTO orders(order_id, amount, currency, user_id, status) VALUES($1,$2,$3,$4,'pending')",
        e.OrderID, e.Amount, e.Currency, e.Notes["user_id"])
    return err
}

// 3) Fulfil on the webhook (IDEMPOTENT — Razorpay retries).
func (h MyHooks) OnPaymentCaptured(ctx context.Context, e razorpay.PaymentCaptured) error {
    res, err := h.db.ExecContext(ctx,
        "UPDATE orders SET status='paid', payment_id=$1 WHERE order_id=$2 AND status<>'paid'",
        e.PaymentID, e.OrderID)
    if err != nil { return err }
    if n, _ := res.RowsAffected(); n == 0 { return nil } // already handled
    // ... credit the user, send receipt, etc.
    return nil
}

func (h MyHooks) OnSubscriptionCharged(ctx context.Context, e razorpay.SubscriptionCharged) error {
    // credit the new billing period (also idempotent on e.PaymentID)
    return nil
}
```

Wire it up:

```go
cfg, _ := razorpay.LoadConfigFromEnv()
client := razorpay.New(cfg, MyHooks{db: db})

mux := http.NewServeMux()
transport.NewHandler(client).RegisterRoutes(mux)
http.ListenAndServe(":8080", mux)
```

`cmd/server/main.go` is a complete, runnable version of the above using an
in-memory example implementation.

### Endpoints registered by `RegisterRoutes`

| Method & path | Body | Purpose |
|---|---|---|
| `POST /api/payments/order` | `{amount, currency?, receipt?, notes?}` | create one-time order |
| `POST /api/payments/link` | `{amount, description, customer_email, …}` | create hosted payment link |
| `POST /api/payments/verify` | Checkout result | verify signature server-side |
| `POST /api/subscriptions` | `{plan_id, interval, customer_email?, notes?}` | create subscription |
| `POST /api/subscriptions/cancel` | `{subscription_id, cancel_at_cycle_end}` | cancel |
| `POST /api/subscriptions/pause` | `{subscription_id}` | pause |
| `POST /api/subscriptions/resume` | `{subscription_id}` | resume |
| `POST /api/subscriptions/change-plan` | `{subscription_id, new_plan_id, interval}` | upgrade/downgrade (cycle-end) |
| `GET  /api/subscriptions/{id}` | – | fetch live status |
| `POST /api/webhooks/razorpay` | Razorpay event | webhook receiver |
| `GET  /api/config` | – | returns public `key_id` for the frontend |

> Uses Go 1.22+ `http.ServeMux` method+path patterns. On older Go or another
> router (chi/gin/echo), copy the handler bodies — they only depend on
> `razorpay.Client`.

### Webhook configuration
In the Razorpay Dashboard → Settings → Webhooks, point a webhook at
`https://your-domain/api/webhooks/razorpay`, set the signing secret to
`RAZORPAY_WEBHOOK_SECRET`, and subscribe to:
`payment.captured`, `payment.failed`, `order.paid`, `payment_link.paid`,
`subscription.authenticated`, `subscription.activated`, `subscription.charged`,
`subscription.paused`, `subscription.resumed`, `subscription.cancelled`.

---

## 3. Frontend setup (React / TypeScript / Next.js)

Copy `frontend/src` into your app (or publish it as an internal package). No
build step is required to consume the source with Vite/Next; the included
`tsconfig.json` is for type-checking.

### Wrap your app once
```tsx
import { RazorpayProvider } from "./razorpay";

<RazorpayProvider apiBase="http://localhost:8080" merchantName="Acme Inc" themeColor="#5b21b6">
  <App />
</RazorpayProvider>
```

### One-time payment — button
```tsx
import { CheckoutButton } from "./razorpay";

<CheckoutButton
  order={{ amount: 499, notes: { user_id: user.id } }}
  checkout={{ prefill: { email: user.email }, description: "Pro pack" }}
  onSuccess={(r) => toast.success(`Paid: ${r.razorpay_payment_id}`)}
  onError={(e) => toast.error(e.message)}
/>
```

### One-time payment — hook (full control)
```tsx
import { useRazorpayCheckout } from "./razorpay";

const { pay, status, error } = useRazorpayCheckout({ onSuccess });
<button disabled={status === "processing"} onClick={() => pay({ amount: 499 })}>
  Pay ₹499
</button>
```

### Subscription
```tsx
import { SubscribeButton, useRazorpaySubscription } from "./razorpay";

// Button (Checkout modal):
<SubscribeButton
  subscription={{ planId: "pro", interval: "monthly", customerEmail: user.email }}
  onSuccess={() => router.push("/welcome")}
/>

// Or hook with hosted-page redirect:
const { subscribe } = useRazorpaySubscription({ mode: "redirect" });
subscribe({ planId: "pro", interval: "yearly" });
```

### Next.js notes
- The script loader and hooks are **SSR-safe** (they guard on `window`).
- Mark any component that renders a button/hook with `"use client"`.
- `apiBase` can be `""` to call same-origin Next.js route handlers — just port
  the handler bodies from `transport/http.go` into `app/api/.../route.ts`, or
  proxy to the Go backend.

---

## 4. Security checklist
- **Never** trust the Checkout `handler` result alone — always verify the
  signature server-side (the template does this in `/api/payments/verify`).
- Treat the **webhook as the source of truth** for fulfilment; the verify call
  is just UX confirmation.
- Keep `RAZORPAY_KEY_SECRET` and `RAZORPAY_WEBHOOK_SECRET` server-side only. The
  frontend only ever receives the public `key_id`.
- Make every webhook hook **idempotent** — Razorpay retries until you 200.
- Lock down CORS (the example uses `*` for local dev only).

---

## 5. What was intentionally left out
This is a *pure payments* template. It deliberately omits credits/wallets,
coupons, referral commissions, emails, and user management — those belong in
your `Hooks` implementation. The `notes` map (one-time) and subscription
`notes` carry whatever identifiers you need to bridge back to your domain.
