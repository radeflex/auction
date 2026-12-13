CREATE TABLE users (
 id BIGSERIAL PRIMARY KEY, login VARCHAR(30) NOT NULL, email VARCHAR(100) NOT NULL,
 password_hash TEXT NOT NULL, role TEXT NOT NULL DEFAULT 'USER' CHECK(role IN ('USER','ADMIN')),
 status TEXT NOT NULL DEFAULT 'ACTIVE' CHECK(status IN ('ACTIVE','BLOCKED')), created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX users_login_ci ON users(lower(login));
CREATE UNIQUE INDEX users_email_ci ON users(lower(email));
CREATE TABLE topics(id BIGSERIAL PRIMARY KEY,name VARCHAR(30) NOT NULL);
CREATE UNIQUE INDEX topics_name_ci ON topics(lower(name));
CREATE TABLE lots (
 id BIGSERIAL PRIMARY KEY,seller_id BIGINT NOT NULL REFERENCES users(id),topic_id BIGINT NOT NULL REFERENCES topics(id),
 title VARCHAR(30) NOT NULL,description VARCHAR(255) NOT NULL,
 status TEXT NOT NULL DEFAULT 'DRAFT' CHECK(status IN ('DRAFT','ON_AUCTION','SOLD','UNSOLD')),created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX lots_catalog ON lots(topic_id,status,id DESC);
CREATE TABLE photos (
 id BIGSERIAL PRIMARY KEY,lot_id BIGINT NOT NULL REFERENCES lots(id),object_key TEXT NOT NULL UNIQUE,
 content_type TEXT NOT NULL,is_main BOOLEAN NOT NULL DEFAULT false,position INT NOT NULL DEFAULT 0 CHECK(position>=0)
);
CREATE UNIQUE INDEX photos_one_main ON photos(lot_id) WHERE is_main;
CREATE TABLE auctions (
 id BIGSERIAL PRIMARY KEY,lot_id BIGINT NOT NULL REFERENCES lots(id),start_price BIGINT NOT NULL CHECK(start_price>0 AND start_price<=1000000000000),
 min_step BIGINT NOT NULL CHECK(min_step>0 AND min_step<=1000000000000),deposit_amount BIGINT NOT NULL CHECK(deposit_amount>0 AND deposit_amount<=1000000000000),
 starts_at TIMESTAMPTZ NOT NULL,ends_at TIMESTAMPTZ NOT NULL CHECK(ends_at>starts_at),
 status TEXT NOT NULL DEFAULT 'SCHEDULED' CHECK(status IN ('SCHEDULED','ACTIVE','FINISHED','NO_BIDS')),
 current_price BIGINT NOT NULL DEFAULT 0 CHECK(current_price>=0 AND current_price<=1000000000000),leader_id BIGINT REFERENCES users(id),created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX auctions_one_live ON auctions(lot_id) WHERE status IN ('SCHEDULED','ACTIVE');
CREATE INDEX auctions_due ON auctions(status,ends_at,starts_at);
CREATE TABLE topic_subscriptions(user_id BIGINT REFERENCES users(id),topic_id BIGINT REFERENCES topics(id),PRIMARY KEY(user_id,topic_id));
CREATE TABLE lot_subscriptions(user_id BIGINT REFERENCES users(id),lot_id BIGINT REFERENCES lots(id),PRIMARY KEY(user_id,lot_id));
CREATE TABLE participations(id BIGSERIAL PRIMARY KEY,user_id BIGINT NOT NULL REFERENCES users(id),auction_id BIGINT NOT NULL REFERENCES auctions(id),created_at TIMESTAMPTZ NOT NULL DEFAULT now(),UNIQUE(user_id,auction_id));
CREATE TABLE deposits (
 id BIGSERIAL PRIMARY KEY,participation_id BIGINT NOT NULL UNIQUE REFERENCES participations(id),amount BIGINT NOT NULL CHECK(amount>0),
 status TEXT NOT NULL DEFAULT 'PENDING' CHECK(status IN ('PENDING','PAID','REFUNDED','FORFEITED')),created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE autobids (
 id BIGSERIAL PRIMARY KEY,participation_id BIGINT NOT NULL UNIQUE REFERENCES participations(id),initial_amount BIGINT NOT NULL CHECK(initial_amount>0),
 max_amount BIGINT NOT NULL CHECK(max_amount>=initial_amount AND max_amount<=1000000000000),created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE bids (
 id BIGSERIAL PRIMARY KEY,auction_id BIGINT NOT NULL REFERENCES auctions(id),user_id BIGINT NOT NULL REFERENCES users(id),
 amount BIGINT NOT NULL CHECK(amount>0 AND amount<=1000000000000),method TEXT NOT NULL CHECK(method IN ('MANUAL','AUTO')),created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX bids_history ON bids(auction_id,id DESC);
CREATE TABLE deals (
 id BIGSERIAL PRIMARY KEY,auction_id BIGINT NOT NULL UNIQUE REFERENCES auctions(id),buyer_id BIGINT NOT NULL REFERENCES users(id),amount BIGINT NOT NULL CHECK(amount>0),
 status TEXT NOT NULL DEFAULT 'AWAITING_PAYMENT' CHECK(status IN ('AWAITING_PAYMENT','PAID','SHIPPED','RECEIVED','CLOSED','FORFEITED')),
 payment_due_at TIMESTAMPTZ NOT NULL,paid_at TIMESTAMPTZ,address VARCHAR(100),tracking_number VARCHAR(100),delivered_at TIMESTAMPTZ,review VARCHAR(255),created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX deals_due ON deals(payment_due_at) WHERE status='AWAITING_PAYMENT';
CREATE TABLE payments (
 id TEXT PRIMARY KEY,user_id BIGINT NOT NULL REFERENCES users(id),deposit_id BIGINT UNIQUE REFERENCES deposits(id),deal_id BIGINT UNIQUE REFERENCES deals(id),
 amount BIGINT NOT NULL CHECK(amount>0),status TEXT NOT NULL DEFAULT 'PENDING' CHECK(status IN ('PENDING','PAID','REFUNDED','FORFEITED')),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),CHECK((deposit_id IS NULL)<>(deal_id IS NULL))
);
CREATE TABLE payment_events(id TEXT PRIMARY KEY,payment_id TEXT NOT NULL REFERENCES payments(id),event_type TEXT NOT NULL,created_at TIMESTAMPTZ NOT NULL DEFAULT now());
CREATE TABLE outbox (
 id BIGSERIAL PRIMARY KEY,kind TEXT NOT NULL,payload JSONB NOT NULL,created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 delivered_at TIMESTAMPTZ,attempts INT NOT NULL DEFAULT 0,next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),last_error TEXT
);
CREATE INDEX outbox_pending ON outbox(next_attempt_at,id) WHERE delivered_at IS NULL;
CREATE TABLE notifications (
 id BIGSERIAL PRIMARY KEY,event_id BIGINT NOT NULL REFERENCES outbox(id),user_id BIGINT NOT NULL REFERENCES users(id),
 event_type TEXT NOT NULL,title TEXT NOT NULL,body TEXT NOT NULL,payload JSONB NOT NULL,read_at TIMESTAMPTZ,created_at TIMESTAMPTZ NOT NULL DEFAULT now(),UNIQUE(event_id,user_id)
);
CREATE INDEX notifications_inbox ON notifications(user_id,id DESC);
CREATE TABLE email_deliveries(notification_id BIGINT PRIMARY KEY REFERENCES notifications(id),sent_at TIMESTAMPTZ);
CREATE TABLE audit_log(id BIGSERIAL PRIMARY KEY,actor_id BIGINT REFERENCES users(id),action TEXT NOT NULL,entity_id TEXT NOT NULL,details JSONB NOT NULL DEFAULT '{}',created_at TIMESTAMPTZ NOT NULL DEFAULT now());

-- Historical bid and participation records are immutable, including direct SQL.
CREATE FUNCTION forbid_history_change() RETURNS TRIGGER LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'immutable auction history'; END $$;
CREATE TRIGGER bids_immutable BEFORE UPDATE OR DELETE ON bids FOR EACH ROW EXECUTE FUNCTION forbid_history_change();
CREATE TRIGGER participations_immutable BEFORE UPDATE OR DELETE ON participations FOR EACH ROW EXECUTE FUNCTION forbid_history_change();
CREATE TRIGGER autobids_immutable BEFORE UPDATE OR DELETE ON autobids FOR EACH ROW EXECUTE FUNCTION forbid_history_change();
CREATE TRIGGER audit_immutable BEFORE UPDATE OR DELETE ON audit_log FOR EACH ROW EXECUTE FUNCTION forbid_history_change();
