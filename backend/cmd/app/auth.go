package main

import (
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/zkqw3r/FLIBRY/internal/services"
)

const sessionLifetime = 14 * 24 * 60 * 60

// Bound both the number of attempts per minute and concurrent Argon2 jobs.
func limitAuth() gin.HandlerFunc {
	slots := make(chan struct{}, 4)
	var mu sync.Mutex
	counts := make(map[string]int)
	reset := time.Now().Add(time.Minute)
	return func(c *gin.Context) {
		ip := c.ClientIP()
		mu.Lock()
		if time.Now().After(reset) {
			clear(counts)
			reset = time.Now().Add(time.Minute)
		}
		allowed := counts[ip] < 20 && (counts[ip] > 0 || len(counts) < 10000)
		if allowed {
			counts[ip]++
		}
		mu.Unlock()
		if allowed {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
				c.Next()
				return
			default:
			}
		}
		c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "Слишком много запросов. Повторите через минуту"})
	}
}

func checkPageAccount(c *gin.Context) {
	id, _ := sessions.Default(c).Get("user_id").(int32)
	if !staleAccount(c.Request, id) {
		c.Next()
		return
	}
	c.Abort()
	if wantsPage(c.Request) {
		c.Redirect(http.StatusSeeOther, "/")
		return
	}
	c.Header("HX-Redirect", "/")
	c.JSON(http.StatusConflict, gin.H{"error": "В другой вкладке сменился аккаунт. Обновите страницу."})
}

func (h *Handlers) AuthRequired(c *gin.Context) {
	session := sessions.Default(c)
	id, _ := session.Get("user_id").(int32)
	expires, _ := session.Get("expires").(int64)
	if id > 0 && expires > time.Now().Unix() {
		user, err := h.queries.GetUserByID(c.Request.Context(), id)
		if err == nil && user.IsVerified.Bool {
			c.Set("user_id", int(id))
			c.Set("user", user)
			c.Next()
			return
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			c.AbortWithStatus(http.StatusServiceUnavailable)
			return
		}
	}
	c.Abort()
	if c.GetHeader("HX-Request") == "true" {
		c.Header("HX-Redirect", "/login")
	}
	switch {
	case c.Request.URL.Path == "/":
		c.Redirect(http.StatusFound, "/login")
	case strings.HasPrefix(c.Request.URL.Path, "/api/"):
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Требуется вход"})
	default:
		c.HTML(http.StatusUnauthorized, "401.html", nil)
	}
}

func (h *Handlers) Profile(c *gin.Context) {
	c.HTML(http.StatusOK, "profile.html", gin.H{"User": c.MustGet("user")})
}

func authError(c *gin.Context, err error) {
	var code int
	message := "Ошибка сервера. Попробуйте позже"
	switch err {
	case services.ErrUsername, services.ErrEmail, services.ErrPassword:
		code = http.StatusBadRequest
	case services.ErrTaken:
		code = http.StatusConflict
	case services.ErrDelivery:
		code = http.StatusBadGateway
	case services.ErrCredentials, services.ErrUnverified:
		code = http.StatusUnauthorized
	default:
		code = http.StatusInternalServerError
	}
	if code != http.StatusInternalServerError {
		message = err.Error()
	}
	if wantsPage(c.Request) {
		page := "login.html"
		if c.Request.URL.Path == "/register" {
			page = "register.html"
		}
		c.HTML(code, page, gin.H{"error": message})
		return
	}
	c.JSON(code, gin.H{"error": message})
}

func (h *Handlers) RegisterPOST(c *gin.Context) {
	err := h.userService.Register(c.Request.Context(), c.PostForm("username"), c.PostForm("email"), c.PostForm("password"))
	if err != nil {
		authError(c, err)
		return
	}
	if wantsPage(c.Request) {
		if h.userService.RequiresVerification() {
			c.HTML(http.StatusOK, "register.html", gin.H{"sent": true})
		} else {
			c.Redirect(http.StatusSeeOther, "/login?registered=true")
		}
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "success", "verification_required": h.userService.RequiresVerification()})
}

func (h *Handlers) VerifyGET(c *gin.Context) {
	// Opening a link (for instance in a mail preview) must not consume it.
	c.HTML(http.StatusOK, "verify.html", gin.H{"token": c.Query("token")})
}

func (h *Handlers) VerifyPOST(c *gin.Context) {
	err := h.userService.VerifyEmail(c.Request.Context(), c.PostForm("token"))
	if errors.Is(err, services.ErrInvalidToken) {
		c.HTML(http.StatusBadRequest, "verify.html", gin.H{"error": err.Error()})
		return
	}
	if err != nil {
		c.String(http.StatusServiceUnavailable, "Не удалось подтвердить почту. Повторите позже.")
		return
	}
	c.Redirect(http.StatusSeeOther, "/login?verified=true")
}

func (h *Handlers) LoginPOST(c *gin.Context) {
	user, err := h.userService.Login(c.Request.Context(), c.PostForm("username"), c.PostForm("password"))
	if err != nil {
		authError(c, err)
		return
	}
	session := sessions.Default(c)
	session.Clear()
	session.Set("user_id", user.ID)
	session.Set("expires", time.Now().Unix()+sessionLifetime)
	if err := session.Save(); err != nil {
		authError(c, err)
		return
	}
	if wantsPage(c.Request) {
		c.Redirect(http.StatusSeeOther, "/")
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "success"})
}

func (h *Handlers) LogoutPOST(c *gin.Context) {
	session := sessions.Default(c)
	session.Clear()
	session.Options(sessions.Options{Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	if err := session.Save(); err != nil {
		authError(c, err)
		return
	}
	if wantsPage(c.Request) {
		c.Redirect(http.StatusSeeOther, "/login")
		return
	}
	c.Header("HX-Redirect", "/login")
	c.JSON(http.StatusOK, gin.H{"message": "success"})
}
