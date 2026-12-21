package cpa

import (
	"testing"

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

func TestHostOwnsModelRules(t *testing.T) {
	p := NewPlugin(nil)
	for _, tc := range []struct {
		raw  string
		want int
	}{
		{`{"type":"qwenwork","auth_kind":"oauth","token":"fixture","excluded_models":["flash"],"model_aliases":[{"name":"pro","alias":"my-pro"}]}`, 14},
		{`{"type":"qwenwork","auth_kind":"oauth","token":"fixture","disabled":true}`, 0},
		{`{}`, 0},
	} {
		r, err := p.handleModelForAuth(marshalQwenWorkTest(t, pluginapi.AuthModelRequest{StorageJSON: []byte(tc.raw)}))
		if err != nil {
			t.Fatal(err)
		}
		models := r.(pluginapi.ModelResponse).Models
		if len(models) != tc.want || tc.want > 0 && models[0].ID != "flash" {
			t.Fatal("wrong discovery catalog")
		}
	}
}

func TestOnlyUpstreamModelIDs(t *testing.T) {
	if !IsKnownModel("flash") || IsKnownModel("qwenwork/flash") {
		t.Fatal("model IDs must match upstream exactly")
	}
}

func TestAdvertisesBothRegions(t *testing.T) {
	raw, err := NewPlugin(nil).HandleMethod(pluginabi.MethodAuthIdentifier, nil)
	if err != nil {
		t.Fatal(err)
	}
	id := raw.(rpcIdentifierResponse)
	want := map[string]string{ProviderID: "千问办公", IntlProviderID: "QwenWork"}
	if len(id.Entries) != len(want) || len(id.Identifiers) != len(want) || len(id.CredentialProviders) != len(want) {
		t.Fatalf("unexpected identifiers %+v", id)
	}
	for _, e := range id.Entries {
		if want[e.Identifier] != e.Name {
			t.Fatalf("unexpected entry %+v", e)
		}
	}
}
