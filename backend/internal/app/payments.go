package app

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type Payment struct {
	ID       string `json:"id"`
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	Status   string `json:"status"`
	URL      string `json:"payment_url"`
	Mode     string `json:"mode"`
}

func (a *App) providerRequest(ctx context.Context, path, key string, body any, result any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(a.Cfg.PaymentURL, "/")+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.Cfg.PaymentToken)
	req.Header.Set("Idempotency-Key", key)
	resp, err := a.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("payment provider returned %d", resp.StatusCode)
	}
	if result != nil {
		return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(result)
	}
	return nil
}
func (a *App) paymentLink(ctx context.Context, id string) (Payment, error) {
	p := Payment{ID: id, Currency: "RUB", Mode: a.Cfg.PaymentMode}
	if err := a.DB.QueryRow(ctx, "SELECT amount,status FROM payments WHERE id=$1", id).Scan(&p.Amount, &p.Status); err != nil {
		return p, err
	}
	if a.Cfg.PaymentMode == "mock" {
		p.URL = a.Cfg.PublicURL + "/api/dev/payments/" + id + "/confirm"
		return p, nil
	}
	if p.Status != "PENDING" {
		return p, nil
	}
	var result struct {
		URL string `json:"payment_url"`
	}
	err := a.providerRequest(ctx, "/payments", id, map[string]any{"payment_id": id, "amount": p.Amount, "currency": "RUB", "webhook_url": a.Cfg.PublicURL + "/api/payments/webhook"}, &result)
	if err != nil {
		return p, err
	}
	p.URL = result.URL
	return p, nil
}

type paymentEvent struct {
	ID        string `json:"event_id"`
	PaymentID string `json:"payment_id"`
	Type      string `json:"type"`
	Amount    int64  `json:"amount"`
	Currency  string `json:"currency"`
}

func (a *App) webhook(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return bad("invalid webhook body")
	}
	stamp := r.Header.Get("X-Payment-Timestamp")
	ts, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil || time.Since(time.Unix(ts, 0)).Abs() > 5*time.Minute {
		return &APIError{401, "webhook timestamp expired"}
	}
	mac := hmac.New(sha256.New, []byte(a.Cfg.WebhookSecret))
	_, _ = mac.Write([]byte(stamp + "."))
	_, _ = mac.Write(body)
	sig, err := hex.DecodeString(r.Header.Get("X-Payment-Signature"))
	if err != nil || !hmac.Equal(mac.Sum(nil), sig) {
		return &APIError{401, "invalid webhook signature"}
	}
	var event paymentEvent
	if err = json.Unmarshal(body, &event); err != nil {
		return bad("invalid payment event")
	}
	if err = a.applyPaymentEvent(r.Context(), event); err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}
func (a *App) mockConfirm(w http.ResponseWriter, r *http.Request) error {
	if a.Cfg.PaymentMode != "mock" {
		return pgx.ErrNoRows
	}
	u, err := a.user(r)
	if err != nil {
		return err
	}
	id := r.PathValue("id")
	var owner, amount int64
	if err = a.DB.QueryRow(r.Context(), "SELECT user_id,amount FROM payments WHERE id=$1", id).Scan(&owner, &amount); err != nil {
		return err
	}
	if owner != u.ID {
		return forbidden()
	}
	if err = a.applyPaymentEvent(r.Context(), paymentEvent{ID: "mock-paid-" + id, PaymentID: id, Type: "paid", Amount: amount, Currency: "RUB"}); err != nil {
		return err
	}
	jsonResponse(w, 200, map[string]string{"status": "confirmed", "mode": "mock"})
	return nil
}
func (a *App) applyPaymentEvent(ctx context.Context, event paymentEvent) error {
	if event.ID == "" || len(event.ID) > 200 || event.Currency != "RUB" || event.Type != "paid" && event.Type != "refunded" {
		return bad("invalid event_id, currency or type")
	}
	return a.tx(ctx, func(tx pgx.Tx) error {
		var depositID, dealID *int64
		var auctionID int64
		if err := tx.QueryRow(ctx, `SELECT x.deposit_id,x.deal_id,COALESCE(p.auction_id,d.auction_id) FROM payments x LEFT JOIN deposits z ON z.id=x.deposit_id LEFT JOIN participations p ON p.id=z.participation_id LEFT JOIN deals d ON d.id=x.deal_id WHERE x.id=$1`, event.PaymentID).Scan(&depositID, &dealID, &auctionID); err != nil {
			return err
		}
		auction, err := lockAuction(ctx, tx, auctionID)
		if err != nil {
			return err
		}
		var dealStatus string
		var due time.Time
		if dealID != nil {
			if err = tx.QueryRow(ctx, "SELECT status,payment_due_at FROM deals WHERE id=$1 FOR UPDATE", *dealID).Scan(&dealStatus, &due); err != nil {
				return err
			}
		}
		var amount int64
		var status string
		if err = tx.QueryRow(ctx, "SELECT amount,status FROM payments WHERE id=$1 FOR UPDATE", event.PaymentID).Scan(&amount, &status); err != nil {
			return err
		}
		if amount != event.Amount {
			return bad("payment amount mismatch")
		}
		var exists bool
		if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM payment_events WHERE id=$1)", event.ID).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return nil
		}
		if _, err = tx.Exec(ctx, "INSERT INTO payment_events(id,payment_id,event_type) VALUES($1,$2,$3)", event.ID, event.PaymentID, event.Type); err != nil {
			return err
		}
		if event.Type == "refunded" {
			// Refund callbacks acknowledge our durable refund command; unsolicited refunds are rejected.
			if status == "REFUNDED" {
				return nil
			}
			return conflict("refund has not been initiated by auction service")
		}
		if status != "PENDING" {
			return nil
		}
		if _, err = tx.Exec(ctx, "UPDATE payments SET status='PAID' WHERE id=$1", event.PaymentID); err != nil {
			return err
		}
		now, err := dbTime(ctx, tx)
		if err != nil {
			return err
		}
		if depositID != nil {
			if _, err = tx.Exec(ctx, "UPDATE deposits SET status='PAID' WHERE id=$1 AND status='PENDING'", *depositID); err != nil {
				return err
			}
			if !now.Before(auction.EndsAt) || auction.Status == "FINISHED" || auction.Status == "NO_BIDS" {
				if err = emit(ctx, tx, "REFUND_DEPOSIT", map[string]any{"deposit_id": *depositID}); err != nil {
					return err
				}
			}
		} else {
			if dealStatus != "AWAITING_PAYMENT" || !now.Before(due) {
				if dealStatus == "AWAITING_PAYMENT" {
					if err = a.forfeit(ctx, tx, *dealID, auction); err != nil {
						return err
					}
				}
				return emit(ctx, tx, "REFUND_PAYMENT", map[string]any{"payment_id": event.PaymentID})
			}
			if _, err = tx.Exec(ctx, "UPDATE deals SET status='PAID',paid_at=$2 WHERE id=$1", *dealID, now); err != nil {
				return err
			}
			var winnerDeposit int64
			if err = tx.QueryRow(ctx, `SELECT d.id FROM deposits d JOIN participations p ON p.id=d.participation_id WHERE p.auction_id=$1 AND p.user_id=$2`, auction.ID, *auction.LeaderID).Scan(&winnerDeposit); err != nil {
				return err
			}
			if err = emit(ctx, tx, "REFUND_DEPOSIT", map[string]any{"deposit_id": winnerDeposit}); err != nil {
				return err
			}
			if err = emit(ctx, tx, "DEAL_PAID", map[string]any{"auction_id": auction.ID, "lot_id": auction.LotID, "deal_id": *dealID}); err != nil {
				return err
			}
		}
		return audit(ctx, tx, nil, "PAYMENT_CONFIRMED", event.PaymentID)
	})
}
