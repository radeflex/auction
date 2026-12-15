-- V3 includes existing tables in public, which can include Flyway's own history.
DO $$
BEGIN
    IF current_schema() = 'public'
       AND to_regclass('public.flyway_schema_history') IS NOT NULL
       AND EXISTS (SELECT FROM pg_roles WHERE rolname = 'auction_app') THEN
        REVOKE ALL ON TABLE public.flyway_schema_history FROM auction_app;
    END IF;
END
$$;
