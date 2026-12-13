package domain

import (
	"errors"
	"sort"
	"time"
)

// Monetary amounts are integer kopecks, never floating point.
const MaxMoney int64 = 1_000_000_000_000

type Auction struct {
	ID            int64     `json:"id"`
	LotID         int64     `json:"lot_id"`
	SellerID      int64     `json:"seller_id"`
	StartPrice    int64     `json:"start_price"`
	MinStep       int64     `json:"min_step"`
	DepositAmount int64     `json:"deposit_amount"`
	StartsAt      time.Time `json:"starts_at"`
	EndsAt        time.Time `json:"ends_at"`
	Status        string    `json:"status"`
	CurrentPrice  int64     `json:"current_price"`
	LeaderID      *int64    `json:"leader_id"`
}

func (a Auction) Minimum() int64 {
	if a.LeaderID == nil {
		return a.StartPrice
	}
	return a.CurrentPrice + a.MinStep
}
func (a Auction) ValidateBid(amount int64, now time.Time) error {
	if a.Status != "ACTIVE" || now.Before(a.StartsAt) || !now.Before(a.EndsAt) {
		return errors.New("auction is not active")
	}
	if amount < a.Minimum() || amount > MaxMoney {
		return errors.New("bid is below minimum or exceeds maximum")
	}
	return nil
}
func (a *Auction) Extend(now time.Time) bool {
	if a.EndsAt.Sub(now) > 0 && a.EndsAt.Sub(now) <= 2*time.Minute {
		a.EndsAt = a.EndsAt.Add(2 * time.Minute)
		return true
	}
	return false
}

type Proxy struct{ UserID, Max, Order int64 }
type ProxyBid struct{ UserID, Amount int64 }

// ResolveProxy compresses a proxy bidding contest into at most one final counterbid.
// An existing bid keeps an equal price. Unspent equal limits prefer earlier settings.
func ResolveProxy(a Auction, proxies []Proxy) *ProxyBid {
	if len(proxies) == 0 {
		return nil
	}
	ps := append([]Proxy(nil), proxies...)
	sort.SliceStable(ps, func(i, j int) bool {
		if ps[i].Max != ps[j].Max {
			return ps[i].Max > ps[j].Max
		}
		iHasEqualBid := a.LeaderID != nil && ps[i].UserID == *a.LeaderID && a.CurrentPrice == ps[i].Max
		jHasEqualBid := a.LeaderID != nil && ps[j].UserID == *a.LeaderID && a.CurrentPrice == ps[j].Max
		if iHasEqualBid != jHasEqualBid {
			return iHasEqualBid
		}
		return ps[i].Order < ps[j].Order
	})
	winner := ps[0]
	price := a.Minimum()
	if winner.Max < price {
		return nil
	}
	if len(ps) > 1 && ps[1].Max >= price {
		price = ps[1].Max + a.MinStep
		if price > winner.Max {
			price = winner.Max
		}
	}
	if a.LeaderID != nil && winner.UserID == *a.LeaderID && (len(ps) < 2 || ps[1].Max < a.Minimum()) {
		return nil
	}
	if price < a.Minimum() {
		return nil
	}
	return &ProxyBid{winner.UserID, price}
}
