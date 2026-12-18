package agent

import (
	"errors"
	"fmt"
	"strings"

	"github.com/LCUstiEcho/suncrow-legacy-agent/link"
)

// effectiveConnectProxy resolves the outbound proxy for one command. cliValue
// already includes the SUNCROW_CONNECT_PROXY default when invoked from the CLI;
// persisted is the optional agent.json.connect_proxy value.
func effectiveConnectProxy(cliValue, persisted string) string {
	if value := strings.TrimSpace(cliValue); value != "" {
		return value
	}
	return strings.TrimSpace(persisted)
}

func connectProxyDialer(value string) (*link.ProxyDialer, link.DialContextFunc, error) {
	dialer, err := link.ParseProxy(value)
	if err != nil {
		return nil, nil, err
	}
	if dialer == nil {
		return nil, nil, nil
	}
	return dialer, dialer.DialContext, nil
}

// SaveConnectProxy validates and persists value in agent.json. "direct" (or
// none/off) clears the persisted proxy; an empty value is rejected because
// --persist-proxy requires an explicit proxy value.
func SaveConnectProxy(dataDir, value string) error {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return errors.New("proxy value is required to persist (use --proxy <url> or --proxy direct)")
	}
	normalized, err := link.NormalizeProxy(raw)
	if err != nil {
		return fmt.Errorf("--proxy: %w", err)
	}
	identity, _, _, err := loadIdentity(dataDir)
	if err != nil {
		return err
	}
	if identity.ConnectProxy == normalized {
		return nil
	}
	identity.ConnectProxy = normalized
	return saveIdentity(dataDir, identity)
}
