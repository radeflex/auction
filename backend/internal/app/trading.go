package app

import (
	"context"
	"net/http"
	"time"

	"auction/internal/domain"
	"github.com/jackc/pgx/v5"
)

func lockAuction(ctx context.Context, tx pgx.Tx, id int64) (domain.Auction, error) {
	var a domain.Auction
	err := tx.QueryRow(ctx, `SELECT a.id,a.lot_id,l.seller_id,a.start_price,a.min_step,a.deposit_amount,a.starts_at,a.ends_at,a.status,a.current_price,a.leader_id FROM auctions a JOIN lots l ON l.id=a.lot_id WHERE a.id=$1 FOR UPDATE OF a`, id).Scan(&a.ID, &a.LotID, &a.SellerID, &a.StartPrice, &a.MinStep, &a.DepositAmount, &a.StartsAt, &a.EndsAt, &a.Status, &a.CurrentPrice, &a.LeaderID)
	return a, err
}
func dbTime(ctx context.Context, tx pgx.Tx) (time.Time, error) {
	var now time.Time
	err := tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now)
	return now, err
}
func (a *App) activate(ctx context.Context, tx pgx.Tx, auction *domain.Auction, now time.Time) error {
	if auction.Status != "SCHEDULED" || now.Before(auction.StartsAt) || !now.Before(auction.EndsAt) {
		return nil
	}
	if _, err := tx.Exec(ctx, "UPDATE auctions SET status='ACTIVE' WHERE id=$1", auction.ID); err != nil {
		return err
	}
	auction.Status = "ACTIVE"
	if err := emit(ctx, tx, "AUCTION_STARTED", map[string]any{"auction_id": auction.ID, "lot_id": auction.LotID, "ends_at": auction.EndsAt}); err != nil {
		return err
	}
	return a.settleAutos(ctx, tx, auction, now)
}
func (a *App) auction(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	limit, offset := page(r)
	rows, err := a.jsonRows(r.Context(), `SELECT to_jsonb(x) FROM (SELECT a.*,clock_timestamp() server_time,COALESCE((SELECT jsonb_agg(b ORDER BY b.id DESC) FROM (SELECT b.id,b.user_id,u.login,b.amount,b.method,b.created_at FROM bids b JOIN users u ON u.id=b.user_id WHERE b.auction_id=a.id ORDER BY b.id DESC LIMIT $2 OFFSET $3) b),'[]'::jsonb) bids FROM auctions a WHERE a.id=$1) x`, id, limit, offset)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return pgx.ErrNoRows
	}
	jsonResponse(w, 200, rows[0])
	return nil
}
func (a *App) participate(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var participationID, depositID int64
	var paymentID string
	err = a.tx(r.Context(), func(tx pgx.Tx) error {
		auction, e := lockAuction(r.Context(), tx, id)
		if e != nil {
			return e
		}
		if auction.SellerID == u.ID {
			return forbidden()
		}
		// Repeated registration returns the original payment and never creates another deposit.
		e = tx.QueryRow(r.Context(), `SELECT p.id,d.id,x.id FROM participations p JOIN deposits d ON d.participation_id=p.id JOIN payments x ON x.deposit_id=d.id WHERE p.auction_id=$1 AND p.user_id=$2`, id, u.ID).Scan(&participationID, &depositID, &paymentID)
		if e == nil {
			return nil
		}
		if e != pgx.ErrNoRows {
			return e
		}
		now, e := dbTime(r.Context(), tx)
		if e != nil {
			return e
		}
		if auction.Status != "SCHEDULED" && auction.Status != "ACTIVE" || !now.Before(auction.EndsAt) {
			return conflict("registration is closed")
		}
		if e = tx.QueryRow(r.Context(), "INSERT INTO participations(user_id,auction_id) VALUES($1,$2) RETURNING id", u.ID, id).Scan(&participationID); e != nil {
			return e
		}
		if e = tx.QueryRow(r.Context(), "INSERT INTO deposits(participation_id,amount) VALUES($1,$2) RETURNING id", participationID, auction.DepositAmount).Scan(&depositID); e != nil {
			return e
		}
		paymentID = ID()
		if _, e = tx.Exec(r.Context(), "INSERT INTO payments(id,user_id,deposit_id,amount) VALUES($1,$2,$3,$4)", paymentID, u.ID, depositID, auction.DepositAmount); e != nil {
			return e
		}
		if _, e = tx.Exec(r.Context(), "INSERT INTO lot_subscriptions VALUES($1,$2) ON CONFLICT DO NOTHING", u.ID, auction.LotID); e != nil {
			return e
		}
		return audit(r.Context(), tx, u.ID, "PARTICIPATE", participationID)
	})
	if err != nil {
		return err
	}
	payment, err := a.paymentLink(r.Context(), paymentID)
	if err != nil {
		return err
	}
	jsonResponse(w, 201, map[string]any{"participation_id": participationID, "deposit_id": depositID, "payment": payment})
	return nil
}
func canBid(ctx context.Context, tx pgx.Tx, auction, user int64) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `SELECT p.id FROM participations p JOIN deposits d ON d.participation_id=p.id JOIN users u ON u.id=p.user_id WHERE p.auction_id=$1 AND p.user_id=$2 AND d.status='PAID' AND u.status='ACTIVE'`, auction, user).Scan(&id)
	if err == pgx.ErrNoRows {
		return 0, &APIError{403, "paid deposit and participation required"}
	}
	return id, err
}
func (a *App) recordBid(ctx context.Context, tx pgx.Tx, auction *domain.Auction, user, amount int64, method string, now time.Time) error {
	if err := auction.ValidateBid(amount, now); err != nil {
		return conflict(err.Error())
	}
	var bidID int64
	if err := tx.QueryRow(ctx, "INSERT INTO bids(auction_id,user_id,amount,method) VALUES($1,$2,$3,$4) RETURNING id", auction.ID, user, amount, method).Scan(&bidID); err != nil {
		return err
	}
	extended := auction.Extend(now)
	auction.CurrentPrice = amount
	auction.LeaderID = &user
	if _, err := tx.Exec(ctx, "UPDATE auctions SET current_price=$2,leader_id=$3,ends_at=$4 WHERE id=$1", auction.ID, amount, user, auction.EndsAt); err != nil {
		return err
	}
	if err := emit(ctx, tx, "BID_PLACED", map[string]any{"auction_id": auction.ID, "lot_id": auction.LotID, "bid_id": bidID, "user_id": user, "amount": amount, "method": method, "ends_at": auction.EndsAt, "time": now}); err != nil {
		return err
	}
	if extended {
		return emit(ctx, tx, "END_TIME_EXTENDED", map[string]any{"auction_id": auction.ID, "lot_id": auction.LotID, "ends_at": auction.EndsAt})
	}
	return nil
}
func (a *App) settleAutos(ctx context.Context, tx pgx.Tx, auction *domain.Auction, now time.Time) error {
	rows, err := tx.Query(ctx, `SELECT p.user_id,b.max_amount,b.id,b.initial_amount FROM autobids b JOIN participations p ON p.id=b.participation_id JOIN deposits d ON d.participation_id=p.id JOIN users u ON u.id=p.user_id WHERE p.auction_id=$1 AND d.status='PAID' AND u.status='ACTIVE' ORDER BY b.id`, auction.ID)
	if err != nil {
		return err
	}
	var proxies []domain.Proxy
	var initials []int64
	for rows.Next() {
		var p domain.Proxy
		var initial int64
		if err = rows.Scan(&p.UserID, &p.Max, &p.Order, &initial); err != nil {
			rows.Close()
			return err
		}
		proxies = append(proxies, p)
		initials = append(initials, initial)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if auction.LeaderID == nil && len(proxies) > 0 {
		if err = a.recordBid(ctx, tx, auction, proxies[0].UserID, initials[0], "AUTO", now); err != nil {
			return err
		}
	}
	if auction.LeaderID != nil {
		found := false
		for i := range proxies {
			if proxies[i].UserID == *auction.LeaderID {
				found = true
				if proxies[i].Max < auction.CurrentPrice {
					proxies[i].Max = auction.CurrentPrice
				}
			}
		}
		if !found {
			proxies = append(proxies, domain.Proxy{UserID: *auction.LeaderID, Max: auction.CurrentPrice, Order: -1})
		}
	}
	if b := domain.ResolveProxy(*auction, proxies); b != nil {
		// A proxy configured before the start must still honor its explicit initial offer.
		for i, initial := range initials {
			if proxies[i].UserID == b.UserID && b.Amount < initial {
				b.Amount = initial
			}
		}
		return a.recordBid(ctx, tx, auction, b.UserID, b.Amount, "AUTO", now)
	}
	return nil
}
func (a *App) bid(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Amount int64 `json:"amount"`
	}
	if err = decode(w, r, &in); err != nil {
		return err
	}
	var result domain.Auction
	err = a.tx(r.Context(), func(tx pgx.Tx) error {
		auction, e := lockAuction(r.Context(), tx, id)
		if e != nil {
			return e
		}
		if _, e = canBid(r.Context(), tx, id, u.ID); e != nil {
			return e
		}
		now, e := dbTime(r.Context(), tx)
		if e != nil {
			return e
		}
		if e = a.activate(r.Context(), tx, &auction, now); e != nil {
			return e
		}
		if e = a.recordBid(r.Context(), tx, &auction, u.ID, in.Amount, "MANUAL", now); e != nil {
			return e
		}
		if e = a.settleAutos(r.Context(), tx, &auction, now); e != nil {
			return e
		}
		result = auction
		return audit(r.Context(), tx, u.ID, "BID", id)
	})
	if err != nil {
		return err
	}
	jsonResponse(w, 201, result)
	return nil
}
func (a *App) autobid(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		InitialAmount int64 `json:"initial_amount"`
		MaxAmount     int64 `json:"max_amount"`
	}
	if err = decode(w, r, &in); err != nil {
		return err
	}
	var autoID int64
	err = a.tx(r.Context(), func(tx pgx.Tx) error {
		auction, e := lockAuction(r.Context(), tx, id)
		if e != nil {
			return e
		}
		participation, e := canBid(r.Context(), tx, id, u.ID)
		if e != nil {
			return e
		}
		now, e := dbTime(r.Context(), tx)
		if e != nil {
			return e
		}
		if e = a.activate(r.Context(), tx, &auction, now); e != nil {
			return e
		}
		if auction.Status != "SCHEDULED" && auction.Status != "ACTIVE" || !now.Before(auction.EndsAt) {
			return conflict("auction closed")
		}
		if in.InitialAmount < auction.StartPrice || in.MaxAmount < in.InitialAmount || in.MaxAmount > domain.MaxMoney {
			return bad("start_price <= initial_amount <= max_amount <= 1000000000000 required")
		}
		if e = tx.QueryRow(r.Context(), "INSERT INTO autobids(participation_id,initial_amount,max_amount) VALUES($1,$2,$3) RETURNING id", participation, in.InitialAmount, in.MaxAmount).Scan(&autoID); e != nil {
			return e
		}
		if auction.Status == "ACTIVE" {
			if auction.LeaderID == nil || *auction.LeaderID != u.ID || in.InitialAmount >= auction.Minimum() {
				if e = a.recordBid(r.Context(), tx, &auction, u.ID, in.InitialAmount, "AUTO", now); e != nil {
					return e
				}
			}
			if e = a.settleAutos(r.Context(), tx, &auction, now); e != nil {
				return e
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	jsonResponse(w, 201, map[string]any{"id": autoID, "initial_amount": in.InitialAmount, "max_amount": in.MaxAmount})
	return nil
}
func (a *App) myAutobid(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	rows, err := a.jsonRows(r.Context(), "SELECT to_jsonb(b) FROM autobids b JOIN participations p ON p.id=b.participation_id WHERE p.auction_id=$1 AND p.user_id=$2", id, u.ID)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return pgx.ErrNoRows
	}
	jsonResponse(w, 200, rows[0])
	return nil
}
func (a *App) deposits(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	limit, offset := page(r)
	rows, err := a.jsonRows(r.Context(), `SELECT to_jsonb(x) FROM (SELECT d.*,p.auction_id,p.user_id FROM deposits d JOIN participations p ON p.id=d.participation_id WHERE (p.user_id=$1 OR $2='ADMIN') ORDER BY d.id DESC LIMIT $3 OFFSET $4) x`, u.ID, u.Role, limit, offset)
	if err != nil {
		return err
	}
	jsonResponse(w, 200, rows)
	return nil
}

func (a *App) finishAuction(ctx context.Context, tx pgx.Tx, auction domain.Auction, now time.Time) error {
	if now.Before(auction.EndsAt) || auction.Status != "SCHEDULED" && auction.Status != "ACTIVE" {
		return nil
	}
	status, lotStatus := "NO_BIDS", "UNSOLD"
	if auction.LeaderID != nil {
		status, lotStatus = "FINISHED", "SOLD"
		if _, err := tx.Exec(ctx, "INSERT INTO deals(auction_id,buyer_id,amount,payment_due_at) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING", auction.ID, *auction.LeaderID, auction.CurrentPrice, now.Add(a.Cfg.PaymentTTL)); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, "UPDATE auctions SET status=$2 WHERE id=$1", auction.ID, status); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "UPDATE lots SET status=$2 WHERE id=$1", auction.LotID, lotStatus); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT d.id FROM deposits d JOIN participations p ON p.id=d.participation_id WHERE p.auction_id=$1 AND d.status='PAID' AND ($2::bigint IS NULL OR p.user_id<>$2)`, auction.ID, auction.LeaderID)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err = emit(ctx, tx, "REFUND_DEPOSIT", map[string]any{"deposit_id": id}); err != nil {
			return err
		}
	}
	return emit(ctx, tx, "AUCTION_FINISHED", map[string]any{"auction_id": auction.ID, "lot_id": auction.LotID, "winner_id": auction.LeaderID, "amount": auction.CurrentPrice, "status": status})
}
