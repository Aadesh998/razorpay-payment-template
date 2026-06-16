package transport

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"

	"github.com/example/razorpay-template/razorpay"
)

type Handler struct {
	client *razorpay.Client
}

func NewHandler(client *razorpay.Client) *Handler {
	return &Handler{client: client}
}

// RegisterRoutes mounts the endpoints on a stdlib ServeMux:
//
//	POST /api/payments/order               -> create one-time order
//	POST /api/payments/link                -> create hosted payment link
//	POST /api/payments/verify              -> verify checkout signature
//	POST /api/subscriptions                -> create subscription
//	POST /api/subscriptions/cancel         -> cancel
//	POST /api/subscriptions/pause          -> pause
//	POST /api/subscriptions/resume         -> resume
//	POST /api/subscriptions/change-plan    -> upgrade/downgrade
//	GET  /api/subscriptions/{id}           -> fetch status
//	POST /api/webhooks/razorpay            -> webhook receiver
//	GET  /api/config                       -> public key id for the frontend
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/payments/order", h.createOrder)
	mux.HandleFunc("POST /api/payments/link", h.createPaymentLink)
	mux.HandleFunc("POST /api/payments/verify", h.verifyPayment)
	mux.HandleFunc("POST /api/subscriptions", h.createSubscription)
	mux.HandleFunc("POST /api/subscriptions/cancel", h.cancelSubscription)
	mux.HandleFunc("POST /api/subscriptions/pause", h.pauseSubscription)
	mux.HandleFunc("POST /api/subscriptions/resume", h.resumeSubscription)
	mux.HandleFunc("POST /api/subscriptions/change-plan", h.changePlan)
	mux.HandleFunc("GET /api/subscriptions/{id}", h.subscriptionStatus)
	mux.HandleFunc("POST /api/webhooks/razorpay", h.webhook)
	mux.HandleFunc("GET /api/config", h.config)
}

// --- one-time ---

func (h *Handler) createOrder(w http.ResponseWriter, r *http.Request) {
	var req razorpay.OrderRequest
	if !decode(w, r, &req) {
		return
	}
	order, err := h.client.CreateOrder(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	// The frontend needs the key id to open Checkout, so include it.
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"order":  order,
		"key_id": h.client.KeyID(),
	})
}

func (h *Handler) createPaymentLink(w http.ResponseWriter, r *http.Request) {
	var req razorpay.PaymentLinkRequest
	if !decode(w, r, &req) {
		return
	}
	link, err := h.client.CreatePaymentLink(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, link)
}

type verifyRequest struct {
	OrderID        string `json:"razorpay_order_id"`
	PaymentID      string `json:"razorpay_payment_id"`
	Signature      string `json:"razorpay_signature"`
	SubscriptionID string `json:"razorpay_subscription_id"`
}

func (h *Handler) verifyPayment(w http.ResponseWriter, r *http.Request) {
	var req verifyRequest
	if !decode(w, r, &req) {
		return
	}

	var err error
	if req.SubscriptionID != "" {
		err = h.client.VerifySubscriptionSignature(req.SubscriptionID, req.PaymentID, req.Signature)
	} else {
		err = h.client.VerifyPaymentSignature(req.OrderID, req.PaymentID, req.Signature)
	}

	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"verified": true})
}

// --- subscriptions ---

func (h *Handler) createSubscription(w http.ResponseWriter, r *http.Request) {
	var req razorpay.SubscriptionRequest
	if !decode(w, r, &req) {
		return
	}
	sub, err := h.client.CreateSubscription(r.Context(), req)
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, razorpay.ErrPlanNotResolved) {
			status = http.StatusBadRequest
		}
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"subscription": sub,
		"key_id":       h.client.KeyID(),
	})
}

type subActionRequest struct {
	SubscriptionID   string `json:"subscription_id"`
	CancelAtCycleEnd bool   `json:"cancel_at_cycle_end"`
	NewPlanID        string `json:"new_plan_id"`
	Interval         string `json:"interval"`
}

func (h *Handler) cancelSubscription(w http.ResponseWriter, r *http.Request) {
	var req subActionRequest
	if !decode(w, r, &req) {
		return
	}
	sub, err := h.client.CancelSubscription(req.SubscriptionID, req.CancelAtCycleEnd)
	respondSub(w, sub, err)
}

func (h *Handler) pauseSubscription(w http.ResponseWriter, r *http.Request) {
	var req subActionRequest
	if !decode(w, r, &req) {
		return
	}
	sub, err := h.client.PauseSubscription(req.SubscriptionID)
	respondSub(w, sub, err)
}

func (h *Handler) resumeSubscription(w http.ResponseWriter, r *http.Request) {
	var req subActionRequest
	if !decode(w, r, &req) {
		return
	}
	sub, err := h.client.ResumeSubscription(req.SubscriptionID)
	respondSub(w, sub, err)
}

func (h *Handler) changePlan(w http.ResponseWriter, r *http.Request) {
	var req subActionRequest
	if !decode(w, r, &req) {
		return
	}
	sub, err := h.client.ChangePlan(r.Context(), req.SubscriptionID, req.NewPlanID, razorpay.Interval(req.Interval))
	respondSub(w, sub, err)
}

func (h *Handler) subscriptionStatus(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sub, err := h.client.FetchSubscription(id)
	respondSub(w, sub, err)
}

// --- webhook ---

func (h *Handler) webhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	signature := r.Header.Get("X-Razorpay-Signature")

	if err := h.client.HandleWebhook(r.Context(), body, signature); err != nil {
		if errors.Is(err, razorpay.ErrInvalidSignature) {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		log.Printf("[razorpay webhook] handling failed: %v", err)
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (h *Handler) config(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"key_id": h.client.KeyID()})
}

// --- helpers ---

func decode(w http.ResponseWriter, r *http.Request, dst interface{}) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, errors.New("invalid JSON body"))
		return false
	}
	return true
}

func respondSub(w http.ResponseWriter, sub *razorpay.Subscription, err error) {
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, sub)
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
