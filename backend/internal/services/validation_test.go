package services

import "testing"

func TestRegistrationValidation(t *testing.T) {
	for _, tc := range []struct {
		name, email, password string
		want                  error
	}{
		{"Семён", "test@example.org", "пароль12", nil},
		{"Юя", "test@example.org", "12345678", ErrUsername},
		{"Мария", "test@example.org", "пароль", ErrPassword},
		{"Мария", "Name <test@example.org>", "12345678", ErrEmail},
		{"Мария", "test@example.org\r\nX: value", "12345678", ErrEmail},
		{"Мария", "invalid", "12345678", ErrEmail},
	} {
		if got := validateRegistration(tc.name, tc.email, tc.password); got != tc.want {
			t.Errorf("got %v, want %v", got, tc.want)
		}
	}
}
