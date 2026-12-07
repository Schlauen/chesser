// Package config loads settings from environment variables.
package config

import (
	"os"
	"strconv"
	"strings"
)

type Config struct {
	ListenAddr        string
	DatabaseURL       string
	BaseURL           string // public URL of the app, used in links sent by email
	StaticDir         string // built frontend; empty = API only
	CookieSecure      bool
	AllowRegistration bool // anyone may create a new club

	SMTPHost     string
	SMTPPort     int
	SMTPUser     string
	SMTPPassword string
	SMTPFrom     string

	WhatsAppToken         string
	WhatsAppPhoneNumberID string
	WhatsAppTemplate      string
	WhatsAppTemplateLang  string
	WhatsAppAPIVersion    string
	DefaultCountryCode    string
}

func Load() Config {
	return Config{
		ListenAddr:        env("LISTEN_ADDR", ":8080"),
		DatabaseURL:       env("DATABASE_URL", "postgres://chesser:chesser@localhost:5432/chesser?sslmode=disable"),
		BaseURL:           strings.TrimRight(env("BASE_URL", "http://localhost:5173"), "/"),
		StaticDir:         env("STATIC_DIR", ""),
		CookieSecure:      envBool("COOKIE_SECURE", false),
		AllowRegistration: envBool("ALLOW_CLUB_REGISTRATION", true),

		SMTPHost:     env("SMTP_HOST", ""),
		SMTPPort:     envInt("SMTP_PORT", 587),
		SMTPUser:     env("SMTP_USER", ""),
		SMTPPassword: env("SMTP_PASSWORD", ""),
		SMTPFrom:     env("SMTP_FROM", ""),

		WhatsAppToken:         env("WHATSAPP_TOKEN", ""),
		WhatsAppPhoneNumberID: env("WHATSAPP_PHONE_NUMBER_ID", ""),
		WhatsAppTemplate:      env("WHATSAPP_TEMPLATE", ""),
		WhatsAppTemplateLang:  env("WHATSAPP_TEMPLATE_LANG", "de"),
		WhatsAppAPIVersion:    env("WHATSAPP_API_VERSION", "v21.0"),
		DefaultCountryCode:    env("DEFAULT_COUNTRY_CODE", "41"),
	}
}

func env(k, def string) string {
	if v, ok := os.LookupEnv(k); ok && v != "" {
		return v
	}
	return def
}

func envBool(k string, def bool) bool {
	v, err := strconv.ParseBool(env(k, strconv.FormatBool(def)))
	if err != nil {
		return def
	}
	return v
}

func envInt(k string, def int) int {
	v, err := strconv.Atoi(env(k, strconv.Itoa(def)))
	if err != nil {
		return def
	}
	return v
}
