package agent

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestLLMTimeoutResponseHeader(t *testing.T) {
	tr := &llmTimeoutTransport{
		base: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			<-req.Context().Done()
			return nil, req.Context().Err()
		}),
		headerTimeout: 30 * time.Millisecond,
		idleTimeout:   time.Second,
	}
	req, _ := http.NewRequest(http.MethodPost, "https://llm.example/v1", nil)
	start := time.Now()
	_, err := tr.RoundTrip(req)
	if !errors.Is(err, ErrLLMResponseHeaderTimeout) {
		t.Fatalf("err = %v, want ErrLLMResponseHeaderTimeout", err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("header timeout took too long: %v", time.Since(start))
	}
}

func TestLLMTimeoutLongStreamNotKilled(t *testing.T) {
	pr, pw := io.Pipe()
	tr := &llmTimeoutTransport{
		base: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: pr, Header: http.Header{}}, nil
		}),
		headerTimeout: time.Second,
		idleTimeout:   80 * time.Millisecond,
	}
	go func() {
		for range 10 {
			time.Sleep(20 * time.Millisecond)
			_, _ = pw.Write([]byte("data: chunk\n\n"))
		}
		_ = pw.Close()
	}()
	req, _ := http.NewRequest(http.MethodPost, "https://llm.example/v1", nil)
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("long active stream killed: %v", err)
	}
	if got := strings.Count(string(body), "chunk"); got != 10 {
		t.Fatalf("stream chunks = %d, want 10", got)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

func TestLLMTimeoutStreamIdle(t *testing.T) {
	pr, pw := io.Pipe()
	tr := &llmTimeoutTransport{
		base: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: pr, Header: http.Header{}}, nil
		}),
		headerTimeout: time.Second,
		idleTimeout:   40 * time.Millisecond,
	}
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		_, _ = pw.Write([]byte("first"))
		<-stop
		_ = pw.Close()
	}()
	req, _ := http.NewRequest(http.MethodPost, "https://llm.example/v1", nil)
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	buf := make([]byte, 32)
	if _, err := resp.Body.Read(buf); err != nil {
		t.Fatalf("first read: %v", err)
	}
	_, err = resp.Body.Read(buf)
	if !errors.Is(err, ErrLLMStreamIdleTimeout) {
		t.Fatalf("idle read err = %v, want ErrLLMStreamIdleTimeout", err)
	}
}

func TestLLMTimeoutCallerCancelWins(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	tr := &llmTimeoutTransport{
		base: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			<-req.Context().Done()
			return nil, req.Context().Err()
		}),
		headerTimeout: time.Minute,
		idleTimeout:   time.Minute,
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://llm.example/v1", nil)
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	_, err := tr.RoundTrip(req)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestLLMTimeoutEnvOverridesAndDefaults(t *testing.T) {
	t.Setenv("SUNCROW_LLM_RESPONSE_HEADER_TIMEOUT_SECONDS", "invalid")
	if got := LLMResponseHeaderTimeout(); got != DefaultLLMResponseHeaderTimeout {
		t.Fatalf("invalid env override = %v, want default %v", got, DefaultLLMResponseHeaderTimeout)
	}
	t.Setenv("SUNCROW_LLM_RESPONSE_HEADER_TIMEOUT_SECONDS", "42")
	if got := LLMResponseHeaderTimeout(); got != 42*time.Second {
		t.Fatalf("env override = %v, want 42s", got)
	}
	t.Setenv("SUNCROW_LLM_STREAM_IDLE_TIMEOUT_SECONDS", "99999999")
	if got := LLMStreamIdleTimeout(); got != maxLLMTransportTimeout {
		t.Fatalf("excessive override = %v, want cap %v", got, maxLLMTransportTimeout)
	}
}
