package services

import (
	"errors"
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	ErrUsername = errors.New("Имя пользователя должно содержать от 3 до 100 символов")
	ErrPassword = errors.New("Пароль должен содержать от 8 до 256 символов")
	ErrEmail    = errors.New("Введите корректный адрес почты")
)

func validateRegistration(username, email, password string) error {
	if n := utf8.RuneCountInString(username); !utf8.ValidString(username) || n < 3 || n > 100 || strings.IndexFunc(username, unicode.IsControl) >= 0 {
		return ErrUsername
	}
	if n := utf8.RuneCountInString(password); !utf8.ValidString(password) || n < 8 || n > 256 {
		return ErrPassword
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || addr.Name != "" || len(email) > 255 || strings.ContainsAny(email, "\r\n") {
		return ErrEmail
	}
	return nil
}
