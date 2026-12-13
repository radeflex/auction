package domain

import (
	"testing"
	"time"
)

func pointer(n int64) *int64 { return &n }
func TestBidBoundaries(t *testing.T) {
	now := time.Now()
	a := Auction{Status: "ACTIVE", StartPrice: 10000, MinStep: 500, StartsAt: now.Add(-time.Hour), EndsAt: now.Add(time.Hour)}
	if a.ValidateBid(9999, now) == nil {
		t.Fatal("accepted bid below start")
	}
	if err := a.ValidateBid(10000, now); err != nil {
		t.Fatal(err)
	}
	a.LeaderID = pointer(1)
	a.CurrentPrice = 10000
	if a.ValidateBid(10499, now) == nil {
		t.Fatal("accepted bid below step")
	}
	if err := a.ValidateBid(10500, now); err != nil {
		t.Fatal(err)
	}
	if a.ValidateBid(11000, a.EndsAt) == nil {
		t.Fatal("accepted bid at exact auction end")
	}
	if a.ValidateBid(MaxMoney+1, now) == nil {
		t.Fatal("accepted overflow amount")
	}
}
func TestExtensionRepeatsAtTwoMinuteBoundary(t *testing.T) {
	now := time.Now()
	a := Auction{EndsAt: now.Add(2 * time.Minute)}
	original := a.EndsAt
	if !a.Extend(now) || !a.EndsAt.Equal(original.Add(2*time.Minute)) {
		t.Fatal("boundary must add exactly two minutes to existing end")
	}
	if a.Extend(now) {
		t.Fatal("extended outside last two minutes")
	}
	if !a.Extend(now.Add(2 * time.Minute)) {
		t.Fatal("did not extend a second time")
	}
	if a.Extend(a.EndsAt) {
		t.Fatal("extended expired auction")
	}
}
func TestProxyBidding(t *testing.T) {
	tests := []struct {
		Name           string
		Leader, Price  int64
		Proxies        []Proxy
		Winner, Amount int64
	}{
		{"single counterbid", 1, 100, []Proxy{{2, 1000, 1}, {1, 100, -1}}, 2, 110},
		{"highest limit pays second plus step", 1, 100, []Proxy{{2, 1000, 1}, {3, 700, 2}, {1, 100, -1}}, 2, 710},
		{"equal limits earlier setting", 1, 100, []Proxy{{3, 700, 2}, {2, 700, 1}, {1, 100, -1}}, 2, 700},
		{"equal limits prefer earlier proxy over lower current bid", 3, 110, []Proxy{{3, 200, 2}, {2, 200, 1}}, 2, 200},
		{"current leader keeps equal limit", 2, 700, []Proxy{{3, 700, 1}, {2, 700, 2}}, 0, 0},
		{"leader counters challenger proxy", 2, 100, []Proxy{{2, 1000, 1}, {3, 700, 2}}, 2, 710},
		{"leader does not bid against itself", 2, 100, []Proxy{{2, 1000, 1}}, 0, 0},
		{"limit below next step", 1, 100, []Proxy{{2, 109, 1}, {1, 100, -1}}, 0, 0},
		{"winner never exceeds limit", 1, 100, []Proxy{{2, 705, 1}, {3, 700, 2}, {1, 100, -1}}, 2, 705},
	}
	for _, tt := range tests {
		t.Run(tt.Name, func(t *testing.T) {
			a := Auction{LeaderID: pointer(tt.Leader), CurrentPrice: tt.Price, MinStep: 10}
			b := ResolveProxy(a, tt.Proxies)
			if tt.Winner == 0 {
				if b != nil {
					t.Fatalf("unexpected bid %+v", b)
				}
				return
			}
			if b == nil || b.UserID != tt.Winner || b.Amount != tt.Amount {
				t.Fatalf("got %+v; want user %d amount %d", b, tt.Winner, tt.Amount)
			}
		})
	}
}
