# How It Works — Architecture & Integration Guide

A deep-dive into how the Razorpay template is built, how the frontend and
backend interact, and how to drop it into any client's backend.

> For the quick-start and API reference, see the main [README](../README.md).
> This document explains the *why* and the *how*.

---

## Table of contents
1. [The core idea: why it's built this way](#1-the-core-idea-why-its-built-this-way)
2. [Backend anatomy](#2-backend-anatomy--what-each-file-does)
3. [One-time payment flow](#3-how-a-one-time-payment-actually-flows)
4. [Subscription flow](#4-how-a-subscription-flows)
5. [The `notes` flow — how a payment finds its user](#5-the-notes-flow--how-a-payment-finds-its-user)
6. [Frontend anatomy](#6-frontend-anatomy)
7. [Integrating into a client's backend](#7-how-to-integrate-into-a-clients-backend-step-by-step)

---

## 1. The core idea: why it's built this way

When you build Razorpay integrations for many different clients, **~90% of the
code is identical** (creating orders, verifying signatures, handling webhooks)
and **~10% is client-specific** (their database, their plans, what
"fulfillment" means — credit a wallet, unlock a course, mark an order paid).

So the design rule is: **put the 90% in a reusable package, and expose the 10%
as one interface the client fills in.**

That interface is `Hooks` (in `razorpay/hooks.go`). The package never imports a
database and never knows about your pricing — it just *calls you back* at the
right moments. This is the single most important concept in the whole template.

```
┌─────────────────────────────────────────────┐
│  razorpay/  ← the reusable 90% (never changes)│
│  - talks to Razorpay API                      │
│  - verifies signatures                        │
│  - parses webhooks                            │
│         │                                     │
│         │ calls back via Hooks interface      │
│         ▼                                     │
│  YOUR Hooks impl ← the client-specific 10%    │
│  - ResolvePlan (your plans)                   │
│  - OnPaymentCaptured (your fulfillment)       │
└─────────────────────────────────────────────┘
```

---

## 2. Backend anatomy — what each file does

From "pure Razorpay logic" up to "HTTP":

| File | Role | Analogy |
|------|------|---------|
| `razorpay/config.go` | Holds your keys/secrets, loads from env | The settings |
| `razorpay/client.go` | `Client` struct = entry point; holds the SDK client + your hooks | The engine |
| `razorpay/types.go` | Request/response shapes (`OrderRequest`, `Subscription`, …) | The vocabulary |
| `razorpay/hooks.go` | **The `Hooks` interface — your integration point** | The contract |
| `razorpay/onetime.go` | `CreateOrder`, `CreatePaymentLink` | One-time logic |
| `razorpay/subscription.go` | Create / cancel / pause / resume / change-plan | Subscription logic |
| `razorpay/verify.go` | HMAC signature checks | The bouncer |
| `razorpay/webhook.go` | Verify + parse + route events to your hooks | The dispatcher |
| `transport/http.go` | Turns all of the above into HTTP endpoints | The waiter |
| `cmd/server/main.go` | A runnable example wiring it together | The demo |

The key relationship: **`Client` holds your `Hooks`.** When you call
`razorpay.New(cfg, MyHooks{})`, you inject your business logic into the engine.
From then on, whenever the engine needs to do something app-specific, it calls a
method on the hooks you gave it.

---

## 3. How a ONE-TIME payment actually flows

Tracing a real ₹499 payment from button-click to fulfillment. Watch where
frontend and backend hand off to each other:

```
FRONTEND (React)              BACKEND (Go)                    RAZORPAY
─────────────────────────────────────────────────────────────────────
1. user clicks Pay
   pay({amount: 499})
        │
        │  POST /api/payments/order
        │  { amount: 499, notes: {user_id} }
        ├───────────────────────────►  createOrder() handler
        │                              → client.CreateOrder()
        │                                ├─ converts 499 → 49900 paise
        │                                ├─ calls ──────────────────► Orders API
        │                                │                            returns order_xyz
        │                                ├─ calls YOUR hook:
        │                                │  OnOrderCreated()  ← you save "pending" to DB
        │  ◄─────────────────────────────┤
        │  { order: {id, amount}, key_id }
        │
2. open Razorpay Checkout modal
   new window.Razorpay({order_id, key_id})
        │
        │  ── user types card & pays ──────────────────────────────► (processes payment)
        │  ◄── handler({payment_id, order_id, signature})
        │
3. verify the payment is real
        │  POST /api/payments/verify
        │  { order_id, payment_id, signature }
        ├───────────────────────────►  verifyPayment() handler
        │                              → client.VerifyPaymentSignature()
        │                                HMAC-SHA256(order|payment, secret)
        │                                == signature?  ✓
        │  ◄──────────── { verified: true }
        │
4. show "success" UI

   ── MEANWHILE, independently ──
                                   Razorpay → POST /api/webhooks/razorpay
                                   → client.HandleWebhook()
                                     ├─ verifies X-Razorpay-Signature
                                     ├─ event = "payment.captured"
                                     └─ calls YOUR hook:
                                        OnPaymentCaptured() ← YOU FULFILL HERE
                                        (credit user, mark paid, send email)
```

### The one subtle-but-critical design decision

**Fulfillment happens in the webhook (step 4), NOT in the verify call (step 3).**

Why? The verify call runs in response to the user's browser. If the user closes
the tab right after paying, the verify call might never happen — but the money
was still taken. The **webhook is fired by Razorpay's servers** and is
**retried until your server returns 200**, so it is the reliable source of
truth.

The verify endpoint is just for UX — it lets you instantly show "Success!"
without waiting for the webhook. The webhook does the actual value-granting.

This is why your `OnPaymentCaptured` hook **must be idempotent** (safe to run
twice) — Razorpay may deliver the same webhook more than once. In the README
example this is done with `WHERE status <> 'paid'` so a second delivery changes
nothing.

---

## 4. How a SUBSCRIPTION flows

Same shape, but with one extra hook call up front — `ResolvePlan`:

```
FRONTEND                      BACKEND                          RAZORPAY
─────────────────────────────────────────────────────────────────────
subscribe({planId:"pro",
          interval:"monthly"})
        │  POST /api/subscriptions
        ├──────────────────────────►  createSubscription() handler
        │                            → client.CreateSubscription()
        │                              ├─ calls YOUR hook:
        │                              │  ResolvePlan("pro","monthly")
        │                              │  ← you return "plan_RAZxyz"
        │                              ├─ creates sub ─────────────► Subscriptions API
        │                              ├─ calls YOUR hook:
        │                              │  OnSubscriptionCreated() ← save pending
        │  ◄── { subscription, key_id }
        │
   open Checkout(subscription_id)
   OR redirect to subscription.short_url
        │  ── user authorizes the mandate ─────────────────────────►
        │
        └─ webhooks fire over time:
                                   subscription.activated  → OnSubscriptionActivated()
                                   subscription.charged    → OnSubscriptionCharged() ← credit each cycle
                                   subscription.cancelled  → OnSubscriptionCancelled()
```

`ResolvePlan` is the magic that keeps the package generic. Razorpay needs a
`plan_id` like `plan_NxyZ123`, but *your* app thinks in terms of `"pro"` +
`"monthly"`. The package doesn't know your pricing table, so it asks **you** to
do the translation. That is the only reason this works across totally different
client projects.

---

## 5. The `notes` flow — how a payment finds its user

This is the question every integration eventually hits: **"A webhook just told
me payment `pay_abc` succeeded. Who does it belong to?"**

Razorpay doesn't know about your users. The bridge is the **`notes`** field — an
arbitrary string map you attach when creating the order/subscription. Razorpay
**stores it and echoes it back verbatim in every webhook**. So you stash your
own identifiers (user id, internal order id, anything) in `notes` on the way
*out*, and read them back on the way *in*.

### The round-trip

```
 OUTBOUND (creating the payment)                INBOUND (webhook arrives)
─────────────────────────────────────────────────────────────────────────────

 FRONTEND
 pay({ amount: 499,
       notes: { user_id: "u_123",
                order_ref: "cart_88" } })
        │
        │  POST /api/payments/order
        │  { amount, notes:{user_id,order_ref} }
        ▼
 BACKEND  transport/http.go → OrderRequest.Notes
        │
        ▼
 razorpay/onetime.go  CreateOrder()
        │  toNotes(req.Notes)  →  attached to the Razorpay order
        │
        ├──────────────────────────────────────────►  RAZORPAY
        │                                              stores notes ON the order
        │                                                    │
        │  also passes the same notes to YOUR hook:          │  (time passes…
        │  OnOrderCreated{ Notes:{user_id,order_ref} }       │   user pays)
        │  └─ you persist: orders(order_id → user_id)        │
        │                                                    ▼
        │                                  payment.captured webhook fires,
        │                                  payload.payment.entity.notes =
        │                                       { user_id:"u_123",
        │                                         order_ref:"cart_88" }
        │                                                    │
        │                          POST /api/webhooks/razorpay
        │                                                    ▼
        │                          razorpay/webhook.go
        │                          extractNotes(entity)  ← pulls notes back out
        │                                                    │
        │                                                    ▼
        │                          OnPaymentCaptured{
        │                              PaymentID:"pay_abc",
        │                              OrderID:"order_xyz",
        │                              Notes:{ user_id:"u_123",  ◄── REUNITED
        │                                      order_ref:"cart_88" } }
        ▼                                                    │
 YOUR HOOK now knows the payment belongs to user u_123.      │
 e.Notes["user_id"] → credit the right account. ◄────────────┘
```

### Two ways to reconnect — pick either (or both)

You actually get **two independent links back to your user**, and robust
integrations use both:

1. **By stored record (recommended primary):** In `OnOrderCreated` you saved
   `order_id → user_id` in your DB. In the webhook you look up by
   `e.OrderID`. This works even if `notes` were somehow stripped.

2. **By notes (convenient fallback / self-contained):** Read `e.Notes["user_id"]`
   straight off the webhook — no DB lookup needed. Great for stateless handlers.

```go
func (h MyHooks) OnPaymentCaptured(ctx context.Context, e razorpay.PaymentCaptured) error {
    // Option A: look up the record you saved in OnOrderCreated
    userID := lookupUserByOrder(e.OrderID)

    // Option B: read it straight from notes (no DB hit)
    if userID == "" {
        userID = e.Notes["user_id"]
    }

    // fulfill idempotently for userID …
    return nil
}
```

### Where notes are read back from (the defensive bit)

Different events put the entity in different places, so `webhook.go`'s
`extractNotes` / `buildPaymentCaptured` look in several spots:

| Event | Notes live under |
|-------|------------------|
| `payment.captured` | `payload.payment.entity.notes` |
| `payment_link.paid` | `payload.payment_link.entity.notes` (falls back from payment) |
| `order.paid` | `payload.order.entity.notes` |
| `subscription.*` | `payload.subscription.entity.notes` |

The builders try the payment entity first, then fall back to the link/order
entity, so you get the notes no matter which event shape arrives.

### Rules for notes
- **Values must be strings.** `toNotes` enforces this on the way out; put
  `"123"`, not `123`.
- **Keep them small.** Razorpay limits notes to 15 key/value pairs. Store ids,
  not blobs.
- **Don't put secrets in notes** — they're visible in the Dashboard and webhook
  payloads. Put identifiers, then look up sensitive data server-side.
- For subscriptions the package automatically adds `notes["interval"]` so the
  webhook handlers know the billing cadence; your own keys sit alongside it.

---

## 6. Frontend anatomy

| File | Role |
|------|------|
| `loadScript.ts` | Injects Razorpay's `checkout.js` on demand, once, SSR-safe |
| `client.ts` | `PaymentClient` — typed `fetch` wrapper for the backend endpoints |
| `RazorpayProvider.tsx` | React context holding the API base URL + branding |
| `useRazorpayCheckout.ts` | Hook orchestrating the one-time flow (create→open→verify) |
| `useRazorpaySubscription.ts` | Same for subscriptions |
| `components/*Button.tsx` | Drop-in buttons that wrap the hooks |

The hooks encapsulate the whole 3-step dance (create order → open modal →
verify) so the consumer just calls `pay({amount: 499})` and gets
`onSuccess`/`onError` callbacks. The buttons are for people who don't even want
to touch hooks.

**The frontend↔backend contract is just JSON over HTTP** — that's what makes it
framework-agnostic. The React SDK doesn't care whether your backend is Go, Node,
or Python, as long as it speaks the same endpoint shapes
(`/api/payments/order`, `/api/payments/verify`, etc.).

---

## 7. How to integrate into a client's backend (step by step)

The actual process you follow per client:

### Step 1 — Copy the package in
Copy the `razorpay/` folder into their Go module. If they use the stdlib router
or you want the endpoints for free, copy `transport/` too. (If they're on
Node/Python, keep the React SDK and reimplement the ~11 endpoints in their
language — the contract is in the README's endpoint table.)

### Step 2 — Set the env vars
```
RAZORPAY_KEY_ID, RAZORPAY_KEY_SECRET, RAZORPAY_WEBHOOK_SECRET
```

### Step 3 — Write ONE file: their `Hooks` implementation
This is the only real work. Embed `NoopHooks` and override what matters:

```go
type AcmeHooks struct {
    razorpay.NoopHooks   // gives you no-op defaults for everything
    db *sql.DB
}

// Translate their plans → Razorpay plan ids
func (h AcmeHooks) ResolvePlan(ctx context.Context, planID string, iv razorpay.Interval) (string, error) {
    var rzp string
    h.db.QueryRow("SELECT rzp_plan_id FROM plans WHERE code=$1 AND interval=$2", planID, iv).Scan(&rzp)
    if rzp == "" { return "", razorpay.ErrPlanNotResolved }
    return rzp, nil
}

// Save pending order (note user_id arrives via notes)
func (h AcmeHooks) OnOrderCreated(ctx context.Context, e razorpay.OrderCreated) error {
    _, err := h.db.Exec("INSERT INTO orders(id, user_id, status) VALUES($1,$2,'pending')",
        e.OrderID, e.Notes["user_id"])
    return err
}

// Fulfill (idempotent!)
func (h AcmeHooks) OnPaymentCaptured(ctx context.Context, e razorpay.PaymentCaptured) error {
    res, _ := h.db.Exec("UPDATE orders SET status='paid' WHERE id=$1 AND status<>'paid'", e.OrderID)
    if n, _ := res.RowsAffected(); n == 0 { return nil }  // already done
    // …grant the thing they bought…
    return nil
}
```

Because of `NoopHooks`, if a client doesn't use subscriptions they simply don't
override the subscription methods — they stay as free no-ops.

### Step 4 — Wire it into their server (3 lines)
```go
cfg, _ := razorpay.LoadConfigFromEnv()
client := razorpay.New(cfg, AcmeHooks{db: db})
transport.NewHandler(client).RegisterRoutes(theirMux)
```

### Step 5 — Register the webhook in the Razorpay Dashboard
Point it at `https://their-domain/api/webhooks/razorpay`, set the signing
secret, and subscribe to the events listed in the README.

### Step 6 — Frontend
Copy `frontend/src`, wrap their app in `<RazorpayProvider apiBase="…">`, and
drop in `<CheckoutButton>` / `<SubscribeButton>`.

---

### The payoff
Per client, you write **one Go file** (their hooks) and **one config**.
Everything else is copy-paste. The entire design exists to shrink each new
integration down to "implement this interface."
```

> Tip: pass identifiers you'll need later through `notes` on **every**
> create call — it's the cheapest insurance for reconnecting payments to users.
