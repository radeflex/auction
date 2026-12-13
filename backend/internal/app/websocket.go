package app

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/gorilla/websocket"
)

func (a *App) auctionSocket(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var exists bool
	if err = a.DB.QueryRow(r.Context(), "SELECT EXISTS(SELECT 1 FROM auctions WHERE id=$1)", id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return &APIError{404, "auction not found"}
	}
	return a.socket(w, r, fmt.Sprintf("auction:%d", id), 0)
}
func (a *App) notificationSocket(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	return a.socket(w, r, fmt.Sprintf("user:%d", u.ID), u.ID)
}
func (a *App) socket(w http.ResponseWriter, r *http.Request, channel string, userID int64) error {
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	sub := a.Redis.Subscribe(ctx, channel)
	defer sub.Close()
	if _, err := sub.Receive(ctx); err != nil {
		return err
	}
	upgrader := websocket.Upgrader{HandshakeTimeout: 5 * time.Second, CheckOrigin: func(r *http.Request) bool { o := r.Header.Get("Origin"); return o == "" || a.allowedOrigin(o) }}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return nil
	}
	defer conn.Close()
	conn.SetReadLimit(1024)
	_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(60 * time.Second)) })
	go func() {
		defer cancel()
		for {
			if _, _, e := conn.ReadMessage(); e != nil {
				return
			}
		}
	}()
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if err = conn.WriteJSON(map[string]any{"type": "CONNECTED", "channel": channel, "server_time": time.Now().UTC(), "resync": "GET the auction or notifications REST resource; deduplicate events by event_id"}); err != nil {
		return nil
	}
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	messages := sub.Channel()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ping.C:
			if userID != 0 {
				if _, e := a.authenticate(r); e != nil {
					return nil
				}
			}
			if err = conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
				return nil
			}
		case msg, ok := <-messages:
			if !ok {
				return nil
			}
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err = conn.WriteMessage(websocket.TextMessage, []byte(msg.Payload)); err != nil {
				return nil
			}
		}
	}
}
