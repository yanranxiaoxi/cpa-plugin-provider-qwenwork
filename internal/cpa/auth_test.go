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

func startLogin(t *testing.T, p *Plugin, provider string) pluginapi.AuthLoginStartResponse {
	t.Helper()
	raw, err := p.handleAuthLoginStart(marshalQwenWorkTest(t, pluginapi.AuthLoginStartRequest{Provider: provider}))
	if err != nil {
		t.Fatalf("start %s: %v", provider, err)
	}
	return raw.(pluginapi.AuthLoginStartResponse)
}

func TestLoginStartBuildsDeviceURL(t *testing.T) {
	p := NewPlugin(nil)
	for _, r := range regions {
		out := startLogin(t, p, r.ID)
		u, err := url.Parse(out.URL)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		if out.Provider != r.ID || u.Scheme+"://"+u.Host != r.Origin || u.Path != "/device/selectAccounts" ||
			q.Get("client_id") != r.ClientID || q.Get("redirect_uri") != r.Redirect || q.Get("challenge_method") != "S256" ||
			q.Get("challenge") == "" || q.Get("machine_id") == "" || q.Get("nonce") != out.State {
			t.Fatalf("%s: bad device URL %s", r.ID, out.URL)
		}
	}
	if regions[0].ClientID == regions[1].ClientID || regions[0].Redirect == regions[1].Redirect {
		t.Fatal("regions must not share OAuth client settings")
	}
	if _, err := p.handleAuthLoginStart(marshalQwenWorkTest(t, pluginapi.AuthLoginStartRequest{Provider: "other"})); err == nil {
		t.Fatal("unknown provider accepted")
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

// mockGateway routes requests for origin (China by default) to target and
// fails on any other host, proving which region a request used.
func mockGateway(t *testing.T, target string, origin ...string) {
	u, err := url.Parse(target)
	if err != nil {
		t.Fatal(err)
	}
	want := regions[0].Origin
	if len(origin) > 0 {
		want = origin[0]
	}
	old := httpClient
	httpClient = &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme+"://"+r.URL.Host != want {
			t.Errorf("unexpected gateway host %s, want %s", r.URL.Host, want)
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
	for _, r := range regions {
		t.Run(r.ID, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				switch req.URL.Path {
				case "/api/v1/deviceToken/poll":
					io.WriteString(w, `{"token":"fixture","refresh_token":"renew"}`)
				case "/api/v1/adapter/user/account-context":
					io.WriteString(w, `{"data":{"user":{"id":"42","name":"Tester"}}}`)
				case "/api/v1/deviceToken/refresh":
					var body map[string]string
					if json.NewDecoder(req.Body).Decode(&body) != nil || body["client_id"] != r.ClientID || body["redirect_uri"] != r.Redirect {
						t.Errorf("refresh used wrong client settings: %v", body)
					}
					io.WriteString(w, `{"token":"updated","refresh_token":"next"}`)
				default:
					t.Errorf("unexpected request %s", req.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			mockGateway(t, srv.URL, r.Origin)
			p := NewPlugin(nil)
			poll := marshalQwenWorkTest(t, pluginapi.AuthLoginPollRequest{State: startLogin(t, p, r.ID).State})
			res, err := p.handleAuthLoginPoll(poll)
			if err != nil {
				t.Fatal(err)
			}
			login := res.(pluginapi.AuthLoginPollResponse)
			var stored credentialFile
			_ = json.Unmarshal(login.Auth.StorageJSON, &stored)
			if login.Status != "success" || login.Auth.Label != "Tester" || login.Auth.Provider != r.ID ||
				stored.Type != r.ID || !strings.HasPrefix(login.Auth.ID, r.ID+"-") || login.Auth.FileName != login.Auth.ID+".json" {
				t.Fatalf("unexpected login result %+v", login.Auth)
			}
			again, _ := p.handleAuthLoginPoll(poll)
			if again.(pluginapi.AuthLoginPollResponse).Status != "error" {
				t.Fatal("state reused")
			}
			parsed, err := p.handleAuthParse(marshalQwenWorkTest(t, pluginapi.AuthParseRequest{RawJSON: login.Auth.StorageJSON}))
			if err != nil || !parsed.(pluginapi.AuthParseResponse).Handled || parsed.(pluginapi.AuthParseResponse).Auth.Provider != r.ID {
				t.Fatal("cannot reload")
			}
			var doc map[string]any
			if err := json.Unmarshal(login.Auth.StorageJSON, &doc); err != nil {
				t.Fatal(err)
			}
			doc["excluded_models"] = []string{"pro"}
			doc["model_aliases"] = []map[string]string{{"name": "flash", "alias": "fast"}}
			doc["disabled"] = true
			doc["future_field"] = true
			refreshed, err := p.handleAuthRefresh(marshalQwenWorkTest(t, pluginapi.AuthRefreshRequest{AuthID: login.Auth.ID, StorageJSON: marshalQwenWorkTest(t, doc)}))
			if err != nil {
				t.Fatal(err)
			}
			if refreshed.(pluginapi.AuthRefreshResponse).Auth.Provider != r.ID {
				t.Fatal("refresh changed provider")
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
		})
	}
}
func TestRejectLocalAndUnrelatedAuth(t *testing.T) {
	p := NewPlugin(nil)
	for _, s := range []string{`{"type":"qwenwork-cn","auth_kind":"local"}`, `{"type":"other","auth_kind":"oauth","token":"fixture"}`, `{}`} {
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
