package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	actool "github.com/Autumn-27/norma/tool"
	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/postex"
	"github.com/LCUstiEcho/suncrow/server/perm"
)

func (s *Server) accessToolC2Control(ctx context.Context, taskID int64) (*db.User, perm.Perm, error) {
	user, perms, err := s.accessToolInitiator(ctx, taskID)
	if err != nil {
		return nil, 0, err
	}
	if user == nil {
		return nil, 0, errors.New("C2 control requires a task created by an authenticated user")
	}
	if !perms.Has(perm.C2Operate) {
		return nil, 0, errors.New("C2Operate permission is required for C2 control")
	}
	cfg, err := s.accessToolConfig(ctx)
	if err != nil {
		return nil, 0, err
	}
	if !cfg.C2Enabled {
		return nil, 0, postex.ErrC2Disabled
	}
	return user, perms, nil
}

func (s *Server) accessToolRequireCompanyScope(ctx context.Context, taskID, companyID int64) error {
	ok, err := s.accessDB().TaskCoversCompany(ctx, taskID, companyID)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("task scope does not cover the C2 company")
	}
	return nil
}

func accessToolRequireC2SystemAdmin(perms perm.Perm, action string) error {
	if !perms.Has(perm.SystemAdmin) {
		return fmt.Errorf("SystemAdmin permission is required to %s", action)
	}
	return nil
}

func (s *Server) recordAccessToolAudit(ctx context.Context, action, target string, taskID, userID int64, actor, agentKey string, companyID int64, after map[string]any) {
	store := s.accessDB()
	if store == nil {
		return
	}
	payload := map[string]any{
		"source":    "ai",
		"task_id":   taskID,
		"agent_key": agentKey,
	}
	for key, value := range after {
		payload[key] = value
	}
	var uid *int64
	if userID > 0 {
		id := userID
		uid = &id
	}
	company := companyID
	_ = store.RecordAccessAudit(ctx, db.AccessAuditEvent{
		ActorType:   "agent",
		ActorID:     actor,
		ActorUserID: uid,
		CompanyID:   &company,
		Action:      action,
		Target:      target,
		After:       payload,
		NetworkPath: "provider",
	})
}

func c2ListenerToolView(item *db.C2Listener) map[string]any {
	if item == nil {
		return nil
	}
	var port any
	if item.Port != nil {
		port = *item.Port
	}
	out := map[string]any{
		"id":              item.ID,
		"provider_id":     item.ProviderID,
		"provider_name":   item.ProviderName,
		"company_id":      item.CompanyID,
		"company_name":    item.CompanyName,
		"external_job_id": item.ExternalJobID,
		"name":            item.Name,
		"label":           item.Label,
		"protocol":        item.Protocol,
		"host":            item.Host,
		"port":            port,
		"domains":         item.Domains,
		"status":          item.Status,
		"started_by":      item.StartedBy,
		"stopped_by":      item.StoppedBy,
		"last_seen_at":    item.LastSeenAt,
		"spec":            item.Spec,
	}
	if suggested, err := postex.SuggestC2URL(item); err == nil && suggested != "" {
		out["suggested_c2_url"] = suggested
	}
	return out
}

func c2PayloadToolView(item *db.C2Payload) map[string]any {
	if item == nil {
		return nil
	}
	out := map[string]any{
		"id":                      item.ID,
		"company_id":              item.CompanyID,
		"provider_id":             item.ProviderID,
		"provider_name":           item.ProviderName,
		"listener_id":             item.ListenerID,
		"listener_label":          item.ListenerLabel,
		"name":                    item.Name,
		"filename":                item.Filename,
		"format":                  item.Format,
		"os":                      item.OS,
		"arch":                    item.Arch,
		"is_beacon":               item.IsBeacon,
		"beacon_interval_seconds": item.BeaconIntervalSeconds,
		"beacon_jitter_percent":   item.BeaconJitterPercent,
		"c2_url":                  item.C2URL,
		"size_bytes":              item.SizeBytes,
		"sha256":                  item.SHA256,
		"source":                  item.Source,
		"created_by":              item.CreatedBy,
		"created_at":              item.CreatedAt,
	}
	if item.ListenerID == nil {
		delete(out, "listener_id")
	}
	if item.TaskID != nil {
		out["task_id"] = *item.TaskID
	}
	return out
}

func (s *Server) toolAccessC2List() actool.CoreTool {
	return accessTool("access_c2_list",
		"List C2 providers, listeners and generated payloads visible to the current task's approved company scope. Read-only; returns metadata only, never credentials or payload bytes. Use this first to discover provider/listener/payload ids; use access_list to discover C2 postex_session_id values before staging a payload.",
		objSchema(map[string]any{
			"provider_id": map[string]any{"type": "integer", "description": "optional C2 provider id"},
			"status":      strParam("optional listener status: online, stale or stopped"),
			"limit":       map[string]any{"type": "integer", "description": "max listeners and payloads (default 50, max 200)"},
		}),
		true,
		func(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
			ri, err := s.accessToolTask(ctx)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			var req struct {
				ProviderID int64  `json:"provider_id"`
				Status     string `json:"status"`
				Limit      int    `json:"limit"`
			}
			if err := decodeAccessTool(in, &req); err != nil {
				return actool.Errorf("invalid arguments: " + err.Error()), nil
			}
			if _, _, err := s.accessToolC2Control(ctx, ri.TaskID); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			limit := req.Limit
			if limit <= 0 || limit > 200 {
				limit = 50
			}
			providers := []*db.C2Provider{}
			if req.ProviderID > 0 {
				provider, err := s.accessDB().GetC2Provider(ctx, req.ProviderID)
				if err != nil {
					return actool.Errorf(err.Error()), nil
				}
				if err := s.accessToolRequireCompanyScope(ctx, ri.TaskID, provider.CompanyID); err != nil {
					return actool.Errorf(err.Error()), nil
				}
				providers = append(providers, provider)
			} else {
				companies, err := s.accessDB().TaskCoveredCompanies(ctx, ri.TaskID)
				if err != nil {
					return actool.Errorf(err.Error()), nil
				}
				for _, companyID := range companies {
					items, err := s.accessDB().ListC2Providers(ctx, db.C2ProviderFilter{CompanyID: companyID})
					if err != nil {
						return actool.Errorf(err.Error()), nil
					}
					providers = append(providers, items...)
				}
			}
			providersOut := make([]map[string]any, 0, len(providers))
			listenersOut := make([]map[string]any, 0, limit)
			payloadsOut := make([]map[string]any, 0, limit)
			for _, provider := range providers {
				providersOut = append(providersOut, map[string]any{
					"id":           provider.ID,
					"name":         provider.Name,
					"kind":         provider.Kind,
					"company_id":   provider.CompanyID,
					"company_name": provider.CompanyName,
					"status":       provider.Status,
					"version":      provider.Version,
				})
				if len(listenersOut) < limit {
					listeners, err := s.accessDB().ListC2Listeners(ctx, db.C2ListenerFilter{
						ProviderID: provider.ID,
						Status:     strings.TrimSpace(req.Status),
						Limit:      limit - len(listenersOut),
					})
					if err != nil {
						return actool.Errorf(err.Error()), nil
					}
					for _, listener := range listeners {
						listenersOut = append(listenersOut, c2ListenerToolView(listener))
					}
				}
				if len(payloadsOut) < limit {
					payloads, err := s.accessDB().ListC2Payloads(ctx, db.C2PayloadFilter{
						ProviderID: provider.ID,
						Limit:      limit - len(payloadsOut),
					})
					if err != nil {
						return actool.Errorf(err.Error()), nil
					}
					for _, payload := range payloads {
						payloadsOut = append(payloadsOut, c2PayloadToolView(payload))
					}
				}
			}
			return jsonResult(map[string]any{
				"task_id":   ri.TaskID,
				"providers": providersOut,
				"listeners": listenersOut,
				"payloads":  payloadsOut,
				"count": map[string]int{
					"providers": len(providersOut),
					"listeners": len(listenersOut),
					"payloads":  len(payloadsOut),
				},
			})
		})
}

func (s *Server) toolAccessC2ListenerStart() actool.CoreTool {
	return accessTool("access_c2_listener_start",
		"Start a Sliver listener on a healthy C2 provider. The server enforces C2Operate, task company scope, provider health and records an audit event. HTTP/HTTPS listeners enforce OTP by default; set disable_otp=true only when explicitly required. WG peer IPs are auto-assigned by Sliver when generating payloads.",
		objSchema(map[string]any{
			"provider_id":          map[string]any{"type": "integer", "description": "C2 provider id"},
			"protocol":             map[string]any{"type": "string", "enum": []string{"mtls", "http", "https", "dns", "wg"}, "description": "listener protocol"},
			"host":                 strParam("bind/reachable host (optional; wildcard host requires an explicit c2_url later)"),
			"port":                 map[string]any{"type": "integer", "description": "listener port (protocol default if omitted)"},
			"domain":               strParam("single HTTP/HTTPS domain (optional)"),
			"domains":              map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "DNS listener domains (required for dns)"},
			"acme":                 map[string]any{"type": "boolean", "description": "enable ACME for HTTPS (optional)"},
			"disable_otp":          map[string]any{"type": "boolean", "description": "disable OTP on HTTP/HTTPS listeners (default false)"},
			"long_poll_timeout_ms": map[string]any{"type": "integer", "description": "HTTP/HTTPS long-poll timeout in milliseconds"},
			"long_poll_jitter_ms":  map[string]any{"type": "integer", "description": "HTTP/HTTPS long-poll jitter in milliseconds"},
			"wg_n_port":            map[string]any{"type": "integer", "description": "WG TCP comms port (default 8888)"},
			"wg_key_port":          map[string]any{"type": "integer", "description": "WG key exchange port (default 1337)"},
			"label":                strParam("human-readable listener label (optional)"),
			"reason":               strParam("why this listener is needed (recorded in audit)"),
		}, "provider_id", "protocol"),
		false,
		func(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
			ri, err := s.accessToolTask(ctx)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			var req struct {
				ProviderID        int64    `json:"provider_id"`
				Protocol          string   `json:"protocol"`
				Host              string   `json:"host"`
				Port              int      `json:"port"`
				Domain            string   `json:"domain"`
				Domains           []string `json:"domains"`
				ACME              bool     `json:"acme"`
				DisableOTP        bool     `json:"disable_otp"`
				LongPollTimeoutMS int64    `json:"long_poll_timeout_ms"`
				LongPollJitterMS  int64    `json:"long_poll_jitter_ms"`
				WGNPort           int      `json:"wg_n_port"`
				WGKeyPort         int      `json:"wg_key_port"`
				Label             string   `json:"label"`
				Reason            string   `json:"reason"`
			}
			if err := decodeAccessTool(in, &req); err != nil {
				return actool.Errorf("invalid arguments: " + err.Error()), nil
			}
			user, _, err := s.accessToolC2Control(ctx, ri.TaskID)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			provider, err := s.accessDB().GetC2Provider(ctx, req.ProviderID)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if err := s.accessToolRequireCompanyScope(ctx, ri.TaskID, provider.CompanyID); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			svc, _, err := s.accessPlane()
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			actor, agentKey := s.accessToolActor(ri, tc, user.Username)
			item, err := svc.CreateC2Listener(ctx, postex.C2ListenerRequest{
				ProviderID: req.ProviderID,
				Spec: postex.C2ListenerSpec{
					Protocol:          req.Protocol,
					Host:              req.Host,
					Label:             req.Label,
					Port:              req.Port,
					Domain:            req.Domain,
					Domains:           req.Domains,
					ACME:              req.ACME,
					DisableOTP:        req.DisableOTP,
					LongPollTimeoutMS: req.LongPollTimeoutMS,
					LongPollJitterMS:  req.LongPollJitterMS,
					WGNPort:           req.WGNPort,
					WGKeyPort:         req.WGKeyPort,
				},
				ActorID:     actor,
				ActorUserID: &user.ID,
				Source:      "ai",
				TaskID:      &ri.TaskID,
				AgentKey:    agentKey,
			})
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			s.recordAccessToolAudit(ctx, "c2.listener.started", item.Name, ri.TaskID, user.ID, actor, agentKey, item.CompanyID, map[string]any{
				"listener": c2ListenerToolView(item),
				"reason":   strings.TrimSpace(req.Reason),
			})
			return jsonResult(map[string]any{"task_id": ri.TaskID, "source": "ai", "listener": c2ListenerToolView(item)})
		})
}

func (s *Server) toolAccessC2ListenerStop() actool.CoreTool {
	return accessTool("access_c2_listener_stop",
		"Stop a running Sliver listener by listener_id. Requires C2Operate and SystemAdmin, task company scope and records an audit event. This stops the listener job; it does not kill existing implants/sessions.",
		objSchema(map[string]any{
			"listener_id": map[string]any{"type": "integer", "description": "C2 listener id from access_c2_list"},
			"reason":      strParam("why this listener should be stopped (recorded in audit)"),
		}, "listener_id"),
		false,
		func(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
			ri, err := s.accessToolTask(ctx)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			var req struct {
				ListenerID int64  `json:"listener_id"`
				Reason     string `json:"reason"`
			}
			if err := decodeAccessTool(in, &req); err != nil {
				return actool.Errorf("invalid arguments: " + err.Error()), nil
			}
			if req.ListenerID <= 0 {
				return actool.Errorf("listener_id is required"), nil
			}
			user, perms, err := s.accessToolC2Control(ctx, ri.TaskID)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if err := accessToolRequireC2SystemAdmin(perms, "stop a C2 listener"); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			current, err := s.accessDB().GetC2Listener(ctx, req.ListenerID)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if err := s.accessToolRequireCompanyScope(ctx, ri.TaskID, current.CompanyID); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			actor, agentKey := s.accessToolActor(ri, tc, user.Username)
			if current.Status == "stopped" {
				return jsonResult(map[string]any{
					"task_id":         ri.TaskID,
					"source":          "ai",
					"already_stopped": true,
					"listener":        c2ListenerToolView(current),
				})
			}
			svc, _, err := s.accessPlane()
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			item, err := svc.StopC2Listener(ctx, current.ID, actor)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			s.recordAccessToolAudit(ctx, "c2.listener.stopped", item.Name, ri.TaskID, user.ID, actor, agentKey, item.CompanyID, map[string]any{
				"listener": c2ListenerToolView(item),
				"reason":   strings.TrimSpace(req.Reason),
			})
			return jsonResult(map[string]any{"task_id": ri.TaskID, "source": "ai", "listener": c2ListenerToolView(item)})
		})
}

func (s *Server) toolAccessC2PayloadGenerate() actool.CoreTool {
	return accessTool("access_c2_payload_generate",
		"Generate a Sliver implant payload on a healthy C2 provider and store it in the Suncrow payload catalog. The server enforces C2Operate, task company scope and audit; OTP-capable listeners default to OTP on. If listener_id is supplied the c2_url is derived when omitted. Generation may take minutes; the result is metadata only, never payload bytes.",
		objSchema(map[string]any{
			"provider_id":             map[string]any{"type": "integer", "description": "C2 provider id"},
			"listener_id":             map[string]any{"type": "integer", "description": "optional listener id used to derive c2_url and WG ports"},
			"name":                    strParam("payload build name matching [A-Za-z0-9][A-Za-z0-9_-]{0,63}"),
			"os":                      map[string]any{"type": "string", "enum": []string{"windows", "linux", "darwin", "freebsd", "openbsd"}, "description": "target operating system"},
			"arch":                    map[string]any{"type": "string", "enum": []string{"amd64", "arm64", "386", "arm"}, "description": "target architecture"},
			"format":                  map[string]any{"type": "string", "enum": []string{"executable", "shared_lib", "shellcode", "service"}, "description": "output format (default executable)"},
			"is_beacon":               map[string]any{"type": "boolean", "description": "beacon mode (default true; false = interactive session)"},
			"beacon_interval_seconds": map[string]any{"type": "integer", "description": "beacon interval seconds (default 60)"},
			"beacon_jitter_percent":   map[string]any{"type": "integer", "description": "beacon jitter 0-100"},
			"c2_url":                  strParam("implant C2 URL; optional when listener_id is supplied"),
			"wg_n_port":               map[string]any{"type": "integer", "description": "WireGuard TCP comms port (optional)"},
			"wg_key_port":             map[string]any{"type": "integer", "description": "WireGuard key exchange port (optional)"},
			"wg_peer_tun_ip":          strParam("optional WireGuard peer tunnel IP; omit to let Sliver auto-assign a unique IP"),
			"reason":                  strParam("why this payload is needed (recorded in audit)"),
		}, "provider_id", "name", "os", "arch"),
		false,
		func(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
			ri, err := s.accessToolTask(ctx)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			var req struct {
				ProviderID            int64  `json:"provider_id"`
				ListenerID            int64  `json:"listener_id"`
				Name                  string `json:"name"`
				OS                    string `json:"os"`
				Arch                  string `json:"arch"`
				Format                string `json:"format"`
				IsBeacon              *bool  `json:"is_beacon"`
				BeaconIntervalSeconds int    `json:"beacon_interval_seconds"`
				BeaconJitterPercent   int    `json:"beacon_jitter_percent"`
				C2URL                 string `json:"c2_url"`
				WGNPort               int    `json:"wg_n_port"`
				WGKeyPort             int    `json:"wg_key_port"`
				WGPeerTunIP           string `json:"wg_peer_tun_ip"`
				Reason                string `json:"reason"`
			}
			if err := decodeAccessTool(in, &req); err != nil {
				return actool.Errorf("invalid arguments: " + err.Error()), nil
			}
			user, _, err := s.accessToolC2Control(ctx, ri.TaskID)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			provider, err := s.accessDB().GetC2Provider(ctx, req.ProviderID)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if err := s.accessToolRequireCompanyScope(ctx, ri.TaskID, provider.CompanyID); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if req.ListenerID > 0 {
				listener, err := s.accessDB().GetC2Listener(ctx, req.ListenerID)
				if err != nil {
					return actool.Errorf(err.Error()), nil
				}
				if listener.ProviderID != provider.ID {
					return actool.Errorf("listener does not belong to the selected C2 provider"), nil
				}
				if err := s.accessToolRequireCompanyScope(ctx, ri.TaskID, listener.CompanyID); err != nil {
					return actool.Errorf(err.Error()), nil
				}
			}
			if strings.TrimSpace(req.C2URL) == "" && req.ListenerID <= 0 {
				return actool.Errorf("c2_url is required when listener_id is not supplied"), nil
			}
			beacon := true
			if req.IsBeacon != nil {
				beacon = *req.IsBeacon
			}
			svc, _, err := s.accessPlane()
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			actor, agentKey := s.accessToolActor(ri, tc, user.Username)
			item, err := svc.GenerateC2Payload(ctx, postex.C2PayloadRequest{
				ProviderID: req.ProviderID,
				ListenerID: req.ListenerID,
				Spec: postex.C2PayloadSpec{
					Name:                  req.Name,
					OS:                    req.OS,
					Arch:                  req.Arch,
					Format:                req.Format,
					IsBeacon:              beacon,
					BeaconIntervalSeconds: req.BeaconIntervalSeconds,
					BeaconJitterPercent:   req.BeaconJitterPercent,
					C2URL:                 req.C2URL,
					WGNPort:               req.WGNPort,
					WGKeyPort:             req.WGKeyPort,
					WGPeerTunIP:           req.WGPeerTunIP,
				},
				ActorID:     actor,
				ActorUserID: &user.ID,
				Source:      "ai",
				TaskID:      &ri.TaskID,
				AgentKey:    agentKey,
			})
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			s.recordAccessToolAudit(ctx, "c2.payload.generated", item.Name, ri.TaskID, user.ID, actor, agentKey, item.CompanyID, map[string]any{
				"payload": c2PayloadToolView(item),
				"reason":  strings.TrimSpace(req.Reason),
			})
			return jsonResult(map[string]any{"task_id": ri.TaskID, "source": "ai", "payload": c2PayloadToolView(item)})
		})
}

func (s *Server) toolAccessC2PayloadDelete() actool.CoreTool {
	return accessTool("access_c2_payload_delete",
		"Delete a generated C2 payload from the Suncrow catalog and its Sliver build. Requires C2Operate and SystemAdmin, task company scope and records an audit event. Generated artifacts already staged into a session remain in the action ledger.",
		objSchema(map[string]any{
			"payload_id": map[string]any{"type": "integer", "description": "C2 payload id from access_c2_list"},
			"reason":     strParam("why this payload should be deleted (recorded in audit)"),
		}, "payload_id"),
		false,
		func(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
			ri, err := s.accessToolTask(ctx)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			var req struct {
				PayloadID int64  `json:"payload_id"`
				Reason    string `json:"reason"`
			}
			if err := decodeAccessTool(in, &req); err != nil {
				return actool.Errorf("invalid arguments: " + err.Error()), nil
			}
			if req.PayloadID <= 0 {
				return actool.Errorf("payload_id is required"), nil
			}
			user, perms, err := s.accessToolC2Control(ctx, ri.TaskID)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if err := accessToolRequireC2SystemAdmin(perms, "delete a C2 payload"); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			current, err := s.accessDB().GetC2Payload(ctx, req.PayloadID)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if err := s.accessToolRequireCompanyScope(ctx, ri.TaskID, current.CompanyID); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			svc, _, err := s.accessPlane()
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			actor, agentKey := s.accessToolActor(ri, tc, user.Username)
			item, err := svc.DeleteC2Payload(ctx, current.ID, actor)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			s.recordAccessToolAudit(ctx, "c2.payload.deleted", item.Name, ri.TaskID, user.ID, actor, agentKey, item.CompanyID, map[string]any{
				"payload": c2PayloadToolView(item),
				"reason":  strings.TrimSpace(req.Reason),
			})
			return jsonResult(map[string]any{"task_id": ri.TaskID, "source": "ai", "deleted": true, "payload": c2PayloadToolView(item)})
		})
}

func (s *Server) accessToolStagePayloadArtifact(ctx context.Context, taskID int64, session *db.PostexSession, payloadID int64) (*db.PostexArtifact, *db.C2Payload, *db.User, error) {
	if session == nil {
		return nil, nil, nil, errors.New("access session is required")
	}
	user, _, err := s.accessToolC2Control(ctx, taskID)
	if err != nil {
		return nil, nil, nil, err
	}
	payload, err := s.accessDB().GetC2Payload(ctx, payloadID)
	if err != nil {
		return nil, nil, nil, err
	}
	if payload.CompanyID != session.CompanyID {
		return nil, nil, nil, errors.New("payload does not belong to the session company")
	}
	if err := s.accessToolRequireCompanyScope(ctx, taskID, payload.CompanyID); err != nil {
		return nil, nil, nil, err
	}
	svc, _, err := s.accessPlane()
	if err != nil {
		return nil, nil, nil, err
	}
	if svc.Artifacts == nil || svc.Payloads == nil {
		return nil, nil, nil, errors.New("C2 payload or artifact store is not configured")
	}
	item, reader, err := svc.OpenC2Payload(ctx, payloadID)
	if err != nil {
		return nil, nil, nil, err
	}
	defer reader.Close()
	if item.SizeBytes > postex.MaxArtifactBytes {
		return nil, nil, nil, fmt.Errorf("payload exceeds the %d byte artifact limit", postex.MaxArtifactBytes)
	}
	filename := strings.TrimSpace(item.Filename)
	if filename == "" {
		filename = item.Name + ".bin"
	}
	artifact, err := svc.Artifacts.Put(ctx, session.CompanyID, session.ID, "upload", filename, "application/octet-stream",
		io.LimitReader(reader, postex.MaxArtifactBytes+1))
	if err != nil {
		return nil, nil, nil, err
	}
	if artifact.SHA256 != item.SHA256 {
		_ = svc.Artifacts.Remove(ctx, artifact)
		return nil, nil, nil, errors.New("stored payload blob hash does not match its metadata")
	}
	return artifact, item, user, nil
}

func (s *Server) toolAccessC2PayloadStage() actool.CoreTool {
	return accessTool("access_c2_payload_stage",
		"Stage a generated C2 payload and upload it to a WebShell or C2 session at path. Reuses the artifact store, task scope, C2Operate, L4 upload approval and action ledger. Use access_c2_list for payload_id and access_list for postex_session_id; the upload still requires approval according to policy.",
		objSchema(map[string]any{
			"postex_session_id": map[string]any{"type": "integer", "description": "target Access session id"},
			"payload_id":        map[string]any{"type": "integer", "description": "generated C2 payload id"},
			"path":              strParam("destination file path on the target"),
			"reason":            strParam("why this payload upload is needed (shown to an approver)"),
			"wait_seconds":      map[string]any{"type": "integer", "description": "wait for a terminal result (default 20, max 90)"},
		}, "postex_session_id", "payload_id", "path"),
		false,
		func(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
			ri, err := s.accessToolTask(ctx)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			var req struct {
				PostexSessionID int64  `json:"postex_session_id"`
				PayloadID       int64  `json:"payload_id"`
				Path            string `json:"path"`
				Reason          string `json:"reason"`
				WaitSeconds     int    `json:"wait_seconds"`
			}
			if err := decodeAccessTool(in, &req); err != nil {
				return actool.Errorf("invalid arguments: " + err.Error()), nil
			}
			if req.PayloadID <= 0 {
				return actool.Errorf("payload_id is required"), nil
			}
			if strings.TrimSpace(req.Path) == "" {
				return actool.Errorf("path is required"), nil
			}
			session, err := s.accessToolSession(ctx, ri.TaskID, req.PostexSessionID)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			user, _, err := s.accessToolAuthorizeAction(ctx, ri.TaskID, session)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			artifact, payload, _, err := s.accessToolStagePayloadArtifact(ctx, ri.TaskID, session, req.PayloadID)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			actor, agentKey := s.accessToolActor(ri, tc, user.Username)
			s.recordAccessToolAudit(ctx, "c2.payload.staged", payload.Name, ri.TaskID, user.ID, actor, agentKey, session.CompanyID, map[string]any{
				"payload_id":  payload.ID,
				"artifact_id": artifact.ID,
				"session_id":  session.ID,
				"path":        req.Path,
				"reason":      strings.TrimSpace(req.Reason),
			})
			return s.accessToolFileRequest(ctx, ri, tc, session, "upload", req.Path, "", req.Reason, artifact.ID, req.WaitSeconds)
		})
}
