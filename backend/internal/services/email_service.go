package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/gmail/v1"
	"google.golang.org/api/option"
)

type EmailService struct {
	gmailService *gmail.Service
	publicURL    string
}

func getToken() (*oauth2.Token, error) {
	tokFile := "token.json"
	file, err := os.Open(tokFile)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	tok := &oauth2.Token{}
	err = json.NewDecoder(file).Decode(tok)
	if err != nil {
		return nil, fmt.Errorf("unable to decode token: %w", err)
	}
	if tok.RefreshToken == "" && !tok.Valid() {
		return nil, fmt.Errorf("missing valid Gmail token")
	}
	return tok, nil
}

func NewEmailService(credentialsPath, publicURL string) (*EmailService, error) {
	b, err := os.ReadFile(credentialsPath)
	if err != nil {
		return nil, fmt.Errorf("unable to read credentials: %w", err)
	}

	config, err := google.ConfigFromJSON(b, gmail.GmailSendScope)
	if err != nil {
		return nil, fmt.Errorf("unable to parse credentials: %w", err)
	}

	token, err := getToken()
	if err != nil {
		return nil, fmt.Errorf("unable to get token config: %w", err)
	}

	srv, err := gmail.NewService(context.Background(), option.WithTokenSource(config.TokenSource(context.Background(), token)))
	if err != nil {
		return nil, fmt.Errorf("unable to create gmail service: %w", err)
	}

	return &EmailService{
		gmailService: srv, publicURL: publicURL,
	}, nil
}

func (s *EmailService) SendVerificationEmail(ctx context.Context, to, token string) error {
	verificationLink := fmt.Sprintf("%s/verify?token=%s", s.publicURL, token)
	subject := "Flibusta Registration Confirmation"
	body := fmt.Sprintf("Welcome!\n\nPlease follow the link to confirm your registration:\n%s\n", verificationLink)

	var message strings.Builder
	message.WriteString(fmt.Sprintf("To: %s\r\n", to))
	message.WriteString("Subject: " + subject + "\r\n")
	message.WriteString("MIME-Version: 1.0\r\n")
	message.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	message.WriteString("\r\n")
	message.WriteString(body)

	// Use URLEncoding without padding to comply with Google API requirements (avoids 400 Invalid Base64 error).
	raw := base64.URLEncoding.WithPadding(base64.NoPadding).EncodeToString([]byte(message.String()))

	gmailMessage := &gmail.Message{
		Raw: raw,
	}

	_, err := s.gmailService.Users.Messages.Send("me", gmailMessage).Context(ctx).Do()
	if err != nil {
		return fmt.Errorf("unable to send email: %w", err)
	}
	return nil
}
