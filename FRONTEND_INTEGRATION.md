# Frontend Integration Guide

You do **not** need the `frontend/` package. Your own frontend talks to this Go
backend over plain HTTP/JSON. This doc lists every endpoint, the JSON payload to
send, and the response you get back.

Base URL = wherever the server runs (default `http://localhost:8080`).
All bodies are JSON. All request bodies are `POST` unless noted.

The only Razorpay browser dependency you need is their Checkout script:

```html
<script src="https://checkout.razorpay.com/v1/checkout.js"></script>
```

---

## The 3-step one-time payment flow

```
[1] POST /api/payments/order   ──►  backend creates order, returns order + key_id
[2] open Razorpay Checkout     ──►  user pays in the modal (browser)
[3] POST /api/payments/verify  ──►  backend verifies the signature is genuine
```

Actual fulfilment (crediting the user / marking paid) happens server-side in the
**webhook**, not in step 3. Step 3 just tells the browser "payment is real".

---

## Endpoints

### `GET /api/config`
Get the public Razorpay key id (safe to expose in the browser).

**Response**
```json
{ "key_id": "rzp_test_xxxxxxxx" }
```

---

### `POST /api/payments/order` — create a one-time order

**Request payload**
```json
{
  "amount": 499,                       // in RUPEES (major unit), not paise
  "currency": "INR",                   // optional, defaults to server config
  "receipt": "order_rcptid_11",        // optional, your internal reference
  "notes": {                           // optional, echoed back in the webhook
    "user_id": "42",
    "internal_order_id": "abc-123"
  }
}
```
> Put any id you'll need later in `notes` — it comes back verbatim in webhooks.

**Response**
```json
{
  "key_id": "rzp_test_xxxxxxxx",
  "order": {
    "id": "order_Pqr123...",
    "amount": 49900,                   // smallest unit (paise)
    "currency": "INR",
    "status": "created",
    "receipt": "order_rcptid_11",
    "created_at": 1718000000
  }
}
```

**Then open Checkout in the browser:**
```js
const res  = await fetch("/api/payments/order", {
  method: "POST",
  headers: { "Content-Type": "application/json" },
  body: JSON.stringify({ amount: 499, notes: { user_id: "42" } }),
});
const { key_id, order } = await res.json();

const rzp = new Razorpay({
  key: key_id,
  order_id: order.id,
  amount: order.amount,        // paise, from the response
  currency: order.currency,
  name: "Your Company",
  description: "Pro plan",
  handler: async (resp) => {
    // resp = { razorpay_order_id, razorpay_payment_id, razorpay_signature }
    await fetch("/api/payments/verify", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(resp),
    });
  },
  prefill: { email: "user@example.com", contact: "9999999999" },
});
rzp.open();
```

---

### `POST /api/payments/verify` — verify checkout signature

Send the **exact object** Checkout's `handler` gives you.

**Request payload (one-time)**
```json
{
  "razorpay_order_id":   "order_Pqr123...",
  "razorpay_payment_id": "pay_Pqr456...",
  "razorpay_signature":  "hex-signature-from-checkout"
}
```

**Request payload (subscription)** — send the subscription id instead of order id:
```json
{
  "razorpay_subscription_id": "sub_Pqr789...",
  "razorpay_payment_id":      "pay_Pqr456...",
  "razorpay_signature":       "hex-signature-from-checkout"
}
```

**Response**
- `200` → `{ "verified": true }`
- `400` → `{ "error": "..." }` (signature did not match — do **not** grant value)

---

### `POST /api/payments/link` — hosted payment page (no Checkout needed)

Use this when you'd rather send the customer a link than open the modal.

**Request payload**
```json
{
  "amount": 499,
  "currency": "INR",
  "description": "Invoice #221",
  "customer_name":  "Asha",
  "customer_email": "asha@example.com",
  "customer_phone": "9999999999",
  "notify_email": true,
  "notify_sms": false,
  "notes": { "invoice_id": "221" }
}
```

**Response**
```json
{
  "id": "plink_Pqr...",
  "short_url": "https://rzp.io/i/abcd",   // give this to the customer
  "status": "created"
}
```

---

### `POST /api/subscriptions` — create a subscription

**Request payload**
```json
{
  "plan_id": "pro",            // YOUR internal plan id (mapped server-side)
  "interval": "monthly",       // monthly | quarterly | yearly
  "customer_email": "user@example.com",
  "customer_phone": "9999999999",
  "total_count": 12,           // optional; billing cycles. 0 = sensible default
  "notes": { "user_id": "42" }
}
```
> `plan_id` is **your** identifier (e.g. `"pro"`). The backend maps
> `plan_id:interval` to the real Razorpay plan id. If it can't resolve, you get
> `400`. Make sure the server's plan env vars are set (see `.env.example`).

**Response**
```json
{
  "key_id": "rzp_test_xxxxxxxx",
  "subscription": {
    "id": "sub_Pqr789...",
    "status": "created",
    "short_url": "https://rzp.io/i/xyz",   // hosted auth — or use id with Checkout
    "plan_id": "plan_Razorpay...",
    "total_count": 12,
    "paid_count": 0,
    "remaining_count": 12
  }
}
```

**Two ways to collect the subscription:**
1. **Hosted:** redirect the customer to `subscription.short_url`. Simplest.
2. **Checkout:** open `new Razorpay({ key: key_id, subscription_id: subscription.id, ... })`,
   then `POST /api/payments/verify` with the subscription payload (above) from the handler.

---

### Subscription management

| Endpoint | Payload | Notes |
|---|---|---|
| `POST /api/subscriptions/cancel` | `{ "subscription_id": "sub_...", "cancel_at_cycle_end": true }` | `false` cancels immediately |
| `POST /api/subscriptions/pause` | `{ "subscription_id": "sub_..." }` | |
| `POST /api/subscriptions/resume` | `{ "subscription_id": "sub_..." }` | |
| `POST /api/subscriptions/change-plan` | `{ "subscription_id": "sub_...", "new_plan_id": "plan_...", "interval": "yearly" }` | upgrade/downgrade |
| `GET /api/subscriptions/{id}` | — (id in URL) | fetch current status |

All return the normalized `Subscription` object (same shape as the
`subscription` field above). `change-plan` also fills `message` and
`effective_at` describing when the change takes effect.

---

### `POST /api/webhooks/razorpay` — webhook receiver

**Not called by your frontend.** Razorpay calls this server-to-server. This is
where real fulfilment happens (idempotently). Configure the URL and signing
secret in the Razorpay Dashboard → Settings → Webhooks.

---

## Notes & gotchas

- **Amounts in requests are in the major unit (rupees).** The backend converts
  to paise. Responses report `amount` in paise — pass that paise value straight
  into Checkout's `amount`.
- **Always verify server-side.** The Checkout `handler` runs in the browser and
  can't be trusted alone — step 3 (`/verify`) is mandatory before showing success.
- **Don't grant access in the frontend.** Treat `/verify` success as "show the
  thank-you page". Grant entitlements from the webhook, which is the source of truth.
- **CORS:** the example server allows all origins (`*`) for dev. Lock this down
  in production (`cmd/server/main.go` → `withCORS`).
- **`notes` is your friend.** Anything you put there comes back in the webhook,
  so stash your user/order ids there to reconcile payments.

## Server env vars (so the backend actually works)

See `.env.example`. Minimum to set:
```
RAZORPAY_KEY_ID=rzp_test_xxx
RAZORPAY_KEY_SECRET=xxx
RAZORPAY_WEBHOOK_SECRET=whsec_xxx        # needed if you mount the webhook
RAZORPAY_CURRENCY=INR
FRONTEND_URL=http://localhost:3000       # redirect target for hosted flows
# subscription plan id mapping (internal:interval -> Razorpay plan id):
RAZORPAY_PRO_MONTHLY_PLAN_ID=plan_xxx
RAZORPAY_PRO_QUARTERLY_PLAN_ID=plan_xxx
RAZORPAY_PRO_YEARLY_PLAN_ID=plan_xxx
```
</content>
</invoke>
