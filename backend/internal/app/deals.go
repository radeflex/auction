package app

import (
	"context"
	"net/http"
	"time"

	"auction/internal/domain"
	"github.com/jackc/pgx/v5"
)

type lockedDeal struct {
	ID, BuyerID, Amount int64
	Status              string
	Due                 time.Time
	Address             *string
	Auction             domain.Auction
}

func lockDeal(ctx context.Context, tx pgx.Tx, id int64) (lockedDeal, error) {
	d := lockedDeal{ID: id}
	var auctionID int64
	if err := tx.QueryRow(ctx, "SELECT auction_id FROM deals WHERE id=$1", id).Scan(&auctionID); err != nil {
		return d, err
	}
	var err error
	d.Auction, err = lockAuction(ctx, tx, auctionID)
	if err != nil {
		return d, err
	}
	err = tx.QueryRow(ctx, "SELECT buyer_id,amount,status,payment_due_at,address FROM deals WHERE id=$1 FOR UPDATE", id).Scan(&d.BuyerID, &d.Amount, &d.Status, &d.Due, &d.Address)
	return d, err
}
func (a *App) myDeals(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	limit, offset := page(r)
	rows, err := a.jsonRows(r.Context(), `SELECT to_jsonb(x) FROM (SELECT d.*,l.seller_id,l.title FROM deals d JOIN auctions a ON a.id=d.auction_id JOIN lots l ON l.id=a.lot_id WHERE d.buyer_id=$1 OR l.seller_id=$1 ORDER BY d.id DESC LIMIT $2 OFFSET $3) x`, u.ID, limit, offset)
	if err != nil {
		return err
	}
	jsonResponse(w, 200, rows)
	return nil
}
func (a *App) deal(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	rows, err := a.jsonRows(r.Context(), `SELECT to_jsonb(x) FROM (SELECT d.*,l.seller_id,l.title FROM deals d JOIN auctions a ON a.id=d.auction_id JOIN lots l ON l.id=a.lot_id WHERE d.id=$1 AND (d.buyer_id=$2 OR l.seller_id=$2 OR $3='ADMIN')) x`, id, u.ID, u.Role)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return pgx.ErrNoRows
	}
	jsonResponse(w, 200, rows[0])
	return nil
}
func (a *App) dealPayment(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var paymentID string
	err = a.tx(r.Context(), func(tx pgx.Tx) error {
		d, e := lockDeal(r.Context(), tx, id)
		if e != nil {
			return e
		}
		if d.BuyerID != u.ID {
			return forbidden()
		}
		now, e := dbTime(r.Context(), tx)
		if e != nil {
			return e
		}
		if d.Status != "AWAITING_PAYMENT" || !now.Before(d.Due) {
			return conflict("deal payment is not available")
		}
		paymentID = ID()
		if _, e = tx.Exec(r.Context(), "INSERT INTO payments(id,user_id,deal_id,amount) VALUES($1,$2,$3,$4) ON CONFLICT(deal_id) DO NOTHING", paymentID, u.ID, id, d.Amount); e != nil {
			return e
		}
		return tx.QueryRow(r.Context(), "SELECT id FROM payments WHERE deal_id=$1", id).Scan(&paymentID)
	})
	if err != nil {
		return err
	}
	payment, err := a.paymentLink(r.Context(), paymentID)
	if err != nil {
		return err
	}
	jsonResponse(w, 200, payment)
	return nil
}
func (a *App) address(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Address string `json:"address"`
	}
	if err = decode(w, r, &in); err != nil {
		return err
	}
	if !textValid(in.Address, 5, 100) {
		return bad("address: 5-100 characters")
	}
	err = a.tx(r.Context(), func(tx pgx.Tx) error {
		d, e := lockDeal(r.Context(), tx, id)
		if e != nil {
			return e
		}
		if d.BuyerID != u.ID {
			return forbidden()
		}
		if d.Status != "PAID" {
			return conflict("address can be set after payment and before shipping")
		}
		_, e = tx.Exec(r.Context(), "UPDATE deals SET address=$2 WHERE id=$1", id, in.Address)
		return e
	})
	if err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}
func (a *App) shipment(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Status         string `json:"status"`
		TrackingNumber string `json:"tracking_number"`
	}
	if err = decode(w, r, &in); err != nil {
		return err
	}
	if in.Status != "SHIPPED" && in.Status != "RECEIVED" || !textValid(in.TrackingNumber, 0, 100) {
		return bad("status must be SHIPPED or RECEIVED; tracking_number <=100 characters")
	}
	err = a.tx(r.Context(), func(tx pgx.Tx) error {
		d, e := lockDeal(r.Context(), tx, id)
		if e != nil {
			return e
		}
		if d.Auction.SellerID != u.ID {
			return forbidden()
		}
		if in.Status == "SHIPPED" && (d.Status != "PAID" || d.Address == nil) || in.Status == "RECEIVED" && d.Status != "SHIPPED" {
			return conflict("invalid shipment transition or missing delivery address")
		}
		if _, e = tx.Exec(r.Context(), "UPDATE deals SET status=$2,tracking_number=CASE WHEN $3='' THEN tracking_number ELSE $3 END,delivered_at=CASE WHEN $2='RECEIVED' THEN clock_timestamp() ELSE delivered_at END WHERE id=$1", id, in.Status, in.TrackingNumber); e != nil {
			return e
		}
		return emit(r.Context(), tx, "DEAL_"+in.Status, map[string]any{"auction_id": d.Auction.ID, "lot_id": d.Auction.LotID, "deal_id": id})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}
func (a *App) closeDeal(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Review string `json:"review"`
	}
	if err = decode(w, r, &in); err != nil {
		return err
	}
	if !textValid(in.Review, 0, 255) {
		return bad("review <=255 characters")
	}
	err = a.tx(r.Context(), func(tx pgx.Tx) error {
		d, e := lockDeal(r.Context(), tx, id)
		if e != nil {
			return e
		}
		if d.BuyerID != u.ID {
			return forbidden()
		}
		if d.Status == "CLOSED" {
			return nil
		}
		if d.Status != "RECEIVED" && d.Status != "SHIPPED" {
			return conflict("buyer can confirm receipt only after shipment")
		}
		if _, e = tx.Exec(r.Context(), "UPDATE deals SET status='CLOSED',review=$2,delivered_at=COALESCE(delivered_at,clock_timestamp()) WHERE id=$1", id, in.Review); e != nil {
			return e
		}
		return audit(r.Context(), tx, u.ID, "DEAL_CLOSED", id)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}
func (a *App) forfeit(ctx context.Context, tx pgx.Tx, dealID int64, auction domain.Auction) error {
	if _, err := tx.Exec(ctx, "UPDATE deals SET status='FORFEITED' WHERE id=$1 AND status='AWAITING_PAYMENT'", dealID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "UPDATE lots SET status='UNSOLD' WHERE id=$1", auction.LotID); err != nil {
		return err
	}
	var depositID int64
	if err := tx.QueryRow(ctx, `UPDATE deposits d SET status='FORFEITED' FROM participations p WHERE p.id=d.participation_id AND p.auction_id=$1 AND p.user_id=$2 AND d.status='PAID' RETURNING d.id`, auction.ID, *auction.LeaderID).Scan(&depositID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "UPDATE payments SET status='FORFEITED' WHERE deposit_id=$1", depositID); err != nil {
		return err
	}
	if err := emit(ctx, tx, "FORFEIT_DEPOSIT", map[string]any{"deposit_id": depositID, "seller_id": auction.SellerID}); err != nil {
		return err
	}
	return emit(ctx, tx, "DEAL_FORFEITED", map[string]any{"auction_id": auction.ID, "lot_id": auction.LotID, "deal_id": dealID})
}
