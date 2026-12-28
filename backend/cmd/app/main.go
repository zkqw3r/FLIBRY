package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
	"github.com/zkqw3r/FLIBRY/internal/cache"
	"github.com/zkqw3r/FLIBRY/internal/config"
	"github.com/zkqw3r/FLIBRY/internal/database"
	"github.com/zkqw3r/FLIBRY/internal/db"
	"github.com/zkqw3r/FLIBRY/internal/services"
	"github.com/zkqw3r/FLIBRY/internal/torclient"
)

type Handlers struct {
	pingDB      func(context.Context) error
	bookService *services.BookService
	userService *services.UserService
	queries     *db.Queries
}

func router(cfg *config.Config, h *Handlers) http.Handler {
	// Avoid logging search terms and verification tokens from query strings.
	r := gin.New()
	r.Use(gin.Recovery())
	if err := r.SetTrustedProxies(nil); err != nil {
		panic(err)
	}
	tpl := cfg.TemplatesPath
	root := filepath.Dir(filepath.Clean(tpl))
	names := []string{"index.html", "library.html", "reader.html", "login.html", "register.html",
		"partials/book_card.html", "profile.html", "401.html", "verify.html"}
	for i, name := range names {
		names[i] = filepath.Join(tpl, name)
	}
	r.LoadHTMLFiles(names...)

	store := cookie.NewStore([]byte(cfg.SessionSecret))
	store.Options(sessions.Options{
		Path: "/", MaxAge: sessionLifetime, HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: strings.HasPrefix(cfg.PublicURL, "https://"),
	})
	r.GET("/healthz", gin.WrapF(readiness(h.pingDB)))
	r.Use(sessions.Sessions("flibusta_session", store))
	r.Static("/static", filepath.Join(root, "static"))
	r.StaticFile("/sw.js", filepath.Join(root, "sw.js"))
	r.StaticFile("/manifest.json", filepath.Join(root, "manifest.json"))

	r.GET("/login", func(c *gin.Context) {
		c.HTML(http.StatusOK, "login.html", gin.H{
			"registered": c.Query("registered") == "true",
			"verified":   c.Query("verified") == "true",
		})
	})
	r.GET("/register", func(c *gin.Context) { c.HTML(http.StatusOK, "register.html", nil) })
	r.GET("/verify", h.VerifyGET)
	limited := r.Group("/", limitAuth())
	limited.POST("/register", h.RegisterPOST)
	limited.POST("/login", h.LoginPOST)
	limited.POST("/verify", h.VerifyPOST)
	r.Use(checkPageAccount)
	r.POST("/logout", h.LogoutPOST)

	auth := r.Group("/", h.AuthRequired)
	auth.GET("/", h.Search)
	auth.GET("/search", h.Search)
	auth.GET("/cover/:flibustaID", h.GetCover)
	auth.GET("/cover-by-id/:id", h.GetCoverByID)
	auth.GET("/library", h.Library)
	auth.GET("/reader/:id", h.Reader)
	auth.GET("/profile", h.Profile)
	auth.GET("/download/:id", h.DownloadFile)
	auth.GET("/api/books/:id/epub", h.DownloadEpubAPI)
	auth.POST("/api/library/:id/toggle", h.ToggleLibrary)
	auth.POST("/api/library/:id/progress", h.SaveProgress)
	return protect(r)
}

func main() {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Fatal("Cannot parse .env")
	}
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	pool, err := database.Connect(cfg.DBHost, cfg.DBPort, cfg.DBUser, cfg.DBPassword, cfg.DBName, cfg.DBSSLMode)
	if err != nil {
		log.Fatal("Failed to connect to database: ", err)
	}
	defer pool.Close()
	queries := db.New(pool)
	redisCache, err := cache.NewRedisCache(cfg.RedisHost, cfg.RedisPort)
	if err != nil {
		log.Printf("Redis unavailable, caching disabled: %v", err)
	} else {
		defer redisCache.Close()
	}
	torClient, err := torclient.NewTorClient(cfg.TorProxyURL)
	if err != nil {
		log.Fatal(err)
	}
	var emailService services.VerificationSender
	if cfg.EmailVerification {
		emailService, err = services.NewEmailService("credentials.json", cfg.PublicURL)
		if err != nil {
			log.Fatal("Email verification enabled but Gmail setup failed: ", err)
		}
	}
	h := &Handlers{
		pingDB:      pool.Ping,
		bookService: services.NewBookService(queries, torClient, cfg.TorFlibustaURL, cfg.StoragePath, redisCache),
		userService: services.NewUserService(queries, emailService),
		queries:     queries,
	}
	srv := &http.Server{
		Addr: ":" + cfg.ServerPort, Handler: router(cfg, h),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 7 * time.Minute, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 64 << 10,
	}
	quit, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
	<-quit.Done()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("Shutdown: %v", err)
		srv.Close()
	}
}
