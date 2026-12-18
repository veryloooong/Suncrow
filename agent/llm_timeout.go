package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// LLM transport timeouts bound the two ways a model connection can stall
// without any useful progress: waiting for response headers, and waiting for
// the next chunk of an already-started stream. They deliberately do NOT set a
// total request timeout, so a long stream that keeps producing chunks stays
// alive until the run's own wall-clock budget ends it.
const (
	DefaultLLMResponseHeaderTimeout = 5 * time.Minute
	DefaultLLMStreamIdleTimeout     = 3 * time.Minute
	maxLLMTransportTimeout          = 60 * time.Minute
)

var (
	// ErrLLMResponseHeaderTimeout fires when no response headers arrive within
	// the configured window.
	ErrLLMResponseHeaderTimeout = errors.New("llm: response header timeout")
	// ErrLLMStreamIdleTimeout fires when an established response stream goes
	// silent for longer than the configured idle window.
	ErrLLMStreamIdleTimeout = errors.New("llm: stream idle timeout")
)

func llmTimeoutFromEnv(name string, def time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return def
	}
	secs, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || secs <= 0 {
		return def
	}
	d := time.Duration(secs) * time.Second
	if d > maxLLMTransportTimeout {
		return maxLLMTransportTimeout
	}
	return d
}

// LLMResponseHeaderTimeout returns the configured response-header deadline.
func LLMResponseHeaderTimeout() time.Duration {
	return llmTimeoutFromEnv("SUNCROW_LLM_RESPONSE_HEADER_TIMEOUT_SECONDS", DefaultLLMResponseHeaderTimeout)
}

// LLMStreamIdleTimeout returns the configured inter-chunk idle deadline.
func LLMStreamIdleTimeout() time.Duration {
	return llmTimeoutFromEnv("SUNCROW_LLM_STREAM_IDLE_TIMEOUT_SECONDS", DefaultLLMStreamIdleTimeout)
}

// llmTimeoutTransport bounds header wait and stream idleness around a base
// RoundTripper (usually *http.Transport). The base's own transport is left
// untouched; this layer is independent of retry/quota handling.
type llmTimeoutTransport struct {
	base          http.RoundTripper
	headerTimeout time.Duration
	idleTimeout   time.Duration
}

func newLLMTimeoutTransport(base http.RoundTripper) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return &llmTimeoutTransport{
		base:          base,
		headerTimeout: LLMResponseHeaderTimeout(),
		idleTimeout:   LLMStreamIdleTimeout(),
	}
}

type roundTripResult struct {
	resp *http.Response
	err  error
}

func isTimeoutError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

func (t *llmTimeoutTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	// Give the wait for headers its own cancelable context so a stalled base
	// transport can be aborted without affecting the caller's context.
	waitCtx, cancel := context.WithCancel(ctx)
	req2 := req.Clone(waitCtx)

	done := make(chan roundTripResult, 1)
	go func() {
		resp, err := t.base.RoundTrip(req2)
		done <- roundTripResult{resp: resp, err: err}
	}()

	timer := time.NewTimer(t.headerTimeout)
	defer timer.Stop()
	select {
	case r := <-done:
		if r.err != nil {
			cancel()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if isTimeoutError(r.err) {
				return nil, fmt.Errorf("%w: %v", ErrLLMResponseHeaderTimeout, r.err)
			}
			return nil, r.err
		}
		if r.resp == nil {
			cancel()
			return nil, errors.New("llm: transport returned an empty response")
		}
		if t.idleTimeout > 0 && r.resp.Body != nil {
			r.resp.Body = newIdleTimeoutBody(r.resp.Body, t.idleTimeout)
		}
		if r.resp.Body == nil {
			cancel()
		} else {
			r.resp.Body = &cancelOnCloseBody{ReadCloser: r.resp.Body, cancel: cancel}
		}
		return r.resp, nil
	case <-ctx.Done():
		cancel()
		go closeLateResponse(done)
		return nil, ctx.Err()
	case <-timer.C:
		cancel()
		go closeLateResponse(done)
		return nil, ErrLLMResponseHeaderTimeout
	}
}

type cancelOnCloseBody struct {
	io.ReadCloser
	cancel context.CancelFunc
	once   sync.Once
}

func (b *cancelOnCloseBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil {
		b.cancelOnce()
	}
	return n, err
}

func (b *cancelOnCloseBody) Close() error {
	b.cancelOnce()
	return b.ReadCloser.Close()
}

func (b *cancelOnCloseBody) cancelOnce() {
	b.once.Do(b.cancel)
}

// closeLateResponse releases a response that arrives after the caller has
// already given up on the request, so a raced completion cannot leak a body.
func closeLateResponse(done <-chan roundTripResult) {
	if r := <-done; r.resp != nil && r.resp.Body != nil {
		_ = r.resp.Body.Close()
	}
}

// idleTimeoutBody resets an idle timer before every Read and aborts the read
// when no bytes arrive in time. Each successful read (including a zero-byte
// read with no error) re-arms it, so chatty SSE streams are never killed.
type idleTimeoutBody struct {
	body    io.ReadCloser
	timeout time.Duration
	mu      sync.Mutex
	closed  bool
}

func newIdleTimeoutBody(body io.ReadCloser, timeout time.Duration) io.ReadCloser {
	return &idleTimeoutBody{body: body, timeout: timeout}
}

func (b *idleTimeoutBody) Read(p []byte) (int, error) {
	b.mu.Lock()
	closed := b.closed
	b.mu.Unlock()
	if closed {
		return 0, io.ErrClosedPipe
	}
	type readResult struct {
		buf []byte
		n   int
		err error
	}
	buf := make([]byte, len(p))
	done := make(chan readResult, 1)
	go func() {
		n, err := b.body.Read(buf)
		done <- readResult{buf: buf, n: n, err: err}
	}()
	timer := time.NewTimer(b.timeout)
	defer timer.Stop()
	select {
	case r := <-done:
		if r.err != nil && isTimeoutError(r.err) {
			return r.n, fmt.Errorf("%w: %v", ErrLLMStreamIdleTimeout, r.err)
		}
		copy(p, r.buf[:r.n])
		return r.n, r.err
	case <-timer.C:
		// Closing the underlying body unblocks a read stuck in the transport.
		_ = b.Close()
		return 0, ErrLLMStreamIdleTimeout
	}
}

func (b *idleTimeoutBody) Close() error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil
	}
	b.closed = true
	b.mu.Unlock()
	return b.body.Close()
}
