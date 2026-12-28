package config

import (
	"strings"
	"testing"
)

func TestSettings(t *testing.T) {
	for key, value := range map[string]string{
		"PORT": "8080", "DB_HOST": "db", "DB_PORT": "5432", "DB_NAME": "db", "DB_USER": "test", "DB_PASSWORD": "test", "DB_SSLMODE": "disable",
		"FLIBUSTA_URL": "http://catalog.example/", "TOR_PROXY": "socks5h://tor:9050", "STORAGE_PATH": "books", "TEMPLATES_PATH": "templates",
		"SESSION_SECRET": strings.Repeat("a", 64), "PUBLIC_URL": "http://localhost:8080/", "EMAIL_VERIFICATION": "false",
	} {
		t.Setenv(key, value)
	}
	c, err := Load()
	if err != nil || c.EmailVerification || c.PublicURL != "http://localhost:8080" {
		t.Fatal(err)
	}
	for key, value := range map[string]string{"SESSION_SECRET": "short", "PUBLIC_URL": "http://public.example", "FLIBUSTA_URL": "file:///tmp", "EMAIL_VERIFICATION": "maybe"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, value)
			if _, err := Load(); err == nil {
				t.Error("invalid setting accepted")
			}
		})
	}
}
