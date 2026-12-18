// Command suncrow-secret-fetch downloads the in-scope URLs assigned to one
// secret-scan work item, runs trufflehog over the bodies, and rewrites every
// finding so the plaintext secret never reaches the output file. It runs
// inside the scan-engine container, so it inherits the job's egress proxy and
// network policy.
package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type options struct {
	input       string
	out         string
	dir         string
	trufflehog  string
	maxURLs     int
	maxBytes    int64
	timeout     time.Duration
	concurrency int
	maxFindings int
	noVerify    bool
}

func main() {
	var opts options
	flag.StringVar(&opts.input, "input", "/work/input.txt", "newline-delimited http(s) URLs")
	flag.StringVar(&opts.out, "out", "/work/output.jsonl", "trufflehog JSONL output")
	flag.StringVar(&opts.dir, "dir", "/work/secret-input", "temporary body directory")
	flag.StringVar(&opts.trufflehog, "trufflehog", "/usr/local/bin/trufflehog", "trufflehog binary")
	flag.IntVar(&opts.maxURLs, "max-urls", 200, "maximum URLs to fetch")
	flag.Int64Var(&opts.maxBytes, "max-bytes", 5<<20, "maximum body size per URL")
	flag.DurationVar(&opts.timeout, "timeout", 10*time.Second, "per-request timeout")
	flag.IntVar(&opts.concurrency, "concurrency", 8, "parallel downloads and trufflehog workers")
	flag.IntVar(&opts.maxFindings, "max-findings", 2000, "maximum findings written")
	flag.BoolVar(&opts.noVerify, "no-verification", false, "disable trufflehog verification calls")
	flag.Parse()
	if err := clampOptions(&opts); err != nil {
		fmt.Fprintln(os.Stderr, "suncrow-secret-fetch:", err)
		os.Exit(2)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := run(ctx, opts); err != nil {
		fmt.Fprintln(os.Stderr, "suncrow-secret-fetch:", err)
		os.Exit(1)
	}
}

func clampOptions(opts *options) error {
	if opts.maxURLs < 1 {
		opts.maxURLs = 1
	}
	if opts.maxURLs > 1000 {
		opts.maxURLs = 1000
	}
	if opts.maxBytes < 64<<10 {
		opts.maxBytes = 64 << 10
	}
	if opts.maxBytes > 32<<20 {
		opts.maxBytes = 32 << 20
	}
	if opts.timeout < time.Second {
		opts.timeout = time.Second
	}
	if opts.timeout > 60*time.Second {
		opts.timeout = 60 * time.Second
	}
	if opts.concurrency < 1 {
		opts.concurrency = 1
	}
	if opts.concurrency > 32 {
		opts.concurrency = 32
	}
	if opts.maxFindings < 1 {
		opts.maxFindings = 1
	}
	if opts.maxFindings > 10000 {
		opts.maxFindings = 10000
	}
	if strings.TrimSpace(opts.input) == "" || strings.TrimSpace(opts.out) == "" || strings.TrimSpace(opts.dir) == "" {
		return errors.New("input, out and dir are required")
	}
	return nil
}

func run(ctx context.Context, opts options) error {
	targets, err := readTargets(opts.input, opts.maxURLs)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(opts.dir, 0o700); err != nil {
		return fmt.Errorf("create body dir: %w", err)
	}
	files, err := fetchBodies(ctx, targets, opts)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return os.WriteFile(opts.out, nil, 0o600)
	}
	return scanBodies(ctx, files, opts)
}

// readTargets accepts only absolute http(s) URLs, drops duplicates, and caps
// the list so one work item cannot turn into an unbounded download job.
func readTargets(path string, limit int) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open input: %w", err)
	}
	defer f.Close()
	seen := map[string]bool{}
	out := make([]string, 0, limit)
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 8<<10), 4<<20)
	for scanner.Scan() {
		raw := strings.TrimSpace(scanner.Text())
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			continue
		}
		u.Fragment = ""
		key := u.String()
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
		if len(out) >= limit {
			break
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read input: %w", err)
	}
	return out, nil
}

// fetchBodies writes one file per URL and returns the local path -> URL map.
func fetchBodies(ctx context.Context, targets []string, opts options) (map[string]string, error) {
	client := &http.Client{
		Timeout: opts.timeout,
		// A redirect can leave the authorized host; keep the original response.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	var (
		mu    sync.Mutex
		files = map[string]string{}
		wg    sync.WaitGroup
	)
	sem := make(chan struct{}, opts.concurrency)
	for index, target := range targets {
		wg.Add(1)
		go func(index int, target string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			body, ok := fetchOne(ctx, client, target, opts.maxBytes)
			if !ok {
				return
			}
			path := filepath.Join(opts.dir, strconv.Itoa(index)+".bin")
			if err := os.WriteFile(path, body, 0o600); err != nil {
				return
			}
			mu.Lock()
			files[path] = target
			mu.Unlock()
		}(index, target)
	}
	wg.Wait()
	return files, nil
}

func fetchOne(ctx context.Context, client *http.Client, target string, maxBytes int64) ([]byte, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, false
	}
	req.Header.Set("User-Agent", "Suncrow-Scan/1.0")
	req.Header.Set("Accept", "*/*")
	resp, err := client.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, false
	}
	if skippedContentType(resp.Header.Get("Content-Type")) {
		return nil, false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil || len(body) == 0 || int64(len(body)) > maxBytes {
		return nil, false
	}
	return body, true
}

func skippedContentType(raw string) bool {
	ct := strings.ToLower(strings.TrimSpace(strings.SplitN(raw, ";", 2)[0]))
	for _, prefix := range []string{"image/", "video/", "audio/", "font/"} {
		if strings.HasPrefix(ct, prefix) {
			return true
		}
	}
	return false
}

// scanBodies runs trufflehog and rewrites each JSON line: the source file
// becomes the original URL, and Raw/RawV2/ExtraData are replaced with a hash
// and a masked preview. The output file therefore never holds a plaintext
// credential.
func scanBodies(ctx context.Context, files map[string]string, opts options) error {
	args := []string{
		"filesystem", "--json", "--no-update",
		"--concurrency", strconv.Itoa(opts.concurrency),
	}
	if opts.noVerify {
		args = append(args, "--no-verification")
	}
	args = append(args, opts.dir)
	cmd := exec.CommandContext(ctx, opts.trufflehog, args...)
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("trufflehog stdout: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start trufflehog: %w", err)
	}
	out, err := os.OpenFile(opts.out, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		_ = cmd.Process.Kill()
		return fmt.Errorf("create output: %w", err)
	}
	defer out.Close()
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64<<10), 8<<20)
	written := 0
	for scanner.Scan() {
		if written >= opts.maxFindings {
			continue
		}
		line, ok := redactFinding(scanner.Bytes(), files)
		if !ok {
			continue
		}
		if _, err := out.Write(append(line, '\n')); err != nil {
			_ = cmd.Process.Kill()
			return fmt.Errorf("write output: %w", err)
		}
		written++
	}
	scanErr := scanner.Err()
	waitErr := cmd.Wait()
	if scanErr != nil {
		return fmt.Errorf("read trufflehog output: %w", scanErr)
	}
	if waitErr != nil {
		// trufflehog returns 183 when findings are present only with --fail;
		// any non-zero here means the scan itself failed.
		return fmt.Errorf("trufflehog: %w", waitErr)
	}
	return nil
}

func redactFinding(raw []byte, files map[string]string) ([]byte, bool) {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, false
	}
	file := ""
	if meta, ok := doc["SourceMetadata"].(map[string]any); ok {
		if data, ok := meta["Data"].(map[string]any); ok {
			if fs, ok := data["Filesystem"].(map[string]any); ok {
				file, _ = fs["file"].(string)
				if source, ok := files[file]; ok {
					fs["file"] = source
					doc["suncrow_source_url"] = source
				}
			}
		}
	}
	secret := stringField(doc, "Raw")
	if secret == "" {
		secret = stringField(doc, "RawV2")
	}
	if secret == "" {
		// Detectors that only return a hash or metadata carry no value to
		// protect; keep the finding without inventing a preview.
		dropSecretFields(doc)
		return mustJSON(doc)
	}
	sum := sha256.Sum256([]byte(secret))
	doc["suncrow_secret_sha256"] = hex.EncodeToString(sum[:])[:16]
	doc["suncrow_secret_preview"] = maskSecret(secret)
	dropSecretFields(doc)
	// Current trufflehog builds add fields such as SecretParts; scrub every
	// remaining string so a future field cannot smuggle the value out.
	cleaned := scrubValue(doc, secret)
	if m, ok := cleaned.(map[string]any); ok {
		return mustJSON(m)
	}
	return nil, false
}

func dropSecretFields(doc map[string]any) {
	for _, key := range []string{"Raw", "RawV2", "SecretParts", "Redacted", "ExtraData", "StructuredData"} {
		delete(doc, key)
	}
}

func scrubValue(v any, secret string) any {
	switch typed := v.(type) {
	case map[string]any:
		for key, item := range typed {
			typed[key] = scrubValue(item, secret)
		}
		return typed
	case []any:
		for i, item := range typed {
			typed[i] = scrubValue(item, secret)
		}
		return typed
	case string:
		if strings.Contains(typed, secret) {
			return strings.ReplaceAll(typed, secret, "***")
		}
		return typed
	default:
		return v
	}
}

func stringField(doc map[string]any, key string) string {
	v, _ := doc[key].(string)
	return v
}

func mustJSON(doc map[string]any) ([]byte, bool) {
	b, err := json.Marshal(doc)
	if err != nil {
		return nil, false
	}
	return b, true
}

func maskSecret(v string) string {
	runes := []rune(strings.TrimSpace(v))
	if len(runes) <= 12 {
		return "***"
	}
	return string(runes[:4]) + "***" + string(runes[len(runes)-4:])
}
