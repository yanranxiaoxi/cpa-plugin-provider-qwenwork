package cpa

import (
	"encoding/json"
	"gitlab.soraharu.com/XiaoXi/cpa-plugin-provider-qwenwork/internal/pluginapi"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestLoginStartBuildsDeviceURL(t *testing.T) {
	p := NewPlugin(nil)
	raw, err := p.handleAuthLoginStart(nil)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	b, _ := json.Marshal(raw)
	var out struct {
		URL   string `json:"URL"`
		State string `json:"State"`
	}
	_ = json.Unmarshal(b, &out)
	for _, part := range []string{"challenge=", "challenge_method=S256", "client_id=" + oauthClientID, "redirect_uri=", "machine_id="} {
		if !strings.Contains(out.URL, part) {
			t.Fatalf("url missing %s", part)
		}
	}
	if !strings.HasPrefix(out.URL, defaultOrigin+"/device/selectAccounts?") {
		t.Fatalf("bad url prefix: %s", out.URL)
	}
	pr, err := p.handleAuthLoginPoll([]byte(`{"State":"nope"}`))
	if err != nil {
		t.Fatalf("poll: %v", err)
	}
	pb, _ := json.Marshal(pr)
	if !strings.Contains(string(pb), "error") {
		t.Fatalf("expected error status, got %s", pb)
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func mockGateway(t *testing.T, target string) {
	u, err := url.Parse(target)
	if err != nil {
		t.Fatal(err)
	}
	old := httpClient
	httpClient = &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme+"://"+r.URL.Host != defaultOrigin {
			t.Errorf("unexpected gateway host %s", r.URL.Host)
		}
		req := r.Clone(r.Context())
		req.URL.Host = u.Host
		req.URL.Scheme = u.Scheme
		req.Host = u.Host
		return http.DefaultTransport.RoundTrip(req)
	})}
	t.Cleanup(func() { httpClient = old; clear(sessCache) })
}
func TestOAuthLifecycle(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/deviceToken/poll":
			io.WriteString(w, `{"token":"fixture","refresh_token":"renew"}`)
		case "/api/v1/adapter/user/account-context":
			io.WriteString(w, `{"data":{"user":{"id":"42","name":"Tester"}}}`)
		case "/api/v1/deviceToken/refresh":
			io.WriteString(w, `{"token":"updated","refresh_token":"next"}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	mockGateway(t, srv.URL)
	p := NewPlugin(nil)
	start, err := p.handleAuthLoginStart(nil)
	if err != nil {
		t.Fatal(err)
	}
	poll := marshalQwenWorkTest(t, pluginapi.AuthLoginPollRequest{State: start.(pluginapi.AuthLoginStartResponse).State})
	res, err := p.handleAuthLoginPoll(poll)
	if err != nil {
		t.Fatal(err)
	}
	login := res.(pluginapi.AuthLoginPollResponse)
	if login.Status != "success" || login.Auth.Label != "Tester" || login.Auth.FileName != login.Auth.ID+".json" {
		t.Fatal("unexpected login result")
	}
	again, _ := p.handleAuthLoginPoll(poll)
	if again.(pluginapi.AuthLoginPollResponse).Status != "error" {
		t.Fatal("state reused")
	}
	parsed, err := p.handleAuthParse(marshalQwenWorkTest(t, pluginapi.AuthParseRequest{RawJSON: login.Auth.StorageJSON}))
	if err != nil || !parsed.(pluginapi.AuthParseResponse).Handled {
		t.Fatal("cannot reload")
	}
	var doc map[string]any
	if err := json.Unmarshal(login.Auth.StorageJSON, &doc); err != nil {
		t.Fatal(err)
	}
	doc["excluded_models"] = []string{"qwenwork/pro"}
	doc["model_aliases"] = []map[string]string{{"name": "qwenwork/flash", "alias": "fast"}}
	doc["disabled"] = true
	doc["future_field"] = true
	refreshed, err := p.handleAuthRefresh(marshalQwenWorkTest(t, pluginapi.AuthRefreshRequest{AuthID: login.Auth.ID, StorageJSON: marshalQwenWorkTest(t, doc)}))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(refreshed.(pluginapi.AuthRefreshResponse).Auth.StorageJSON, &got); err != nil {
		t.Fatal(err)
	}
	if got["token"] != "updated" || got["refresh_token"] != "next" {
		t.Fatal("rotation failed")
	}
	for _, k := range []string{"excluded_models", "model_aliases", "disabled", "future_field"} {
		if string(marshalQwenWorkTest(t, doc[k])) != string(marshalQwenWorkTest(t, got[k])) {
			t.Fatal(k)
		}
	}
}
func TestRejectLocalAndUnrelatedAuth(t *testing.T) {
	p := NewPlugin(nil)
	for _, s := range []string{`{"type":"qwenwork","auth_kind":"local"}`, `{"type":"other","auth_kind":"oauth","token":"fixture"}`, `{}`} {
		r, err := p.handleAuthParse(marshalQwenWorkTest(t, pluginapi.AuthParseRequest{FileName: "qwenwork-other.json", RawJSON: []byte(s)}))
		if err != nil || r.(pluginapi.AuthParseResponse).Handled {
			t.Fatal("invalid account accepted")
		}
		if _, err := credentialFromStorage([]byte(s)); err == nil {
			t.Fatal("invalid token accepted")
		}
	}
	if nextRefresh(time.Now().Add(-time.Minute).Format(time.RFC3339)).After(time.Now().Add(time.Minute)) {
		t.Fatal("expired credentials should refresh soon")
	}
}
