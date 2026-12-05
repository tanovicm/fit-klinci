package notify

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/smtp"
	"strings"
	"time"
)

// Sender delivers one message on one channel.
type Sender interface {
	Send(ctx context.Context, to, subject, body string) error
}

// SMTPConfig holds the email server settings (from env FK_SMTP_*).
type SMTPConfig struct {
	Host, Port string
	User, Pass string
	From       string // e.g. "Fit Klinci <info@fitklinci.rs>"
}

// SMTPSender sends email through an SMTP server. Port 465 uses TLS from the start,
// other ports (usually 587) upgrade with STARTTLS.
type SMTPSender struct {
	cfg SMTPConfig
}

// NewSMTPSender returns nil if the host or sender address is missing.
func NewSMTPSender(cfg SMTPConfig) *SMTPSender {
	if cfg.Host == "" || cfg.From == "" {
		return nil
	}
	if cfg.Port == "" {
		cfg.Port = "587"
	}
	return &SMTPSender{cfg: cfg}
}

// Send sends a plain-text UTF-8 email.
func (s *SMTPSender) Send(ctx context.Context, to, subject, body string) error {
	from := s.cfg.From
	addr := from
	if i := strings.LastIndex(from, "<"); i >= 0 {
		addr = strings.Trim(from[i:], "<> ")
	}
	var msg bytes.Buffer
	fmt.Fprintf(&msg, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\n", from, to,
		mime.QEncoding.Encode("utf-8", subject), time.Now().Format(time.RFC1123Z))
	msg.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n")
	msg.WriteString(strings.ReplaceAll(body, "\n", "\r\n"))

	hostPort := net.JoinHostPort(s.cfg.Host, s.cfg.Port)
	d := net.Dialer{Timeout: 20 * time.Second}
	var conn net.Conn
	var err error
	if s.cfg.Port == "465" {
		conn, err = tls.DialWithDialer(&d, "tcp", hostPort, &tls.Config{ServerName: s.cfg.Host})
	} else {
		conn, err = d.DialContext(ctx, "tcp", hostPort)
	}
	if err != nil {
		return err
	}
	conn.SetDeadline(time.Now().Add(time.Minute))
	c, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	if ok, _ := c.Extension("STARTTLS"); ok && s.cfg.Port != "465" {
		if err := c.StartTLS(&tls.Config{ServerName: s.cfg.Host}); err != nil {
			return err
		}
	}
	if s.cfg.User != "" {
		if err := c.Auth(smtp.PlainAuth("", s.cfg.User, s.cfg.Pass, s.cfg.Host)); err != nil {
			return err
		}
	}
	if err := c.Mail(addr); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg.Bytes()); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// InfobipConfig holds the SMS provider settings (from env FK_INFOBIP_* and FK_SMS_FROM).
type InfobipConfig struct {
	BaseURL string // your account's API address, e.g. https://xxxxx.api.infobip.com
	APIKey  string
	From    string // sender name, e.g. "FitKlinci"
}

// InfobipSender sends SMS through the Infobip HTTP API.
type InfobipSender struct {
	cfg    InfobipConfig
	client *http.Client
}

// NewInfobipSender returns nil if the address or API key is missing.
func NewInfobipSender(cfg InfobipConfig) *InfobipSender {
	if cfg.BaseURL == "" || cfg.APIKey == "" {
		return nil
	}
	if !strings.HasPrefix(cfg.BaseURL, "http") {
		cfg.BaseURL = "https://" + cfg.BaseURL
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	return &InfobipSender{cfg: cfg, client: &http.Client{Timeout: 20 * time.Second}}
}

// InternationalPhone turns a normalized Serbian phone ("641234567") into "381641234567".
func InternationalPhone(norm string) string { return "381" + norm }

// Send sends one SMS. to is a normalized phone number.
func (s *InfobipSender) Send(ctx context.Context, to, _, body string) error {
	type dest struct {
		To string `json:"to"`
	}
	type content struct {
		Text string `json:"text"`
	}
	type message struct {
		Sender       string  `json:"sender,omitempty"`
		Destinations []dest  `json:"destinations"`
		Content      content `json:"content"`
	}
	payload, err := json.Marshal(map[string][]message{"messages": {{
		Sender: s.cfg.From, Destinations: []dest{{To: InternationalPhone(to)}}, Content: content{Text: body},
	}}})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.BaseURL+"/sms/3/messages", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "App "+s.cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		return fmt.Errorf("infobip: %s: %s", resp.Status, b)
	}
	return nil
}

// errNotConfigured marks messages for a channel without a sender.
var errNotConfigured = errors.New("sender not configured")

// logOnly is used when a channel has no sender. The message text is not logged,
// because it can hold personal data or a login code.
func logOnly(channel, subject string) {
	slog.Warn("notification skipped: no "+channel+" sender configured", "subject", subject)
}
