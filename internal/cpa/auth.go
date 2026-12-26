package cpa

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"gitlab.soraharu.com/XiaoXi/cpa-plugin-provider-qwenwork/internal/pluginabi"
	"gitlab.soraharu.com/XiaoXi/cpa-plugin-provider-qwenwork/internal/pluginapi"
)

const deviceFlowTTL = 5 * time.Minute

type loginState struct {
	region    region
	verifier  string
	machineID string
	createdAt time.Time
}

var (
	loginMu sync.Mutex
	logins  = map[string]*loginState{}
)

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

func newPKCE() (verifier, challenge string) {
	var b [48]byte
	_, _ = rand.Read(b[:])
	verifier = base64.RawURLEncoding.EncodeToString(b[:])
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return
}

func sweepLogins() {
	loginMu.Lock()
	defer loginMu.Unlock()
	now := time.Now()
	for k, v := range logins {
		if now.Sub(v.createdAt) > deviceFlowTTL {
			delete(logins, k)
		}
	}
}

func (p *Plugin) handleAuthLoginStart(raw []byte) (any, error) {
	var req pluginapi.AuthLoginStartRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, fmt.Errorf("decode auth.login.start: %w", err)
	}
	r, ok := regionOf(req.Provider)
	if !ok {
		return nil, pluginabi.NewError("unknown_provider", "unknown qwenwork login: "+req.Provider, http.StatusBadRequest)
	}
	sweepLogins()
	verifier, challenge := newPKCE()
	nonce := newUUID()
	machineID := newUUID()

	loginMu.Lock()
	logins[nonce] = &loginState{region: r, verifier: verifier, machineID: machineID, createdAt: time.Now()}
	loginMu.Unlock()

	q := url.Values{}
	q.Set("challenge", challenge)
	q.Set("challenge_method", "S256")
	q.Set("nonce", nonce)
	q.Set("machine_id", machineID)
	q.Set("client_id", r.ClientID)
	q.Set("redirect_uri", r.Redirect)

	deviceURL := r.Origin + "/device/selectAccounts?" + q.Encode()
	return pluginapi.AuthLoginStartResponse{
		Provider:  r.ID,
		URL:       deviceURL,
		State:     nonce,
		ExpiresAt: time.Now().Add(deviceFlowTTL),
		Metadata:  map[string]any{"machine_id": machineID},
	}, nil
}

func (p *Plugin) handleAuthLoginPoll(raw []byte) (any, error) {
	var req pluginapi.AuthLoginPollRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, fmt.Errorf("decode auth.login.poll: %w", err)
	}
	loginMu.Lock()
	st := logins[req.State]
	loginMu.Unlock()
	if st == nil {
		return pluginapi.AuthLoginPollResponse{Status: pluginapi.AuthLoginStatusError, Message: "登录已失效，请重新发起"}, nil
	}
	if time.Since(st.createdAt) > deviceFlowTTL {
		loginMu.Lock()
		delete(logins, req.State)
		loginMu.Unlock()
		return pluginapi.AuthLoginPollResponse{Status: pluginapi.AuthLoginStatusError, Message: "登录超时（5 分钟），请重新发起"}, nil
	}

	q := url.Values{}
	q.Set("nonce", req.State)
	q.Set("verifier", st.verifier)
	q.Set("challenge_method", "S256")
	httpReq, err := http.NewRequest(http.MethodGet, st.region.Origin+"/api/v1/deviceToken/poll?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("accept", "application/json")
	httpReq.Header.Set("x-request-id", newUUID())
	httpReq.Header.Set("user-agent", "QwenWork/"+clientVersion)
	for k, v := range clientHeaders() {
		httpReq.Header.Set(k, v)
	}
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return pluginapi.AuthLoginPollResponse{Status: pluginapi.AuthLoginStatusPending, Message: "网络错误，继续等待"}, nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return pluginapi.AuthLoginPollResponse{Status: pluginapi.AuthLoginStatusPending, Message: "等待浏览器完成登录"}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return pluginapi.AuthLoginPollResponse{Status: pluginapi.AuthLoginStatusError, Message: fmt.Sprintf("授权失败 HTTP %d", resp.StatusCode)}, nil
	}
	var out struct {
		Token            string `json:"token"`
		DeviceToken      string `json:"device_token"`
		RefreshToken     string `json:"refresh_token"`
		ExpiresAt        string `json:"expires_at"`
		RefreshExpiresAt string `json:"refresh_token_expires_at"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return pluginapi.AuthLoginPollResponse{Status: pluginapi.AuthLoginStatusError, Message: "解析取票响应失败: " + err.Error()}, nil
	}
	token := out.Token
	if token == "" {
		token = out.DeviceToken
	}
	if token == "" {
		return pluginapi.AuthLoginPollResponse{Status: pluginapi.AuthLoginStatusPending, Message: "等待浏览器完成登录"}, nil
	}
	if out.RefreshToken == "" {
		return pluginapi.AuthLoginPollResponse{Status: pluginapi.AuthLoginStatusError, Message: "取票响应缺少 refresh_token"}, nil
	}
	r := st.region
	uid, label := fetchUserIdentity(r, token)
	suffix := shortHash(token)
	if uid != "" {
		suffix = shortHash(uid)
	}
	accountID := r.ID + "-" + suffix
	displayLabel := firstNonEmpty(label, r.Name)
	cred := credentialFile{
		Type:             r.ID,
		Provider:         r.ID,
		OAuthProvider:    r.ID,
		AuthKind:         "oauth",
		AccountID:        accountID,
		UpdatedAt:        time.Now().Format(time.RFC3339),
		Token:            token,
		RefreshToken:     out.RefreshToken,
		ExpiresAt:        out.ExpiresAt,
		RefreshExpiresAt: out.RefreshExpiresAt,
		MachineID:        st.machineID,
		UID:              uid,
		Label:            displayLabel,
		Name:             r.Name + " OAuth（" + displayLabel + "）",
		DisplayName:      displayLabel,
		KeySource:        "oauth",
	}
	rawStorage, _ := json.Marshal(cred)
	auth := pluginapi.AuthData{
		Provider:    r.ID,
		ID:          accountID,
		FileName:    accountID + ".json",
		Label:       displayLabel,
		StorageJSON: rawStorage,
	}
	cred.configureAuth(&auth, time.Now())
	loginMu.Lock()
	if logins[req.State] != st || time.Since(st.createdAt) >= deviceFlowTTL {
		loginMu.Unlock()
		return pluginapi.AuthLoginPollResponse{Status: pluginapi.AuthLoginStatusError, Message: "登录已失效，请重新发起"}, nil
	}
	delete(logins, req.State)
	loginMu.Unlock()
	return pluginapi.AuthLoginPollResponse{Status: pluginapi.AuthLoginStatusSuccess, Message: "登录成功", Auth: auth}, nil
}

func (p *Plugin) handleAuthParse(raw []byte) (any, error) {
	var req pluginapi.AuthParseRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, fmt.Errorf("decode auth.parse: %w", err)
	}
	if len(req.RawJSON) == 0 {
		return pluginapi.AuthParseResponse{Handled: false}, nil
	}
	var doc credentialFile
	if err := json.Unmarshal(req.RawJSON, &doc); err != nil {
		return pluginapi.AuthParseResponse{Handled: false}, nil
	}
	if !doc.valid() {
		return pluginapi.AuthParseResponse{}, nil
	}
	r, _ := regionOf(doc.Type)
	id := doc.AccountID
	if id == "" {
		id = r.ID + "-" + shortHash(firstNonEmpty(doc.UID, doc.Token))
	}
	fileName := req.FileName
	label := firstNonEmpty(doc.DisplayName, doc.Label, r.Name)
	if fileName == "" || !strings.HasSuffix(fileName, ".json") {
		fileName = id + ".json"
	}
	auth := pluginapi.AuthData{
		Provider:    r.ID,
		ID:          id,
		FileName:    fileName,
		Label:       label,
		Disabled:    doc.Disabled,
		StorageJSON: req.RawJSON,
	}
	doc.configureAuth(&auth, time.Now())
	return pluginapi.AuthParseResponse{Handled: true, Auth: auth}, nil
}

func (p *Plugin) handleAuthRefresh(raw []byte) (any, error) {
	var req pluginapi.AuthRefreshRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, fmt.Errorf("decode auth.refresh: %w", err)
	}
	var doc credentialFile
	if json.Unmarshal(req.StorageJSON, &doc) != nil || !doc.valid() || !doc.canRefresh(time.Now()) {
		return nil, fmt.Errorf("请重新授权千问办公")
	}
	r, _ := regionOf(doc.Type)
	body, _ := json.Marshal(map[string]any{
		"refresh_token": doc.RefreshToken,
		"client_id":     r.ClientID,
		"redirect_uri":  r.Redirect,
	})
	httpReq, err := http.NewRequest(http.MethodPost, r.Origin+"/api/v1/deviceToken/refresh", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("content-type", "application/json")
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, pluginabi.NewError("refresh_failed", fmt.Sprintf("刷新失败 HTTP %d", resp.StatusCode), http.StatusBadGateway)
	}
	var out struct {
		Token            string `json:"token"`
		DeviceToken      string `json:"device_token"`
		RefreshToken     string `json:"refresh_token"`
		ExpiresAt        string `json:"expires_at"`
		RefreshExpiresAt string `json:"refresh_token_expires_at"`
	}
	if err := json.Unmarshal(respBody, &out); err != nil {
		return nil, fmt.Errorf("parse refresh response: %w", err)
	}
	token := firstNonEmpty(out.Token, out.DeviceToken)
	if token == "" {
		return nil, pluginabi.NewError("refresh_failed", "刷新响应缺少 token", http.StatusBadGateway)
	}
	if strings.TrimSpace(out.RefreshToken) != "" {
		if out.RefreshToken != doc.RefreshToken {
			// The previous refresh token's deadline does not belong to its replacement.
			doc.RefreshExpiresAt = ""
		}
		doc.RefreshToken = out.RefreshToken
	}
	doc.Token = token
	doc.ExpiresAt = out.ExpiresAt
	if out.RefreshExpiresAt != "" {
		doc.RefreshExpiresAt = out.RefreshExpiresAt
	}
	doc.UpdatedAt = time.Now().Format(time.RFC3339)
	// Preserve host-specific rules and future fields without re-encoding JSON numbers.
	var saved map[string]json.RawMessage
	if err := json.Unmarshal(req.StorageJSON, &saved); err != nil {
		return nil, err
	}
	if doc.AccountID == "" && req.AuthID != "" {
		// Legacy files may derive their identity from the device token itself.
		saved["account_id"], _ = json.Marshal(req.AuthID)
	}
	for k, v := range map[string]string{"token": doc.Token, "expires_at": doc.ExpiresAt, "refresh_token": doc.RefreshToken, "refresh_token_expires_at": doc.RefreshExpiresAt, "updated_at": doc.UpdatedAt} {
		saved[k], _ = json.Marshal(v)
	}
	rawStorage, err := json.Marshal(saved)
	if err != nil {
		return nil, err
	}
	auth := pluginapi.AuthData{
		Provider: r.ID, ID: req.AuthID, Disabled: doc.Disabled,
		Label: firstNonEmpty(doc.DisplayName, doc.Label, r.Name), StorageJSON: rawStorage,
	}
	doc.configureAuth(&auth, time.Now())
	return pluginapi.AuthRefreshResponse{Auth: auth, NextRefreshAfter: auth.NextRefreshAfter}, nil
}

func fetchUserIdentity(r region, token string) (uid, label string) {
	req, err := http.NewRequest(http.MethodGet, r.Origin+"/api/v1/adapter/user/account-context?include=user,plan,quota", nil)
	if err != nil {
		return "", ""
	}
	req.Header.Set("authorization", "Bearer "+token)
	req.Header.Set("accept", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", ""
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var out struct {
		Data struct {
			User struct {
				ID       string `json:"id"`
				Name     string `json:"name"`
				Username string `json:"username"`
			} `json:"user"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", ""
	}
	return out.Data.User.ID, firstNonEmpty(out.Data.User.Name, out.Data.User.Username)
}

func (doc credentialFile) canRefresh(now time.Time) bool {
	deadline, err := time.Parse(time.RFC3339, doc.RefreshExpiresAt)
	return strings.TrimSpace(doc.RefreshToken) != "" && (err != nil || deadline.After(now))
}

func (doc credentialFile) configureAuth(auth *pluginapi.AuthData, now time.Time) {
	auth.Metadata = map[string]any{"uid": doc.UID, "auth_kind": doc.AuthKind, "note": doc.Note}
	if doc.MachineID != "" {
		auth.Metadata["machine_id"] = doc.MachineID
	}
	auth.Attributes = map[string]string{"auth_provider": doc.Type}
	if !doc.canRefresh(now) {
		return
	}
	// CPA selects bulk refresh from Metadata, not StorageJSON. After a successful
	// renewal CPA clears NextRefreshAfter and uses min(last+interval, expiry-interval).
	// Keep the deadlines in StorageJSON only; publish the computed interval once.
	auth.Metadata["refresh_token"] = doc.RefreshToken
	interval := refreshInterval(doc, now)
	auth.Attributes["refresh_interval"] = interval.String()
	auth.NextRefreshAfter = now.Add(interval)
}

func refreshInterval(doc credentialFile, now time.Time) time.Duration {
	interval := 50 * time.Minute
	if expiry, err := time.Parse(time.RFC3339, doc.ExpiresAt); err == nil {
		interval = refreshDelay(expiry.Sub(now))
	}
	if expiry, err := time.Parse(time.RFC3339, doc.RefreshExpiresAt); err == nil {
		interval = min(interval, refreshDelay(expiry.Sub(now)))
	}
	return interval
}

func refreshDelay(remaining time.Duration) time.Duration {
	return max(time.Second, remaining-min(10*time.Minute, remaining/2))
}

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:10])
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
