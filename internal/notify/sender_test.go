package notify

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInfobipSender(t *testing.T) {
	var got struct {
		Messages []struct {
			Sender       string `json:"sender"`
			Destinations []struct {
				To string `json:"to"`
			} `json:"destinations"`
			Content struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"messages"`
	}
	var auth, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, path = r.Header.Get("Authorization"), r.URL.Path
		json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{"messages":[]}`))
	}))
	defer srv.Close()

	if NewInfobipSender(InfobipConfig{BaseURL: srv.URL}) != nil {
		t.Error("sender without API key should be nil")
	}
	s := NewInfobipSender(InfobipConfig{BaseURL: srv.URL + "/", APIKey: "k", From: "FitKlinci"})
	if err := s.Send(context.Background(), "641234567", "", "Zdravo čika"); err != nil {
		t.Fatal(err)
	}
	if auth != "App k" || path != "/sms/3/messages" || len(got.Messages) != 1 ||
		got.Messages[0].Destinations[0].To != "381641234567" || got.Messages[0].Content.Text != "Zdravo čika" ||
		got.Messages[0].Sender != "FitKlinci" {
		t.Errorf("request: %s %s %+v", auth, path, got)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusUnauthorized)
	}))
	defer bad.Close()
	if err := NewInfobipSender(InfobipConfig{BaseURL: bad.URL, APIKey: "k"}).Send(context.Background(), "641234567", "", "x"); err == nil {
		t.Error("expected an error for 401")
	}
}

// fakeSMTP accepts one message and returns what was sent after DATA.
func fakeSMTP(t *testing.T) (port string, data <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	out := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		r := bufio.NewReader(c)
		fmt.Fprint(c, "220 fake\r\n")
		var body strings.Builder
		inData := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if inData {
				if line == ".\r\n" {
					inData = false
					out <- body.String()
					fmt.Fprint(c, "250 ok\r\n")
					continue
				}
				body.WriteString(line)
				continue
			}
			switch cmd := strings.ToUpper(strings.TrimSpace(line)); {
			case strings.HasPrefix(cmd, "EHLO"):
				fmt.Fprint(c, "250-fake\r\n250 AUTH PLAIN\r\n")
			case strings.HasPrefix(cmd, "DATA"):
				inData = true
				fmt.Fprint(c, "354 go\r\n")
			case strings.HasPrefix(cmd, "AUTH"):
				fmt.Fprint(c, "235 ok\r\n")
			case strings.HasPrefix(cmd, "QUIT"):
				fmt.Fprint(c, "221 bye\r\n")
				return
			default:
				fmt.Fprint(c, "250 ok\r\n")
			}
		}
	}()
	_, port, _ = net.SplitHostPort(ln.Addr().String())
	return port, out
}

func TestSMTPSender(t *testing.T) {
	port, data := fakeSMTP(t)
	s := NewSMTPSender(SMTPConfig{Host: "127.0.0.1", Port: port, User: "u", Pass: "p", From: "Fit Klinci <info@example.com>"})
	if err := s.Send(context.Background(), "coach@example.com", "Novi probni trening", "Zdravo,\nčestitamo"); err != nil {
		t.Fatal(err)
	}
	msg := <-data
	for _, want := range []string{"To: coach@example.com", "Subject: Novi probni trening",
		"charset=utf-8", "Zdravo,\r\nčestitamo"} {
		if !strings.Contains(msg, want) {
			t.Errorf("missing %q in:\n%s", want, msg)
		}
	}
}
