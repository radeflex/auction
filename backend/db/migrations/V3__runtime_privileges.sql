-- The runtime role is created by the PostgreSQL container on a fresh volume.
-- Standalone/test databases can apply this migration without that optional role.
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM pg_roles WHERE rolname='auction_app') THEN
  GRANT USAGE ON SCHEMA public TO auction_app;
  GRANT SELECT,INSERT,UPDATE ON ALL TABLES IN SCHEMA public TO auction_app;
  GRANT DELETE ON photos,topic_subscriptions TO auction_app;
  GRANT USAGE,SELECT ON ALL SEQUENCES IN SCHEMA public TO auction_app;
 END IF;
END $$;
