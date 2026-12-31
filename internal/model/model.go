// Package model talks to an OpenAI-compatible service: chat answers and speech to text.
package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"strings"
	"syscall"
	"time"
)

// Endpoint is one model behind an address.
type Endpoint struct {
	Base, Key, Name string
	AllowPrivate    bool
}

// Ready reports whether the address and the name are set.
func (e Endpoint) Ready() bool { return e.Base != "" && e.Name != "" }

// Usage is the number of tokens the service charged for.
type Usage struct{ In, Out int64 }

// Failure is an error whose text may be shown to people.
type Failure struct {
	Status int
	text   string
	cause  error
}

func (f *Failure) Error() string { return f.text }

// Unwrap gives access to the cause.
func (f *Failure) Unwrap() error { return f.cause }

// Passing reports whether the same request may work a little later.
func (f *Failure) Passing() bool {
	return f.Status == 429 || f.Status >= 500 || f.Status == 0 && !errors.Is(f.cause, errPrivate) && !errors.Is(f.cause, context.Canceled)
}

var errPrivate = errors.New("private and local addresses are blocked")

// client refuses private addresses unless the server allows them.
func client(private bool, timeout time.Duration) *http.Client {
	d := &net.Dialer{Timeout: 10 * time.Second}
	if !private {
		d.Control = func(_, addr string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(addr)
			if err != nil {
				return err
			}
			if !publicIP(net.ParseIP(host)) {
				return errPrivate
			}
			return nil
		}
	}
	return &http.Client{Timeout: timeout, Transport: &http.Transport{DialContext: d.DialContext, TLSHandshakeTimeout: 10 * time.Second, ForceAttemptHTTP2: true, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func publicIP(ip net.IP) bool {
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	for _, n := range reserved {
		if n.Contains(ip) {
			return false
		}
	}
	return true
}

// reserved lists ranges outside the public internet, and IPv6 ranges that can wrap a private IPv4 address.
var reserved = func() (ns []*net.IPNet) {
	for _, s := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "198.18.0.0/15", "240.0.0.0/4", "::/96", "64:ff9b::/32", "2001::/32", "2002::/16", "fec0::/10"} {
		_, n, err := net.ParseCIDR(s)
		if err != nil {
			panic(err)
		}
		ns = append(ns, n)
	}
	return ns
}()

func (e Endpoint) send(ctx context.Context, path, kind string, body io.Reader, wait time.Duration) ([]byte, error) {
	rq, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(e.Base, "/")+path, body)
	if err != nil {
		return nil, &Failure{Status: 400, text: "the address of the model service is not valid", cause: err}
	}
	rq.Header.Set("Content-Type", kind)
	if e.Key != "" {
		rq.Header.Set("Authorization", "Bearer "+e.Key)
	}
	rs, err := client(e.AllowPrivate, wait).Do(rq)
	if err != nil {
		return nil, unreachable(err)
	}
	defer rs.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(rs.Body, 4<<20))
	if err != nil {
		return nil, unreachable(err)
	}
	if rs.StatusCode != 200 {
		slog.Warn("model service refused the request", "status", rs.StatusCode)
		text := fmt.Sprintf("the model service answered %d", rs.StatusCode)
		switch rs.StatusCode {
		case 401, 403:
			text += ": it refused the key"
		case 404:
			text += ": check the address and the model name"
		case 429:
			text += ": too many requests or no credit left"
		}
		return nil, &Failure{Status: rs.StatusCode, text: text}
	}
	return raw, nil
}

// Chat sends a system text and a question, and returns the answer.
func (e Endpoint) Chat(ctx context.Context, system, user string, maxOut int64, wait time.Duration) (string, Usage, error) {
	type msg struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	b, err := json.Marshal(map[string]any{"model": e.Name, "messages": []msg{{"system", system}, {"user", user}}, "max_tokens": maxOut, "temperature": 0.3})
	if err != nil {
		return "", Usage{}, err
	}
	raw, err := e.send(ctx, "/chat/completions", "application/json", bytes.NewReader(b), wait)
	if err != nil {
		return "", Usage{}, err
	}
	var out struct {
		Choices []struct{ Message msg }
		Usage   struct {
			In  int64 `json:"prompt_tokens"`
			Out int64 `json:"completion_tokens"`
		}
	}
	if json.Unmarshal(raw, &out) != nil || len(out.Choices) == 0 {
		return "", Usage{}, &Failure{Status: 200, text: "the model returned an unreadable answer"}
	}
	u := Usage{out.Usage.In, out.Usage.Out}
	if u.In == 0 { // some servers do not report usage: count four characters as one token
		u = Usage{int64(len(system)+len(user))/4 + 1, int64(len(out.Choices[0].Message.Content))/4 + 1}
	}
	return out.Choices[0].Message.Content, u, nil
}

// Transcribe sends a recording and returns the text that was heard.
func (e Endpoint) Transcribe(ctx context.Context, name string, audio io.Reader, lang string) (string, error) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	_ = w.WriteField("model", e.Name)
	_ = w.WriteField("response_format", "json")
	if lang != "" {
		_ = w.WriteField("language", lang)
	}
	f, err := w.CreateFormFile("file", name)
	if err != nil {
		return "", err
	}
	if _, err = io.Copy(f, audio); err != nil {
		return "", err
	}
	_ = w.Close()
	raw, err := e.send(ctx, "/audio/transcriptions", w.FormDataContentType(), &b, 3*time.Minute)
	if err != nil {
		return "", err
	}
	var out struct{ Text string }
	if json.Unmarshal(raw, &out) != nil {
		return "", &Failure{Status: 200, text: "the transcription service returned an unreadable answer"}
	}
	return strings.TrimSpace(out.Text), nil
}

func unreachable(err error) error {
	text := "the model service could not be reached"
	var ne net.Error
	switch {
	case errors.Is(err, context.Canceled):
		text = "the model request was stopped"
	case errors.Is(err, errPrivate):
		text = "the address of the model service is private, and this server does not allow private addresses"
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ne) && ne.Timeout():
		text = "the model service did not answer in time"
	}
	slog.Warn("model request failed", "err", err)
	return &Failure{text: text, cause: err}
}
