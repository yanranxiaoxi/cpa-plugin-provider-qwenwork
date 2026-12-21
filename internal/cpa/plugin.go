package cpa

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"gitlab.soraharu.com/XiaoXi/cpa-plugin-provider-qwenwork/assets"
	"gitlab.soraharu.com/XiaoXi/cpa-plugin-provider-qwenwork/internal/pluginabi"
	"gitlab.soraharu.com/XiaoXi/cpa-plugin-provider-qwenwork/internal/pluginapi"
)

// ProviderID is the China edition (qwenwork.cn); IntlProviderID is the
// global edition (qwenwork.ai). Both share one plugin and model catalog.
const (
	ProviderID     = "qwenwork-cn"
	IntlProviderID = "qwenwork-global"
)

var Version = "0.1.0-dev"

type HostCallFunc func(method string, payload []byte) ([]byte, error)

type rpcRegistration struct {
	SchemaVersion uint32             `json:"schema_version"`
	Metadata      pluginapi.Metadata `json:"metadata"`
	Capabilities  rpcCapabilities    `json:"capabilities"`
}

type rpcCapabilities struct {
	ModelProvider         bool                         `json:"model_provider"`
	AuthProvider          bool                         `json:"auth_provider"`
	Executor              bool                         `json:"executor"`
	ExecutorModelScope    pluginapi.ExecutorModelScope `json:"executor_model_scope,omitempty"`
	ExecutorInputFormats  []string                     `json:"executor_input_formats,omitempty"`
	ExecutorOutputFormats []string                     `json:"executor_output_formats,omitempty"`
	QuotaProvider         bool                         `json:"quota_provider"`
}

type rpcIdentifierResponse struct {
	Identifier          string                        `json:"identifier"`
	Identifiers         []string                      `json:"identifiers,omitempty"`
	CredentialProviders []string                      `json:"credential_providers,omitempty"`
	Entries             []pluginapi.AuthProviderEntry `json:"entries,omitempty"`
}

type Plugin struct {
	mu       sync.RWMutex
	ctx      context.Context
	cancel   context.CancelFunc
	hostCall HostCallFunc
}

func NewPlugin(hostCall HostCallFunc) *Plugin {
	ctx, cancel := context.WithCancel(context.Background())
	return &Plugin{ctx: ctx, cancel: cancel, hostCall: hostCall}
}

func (p *Plugin) SetHostCall(fn HostCallFunc) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.hostCall = fn
}

func (p *Plugin) callHost(method string, req any) ([]byte, error) {
	p.mu.RLock()
	fn := p.hostCall
	p.mu.RUnlock()
	if fn == nil {
		return nil, fmt.Errorf("hostCall is nil")
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	return fn(method, payload)
}

func (p *Plugin) emitStreamChunk(streamID string, payload []byte) error {
	_, err := p.callHost(pluginabi.MethodHostStreamEmit, map[string]any{"stream_id": streamID, "payload": payload})
	return err
}

func (p *Plugin) closeStream(streamID string, streamErr error) error {
	req := map[string]any{"stream_id": streamID}
	if streamErr != nil {
		req["error"] = streamErr.Error()
		var detail *pluginabi.Error
		if errors.As(streamErr, &detail) && detail != nil {
			req["error_detail"] = detail
		}
	}
	_, err := p.callHost(pluginabi.MethodHostStreamClose, req)
	return err
}

func (p *Plugin) HandleMethod(method string, raw []byte) (any, error) {
	switch method {
	case pluginabi.MethodPluginRegister, pluginabi.MethodPluginReconfigure:
		return p.handleRegister(raw)
	case pluginabi.MethodPluginQuiesce:
		return map[string]any{"quiesced": true}, nil
	case pluginabi.MethodPluginShutdown:
		p.cancel()
		return map[string]any{"shutdown": true}, nil
	case pluginabi.MethodAuthIdentifier:
		return rpcIdentifierResponse{Identifier: ProviderID, Identifiers: providerIDs(), CredentialProviders: providerIDs(), Entries: authEntries()}, nil
	case pluginabi.MethodAuthParse:
		return p.handleAuthParse(raw)
	case pluginabi.MethodAuthRefresh:
		return p.handleAuthRefresh(raw)
	case pluginabi.MethodAuthLoginStart:
		return p.handleAuthLoginStart(raw)
	case pluginabi.MethodAuthLoginPoll:
		return p.handleAuthLoginPoll(raw)
	case pluginabi.MethodModelStatic:
		return p.handleModelStatic(raw)
	case pluginabi.MethodModelForAuth:
		return p.handleModelForAuth(raw)
	case pluginabi.MethodExecutorIdentifier:
		return rpcIdentifierResponse{Identifier: ProviderID, Identifiers: providerIDs()}, nil
	case pluginabi.MethodExecutorExecute:
		return p.handleExecute(raw)
	case pluginabi.MethodExecutorExecuteStream:
		return p.handleExecuteStream(raw)
	case pluginabi.MethodExecutorCountTokens:
		return map[string]any{"tokens": 0}, nil
	case pluginabi.MethodQuotaIdentifier:
		return p.handleQuotaIdentifier()
	case pluginabi.MethodQuotaDescribe:
		return p.handleQuotaDescribe()
	case pluginabi.MethodQuotaFetch:
		return p.handleQuotaFetch(raw)
	default:
		return nil, fmt.Errorf("unsupported method: %s", method)
	}
}

func (p *Plugin) handleRegister(raw []byte) (any, error) {
	return rpcRegistration{
		SchemaVersion: pluginabi.SchemaVersion,
		Metadata: pluginapi.Metadata{
			Name: "QwenWork Provider", Version: Version, Author: "XiaoXi",
			GitHubRepository: "https://gitlab.soraharu.com/XiaoXi/cpa-plugin-provider-qwenwork",
			Logo:             assets.LogoURL,
		},
		Capabilities: rpcCapabilities{
			ModelProvider:         true,
			AuthProvider:          true,
			Executor:              true,
			ExecutorModelScope:    pluginapi.ExecutorModelScopeOAuth,
			ExecutorInputFormats:  []string{"chat-completions"},
			ExecutorOutputFormats: []string{"chat-completions"},
			QuotaProvider:         true,
		},
	}, nil
}

func (p *Plugin) handleModelStatic(raw []byte) (any, error) {
	return pluginapi.ModelResponse{Provider: ProviderID, Models: []pluginapi.ModelInfo{}}, nil
}

// authEntries adds one OAuth login card per region, with the frameless mark.
func authEntries() []pluginapi.AuthProviderEntry {
	out := make([]pluginapi.AuthProviderEntry, len(regions))
	for i, r := range regions {
		out[i] = pluginapi.AuthProviderEntry{Identifier: r.ID, Name: r.Name, Logo: assets.OAuthLogoURL}
	}
	return out
}
