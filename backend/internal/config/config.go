package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	ServerPort        string
	DBHost            string
	DBPort            string
	DBUser            string
	DBPassword        string
	DBName            string
	DBSSLMode         string
	TorProxyURL       string
	TorFlibustaURL    string
	StoragePath       string
	SessionSecret     string
	TemplatesPath     string
	RedisHost         string
	RedisPort         string
	PublicURL         string
	EmailVerification bool
}

func Load() (*Config, error) {
	verify, err := strconv.ParseBool(os.Getenv("EMAIL_VERIFICATION"))
	if err != nil {
		return nil, errors.New("set EMAIL_VERIFICATION to true or false")
	}
	c := &Config{
		ServerPort:        os.Getenv("PORT"),
		DBHost:            os.Getenv("DB_HOST"),
		DBPort:            os.Getenv("DB_PORT"),
		DBUser:            os.Getenv("DB_USER"),
		DBPassword:        os.Getenv("DB_PASSWORD"),
		DBName:            os.Getenv("DB_NAME"),
		DBSSLMode:         os.Getenv("DB_SSLMODE"),
		TorProxyURL:       os.Getenv("TOR_PROXY"),
		TorFlibustaURL:    strings.TrimRight(os.Getenv("FLIBUSTA_URL"), "/"),
		StoragePath:       os.Getenv("STORAGE_PATH"),
		SessionSecret:     os.Getenv("SESSION_SECRET"),
		TemplatesPath:     os.Getenv("TEMPLATES_PATH"),
		RedisHost:         os.Getenv("REDIS_HOST"),
		RedisPort:         os.Getenv("REDIS_PORT"),
		PublicURL:         strings.TrimRight(os.Getenv("PUBLIC_URL"), "/"),
		EmailVerification: verify,
	}
	if c.RedisHost == "" {
		c.RedisHost = "redis"
	}
	if c.RedisPort == "" {
		c.RedisPort = "6379"
	}
	return c, c.Validate()
}

func (c *Config) Validate() error {
	for name, value := range map[string]string{
		"PORT": c.ServerPort, "DB_HOST": c.DBHost, "DB_PORT": c.DBPort, "DB_USER": c.DBUser,
		"DB_PASSWORD": c.DBPassword, "DB_NAME": c.DBName, "DB_SSLMODE": c.DBSSLMode,
		"TOR_PROXY": c.TorProxyURL, "STORAGE_PATH": c.StoragePath, "TEMPLATES_PATH": c.TemplatesPath,
	} {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("environment variable %s is not set", name)
		}
	}
	if len(strings.TrimSpace(c.SessionSecret)) < 32 || strings.HasSuffix(strings.TrimSpace(c.SessionSecret), "change_this_in_production") {
		return errors.New("SESSION_SECRET must be a new random key of at least 32 bytes")
	}
	for name, raw := range map[string]string{"PUBLIC_URL": c.PublicURL, "FLIBUSTA_URL": c.TorFlibustaURL} {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
			return fmt.Errorf("%s must be an HTTP(S) origin without path or credentials", name)
		}
		if name == "PUBLIC_URL" && u.Scheme != "https" && u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" && u.Hostname() != "::1" {
			return errors.New("PUBLIC_URL must use HTTPS outside localhost")
		}
	}
	return nil
}
