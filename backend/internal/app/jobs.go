package app

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/smtp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/minio/minio-go/v7"
	amqp "github.com/rabbitmq/amqp091-go"
)

func (a *App) Prepare(ctx context.Context) error {
	exists, err := a.S3.BucketExists(ctx, a.Cfg.MinioBucket)
	if err != nil {
		return err
	}
	if !exists {
		if err = a.S3.MakeBucket(ctx, a.Cfg.MinioBucket, minio.MakeBucketOptions{}); err != nil {
			return err
		}
	}
	return a.BootstrapAdmin(ctx)
}
func (a *App) RunWorker(ctx context.Context) {
	go a.scheduler(ctx)
	for ctx.Err() == nil {
		if err := a.queueSession(ctx); err != nil {
			slog.Error("worker connection failed; retrying", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}
func (a *App) scheduler(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for i := 0; i < 100; i++ {
				worked, err := a.lifecycleTick(ctx)
				if err != nil {
					slog.Error("auction lifecycle failed", "error", err)
					break
				}
				if !worked {
					break
				}
			}
		}
	}
}

// SKIP LOCKED is the distributed claim; a second worker cannot close the same auction.
func (a *App) lifecycleTick(ctx context.Context) (bool, error) {
	worked := false
	err := a.tx(ctx, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `SELECT id FROM auctions WHERE (status='SCHEDULED' AND starts_at<=clock_timestamp()) OR (status='ACTIVE' AND ends_at<=clock_timestamp()) ORDER BY ends_at FOR UPDATE SKIP LOCKED LIMIT 1`).Scan(&id)
		if err != nil && err != pgx.ErrNoRows {
			return err
		}
		if err == nil {
			worked = true
			auction, e := lockAuction(ctx, tx, id)
			if e != nil {
				return e
			}
			now, e := dbTime(ctx, tx)
			if e != nil {
				return e
			}
			if !now.Before(auction.EndsAt) {
				return a.finishAuction(ctx, tx, auction, now)
			}
			return a.activate(ctx, tx, &auction, now)
		}
		// Claim auction before deal to preserve the same lock order as webhook and API.
		err = tx.QueryRow(ctx, `SELECT a.id FROM auctions a WHERE EXISTS(SELECT 1 FROM deals d WHERE d.auction_id=a.id AND d.status='AWAITING_PAYMENT' AND d.payment_due_at<=clock_timestamp()) ORDER BY a.id FOR UPDATE SKIP LOCKED LIMIT 1`).Scan(&id)
		if err == pgx.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		auction, e := lockAuction(ctx, tx, id)
		if e != nil {
			return e
		}
		var dealID int64
		if e = tx.QueryRow(ctx, "SELECT id FROM deals WHERE auction_id=$1 AND status='AWAITING_PAYMENT' AND payment_due_at<=clock_timestamp() FOR UPDATE", id).Scan(&dealID); e == pgx.ErrNoRows {
			return nil
		} else if e != nil {
			return e
		}
		worked = true
		return a.forfeit(ctx, tx, dealID, auction)
	})
	return worked, err
}

type queuedEvent struct {
	ID      int64           `json:"event_id"`
	Kind    string          `json:"kind"`
	Payload json.RawMessage `json:"payload"`
}

func (a *App) queueSession(ctx context.Context) error {
	conn, err := amqp.DialConfig(a.Cfg.RabbitURL, amqp.Config{Heartbeat: 10 * time.Second, Dial: amqp.DefaultDial(5 * time.Second)})
	if err != nil {
		return err
	}
	defer conn.Close()
	pub, err := conn.Channel()
	if err != nil {
		return err
	}
	defer pub.Close()
	consumer, err := conn.Channel()
	if err != nil {
		return err
	}
	defer consumer.Close()
	for _, ch := range []*amqp.Channel{pub, consumer} {
		if _, err = ch.QueueDeclare("auction.notifications", true, false, false, false, nil); err != nil {
			return err
		}
	}
	if err = pub.Confirm(false); err != nil {
		return err
	}
	if err = consumer.Qos(10, 0, false); err != nil {
		return err
	}
	msgs, err := consumer.Consume("auction.notifications", "", false, false, false, false, nil)
	if err != nil {
		return err
	}
	closed := conn.NotifyClose(make(chan *amqp.Error, 1))
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case e := <-closed:
			if e == nil {
				return fmt.Errorf("rabbit connection closed")
			}
			return e
		case msg, ok := <-msgs:
			if !ok {
				return fmt.Errorf("rabbit consumer closed")
			}
			var event queuedEvent
			if err = json.Unmarshal(msg.Body, &event); err != nil {
				_ = msg.Reject(false)
				continue
			}
			if err = a.consumeEvent(ctx, event); err != nil {
				slog.Error("notification delivery failed", "error", err)
				_ = msg.Nack(false, true)
				select {
				case <-ctx.Done():
					return nil
				case <-time.After(time.Second):
				}
			} else {
				_ = msg.Ack(false)
			}
		case <-ticker.C:
			for i := 0; i < 25; i++ {
				worked, e := a.deliverOutbox(ctx, pub)
				if e != nil {
					slog.Error("outbox delivery failed", "error", e)
					break
				}
				if !worked {
					break
				}
			}
		}
	}
}
func (a *App) deliverOutbox(ctx context.Context, pub *amqp.Channel) (bool, error) {
	worked := false
	var eventID int64
	err := a.tx(ctx, func(tx pgx.Tx) error {
		var event queuedEvent
		if err := tx.QueryRow(ctx, "SELECT id,kind,payload FROM outbox WHERE delivered_at IS NULL AND next_attempt_at<=clock_timestamp() ORDER BY id FOR UPDATE SKIP LOCKED LIMIT 1").Scan(&event.ID, &event.Kind, &event.Payload); err == pgx.ErrNoRows {
			return nil
		} else if err != nil {
			return err
		}
		worked = true
		eventID = event.ID
		var payload struct {
			AuctionID int64  `json:"auction_id"`
			DepositID int64  `json:"deposit_id"`
			PaymentID string `json:"payment_id"`
			SellerID  int64  `json:"seller_id"`
			Key       string `json:"key"`
		}
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		switch event.Kind {
		case "DELETE_OBJECT":
			if err := a.S3.RemoveObject(ctx, a.Cfg.MinioBucket, payload.Key, minio.RemoveObjectOptions{}); err != nil {
				return err
			}
		case "REFUND_DEPOSIT", "REFUND_PAYMENT", "FORFEIT_DEPOSIT":
			paymentID := payload.PaymentID
			if paymentID == "" {
				if err := tx.QueryRow(ctx, "SELECT id FROM payments WHERE deposit_id=$1", payload.DepositID).Scan(&paymentID); err != nil {
					return err
				}
			}
			var status string
			if err := tx.QueryRow(ctx, "SELECT status FROM payments WHERE id=$1 FOR UPDATE", paymentID).Scan(&status); err != nil {
				return err
			}
			if event.Kind == "FORFEIT_DEPOSIT" {
				if a.Cfg.PaymentMode == "http" {
					if err := a.providerRequest(ctx, "/payments/"+paymentID+"/forfeit", "forfeit-"+paymentID, map[string]any{"beneficiary_user_id": payload.SellerID}, nil); err != nil {
						return err
					}
				}
			} else if status == "PAID" {
				if a.Cfg.PaymentMode == "http" {
					if err := a.providerRequest(ctx, "/payments/"+paymentID+"/refund", "refund-"+paymentID, map[string]any{}, nil); err != nil {
						return err
					}
				}
				if _, err := tx.Exec(ctx, "UPDATE payments SET status='REFUNDED' WHERE id=$1", paymentID); err != nil {
					return err
				}
				if payload.DepositID != 0 {
					if _, err := tx.Exec(ctx, "UPDATE deposits SET status='REFUNDED' WHERE id=$1 AND status='PAID'", payload.DepositID); err != nil {
						return err
					}
				}
			}
		default:
			data, _ := json.Marshal(event)
			if payload.AuctionID != 0 {
				if err := a.Redis.Publish(ctx, fmt.Sprintf("auction:%d", payload.AuctionID), data).Err(); err != nil {
					return err
				}
				if err := a.Redis.Set(ctx, fmt.Sprintf("auction:last-event:%d", payload.AuctionID), data, 24*time.Hour).Err(); err != nil {
					return err
				}
			}
			confirm, err := pub.PublishWithDeferredConfirmWithContext(ctx, "", "auction.notifications", false, false, amqp.Publishing{DeliveryMode: amqp.Persistent, ContentType: "application/json", MessageId: fmt.Sprint(event.ID), Body: data})
			if err != nil {
				return err
			}
			confirmed, err := confirm.WaitContext(ctx)
			if err != nil {
				return err
			}
			if !confirmed {
				return fmt.Errorf("rabbit did not confirm event %d", event.ID)
			}
		}
		_, err := tx.Exec(ctx, "UPDATE outbox SET delivered_at=clock_timestamp(),last_error=NULL WHERE id=$1", event.ID)
		return err
	})
	if err != nil && eventID != 0 {
		_, recordErr := a.DB.Exec(ctx, "UPDATE outbox SET attempts=attempts+1,last_error=$2,next_attempt_at=clock_timestamp()+make_interval(secs=>LEAST(300,power(2,LEAST(attempts,8))::int)) WHERE id=$1", eventID, err.Error())
		if recordErr != nil {
			slog.Error("cannot record outbox retry", "error", recordErr)
		}
	}
	return worked, err
}
func (a *App) consumeEvent(ctx context.Context, event queuedEvent) error {
	var payload struct {
		LotID int64 `json:"lot_id"`
	}
	if err := json.Unmarshal(event.Payload, &payload); err != nil {
		return err
	}
	err := a.tx(ctx, func(tx pgx.Tx) error {
		query := `SELECT user_id FROM lot_subscriptions WHERE lot_id=$1 UNION SELECT seller_id FROM lots WHERE id=$1 UNION SELECT d.buyer_id FROM deals d JOIN auctions a ON a.id=d.auction_id WHERE a.lot_id=$1`
		if event.Kind == "LOT_PUBLISHED" {
			query = `SELECT s.user_id FROM topic_subscriptions s JOIN lots l ON l.topic_id=s.topic_id WHERE l.id=$1`
		}
		rows, err := tx.Query(ctx, query, payload.LotID)
		if err != nil {
			return err
		}
		var recipients []int64
		for rows.Next() {
			var id int64
			if err = rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			recipients = append(recipients, id)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for _, id := range recipients {
			if _, err = tx.Exec(ctx, "INSERT INTO notifications(event_id,user_id,event_type,title,body,payload) VALUES($1,$2,$3,$3,$4,$5) ON CONFLICT DO NOTHING", event.ID, id, event.Kind, string(event.Payload), event.Payload); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	rows, err := a.DB.Query(ctx, `SELECT n.id,n.user_id,u.email,n.title,n.body,ed.sent_at FROM notifications n JOIN users u ON u.id=n.user_id LEFT JOIN email_deliveries ed ON ed.notification_id=n.id WHERE n.event_id=$1`, event.ID)
	if err != nil {
		return err
	}
	type mailRow struct {
		ID, UserID         int64
		Email, Title, Body string
		Sent               *time.Time
	}
	var mails []mailRow
	for rows.Next() {
		var m mailRow
		if err = rows.Scan(&m.ID, &m.UserID, &m.Email, &m.Title, &m.Body, &m.Sent); err != nil {
			rows.Close()
			return err
		}
		mails = append(mails, m)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, m := range mails {
		data, _ := json.Marshal(map[string]any{"type": "NOTIFICATION_CREATED", "event_id": event.ID, "notification_id": m.ID, "title": m.Title})
		if err = a.Redis.Publish(ctx, fmt.Sprintf("user:%d", m.UserID), data).Err(); err != nil {
			return err
		}
		if m.Sent == nil && a.Cfg.SMTPHost != "" {
			if err = a.sendMail(ctx, m.Email, m.Title, m.Body, m.ID); err != nil {
				return err
			}
			if _, err = a.DB.Exec(ctx, "INSERT INTO email_deliveries(notification_id,sent_at) VALUES($1,clock_timestamp()) ON CONFLICT(notification_id) DO UPDATE SET sent_at=EXCLUDED.sent_at", m.ID); err != nil {
				return err
			}
		}
	}
	return nil
}
func (a *App) sendMail(ctx context.Context, to, subject, body string, id int64) error {
	address := net.JoinHostPort(a.Cfg.SMTPHost, a.Cfg.SMTPPort)
	conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", address)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	c, err := smtp.NewClient(conn, a.Cfg.SMTPHost)
	if err != nil {
		return err
	}
	defer c.Close()
	if ok, _ := c.Extension("STARTTLS"); ok {
		if err = c.StartTLS(&tls.Config{ServerName: a.Cfg.SMTPHost, MinVersion: tls.VersionTLS12}); err != nil {
			return err
		}
	} else if a.Cfg.SMTPUser != "" {
		return fmt.Errorf("SMTP authentication requires STARTTLS")
	}
	if a.Cfg.SMTPUser != "" {
		if err = c.Auth(smtp.PlainAuth("", a.Cfg.SMTPUser, a.Cfg.SMTPPassword, a.Cfg.SMTPHost)); err != nil {
			return err
		}
	}
	if err = c.Mail(a.Cfg.SMTPFrom); err != nil {
		return err
	}
	if err = c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nSubject: Auction: %s\r\nMessage-ID: <notification-%d@auction.local>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s\r\n", a.Cfg.SMTPFrom, to, subject, id, body)
	if err != nil {
		return err
	}
	if err = w.Close(); err != nil {
		return err
	}
	return c.Quit()
}
