# The 10% — Edge Cases You Must Handle

The happy path (create → pay → `OnPaymentCaptured` → save) is the 90%. The 10%
below is the stuff that doesn't go exactly to plan. In payments this 10% is where
the real bugs are — double charges, "I paid but didn't get it", silent revenue
leaks. Handle these and you're production-grade.

---

## 1. Duplicate webhook delivery (idempotency)

**What happens:** Razorpay delivers the *same* event more than once (network
retries, your server being slow to 200). `payment.captured` arriving twice means
you credit the user twice if you're naive.

**Handle it:** every write keyed off `payment_id` / `order_id` / `sub_id` with a
guard:
```go
// no-op if already paid -> retries are safe
UPDATE payments SET status='paid' WHERE order_id=$1 AND status <> 'paid'
// or
INSERT ... ON CONFLICT (payment_id) DO NOTHING
```
This is non-negotiable. See `SAVING_USER_DETAILS.md` golden rule #1.

---

## 2. Payment succeeded but the webhook never arrived (or is late)

**What happens:** the browser saw success and called `/api/payments/verify`, but
the webhook is delayed by minutes — or your server was down when it fired. If you
*only* fulfil in the webhook, the user is stuck "paid but nothing happened".

**Handle it (reconciliation):**
- Keep the pending row from `OnOrderCreated`. A sweep job (cron, every few
  minutes) finds rows stuck `pending` older than N minutes and calls Razorpay to
  check their real status, then fulfils.
- For subscriptions you already have `GET /api/subscriptions/{id}` →
  `FetchSubscription`. Use it to reconcile state on demand.
- Razorpay retries failed webhooks for ~24h, so a brief outage self-heals — but
  don't *rely* on it; the sweep is your safety net.

> Rule of thumb: webhook = primary, polling/sweep = backup. Never only one.

---

## 3. Payment failed

**What happens:** card declined, insufficient funds, 3DS abandoned →
`payment.failed`.

**Handle it:** implement `OnPaymentFailed` — mark the pending row `failed`, maybe
notify the user / let them retry. The template's `ExampleHooks` only logs it.

---

## 4. Abandoned checkout (user closes the modal)

**What happens:** user opens Checkout, then closes it without paying. **No
webhook fires at all.** Your `OnOrderCreated` pending row sits there forever.

**Handle it:**
- Frontend: Razorpay Checkout has a `modal.ondismiss` callback — use it to update
  your UI ("payment cancelled").
- Backend: expire stale `pending` rows in your sweep job (e.g. older than 30 min
  with no payment → mark `abandoned`). Otherwise pending rows pile up and skew
  your reconciliation in #2.

---

## 5. Amount / currency tampering

**What happens:** the order is created client-initiated. A malicious user could
try to pay a different amount than you intended. You should confirm the captured
amount is what you expected before granting value.

**Handle it:** in `OnPaymentCaptured`, compare `e.Amount` (paise, from Razorpay)
against the amount you stored in the pending row at create time. If they don't
match, **do not fulfil** — flag for review:
```go
if e.Amount != expectedPaise {
    log.Printf("AMOUNT MISMATCH order=%s got=%d want=%d", e.OrderID, e.Amount, expectedPaise)
    return nil // don't grant value
}
```
> The signature check (`/verify`, webhook HMAC) proves the message is genuinely
> from Razorpay — it does **not** prove the amount is what *you* wanted. That's on you.

---

## 6. Refunds, disputes & chargebacks (NOT handled by the template)

**What happens:** you refund a payment, or a customer raises a dispute. Razorpay
sends `refund.processed`, `refund.created`, `payment.dispute.*` events. This
template's webhook switch **ignores them** (they fall through to the `default`
no-op in `razorpay/webhook.go`).

**Handle it:** if your use case involves refunds/disputes, you must:
- add the event names to the `switch` in `HandleWebhook`,
- add corresponding `Hooks` methods,
- reverse the value you granted (revoke access, debit wallet) idempotently.

---

## 7. Subscription lifecycle nasties

The recurring world has more failure states than one-time:

| Event | Meaning | What to do |
|---|---|---|
| `subscription.halted` | renewal payments kept failing | revoke access, prompt user to update card (mapped to `OnSubscriptionPaused` here) |
| `subscription.pending` | a renewal failed, retrying | grace period — usually keep access for now |
| `subscription.cancelled` | ended | revoke at period end vs immediately (you chose via `cancel_at_cycle_end`) |
| `subscription.completed` | all cycles done (`total_count` reached) | stop access at period end |
| `subscription.charged` out of order | renewal event may arrive before `activated` | don't assume ordering — upsert, don't require a prior row |

**Handle it:** treat `OnSubscriptionCharged` as "extend access to the new period"
and make it work even if it's the first event you see for that sub.

---

## 8. Out-of-order / interleaved webhooks

**What happens:** webhooks are **not** guaranteed in order. `subscription.charged`
can land before `subscription.activated`; a retry of an old event can arrive
after a newer one.

**Handle it:** make each hook independent and upsert-based. Don't write code that
assumes "activated always runs before charged". Use the event data itself, not
prior in-memory state.

---

## 9. Webhook secret missing / signature mismatch

**What happens:** if `RAZORPAY_WEBHOOK_SECRET` isn't set, `HandleWebhook` returns
an error and *nothing* gets fulfilled — silent revenue loss. A wrong secret means
every webhook 400s.

**Handle it:** set `RAZORPAY_WEBHOOK_SECRET`, and make sure the value matches
exactly what you configured in the Razorpay Dashboard → Settings → Webhooks. Test
with a Dashboard "send test webhook" before going live. A genuine signature
mismatch (`ErrInvalidSignature`) is correctly rejected as `400` — that's tamper
protection, not a bug.

---

## 10. Hook failures & retries

**What happens:** your DB is briefly down when a webhook arrives. If you swallow
the error and return 200, the event is **lost** — Razorpay won't resend.

**Handle it:** return the error from the hook. The transport responds 500, and
Razorpay retries later. That's why hooks must be idempotent (#1) — retries replay
events you may have partially processed.

---

## Priority order (if you're short on time)

1. **Idempotency** (#1) — or you'll double-charge. Do this first.
2. **Amount verification** (#5) — or you leak revenue.
3. **Reconciliation/sweep** (#2, #4) — or users pay and get nothing.
4. **Payment failed + subscription halted** (#3, #7) — basic UX correctness.
5. **Refunds/disputes** (#6) — only if your business does refunds.

Everything else is polish once these five are solid.
</content>
