package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	Addr, DatabaseURL, RedisURL, RabbitURL               string
	MinioEndpoint, MinioAccess, MinioSecret, MinioBucket string
	MinioTLS                                             bool
	PublicURL, AllowedOrigin                             string
	CookieSecure                                         bool
	TrustProxy                                           bool
	SessionTTL, PaymentTTL                               time.Duration
	AdminLogin, AdminEmail, AdminPassword                string
	PaymentMode, PaymentURL, PaymentToken, WebhookSecret string
	SMTPHost, SMTPPort, SMTPFrom, SMTPUser, SMTPPassword string
}

func Env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
func Load() (Config, error) {
	c := Config{
		Addr: Env("HTTP_ADDR", ":8080"), DatabaseURL: os.Getenv("DATABASE_URL"),
		RedisURL: Env("REDIS_URL", "redis://localhost:6379/0"), RabbitURL: Env("RABBITMQ_URL", "amqp://auction:auction@localhost:5672/"),
		MinioEndpoint: Env("MINIO_ENDPOINT", "localhost:9000"), MinioAccess: Env("MINIO_ACCESS_KEY", "auctionminio"), MinioSecret: os.Getenv("MINIO_SECRET_KEY"), MinioBucket: Env("MINIO_BUCKET", "lots"),
		PublicURL: Env("PUBLIC_URL", "http://localhost:8080"), AllowedOrigin: Env("ALLOWED_ORIGIN", "http://localhost:8080"),
		AdminLogin: Env("ADMIN_LOGIN", "admin"), AdminEmail: Env("ADMIN_EMAIL", "admin@example.test"), AdminPassword: os.Getenv("ADMIN_PASSWORD"),
		PaymentMode: Env("PAYMENT_MODE", "mock"), PaymentURL: os.Getenv("PAYMENT_API_URL"), PaymentToken: os.Getenv("PAYMENT_API_TOKEN"), WebhookSecret: os.Getenv("PAYMENT_WEBHOOK_SECRET"),
		SMTPHost: os.Getenv("SMTP_HOST"), SMTPPort: Env("SMTP_PORT", "1025"), SMTPFrom: Env("SMTP_FROM", "auction@example.test"), SMTPUser: os.Getenv("SMTP_USER"), SMTPPassword: os.Getenv("SMTP_PASSWORD"),
		SessionTTL: 24 * time.Hour, PaymentTTL: 48 * time.Hour,
	}
	var err error
	if c.CookieSecure, err = strconv.ParseBool(Env("COOKIE_SECURE", "false")); err != nil {
		return c, fmt.Errorf("invalid COOKIE_SECURE: %w", err)
	}
	if c.TrustProxy, err = strconv.ParseBool(Env("TRUST_PROXY", "false")); err != nil {
		return c, fmt.Errorf("invalid TRUST_PROXY: %w", err)
	}
	if c.MinioTLS, err = strconv.ParseBool(Env("MINIO_TLS", "false")); err != nil {
		return c, fmt.Errorf("invalid MINIO_TLS: %w", err)
	}
	if c.DatabaseURL == "" {
		return c, fmt.Errorf("DATABASE_URL is required")
	}
	if len(c.WebhookSecret) < 32 {
		return c, fmt.Errorf("PAYMENT_WEBHOOK_SECRET must contain at least 32 characters")
	}
	if c.MinioSecret == "" {
		return c, fmt.Errorf("MINIO_SECRET_KEY is required")
	}
	if c.PaymentMode != "mock" && c.PaymentMode != "http" {
		return c, fmt.Errorf("PAYMENT_MODE must be mock or http")
	}
	if c.PaymentMode == "http" && (c.PaymentURL == "" || c.PaymentToken == "") {
		return c, fmt.Errorf("http payments require PAYMENT_API_URL and PAYMENT_API_TOKEN")
	}
	return c, nil
}
