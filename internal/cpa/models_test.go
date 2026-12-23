package cpa

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gitlab.soraharu.com/XiaoXi/cpa-plugin-provider-qwenwork/assets"
	"gitlab.soraharu.com/XiaoXi/cpa-plugin-provider-qwenwork/internal/pluginabi"
	"gitlab.soraharu.com/XiaoXi/cpa-plugin-provider-qwenwork/internal/pluginapi"
)

func TestRegistrationUsesOAuthModelScope(test *testing.T) {
	plugin := NewPlugin(nil)
	result, err := plugin.HandleMethod(pluginabi.MethodPluginRegister, nil)
	if err != nil {
		test.Fatalf("register plugin: %v", err)
	}
	registration, ok := result.(rpcRegistration)
	if !ok {
		test.Fatalf("expected rpcRegistration, got %T", result)
	}
	if !strings.HasPrefix(registration.Metadata.Logo, "data:image/png;base64,iVBORw0KGgo") {
		test.Fatal("plugin logo must be an embedded PNG data URL")
	}
	if registration.Capabilities.ExecutorModelScope != pluginapi.ExecutorModelScopeOAuth {
		test.Fatalf("model scope = %q, want %q", registration.Capabilities.ExecutorModelScope, pluginapi.ExecutorModelScopeOAuth)
	}
}

func TestStaticModelsAreEmpty(test *testing.T) {
	plugin := NewPlugin(nil)
	result, err := plugin.HandleMethod(pluginabi.MethodModelStatic, nil)
	if err != nil {
		test.Fatalf("static models: %v", err)
	}
	response, ok := result.(pluginapi.ModelResponse)
	if !ok {
		test.Fatalf("expected ModelResponse, got %T", result)
	}
	if len(response.Models) != 0 {
		test.Fatalf("static models must be empty, got %d", len(response.Models))
	}
}

const catalogFixture = `{"schema_version":2,"catalog":[
{"key":"flash","enable":true,"is_vl":true,"max_input_tokens":1000000,"i18n":{"display_name":{"en":"Standard","zh":"标准"},"description":{"en":"Fast","zh":"极速"}},
 "is_reasoning":true,"thinking_policy":{"default_level":"auto","levels":{"auto":{"effort":"high"},"low":{"effort":"low"},"high":{"effort":"max"}}},
 "thinking_config":{"effort":"high"},"model_params":{"reasoning_effort":"medium"},
 "price_factor":0.1,"promotion":{"badge":{"en":"Now Live","zh":"首发上线"},"active":true,"windowStart":"00:00","windowEnd":"23:59","timezone":"Asia/Shanghai"},
 "context_config":{"1M":{"is_default":true,"token_count":1048576},"200K":{"token_count":200000}}},
{"key":"pro","enable":true,"input_modalities":["text","video"],"output_modalities":["text","image"],"max_output_tokens":4096,"supported_parameters":["stream"],"i18n":{"display_name":{"en":"Pro"}}},
{"key":"tts","enable":true,"output_modalities":["audio"]},
{"key":"retired","enable":false,"i18n":{}},
{"key":"flash","enable":true,"i18n":{}}]}`

func TestModelsComeFromCatalog(t *testing.T) {
	for _, r := range regions {
		t.Run(r.ID, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.URL.Path != catalogPath || req.Header.Get("Authorization") != "Bearer fixture" {
					t.Errorf("unexpected catalog request %s", req.URL.Path)
				}
				io.WriteString(w, catalogFixture)
			}))
			defer srv.Close()
			mockGateway(t, srv.URL, r.Origin)
			p := NewPlugin(nil)
			storage := `{"type":"` + r.ID + `","auth_kind":"oauth","token":"fixture","excluded_models":["flash"]}`
			res, err := p.handleModelForAuth(marshalQwenWorkTest(t, pluginapi.AuthModelRequest{StorageJSON: []byte(storage)}))
			if err != nil {
				t.Fatal(err)
			}
			got := res.(pluginapi.ModelResponse)
			name := map[string]string{ProviderID: "标准", IntlProviderID: "Standard"}[r.ID]
			if got.Provider != r.ID || len(got.Models) != 2 || got.Models[0].ID != "flash" || got.Models[1].ID != "pro" {
				t.Fatalf("unexpected catalog %+v", got)
			}
			// CPA, not the plugin, applies file-level exclusions and aliases.
			flash := got.Models[0]
			pro := got.Models[1]
			if flash.Thinking == nil || strings.Join(flash.Thinking.Levels, ",") != "low,high,max" || pro.Thinking != nil {
				t.Fatalf("unexpected thinking: flash=%+v pro=%+v", flash.Thinking, pro.Thinking)
			}
			want := "极速 · reasoning_effort: high · 倍率 0.1× · 首发上线 00:00–23:59 Asia/Shanghai · 上下文 1M（默认） / 200K"
			if r.ID == IntlProviderID {
				want = "Fast · reasoning_effort: high · Price 0.1× · Now Live 00:00–23:59 Asia/Shanghai · Context 1M (default) / 200K"
			}
			if flash.Description != want || flash.Name != "flash" || pro.Description != "" {
				t.Fatalf("unexpected metadata: %+v %+v", flash, pro)
			}
			if pro.MaxCompletionTokens != 4096 || pro.OutputTokenLimit != 4096 || strings.Join(pro.SupportedParameters, ",") != "stream" || strings.Join(pro.SupportedInputModalities, ",") != "text,video" || strings.Join(pro.SupportedOutputModalities, ",") != "text" {
				t.Fatalf("unexpected explicit capabilities: %+v", pro)
			}
			if flash.Type != "qwenwork" || got.Models[1].Type != "qwenwork" || flash.OwnedBy != r.ID {
				t.Fatalf("unexpected model family or region: %+v", got.Models)
			}
			if flash.DisplayName != name || flash.ContextLength != 1000000 || len(flash.SupportedInputModalities) != 2 || got.Models[1].DisplayName != "Pro" {
				t.Fatalf("unexpected model fields %+v", flash)
			}
		})
	}
}

func TestCatalogOptionalMetadata(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{`{"is_reasoning":true,"thinking_config":{"effort":"high"},"model_params":{"reasoning_effort":"medium"}}`, ""},
		{`{"is_reasoning":false,"thinking_policy":{"levels":{"low":{"effort":"low"}}}}`, ""},
		{`{"is_reasoning":true,"thinking_policy":{"levels":{"x":{"effort":" high "},"y":{"effort":"high"},"z":{}}}}`, "high"},
		{`{"promotion":{"active":false,"badge":{"zh":"已结束"}},"context_config":{"1M":{"token_count":0}}}`, ""},
	} {
		var e catalogEntry
		if err := json.Unmarshal([]byte(tc.raw), &e); err != nil {
			t.Fatal(err)
		}
		got := e.thinking(ProviderID)
		if (got != nil) != e.IsReasoning || (got != nil && strings.Join(got.Levels, ",") != tc.want) || strings.Contains(e.description("zh"), "已结束") {
			t.Errorf("%s: thinking=%+v description=%q", tc.raw, got, e.description("zh"))
		}
	}
}

func TestRegionalEffortOverrides(t *testing.T) {
	var e catalogEntry
	if err := json.Unmarshal([]byte(`{"key":"qwen3.8-flash","is_reasoning":true,"thinking_policy":{"levels":{"auto":{"effort":"medium"}}}}`), &e); err != nil {
		t.Fatal(err)
	}
	cn, global := e.thinking(ProviderID), e.thinking(IntlProviderID)
	if !cn.ZeroAllowed || global.ZeroAllowed || strings.Join(cn.Levels, ",") != "medium,high" || len(global.Levels) != 1 {
		t.Fatal("CN-only controls leaked or lost")
	}
}

func TestCatalogFailureKeepsHostModels(t *testing.T) {
	for _, body := range []string{"", `{"catalog":[{"key":"x","enable":false}]}`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if body == "" {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			io.WriteString(w, body)
		}))
		mockGateway(t, srv.URL)
		_, err := NewPlugin(nil).handleModelForAuth(marshalQwenWorkTest(t, pluginapi.AuthModelRequest{StorageJSON: []byte(`{"type":"qwenwork-cn","auth_kind":"oauth","token":"fixture"}`)}))
		srv.Close()
		if err == nil {
			t.Fatal("failed or empty catalog must return an error so CPA keeps its models")
		}
	}
	for _, raw := range []string{`{"type":"qwenwork-cn","auth_kind":"oauth","token":"fixture","disabled":true}`, `{}`} {
		res, err := NewPlugin(nil).handleModelForAuth(marshalQwenWorkTest(t, pluginapi.AuthModelRequest{StorageJSON: []byte(raw)}))
		if err != nil || len(res.(pluginapi.ModelResponse).Models) != 0 {
			t.Fatal("unusable credentials must register no models")
		}
	}
}

func TestAdvertisesBothRegions(t *testing.T) {
	raw, err := NewPlugin(nil).HandleMethod(pluginabi.MethodAuthIdentifier, nil)
	if err != nil {
		t.Fatal(err)
	}
	id := raw.(rpcIdentifierResponse)
	want := map[string]string{ProviderID: "QwenWork (CN)", IntlProviderID: "QwenWork (Global)"}
	if len(id.Entries) != len(want) || len(id.Identifiers) != len(want) || len(id.CredentialProviders) != len(want) {
		t.Fatalf("unexpected identifiers %+v", id)
	}
	for _, e := range id.Entries {
		if want[e.Identifier] != e.Name || !strings.HasPrefix(e.Logo, "data:image/png;base64,") || e.Logo == assets.LogoURL {
			t.Fatalf("unexpected entry %+v", e)
		}
	}
}
