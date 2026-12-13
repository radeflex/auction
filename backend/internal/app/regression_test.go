//go:build integration

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"testing"
	"time"
)

func TestIntegrationDirectHTTPCookieSession(t *testing.T) {
	a := testApp(t)
	a.Cfg.AllowedOrigin = "http://localhost:5173"
	server := httptest.NewServer(a.Routes())
	defer server.Close()
	a.Cfg.PublicURL = server.URL
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar, Timeout: 5 * time.Second}
	send := func(method, path, origin, csrf string, body any) *http.Response {
		t.Helper()
		raw, _ := json.Marshal(body)
		req, e := http.NewRequest(method, server.URL+path, bytes.NewReader(raw))
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		resp, e := client.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		return resp
	}
	response := send(http.MethodPost, "/api/auth/register", a.Cfg.AllowedOrigin, "", map[string]any{"login": "directbuyer", "email": "direct@example.test", "password": "Test-password-123!"})
	var session struct {
		CSRF string `json:"csrf_token"`
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		t.Fatalf("registration: %d", response.StatusCode)
	}
	if err = json.NewDecoder(response.Body).Decode(&session); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if session.CSRF == "" {
		t.Fatal("missing CSRF token")
	}
	found := false
	for _, cookie := range response.Cookies() {
		if cookie.Name == "auction_session" {
			found = true
			if cookie.Secure || !cookie.HttpOnly {
				t.Fatal("HTTP development cookie flags are invalid")
			}
		}
	}
	if !found {
		t.Fatal("missing session cookie")
	}
	response = send(http.MethodPatch, "/api/users/me", server.URL, "", map[string]any{"email": "updated@example.test"})
	response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("missing CSRF: %d", response.StatusCode)
	}
	for _, origin := range []string{server.URL, a.Cfg.AllowedOrigin} {
		response = send(http.MethodPatch, "/api/users/me", origin, session.CSRF, map[string]any{"email": "updated@example.test"})
		response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("cookie session with origin %s: %d", origin, response.StatusCode)
		}
	}
}

func TestIntegrationScheduledAutobidRespectsInitialAmount(t *testing.T) {
	a := testApp(t)
	_, seller := registerTestUser(t, a, "seller")
	_, first := registerTestUser(t, a, "first")
	winnerID, winner := registerTestUser(t, a, "winner")
	id := makeAuction(t, a, seller, time.Minute)
	joinPaid(t, a, id, first)
	joinPaid(t, a, id, winner)
	path := fmt.Sprintf("/api/auctions/%d/autobid", id)
	request(t, a, "PUT", path, first, map[string]any{"initial_amount": 10000, "max_amount": 10000}, 201)
	request(t, a, "PUT", path, winner, map[string]any{"initial_amount": 50000, "max_amount": 100000}, 201)
	execSQL(t, a, "UPDATE auctions SET starts_at=clock_timestamp()-interval '1 second' WHERE id=$1", id)
	if _, err := a.lifecycleTick(context.Background()); err != nil {
		t.Fatal(err)
	}
	state := request(t, a, "GET", fmt.Sprintf("/api/auctions/%d", id), "", nil, 200)
	if state["current_price"] != float64(50000) || state["leader_id"] != float64(winnerID) {
		t.Fatalf("initial bid was ignored: %+v", state)
	}
}

func TestIntegrationLeaderAutobidRespectsNewInitialAmount(t *testing.T) {
	a := testApp(t)
	_, seller := registerTestUser(t, a, "seller")
	_, buyer := registerTestUser(t, a, "buyer")
	id := makeAuction(t, a, seller, -time.Second)
	joinPaid(t, a, id, buyer)
	request(t, a, "POST", fmt.Sprintf("/api/auctions/%d/bids", id), buyer, map[string]any{"amount": 10000}, 201)
	request(t, a, "PUT", fmt.Sprintf("/api/auctions/%d/autobid", id), buyer, map[string]any{"initial_amount": 20000, "max_amount": 30000}, 201)
	state := request(t, a, "GET", fmt.Sprintf("/api/auctions/%d", id), "", nil, 200)
	if state["current_price"] != float64(20000) {
		t.Fatalf("leader initial bid was ignored: %+v", state)
	}
}

func TestIntegrationEqualAutobidLimitsPreferEarlierSetting(t *testing.T) {
	a := testApp(t)
	_, seller := registerTestUser(t, a, "seller")
	firstID, first := registerTestUser(t, a, "first")
	_, second := registerTestUser(t, a, "second")
	id := makeAuction(t, a, seller, -time.Second)
	joinPaid(t, a, id, first)
	joinPaid(t, a, id, second)
	path := fmt.Sprintf("/api/auctions/%d/autobid", id)
	request(t, a, "PUT", path, first, map[string]any{"initial_amount": 10000, "max_amount": 20000}, 201)
	request(t, a, "PUT", path, second, map[string]any{"initial_amount": 11000, "max_amount": 20000}, 201)
	state := request(t, a, "GET", fmt.Sprintf("/api/auctions/%d", id), "", nil, 200)
	if state["leader_id"] != float64(firstID) || state["current_price"] != float64(20000) {
		t.Fatalf("earlier proxy lost an equal-limit contest: %+v", state)
	}
}
