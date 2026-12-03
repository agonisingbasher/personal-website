package auth

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/smtp"
	"strings"
	"time"
)

type Mailer interface {
	SendVerification(context.Context, string, string) error
	SendPasswordReset(context.Context, string, string) error
	SendEmailChange(context.Context, string, string) error
}

type SMTPConfig struct {
	Host        string
	Port        string
	Username    string
	Password    string
	From        string
	RequireTLS  bool
	Timeout     time.Duration
}

type SMTPMailer struct{ Config SMTPConfig }

func (m SMTPMailer) SendVerification(ctx context.Context, to, link string) error {
	return m.send(ctx, to, "Confirme seu e-mail no SETLIST", "Para confirmar seu e-mail, abra este link:\n\n"+link+"\n\nSe você não criou uma conta, ignore esta mensagem.")
}

func (m SMTPMailer) SendPasswordReset(ctx context.Context, to, link string) error {
	return m.send(ctx, to, "Redefina sua senha do SETLIST", "Para redefinir sua senha, abra este link. Ele expira em uma hora:\n\n"+link+"\n\nSe você não solicitou a redefinição, ignore esta mensagem.")
}

func (m SMTPMailer) SendEmailChange(ctx context.Context, to, link string) error {
	return m.send(ctx, to, "Confirme seu novo e-mail no SETLIST", "Para confirmar seu novo e-mail, abra este link:\n\n"+link+"\n\nSe você não solicitou a alteração, ignore esta mensagem.")
}

func (m SMTPMailer) send(ctx context.Context, to, subject, body string) error {
	c := m.Config
	if c.Host == "" || c.From == "" {
		return fmt.Errorf("SMTP is not configured")
	}
	if c.Port == "" {
		c.Port = "587"
	}
	if c.Timeout <= 0 {
		c.Timeout = 8 * time.Second
	}
	if strings.ContainsAny(c.From, "\r\n") || strings.ContainsAny(to, "\r\n") || strings.ContainsAny(subject, "\r\n") {
		return fmt.Errorf("invalid mail header")
	}
	dialer := net.Dialer{Timeout: c.Timeout}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(c.Host, c.Port))
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(c.Timeout))
	client, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		return err
	}
	defer client.Close()
	if ok, _ := client.Extension("STARTTLS"); ok {
		if err = client.StartTLS(&tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12}); err != nil {
			return err
		}
	} else if c.RequireTLS {
		return fmt.Errorf("SMTP server does not support STARTTLS")
	}
	if c.Username != "" {
		if err = client.Auth(smtp.PlainAuth("", c.Username, c.Password, c.Host)); err != nil {
			return err
		}
	}
	if err = client.Mail(c.From); err != nil {
		return err
	}
	if err = client.Rcpt(to); err != nil {
		return err
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	message := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s\r\n", c.From, to, subject, body)
	if _, err = w.Write([]byte(message)); err != nil {
		_ = w.Close()
		return err
	}
	return w.Close()
}
