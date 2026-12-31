package model

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPrivateAddresses(t *testing.T) {
	for ip, ok := range map[string]bool{"127.0.0.1": false, "10.1.2.3": false, "169.254.169.254": false, "::1": false, "100.64.1.1": false, "2002:7f00:1::": false, "8.8.8.8": true} {
		if publicIP(net.ParseIP(ip)) != ok {
			t.Error(ip)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { t.Error("reached a private address") }))
	defer srv.Close()
	_, _, err := Endpoint{Base: srv.URL, Name: "m"}.Chat(context.Background(), "", "", 10, time.Second)
	if err == nil || !strings.Contains(err.Error(), "private") || err.(*Failure).Passing() {
		t.Error(err)
	}
}

func TestChatAndTranscribe(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k" {
			w.WriteHeader(401)
			_, _ = io.WriteString(w, "the key k is wrong")
			return
		}
		if r.URL.Path == "/v1/audio/transcriptions" {
			f, h, err := r.FormFile("file")
			if err != nil || h.Filename != "a.webm" || r.FormValue("language") != "en" {
				t.Error(err, h)
			}
			b, _ := io.ReadAll(f)
			_, _ = io.WriteString(w, `{"text":" heard `+string(b)+` "}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"hi"}}],"usage":{"prompt_tokens":7,"completion_tokens":2}}`)
	}))
	defer srv.Close()
	e := Endpoint{Base: srv.URL + "/v1/", Key: "k", Name: "m", AllowPrivate: true}
	if s, u, err := e.Chat(context.Background(), "a", "b", 10, time.Second); s != "hi" || u.In != 7 || u.Out != 2 || err != nil {
		t.Error(s, u, err)
	}
	if s, err := e.Transcribe(context.Background(), "a.webm", strings.NewReader("sound"), "en"); s != "heard sound" || err != nil {
		t.Error(s, err)
	}
	e.Key = "wrong"
	if _, _, err := e.Chat(context.Background(), "a", "b", 10, time.Second); err == nil || strings.Contains(err.Error(), "wrong") || err.(*Failure).Passing() {
		t.Error(err)
	}
}
