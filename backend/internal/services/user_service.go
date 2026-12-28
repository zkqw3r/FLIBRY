package services

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/alexedwards/argon2id"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/zkqw3r/FLIBRY/internal/db"
)

type VerificationSender interface {
	SendVerificationEmail(ctx context.Context, to, token string) error
}

type UserService struct {
	queries      *db.Queries
	emailService VerificationSender
}

func NewUserService(queries *db.Queries, emailService VerificationSender) *UserService {
	return &UserService{queries: queries, emailService: emailService}
}

func (s *UserService) RequiresVerification() bool { return s.emailService != nil }

var (
	ErrTaken        = errors.New("Имя пользователя или почта уже заняты")
	ErrCredentials  = errors.New("Неверное имя пользователя или пароль")
	ErrUnverified   = errors.New("Подтвердите почту. Для повторной отправки письма повторите регистрацию с теми же данными")
	ErrDelivery     = errors.New("Не удалось отправить письмо. Повторите регистрацию с теми же данными")
	ErrInvalidToken = errors.New("Ссылка недействительна или устарела. Для нового письма повторите регистрацию с теми же данными")
)

func tokenHash(token string) pgtype.Text {
	sum := sha256.Sum256([]byte(token))
	return pgtype.Text{String: hex.EncodeToString(sum[:]), Valid: true}
}

func (s *UserService) Register(ctx context.Context, username, email, password string) error {
	username = strings.TrimSpace(username)
	email = strings.TrimSpace(email)
	if err := validateRegistration(username, email, password); err != nil {
		return err
	}

	existing, err := s.queries.GetUserByUsername(ctx, username)
	var hash string
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		hash, err = argon2id.CreateHash(password, argon2id.DefaultParams)
		if err != nil {
			return err
		}
	case err != nil:
		return err
	default:
		// Only the owner of the pending registration can request a new link.
		if existing.IsVerified.Bool || existing.Email != email {
			return ErrTaken
		}
		match, err := argon2id.ComparePasswordAndHash(password, existing.PasswordHash)
		if err != nil {
			return err
		}
		if !match {
			return ErrTaken
		}
		hash = existing.PasswordHash
	}

	params := db.CreateUserParams{Username: username, Email: email, PasswordHash: hash,
		IsVerified: pgtype.Bool{Bool: !s.RequiresVerification(), Valid: true}}
	var token string
	if s.RequiresVerification() {
		var raw [32]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return err
		}
		token = hex.EncodeToString(raw[:])
		params.VerificationToken = tokenHash(token)
	}
	if _, err := s.queries.CreateUser(ctx, params); err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "23505") {
			return ErrTaken
		}
		return err
	}
	if s.RequiresVerification() {
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		if err := s.emailService.SendVerificationEmail(ctx, email, token); err != nil {
			return ErrDelivery
		}
	}
	return nil
}

func (s *UserService) Login(ctx context.Context, username, password string) (*db.User, error) {
	user, err := s.queries.GetUserByUsername(ctx, strings.TrimSpace(username))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrCredentials
	}
	if err != nil {
		return nil, err
	}
	match, err := argon2id.ComparePasswordAndHash(password, user.PasswordHash)
	if err != nil {
		return nil, err
	}
	if !match {
		return nil, ErrCredentials
	}
	if !user.IsVerified.Bool {
		return nil, ErrUnverified
	}
	return &user, nil
}

func (s *UserService) VerifyEmail(ctx context.Context, token string) error {
	if len(token) != 64 {
		return ErrInvalidToken
	}
	if _, err := hex.DecodeString(token); err != nil {
		return ErrInvalidToken
	}
	_, err := s.queries.VerifyUser(ctx, tokenHash(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInvalidToken
	}
	return err
}
