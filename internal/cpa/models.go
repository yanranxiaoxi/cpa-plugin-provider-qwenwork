package cpa

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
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
	IsReasoning     bool     `json:"is_reasoning"`
	PriceFactor     *float64 `json:"price_factor"`
	ThinkingConfig  struct {
		Effort string `json:"effort"`
	} `json:"thinking_config"`
	ModelParams struct {
		Effort string `json:"reasoning_effort"`
	} `json:"model_params"`
	ThinkingPolicy struct {
		Default string `json:"default_level"`
		Levels  map[string]struct {
			Effort string `json:"effort"`
		} `json:"levels"`
	} `json:"thinking_policy"`
	Promotion struct {
		Active      bool              `json:"active"`
		Badge       map[string]string `json:"badge"`
		WindowStart string            `json:"windowStart"`
		WindowEnd   string            `json:"windowEnd"`
		Timezone    string            `json:"timezone"`
	} `json:"promotion"`
	ContextConfig map[string]struct {
		Default    bool  `json:"is_default"`
		TokenCount int64 `json:"token_count"`
	} `json:"context_config"`
	I18N struct {
		DisplayName map[string]string `json:"display_name"`
		Description map[string]string `json:"description"`
	} `json:"i18n"`
}

func (e *catalogEntry) thinking(region string) *pluginapi.ThinkingSupport {
	if !e.IsReasoning {
		return nil
	}
	// Policy keys are UI choices, not necessarily the wire effort values.
	var levels []string
	for _, level := range e.ThinkingPolicy.Levels {
		if effort := strings.TrimSpace(level.Effort); effort != "" {
			levels = append(levels, effort)
		}
	}
	if len(levels) == 0 {
		// Preserve client effort on reasoning models even without named presets.
		return &pluginapi.ThinkingSupport{}
	}
	// The desktop presets omit some accepted API levels. CPA validates them
	// before dispatch, so keep the additional levels confirmed on CN.
	if region == ProviderID {
		switch e.Key {
		case "deepseek-flash":
			levels = append(levels, "medium")
		case "qwen3.8-flash":
			levels = append(levels, "high")
		}
	}
	order := []string{"minimal", "low", "medium", "high", "xhigh", "max"}
	slices.SortFunc(levels, func(a, b string) int {
		return cmp.Or(cmp.Compare(slices.Index(order, a), slices.Index(order, b)), strings.Compare(a, b))
	})
	return &pluginapi.ThinkingSupport{Levels: slices.Compact(levels), ZeroAllowed: region == ProviderID && e.Key == "qwen3.8-flash"}
}

func catalogText(lang string, m map[string]string) string {
	return cmp.Or(m[lang], m["en"], m["zh"])
}

func (e *catalogEntry) description(lang string) string {
	price, context, defaultMark := "倍率 ", "上下文 ", "（默认）"
	if lang == "en" {
		price, context, defaultMark = "Price ", "Context ", " (default)"
	}
	var parts []string
	if text := catalogText(lang, e.I18N.Description); text != "" {
		parts = append(parts, text)
	}
	if e.IsReasoning {
		effort := cmp.Or(e.ThinkingPolicy.Levels[e.ThinkingPolicy.Default].Effort, e.ThinkingConfig.Effort, e.ModelParams.Effort)
		if effort != "" {
			parts = append(parts, "reasoning_effort: "+effort)
		}
	}
	if e.PriceFactor != nil && *e.PriceFactor >= 0 {
		parts = append(parts, fmt.Sprintf("%s%g×", price, *e.PriceFactor))
	}
	if p := e.Promotion; p.Active {
		if badge := catalogText(lang, p.Badge); badge != "" {
			if p.WindowStart != "" && p.WindowEnd != "" {
				badge = strings.TrimSpace(badge + " " + p.WindowStart + "–" + p.WindowEnd + " " + p.Timezone)
			}
			parts = append(parts, badge)
		}
	}
	keys := slices.SortedFunc(maps.Keys(e.ContextConfig), func(a, b string) int {
		return cmp.Or(cmp.Compare(e.ContextConfig[b].TokenCount, e.ContextConfig[a].TokenCount), strings.Compare(a, b))
	})
	var tiers []string
	for _, key := range keys {
		tier := e.ContextConfig[key]
		if tier.TokenCount <= 0 || strings.TrimSpace(key) == "" {
			continue
		}
		if tier.Default {
			key += defaultMark
		}
		tiers = append(tiers, key)
	}
	if len(tiers) > 0 {
		parts = append(parts, context+strings.Join(tiers, " / "))
	}
	return strings.Join(parts, " · ")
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
			if e.IsReasoning {
				params = append(params, "reasoning_effort")
			}
		}
		models = append(models, pluginapi.ModelInfo{
			ID:                         id,
			Object:                     "model",
			OwnedBy:                    cred.region.ID,
			Type:                       "qwenwork",
			DisplayName:                cmp.Or(catalogText(lang, e.I18N.DisplayName), id),
			Name:                       id,
			Description:                e.description(lang),
			Thinking:                   e.thinking(cred.region.ID),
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
