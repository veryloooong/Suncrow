//go:build linux

// Command sliver-adapter is the only process that links Sliver generated
// code. It listens on a local Unix socket and accepts newline-delimited JSON
// from the Suncrow panel. Credentials ride in each request and are never
// persisted here.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const maxRequestBytes = 64 << 20

type targetConfig struct {
	ProviderID     int64           `json:"provider_id"`
	Endpoint       string          `json:"endpoint"`
	TLSMode        string          `json:"tls_mode"`
	TLSFingerprint string          `json:"tls_fingerprint,omitempty"`
	Credential     json.RawMessage `json:"credential"`
}

type taskSpec struct {
	Kind            string   `json:"kind"`
	Argv            []string `json:"argv,omitempty"`
	ShellCommand    string   `json:"shell_command,omitempty"`
	Path            string   `json:"path,omitempty"`
	Pid             int      `json:"pid,omitempty"`
	Data            []byte   `json:"data,omitempty"`
	IntervalSeconds int      `json:"interval_seconds,omitempty"`
	JitterPercent   int      `json:"jitter_percent,omitempty"`
}

type listenerSpec struct {
	Protocol          string   `json:"protocol"`
	Host              string   `json:"host,omitempty"`
	Port              int      `json:"port,omitempty"`
	Domain            string   `json:"domain,omitempty"`
	Domains           []string `json:"domains,omitempty"`
	ACME              bool     `json:"acme,omitempty"`
	DisableOTP        bool     `json:"disable_otp,omitempty"`
	LongPollTimeoutMS int64    `json:"long_poll_timeout_ms,omitempty"`
	LongPollJitterMS  int64    `json:"long_poll_jitter_ms,omitempty"`
	WGNPort           int      `json:"wg_n_port,omitempty"`
	WGKeyPort         int      `json:"wg_key_port,omitempty"`
}

type payloadSpec struct {
	Name                  string `json:"name"`
	OS                    string `json:"os"`
	Arch                  string `json:"arch"`
	Format                string `json:"format,omitempty"`
	IsBeacon              bool   `json:"is_beacon"`
	BeaconIntervalSeconds int    `json:"beacon_interval_seconds,omitempty"`
	BeaconJitterPercent   int    `json:"beacon_jitter_percent,omitempty"`
	C2URL                 string `json:"c2_url"`
	WGNPort               int    `json:"wg_n_port,omitempty"`
	WGKeyPort             int    `json:"wg_key_port,omitempty"`
	WGPeerTunIP           string `json:"wg_peer_tun_ip,omitempty"`
}

type request struct {
	ID          string        `json:"id"`
	Op          string        `json:"op"`
	Target      targetConfig  `json:"target"`
	SessionKind string        `json:"session_kind,omitempty"`
	ExternalID  string        `json:"external_id,omitempty"`
	TargetOS    string        `json:"target_os,omitempty"`
	Spec        taskSpec      `json:"spec,omitempty"`
	Listener    *listenerSpec `json:"listener,omitempty"`
	Payload     *payloadSpec  `json:"payload,omitempty"`
	TaskID      string        `json:"task_id,omitempty"`
	Kind        string        `json:"kind,omitempty"`
}

type health struct {
	Version   string `json:"version,omitempty"`
	LatencyMS int64  `json:"latency_ms,omitempty"`
}

type sessionSnapshot struct {
	ExternalID    string `json:"external_id"`
	SessionKind   string `json:"session_kind"`
	SliverName    string `json:"sliver_name"`
	Hostname      string `json:"hostname"`
	Username      string `json:"username"`
	OS            string `json:"os"`
	Arch          string `json:"arch"`
	PID           int    `json:"pid"`
	ProcessName   string `json:"process_name"`
	Transport     string `json:"transport"`
	RemoteAddress string `json:"remote_address"`
	ActiveC2      string `json:"active_c2"`
	ProxyURL      string `json:"proxy_url"`
	Version       string `json:"version"`
	Integrity     string `json:"integrity"`
	PeerID        string `json:"peer_id"`
	IsAdmin       bool   `json:"is_admin"`
	IsDead        bool   `json:"is_dead"`
	FirstContact  int64  `json:"first_contact"`
	LastCheckin   int64  `json:"last_checkin"`
	NextCheckin   int64  `json:"next_checkin"`
	Interval      int64  `json:"interval"`
	Jitter        int64  `json:"jitter"`
}

type listenerSnapshot struct {
	ExternalJobID string   `json:"external_job_id"`
	Name          string   `json:"name"`
	Description   string   `json:"description"`
	Protocol      string   `json:"protocol"`
	Port          int      `json:"port"`
	Domains       []string `json:"domains,omitempty"`
	ProfileName   string   `json:"profile_name,omitempty"`
	Host          string   `json:"host,omitempty"`
}

type generatedPayload struct {
	Name                  string `json:"name"`
	ImplantBuildID        string `json:"implant_build_id"`
	Filename              string `json:"filename"`
	Format                string `json:"format"`
	OS                    string `json:"os"`
	Arch                  string `json:"arch"`
	IsBeacon              bool   `json:"is_beacon"`
	BeaconIntervalSeconds int    `json:"beacon_interval_seconds"`
	BeaconJitterPercent   int    `json:"beacon_jitter_percent"`
	C2URL                 string `json:"c2_url"`
	Data                  []byte `json:"data"`
}

type outcome struct {
	Done           bool   `json:"done"`
	ExternalTaskID string `json:"external_task_id,omitempty"`
	Stdout         []byte `json:"stdout,omitempty"`
	Stderr         []byte `json:"stderr,omitempty"`
	ExitCode       *int   `json:"exit_code,omitempty"`
	Error          string `json:"error,omitempty"`
	Cancelled      bool   `json:"cancelled,omitempty"`
	FileName       string `json:"file_name,omitempty"`
	ContentType    string `json:"content_type,omitempty"`
	ArtifactData   []byte `json:"artifact_data,omitempty"`
}

type response struct {
	ID        string             `json:"id"`
	OK        bool               `json:"ok"`
	Error     string             `json:"error,omitempty"`
	Health    health             `json:"health,omitempty"`
	Sessions  []sessionSnapshot  `json:"sessions,omitempty"`
	Listeners []listenerSnapshot `json:"listeners,omitempty"`
	Listener  *listenerSnapshot  `json:"listener,omitempty"`
	Generated *generatedPayload  `json:"generated,omitempty"`
	Outcome   outcome            `json:"outcome,omitempty"`
}

func main() {
	defaultSocket := strings.TrimSpace(os.Getenv("SUNCROW_C2_ADAPTER_SOCKET"))
	if defaultSocket == "" {
		defaultSocket = "/run/suncrow/sliver-adapter.sock"
	}
	socket := flag.String("socket", defaultSocket, "Unix socket path")
	flag.Parse()
	if !strings.HasPrefix(*socket, "/") {
		log.Fatalf("socket path must be absolute: %q", *socket)
	}
	if err := os.MkdirAll(filepath.Dir(*socket), 0o700); err != nil {
		log.Fatalf("create socket directory: %v", err)
	}
	if err := removeStaleSocket(*socket); err != nil {
		log.Fatalf("remove stale socket: %v", err)
	}
	ln, err := net.Listen("unix", *socket)
	if err != nil {
		log.Fatalf("listen: %v", err)
	}
	defer os.Remove(*socket)
	if err := os.Chmod(*socket, 0o600); err != nil {
		log.Fatalf("chmod socket: %v", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()
	log.Printf("[sliver-adapter] listening on %s", *socket)
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("[sliver-adapter] accept: %v", err)
			continue
		}
		go serveConn(conn)
	}
}

func removeStaleSocket(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("%s exists and is not a socket", path)
	}
	return os.Remove(path)
}

func serveConn(conn net.Conn) {
	defer conn.Close()
	limited := io.LimitReader(conn, maxRequestBytes)
	dec := json.NewDecoder(bufio.NewReader(limited))
	enc := json.NewEncoder(conn)
	for {
		_ = conn.SetDeadline(time.Now().Add(2 * time.Minute))
		var req request
		if err := dec.Decode(&req); err != nil {
			if !errors.Is(err, io.EOF) {
				log.Printf("[sliver-adapter] decode: %v", err)
			}
			return
		}
		if req.Op == "payload_generate" {
			_ = conn.SetDeadline(time.Now().Add(10 * time.Minute))
		}
		resp := response{ID: req.ID}
		func() {
			defer func() {
				if r := recover(); r != nil {
					resp.OK = false
					resp.Error = fmt.Sprintf("adapter panic: %v", r)
				}
			}()
			result, err := handle(context.Background(), req)
			if err != nil {
				resp.OK = false
				resp.Error = err.Error()
				return
			}
			resp = result
			resp.ID = req.ID
			resp.OK = true
		}()
		if err := enc.Encode(resp); err != nil {
			return
		}
	}
}

func handle(ctx context.Context, req request) (response, error) {
	if strings.TrimSpace(req.Op) == "" {
		return response{}, errors.New("op is required")
	}
	if req.Op == "test" {
		version, latency, err := testProvider(ctx, req.Target)
		if err != nil {
			return response{}, err
		}
		return response{Health: health{Version: version, LatencyMS: latency.Milliseconds()}}, nil
	}
	rpc, conn, err := dialSliver(ctx, req.Target)
	if err != nil {
		return response{}, err
	}
	defer conn.Close()
	switch req.Op {
	case "sync":
		sessions, err := syncSessions(ctx, rpc)
		if err != nil {
			return response{}, err
		}
		return response{Sessions: sessions}, nil
	case "listeners":
		listeners, err := syncListeners(ctx, rpc)
		if err != nil {
			return response{}, err
		}
		return response{Listeners: listeners}, nil
	case "listener_start":
		if req.Listener == nil {
			return response{}, errors.New("listener spec is required")
		}
		listener, err := startListener(ctx, rpc, *req.Listener)
		if err != nil {
			return response{}, err
		}
		return response{Listener: &listener}, nil
	case "listener_stop":
		if err := killListener(ctx, rpc, req.ExternalID); err != nil {
			return response{}, err
		}
		return response{}, nil
	case "payload_generate":
		if req.Payload == nil {
			return response{}, errors.New("payload spec is required")
		}
		generated, err := generatePayload(ctx, rpc, *req.Payload)
		if err != nil {
			return response{}, err
		}
		return response{Generated: &generated}, nil
	case "payload_delete":
		if req.Payload == nil || strings.TrimSpace(req.Payload.Name) == "" {
			return response{}, errors.New("payload name is required")
		}
		if err := deletePayloadBuild(ctx, rpc, req.Payload.Name); err != nil {
			return response{}, err
		}
		return response{}, nil
	case "run":
		out, err := runTask(ctx, rpc, req)
		if err != nil {
			return response{}, err
		}
		return response{Outcome: out}, nil
	case "poll":
		out, err := pollTask(ctx, rpc, req)
		if err != nil {
			return response{}, err
		}
		return response{Outcome: out}, nil
	case "cancel":
		if err := cancelTask(ctx, rpc, req); err != nil {
			return response{}, err
		}
		return response{}, nil
	default:
		return response{}, fmt.Errorf("unknown op %q", req.Op)
	}
}
