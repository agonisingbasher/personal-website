package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net/mail"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"setlist/api/internal/models"
	"setlist/api/internal/store"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrInvalidToken       = errors.New("invalid or expired token")
	ErrRateLimited        = errors.New("authentication rate limit reached")
	ErrUnavailable        = errors.New("authentication service unavailable")
	ErrInvalidInput       = errors.New("invalid authentication input")
)

type Service struct {
	Store      *store.Store
	Mailer     Mailer
	WebBaseURL string
	dummyOnce  sync.Once
	dummyHash  string
}

func New(st *store.Store, mailer Mailer, webBaseURL string) *Service {
	return &Service{Store: st, Mailer: mailer, WebBaseURL: strings.TrimRight(webBaseURL, "/")}
}

func NormalizeEmail(value string) (string, error) {
	value = strings.TrimSpace(value)
	if len(value) == 0 || len(value) > 254 || strings.ContainsAny(value, "\r\n") {
		return "", fmt.Errorf("invalid email")
	}
	parsed, err := mail.ParseAddress(value)
	if err != nil || parsed.Address != value || !strings.Contains(parsed.Address, "@") {
		return "", fmt.Errorf("invalid email")
	}
	return strings.ToLower(value), nil
}

func (s *Service) Register(ctx context.Context, name, email string) error {
	if s.Mailer == nil || s.WebBaseURL == "" {
		return ErrUnavailable
	}
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) < 1 || utf8.RuneCountInString(name) > 120 {
		return ErrInvalidInput
	}
	normalized, err := NormalizeEmail(email)
	if err != nil {
		return ErrInvalidInput
	}
	allowed, err := s.Store.ConsumeAuthRateLimit(ctx, "register", normalized, 3, 24*time.Hour)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrRateLimited
	}
	token, err := randomToken()
	if err != nil {
		return err
	}
	send, err := s.Store.RegisterUser(ctx, name, strings.TrimSpace(email), normalized, tokenHash(token))
	if err != nil {
		return err
	}
	if send {
		s.sendAsync(func(c context.Context) error {
			return s.Mailer.SendVerification(c, normalized, s.WebBaseURL+"/pt/verify-email?token="+token)
		})
	}
	return nil
}

func (s *Service) VerifyEmail(ctx context.Context, token, password string) error {
	if token == "" || len(token) > 128 {
		return ErrInvalidToken
	}
	if err := ValidatePassword(password); err != nil {
		return ErrInvalidInput
	}
	passwordHash, err := HashPassword(password)
	if err != nil {
		return err
	}
	return mapTokenError(s.Store.VerifyEmailToken(ctx, tokenHash(token), []byte(passwordHash)))
}

func (s *Service) Login(ctx context.Context, email, password, oldCookie string) (string, string, models.AuthSession, error) {
	normalized, err := NormalizeEmail(email)
	if err != nil || len(password) > 512 {
		return "", "", models.AuthSession{}, ErrInvalidCredentials
	}
	allowed, err := s.Store.ConsumeAuthRateLimit(ctx, "login", normalized, 10, 15*time.Minute)
	if err != nil {
		return "", "", models.AuthSession{}, err
	}
	if !allowed {
		return "", "", models.AuthSession{}, ErrRateLimited
	}
	u, lookupErr := s.Store.FindAuthUser(ctx, normalized)
	if lookupErr != nil && !errors.Is(lookupErr, store.ErrNotFound) {
		return "", "", models.AuthSession{}, lookupErr
	}
	hash := s.dummyPasswordHash()
	if lookupErr == nil && u.PasswordHash != "" {
		hash = u.PasswordHash
	}
	valid := VerifyPassword(hash, password)
	if lookupErr != nil || !valid || u.Status != "active" || !u.EmailVerified {
		return "", "", models.AuthSession{}, ErrInvalidCredentials
	}
	newCookie, err := randomToken()
	if err != nil {
		return "", "", models.AuthSession{}, err
	}
	session, err := s.Store.AuthenticateSession(ctx, u.ID, tokenHash(oldCookie), tokenHash(newCookie))
	if err != nil {
		return "", "", models.AuthSession{}, err
	}
	return session.ID, newCookie, session, nil
}

func (s *Service) Logout(ctx context.Context, cookie string) error {
	if cookie == "" {
		return nil
	}
	return s.Store.RevokeSessionByToken(ctx, tokenHash(cookie))
}

func (s *Service) CurrentSession(ctx context.Context, cookie string) (models.AuthSession, error) {
	if cookie == "" {
		return models.AuthSession{}, store.ErrNotFound
	}
	return s.Store.AuthSessionByToken(ctx, tokenHash(cookie))
}

func (s *Service) Sessions(ctx context.Context, cookie string) (models.AuthSession, []models.SessionSummary, error) {
	current, err := s.CurrentSession(ctx, cookie)
	if err != nil || current.UserID == "" {
		return models.AuthSession{}, nil, store.ErrNotFound
	}
	rows, err := s.Store.ListSessions(ctx, current.UserID, current.ID)
	return current, rows, err
}

func (s *Service) RevokeSession(ctx context.Context, cookie, sessionID string) error {
	current, err := s.CurrentSession(ctx, cookie)
	if err != nil || current.UserID == "" {
		return store.ErrNotFound
	}
	return s.Store.RevokeUserSession(ctx, current.UserID, sessionID)
}

func (s *Service) UpdateProfile(ctx context.Context, cookie, name string) (models.AuthUser, error) {
	current, err := s.CurrentSession(ctx, cookie)
	if err != nil || current.UserID == "" {
		return models.AuthUser{}, store.ErrNotFound
	}
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) < 1 || utf8.RuneCountInString(name) > 120 {
		return models.AuthUser{}, ErrInvalidInput
	}
	return s.Store.UpdateProfile(ctx, current.UserID, name)
}

func (s *Service) RequestPasswordReset(ctx context.Context, email string) error {
	if s.Mailer == nil || s.WebBaseURL == "" {
		return ErrUnavailable
	}
	normalized, err := NormalizeEmail(email)
	if err != nil {
		// Use the same generic result for syntactically invalid and unknown addresses.
		return nil
	}
	allowed, err := s.Store.ConsumeAuthRateLimit(ctx, "password_reset", normalized, 3, time.Hour)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrRateLimited
	}
	token, err := randomToken()
	if err != nil {
		return err
	}
	address, exists, err := s.Store.CreatePasswordReset(ctx, normalized, tokenHash(token))
	if err != nil {
		return err
	}
	if exists {
		link := s.WebBaseURL + "/pt/reset-password?token=" + token
		s.sendAsync(func(c context.Context) error { return s.Mailer.SendPasswordReset(c, address, link) })
	}
	return nil
}

func (s *Service) ResetPassword(ctx context.Context, token, password string) error {
	if token == "" || len(token) > 128 {
		return ErrInvalidToken
	}
	if err := ValidatePassword(password); err != nil {
		return ErrInvalidInput
	}
	allowed, err := s.Store.ConsumeAuthRateLimit(ctx, "password_reset_token", token, 5, time.Hour)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrRateLimited
	}
	passwordHash, err := HashPassword(password)
	if err != nil {
		return err
	}
	return mapTokenError(s.Store.ResetPassword(ctx, tokenHash(token), []byte(passwordHash)))
}

func (s *Service) RequestEmailChange(ctx context.Context, cookie, newEmail string) error {
	if s.Mailer == nil || s.WebBaseURL == "" {
		return ErrUnavailable
	}
	current, err := s.CurrentSession(ctx, cookie)
	if err != nil || current.UserID == "" {
		return store.ErrNotFound
	}
	normalized, err := NormalizeEmail(newEmail)
	if err != nil {
		return ErrInvalidInput
	}
	allowed, err := s.Store.ConsumeAuthRateLimit(ctx, "email_change", normalized, 3, time.Hour)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrRateLimited
	}
	token, err := randomToken()
	if err != nil {
		return err
	}
	ok, err := s.Store.CreateEmailChange(ctx, current.UserID, normalized, tokenHash(token))
	if err != nil {
		return err
	}
	if ok {
		link := s.WebBaseURL + "/pt/confirm-email-change?token=" + token
		s.sendAsync(func(c context.Context) error { return s.Mailer.SendEmailChange(c, normalized, link) })
	}
	return nil
}

func (s *Service) ConfirmEmailChange(ctx context.Context, token string) error {
	if token == "" || len(token) > 128 {
		return ErrInvalidToken
	}
	return mapTokenError(s.Store.ConfirmEmailChange(ctx, tokenHash(token)))
}

func (s *Service) dummyPasswordHash() string {
	s.dummyOnce.Do(func() {
		s.dummyHash, _ = HashPassword("non-user-dummy-password-value")
	})
	return s.dummyHash
}

func (s *Service) sendAsync(send func(context.Context) error) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := send(ctx); err != nil {
			log.Printf("auth email delivery failed: %v", err)
		}
	}()
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func tokenHash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

func mapTokenError(err error) error {
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrInvalid) {
		return ErrInvalidToken
	}
	return err
}
