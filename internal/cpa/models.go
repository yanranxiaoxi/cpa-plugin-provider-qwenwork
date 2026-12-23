package cpa

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"gitlab.soraharu.com/XiaoXi/cpa-plugin-provider-qwenwork/internal/pluginapi"
)

// catalogPath is the model catalog the official desktop client reads.
const catalogPath = "/api/desktop/chat-modes"

type catalogEntry struct {
	Key             string   `json:"key"`
	Enable          bool     `json:"enable"`
	IsVL            bool     `json:"is_vl"`
	MaxInputTokens  int64    `json:"max_input_tokens"`
	MaxOutputTokens int64    `json:"max_output_tokens"`
	Inputs          []string `json:"input_modalities"`
	Outputs         []string `json:"output_modalities"`
	Parameters      []string `json:"supported_parameters"`
	I18N            struct {
		DisplayName map[string]string `json:"display_name"`
		Description map[string]string `json:"description"`
	} `json:"i18n"`
}

// fetchModels returns the enabled models of the account's edition. On failure
// it returns an error, and CPA keeps the previously registered models.
func (p *Plugin) fetchModels(cred *credential) ([]pluginapi.ModelInfo, error) {
	var out struct {
		Catalog []catalogEntry `json:"catalog"`
	}
	if err := fetchJSON(p, cred, cred.region.Origin+catalogPath, &out); err != nil {
		return nil, fmt.Errorf("查询模型目录失败: %w", err)
	}
	lang := "zh"
	if cred.region.ID == IntlProviderID {
		lang = "en"
	}
	pick := func(m map[string]string) string { return cmp.Or(m[lang], m["en"], m["zh"]) }
	models := make([]pluginapi.ModelInfo, 0, len(out.Catalog))
	seen := map[string]bool{}
	for _, e := range out.Catalog {
		id := strings.TrimSpace(e.Key)
		if !e.Enable || id == "" || seen[id] || (len(e.Outputs) > 0 && !slices.Contains(e.Outputs, "text")) {
			continue
		}
		seen[id] = true
		inputs := e.Inputs
		if len(inputs) == 0 {
			inputs = []string{"text"}
			if e.IsVL {
				inputs = append(inputs, "image")
			}
		}
		params := e.Parameters
		if params == nil {
			params = []string{"temperature", "top_p", "max_tokens", "stream", "tools", "tool_choice"}
		}
		models = append(models, pluginapi.ModelInfo{
			ID:                         id,
			Object:                     "model",
			OwnedBy:                    cred.region.ID,
			Type:                       "qwenwork",
			DisplayName:                cmp.Or(pick(e.I18N.DisplayName), id),
			Name:                       id,
			Description:                pick(e.I18N.Description),
			ContextLength:              max(e.MaxInputTokens, 0),
			InputTokenLimit:            max(e.MaxInputTokens, 0),
			MaxCompletionTokens:        max(e.MaxOutputTokens, 0),
			OutputTokenLimit:           max(e.MaxOutputTokens, 0),
			SupportedGenerationMethods: []string{"chat"},
			SupportedParameters:        params,
			SupportedInputModalities:   inputs,
			SupportedOutputModalities:  []string{"text"},
		})
	}
	if len(models) == 0 {
		return nil, errors.New("模型目录为空")
	}
	return models, nil
}

func (p *Plugin) handleModelForAuth(raw []byte) (any, error) {
	var req pluginapi.AuthModelRequest
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &req); err != nil {
			return nil, err
		}
	}
	metadataDisabled, _ := req.Metadata["disabled"].(bool)
	cred, err := credentialFromStorage(req.StorageJSON)
	if err != nil || metadataDisabled {
		return pluginapi.ModelResponse{Provider: ProviderID, Models: []pluginapi.ModelInfo{}}, nil
	}
	// Register upstream IDs as-is; CPA applies aliases and exclusions after discovery.
	models, err := p.fetchModels(cred)
	if err != nil {
		return nil, err
	}
	return pluginapi.ModelResponse{Provider: cred.region.ID, Models: models}, nil
}
