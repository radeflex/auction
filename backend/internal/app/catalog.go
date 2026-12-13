package app

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"auction/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/minio/minio-go/v7"
)

func (a *App) topics(w http.ResponseWriter, r *http.Request) error {
	rows, err := a.jsonRows(r.Context(), "SELECT to_jsonb(t) FROM topics t ORDER BY name")
	if err != nil {
		return err
	}
	jsonResponse(w, 200, rows)
	return nil
}
func (a *App) createTopic(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	if u.Role != "ADMIN" {
		return forbidden()
	}
	var in struct {
		Name string `json:"name"`
	}
	if err = decode(w, r, &in); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if !textValid(in.Name, 1, 30) {
		return bad("name: 1-30 characters")
	}
	var id int64
	err = a.DB.QueryRow(r.Context(), "INSERT INTO topics(name) VALUES($1) RETURNING id", in.Name).Scan(&id)
	if err != nil {
		return err
	}
	jsonResponse(w, 201, map[string]any{"id": id, "name": in.Name})
	return nil
}

const lotProjection = `SELECT to_jsonb(x) FROM (SELECT l.*,COALESCE((SELECT jsonb_agg(jsonb_build_object('id',p.id,'url','/api/photos/'||p.id,'is_main',p.is_main,'position',p.position) ORDER BY p.position,p.id) FROM photos p WHERE p.lot_id=l.id),'[]'::jsonb) photos,(SELECT to_jsonb(a) FROM auctions a WHERE a.lot_id=l.id ORDER BY a.id DESC LIMIT 1) auction FROM lots l`

func (a *App) lots(w http.ResponseWriter, r *http.Request) error {
	limit, offset := page(r)
	var topic *int64
	if s := r.URL.Query().Get("topic"); s != "" {
		n, e := strconv.ParseInt(s, 10, 64)
		if e != nil || n <= 0 {
			return bad("invalid topic")
		}
		topic = &n
	}
	rows, err := a.jsonRows(r.Context(), lotProjection+` WHERE l.status<>'DRAFT' AND ($1::bigint IS NULL OR l.topic_id=$1) AND ($2='' OR l.title ILIKE '%'||$2||'%' OR l.description ILIKE '%'||$2||'%') ORDER BY l.id DESC LIMIT $3 OFFSET $4) x`, topic, r.URL.Query().Get("q"), limit, offset)
	if err != nil {
		return err
	}
	jsonResponse(w, 200, rows)
	return nil
}
func (a *App) myLots(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	limit, offset := page(r)
	rows, err := a.jsonRows(r.Context(), lotProjection+` WHERE l.seller_id=$1 ORDER BY l.id DESC LIMIT $2 OFFSET $3) x`, u.ID, limit, offset)
	if err != nil {
		return err
	}
	jsonResponse(w, 200, rows)
	return nil
}
func (a *App) lot(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var seller int64
	var status string
	if err = a.DB.QueryRow(r.Context(), "SELECT seller_id,status FROM lots WHERE id=$1", id).Scan(&seller, &status); err != nil {
		return err
	}
	if status == "DRAFT" {
		u, e := a.user(r)
		if e != nil {
			return pgx.ErrNoRows
		}
		if u.ID != seller && u.Role != "ADMIN" {
			return pgx.ErrNoRows
		}
	}
	rows, err := a.jsonRows(r.Context(), lotProjection+` WHERE l.id=$1) x`, id)
	if err != nil {
		return err
	}
	jsonResponse(w, 200, rows[0])
	return nil
}
func (a *App) createLot(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	var in struct {
		TopicID     int64  `json:"topic_id"`
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	if err = decode(w, r, &in); err != nil {
		return err
	}
	if !textValid(in.Title, 1, 30) || !textValid(in.Description, 1, 255) || in.TopicID <= 0 {
		return bad("title: 1-30; description: 1-255; topic_id required")
	}
	var id int64
	err = a.DB.QueryRow(r.Context(), "INSERT INTO lots(seller_id,topic_id,title,description) VALUES($1,$2,$3,$4) RETURNING id", u.ID, in.TopicID, in.Title, in.Description).Scan(&id)
	if err != nil {
		return err
	}
	jsonResponse(w, 201, map[string]any{"id": id, "status": "DRAFT"})
	return nil
}

// Every operation modifying a lot locks that lot first, including auction creation.
func editable(ctx context.Context, tx pgx.Tx, id, user int64) error {
	var seller int64
	var status string
	if err := tx.QueryRow(ctx, "SELECT seller_id,status FROM lots WHERE id=$1 FOR UPDATE", id).Scan(&seller, &status); err != nil {
		return err
	}
	if seller != user {
		return forbidden()
	}
	var scheduled bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM auctions WHERE lot_id=$1 AND status='SCHEDULED' AND starts_at>clock_timestamp())", id).Scan(&scheduled); err != nil {
		return err
	}
	if status != "DRAFT" && !scheduled {
		return conflict("lot can only be edited before auction start")
	}
	return nil
}
func (a *App) updateLot(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Title       *string `json:"title"`
		Description *string `json:"description"`
		TopicID     *int64  `json:"topic_id"`
	}
	if err = decode(w, r, &in); err != nil {
		return err
	}
	if in.Title != nil && !textValid(*in.Title, 1, 30) || in.Description != nil && !textValid(*in.Description, 1, 255) || in.TopicID != nil && *in.TopicID <= 0 {
		return bad("invalid lot values")
	}
	err = a.tx(r.Context(), func(tx pgx.Tx) error {
		if e := editable(r.Context(), tx, id, u.ID); e != nil {
			return e
		}
		_, e := tx.Exec(r.Context(), "UPDATE lots SET title=COALESCE($2,title),description=COALESCE($3,description),topic_id=COALESCE($4,topic_id) WHERE id=$1", id, in.Title, in.Description, in.TopicID)
		return e
	})
	if err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}
func (a *App) createAuction(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	lotID, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		StartPrice    int64     `json:"start_price"`
		MinStep       int64     `json:"min_step"`
		DepositAmount int64     `json:"deposit_amount"`
		StartsAt      time.Time `json:"starts_at"`
		EndsAt        time.Time `json:"ends_at"`
	}
	if err = decode(w, r, &in); err != nil {
		return err
	}
	if in.StartPrice <= 0 || in.MinStep <= 0 || in.DepositAmount <= 0 || in.StartPrice > domain.MaxMoney || in.MinStep > domain.MaxMoney || in.DepositAmount > domain.MaxMoney || !in.EndsAt.After(in.StartsAt) || in.StartsAt.Before(time.Now().Add(-30*time.Second)) || in.EndsAt.Sub(in.StartsAt) > 365*24*time.Hour {
		return bad("positive prices in kopecks, future start, end after start, duration <=365 days required")
	}
	var id int64
	err = a.tx(r.Context(), func(tx pgx.Tx) error {
		var seller int64
		var status string
		if e := tx.QueryRow(r.Context(), "SELECT seller_id,status FROM lots WHERE id=$1 FOR UPDATE", lotID).Scan(&seller, &status); e != nil {
			return e
		}
		if seller != u.ID {
			return forbidden()
		}
		if status != "DRAFT" && status != "UNSOLD" {
			return conflict("lot must be draft or unsold")
		}
		if e := tx.QueryRow(r.Context(), "INSERT INTO auctions(lot_id,start_price,min_step,deposit_amount,starts_at,ends_at) VALUES($1,$2,$3,$4,$5,$6) RETURNING id", lotID, in.StartPrice, in.MinStep, in.DepositAmount, in.StartsAt, in.EndsAt).Scan(&id); e != nil {
			return e
		}
		if _, e := tx.Exec(r.Context(), "UPDATE lots SET status='ON_AUCTION' WHERE id=$1", lotID); e != nil {
			return e
		}
		return emit(r.Context(), tx, "LOT_PUBLISHED", map[string]any{"lot_id": lotID, "auction_id": id})
	})
	if err != nil {
		return err
	}
	jsonResponse(w, 201, map[string]any{"id": id, "status": "SCHEDULED"})
	return nil
}
func (a *App) uploadPhoto(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	lotID, err := pathID(r, "id")
	if err != nil {
		return err
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
	if err = r.ParseMultipartForm(8 << 20); err != nil {
		return bad("multipart upload must be <=8 MiB")
	}
	defer r.MultipartForm.RemoveAll()
	f, header, err := r.FormFile("file")
	if err != nil {
		return bad("file required")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (8<<20)+1))
	if err != nil {
		return err
	}
	if len(data) == 0 || len(data) > 8<<20 {
		return bad("empty or oversized image")
	}
	contentType := http.DetectContentType(data)
	ext := ""
	switch contentType {
	case "image/jpeg":
		ext = ".jpg"
	case "image/png":
		ext = ".png"
	case "image/webp":
		ext = ".webp"
	default:
		return bad("only JPEG, PNG, WebP images are supported")
	}
	_ = header
	position := 0
	if p := r.FormValue("position"); p != "" {
		position, err = strconv.Atoi(p)
		if err != nil || position < 0 || position > 10000 {
			return bad("invalid photo position")
		}
	}
	main := r.FormValue("is_main") == "true"
	key := fmt.Sprintf("lots/%d/%s%s", lotID, ID(), ext)
	var photoID int64
	var old string
	if r.Method == "PUT" {
		photoID, err = pathID(r, "photoId")
		if err != nil {
			return err
		}
	}
	uploaded := false
	err = a.tx(r.Context(), func(tx pgx.Tx) error {
		if e := editable(r.Context(), tx, lotID, u.ID); e != nil {
			return e
		}
		if photoID != 0 {
			var wasMain bool
			if e := tx.QueryRow(r.Context(), "SELECT object_key,is_main FROM photos WHERE id=$1 AND lot_id=$2", photoID, lotID).Scan(&old, &wasMain); e != nil {
				return e
			}
			main = main || wasMain
		}
		if _, e := a.S3.PutObject(r.Context(), a.Cfg.MinioBucket, key, bytes.NewReader(data), int64(len(data)), minio.PutObjectOptions{ContentType: contentType}); e != nil {
			return e
		}
		uploaded = true
		var count int
		if e := tx.QueryRow(r.Context(), "SELECT count(*) FROM photos WHERE lot_id=$1", lotID).Scan(&count); e != nil {
			return e
		}
		main = main || count == 0
		if main {
			if _, e := tx.Exec(r.Context(), "UPDATE photos SET is_main=false WHERE lot_id=$1", lotID); e != nil {
				return e
			}
		}
		if photoID == 0 {
			if e := tx.QueryRow(r.Context(), "INSERT INTO photos(lot_id,object_key,content_type,is_main,position) VALUES($1,$2,$3,$4,$5) RETURNING id", lotID, key, contentType, main, position).Scan(&photoID); e != nil {
				return e
			}
		} else {
			if _, e := tx.Exec(r.Context(), "UPDATE photos SET object_key=$2,content_type=$3,is_main=$4,position=$5 WHERE id=$1", photoID, key, contentType, main, position); e != nil {
				return e
			}
		}
		if old != "" {
			return emit(r.Context(), tx, "DELETE_OBJECT", map[string]any{"key": old})
		}
		return nil
	})
	if err != nil {
		if uploaded {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = a.S3.RemoveObject(ctx, a.Cfg.MinioBucket, key, minio.RemoveObjectOptions{})
		}
		return err
	}
	jsonResponse(w, 201, map[string]any{"id": photoID, "url": fmt.Sprintf("/api/photos/%d", photoID), "is_main": main, "position": position})
	return nil
}
func (a *App) deletePhoto(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	lotID, err := pathID(r, "id")
	if err != nil {
		return err
	}
	photoID, err := pathID(r, "photoId")
	if err != nil {
		return err
	}
	err = a.tx(r.Context(), func(tx pgx.Tx) error {
		if e := editable(r.Context(), tx, lotID, u.ID); e != nil {
			return e
		}
		var key string
		var main bool
		if e := tx.QueryRow(r.Context(), "DELETE FROM photos WHERE id=$1 AND lot_id=$2 RETURNING object_key,is_main", photoID, lotID).Scan(&key, &main); e != nil {
			return e
		}
		if main {
			if _, e := tx.Exec(r.Context(), "UPDATE photos SET is_main=true WHERE id=(SELECT id FROM photos WHERE lot_id=$1 ORDER BY position,id LIMIT 1)", lotID); e != nil {
				return e
			}
		}
		return emit(r.Context(), tx, "DELETE_OBJECT", map[string]any{"key": key})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}
func (a *App) photo(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var key, typ, status string
	var seller int64
	if err = a.DB.QueryRow(r.Context(), "SELECT p.object_key,p.content_type,l.status,l.seller_id FROM photos p JOIN lots l ON l.id=p.lot_id WHERE p.id=$1", id).Scan(&key, &typ, &status, &seller); err != nil {
		return err
	}
	if status == "DRAFT" {
		u, e := a.user(r)
		if e != nil || u.ID != seller && u.Role != "ADMIN" {
			return pgx.ErrNoRows
		}
	}
	obj, err := a.S3.GetObject(r.Context(), a.Cfg.MinioBucket, key, minio.GetObjectOptions{})
	if err != nil {
		return err
	}
	defer obj.Close()
	stat, err := obj.Stat()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", typ)
	w.Header().Set("Cache-Control", "private, max-age=300")
	http.ServeContent(w, r, key, stat.LastModified, obj)
	return nil
}
func (a *App) topicSubscription(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if r.Method == "DELETE" {
		_, err = a.DB.Exec(r.Context(), "DELETE FROM topic_subscriptions WHERE user_id=$1 AND topic_id=$2", u.ID, id)
	} else {
		_, err = a.DB.Exec(r.Context(), "INSERT INTO topic_subscriptions VALUES($1,$2) ON CONFLICT DO NOTHING", u.ID, id)
	}
	if err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}
func (a *App) lotSubscription(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	tag, err := a.DB.Exec(r.Context(), "INSERT INTO lot_subscriptions SELECT $1,id FROM lots WHERE id=$2 AND (status<>'DRAFT' OR seller_id=$1) ON CONFLICT DO NOTHING", u.ID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var exists bool
		if err = a.DB.QueryRow(r.Context(), "SELECT EXISTS(SELECT 1 FROM lot_subscriptions WHERE user_id=$1 AND lot_id=$2)", u.ID, id).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return pgx.ErrNoRows
		}
	}
	w.WriteHeader(204)
	return nil
}
func (a *App) subscriptions(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	topics, err := a.jsonRows(r.Context(), "SELECT to_jsonb(t) FROM topics t JOIN topic_subscriptions s ON s.topic_id=t.id WHERE s.user_id=$1 ORDER BY t.id", u.ID)
	if err != nil {
		return err
	}
	lots, err := a.jsonRows(r.Context(), "SELECT to_jsonb(l) FROM lots l JOIN lot_subscriptions s ON s.lot_id=l.id WHERE s.user_id=$1 ORDER BY l.id", u.ID)
	if err != nil {
		return err
	}
	jsonResponse(w, 200, map[string]any{"topics": topics, "lots": lots})
	return nil
}
func (a *App) notifications(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	limit, offset := page(r)
	rows, err := a.jsonRows(r.Context(), "SELECT to_jsonb(n) FROM notifications n WHERE user_id=$1 ORDER BY id DESC LIMIT $2 OFFSET $3", u.ID, limit, offset)
	if err != nil {
		return err
	}
	jsonResponse(w, 200, rows)
	return nil
}
func (a *App) readNotification(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	tag, err := a.DB.Exec(r.Context(), "UPDATE notifications SET read_at=COALESCE(read_at,now()) WHERE id=$1 AND user_id=$2", id, u.ID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	w.WriteHeader(204)
	return nil
}
