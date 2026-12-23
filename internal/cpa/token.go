package cpa

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	clientVersion  = "2.1.0"
	releaseVersion = "2.1.0-26111906"
	clientBuild    = "26111906"
)

// region is one QwenWork deployment. Values come from the official desktop clients.
type region struct{ ID, Name, Origin, ClientID, Redirect string }

var regions = []region{
	{ProviderID, "QwenWork (CN)", "https://gateway.qwenwork.cn", "e883ade2-e6e3-4d6d-adf7-f92ceff5fdcb", "qwenwork-cn://"},
	{IntlProviderID, "QwenWork (Global)", "https://gateway.qwenwork.ai", "cc65e5fc-05bd-4f5d-a4e8-0df19aa3d75a", "qwenwork://"},
}

func regionOf(id string) (region, bool) {
	for _, r := range regions {
		if r.ID == id {
			return r, true
		}
	}
	return region{}, false
}

func providerIDs() []string {
	ids := make([]string, len(regions))
	for i, r := range regions {
		ids[i] = r.ID
	}
	return ids
}

// credentialFile is the on-disk shape shared with the host auth store.
type credentialFile struct {
	Type             string `json:"type"`
	Provider         string `json:"provider"`
	OAuthProvider    string `json:"oauth_provider"`
	AuthKind         string `json:"auth_kind"`
	AccountID        string `json:"account_id"`
	Disabled         bool   `json:"disabled"`
	UpdatedAt        string `json:"updated_at"`
	Token            string `json:"token"`
	RefreshToken     string `json:"refresh_token"`
	ExpiresAt        string `json:"expires_at"`
	RefreshExpiresAt string `json:"refresh_token_expires_at"`
	MachineID        string `json:"machine_id"`
	UID              string `json:"uid"`
	Label            string `json:"label"`
	Name             string `json:"name"`
	DisplayName      string `json:"display_name"`
	KeySource        string `json:"key_source"`
	Note             string `json:"note"`
}

func (f credentialFile) valid() bool {
	_, ok := regionOf(f.Type)
	return ok && f.AuthKind == "oauth" && strings.TrimSpace(f.Token) != ""
}

type credential struct {
	token  string
	region region
}

func credentialFromStorage(raw []byte) (*credential, error) {
	var f credentialFile
	if json.Unmarshal(raw, &f) != nil || !f.valid() || f.Disabled {
		return nil, errors.New("请在 OAuth 登录页授权千问办公")
	}
	r, _ := regionOf(f.Type)
	return &credential{token: f.Token, region: r}, nil
}
func (c *credential) key() string {
	sum := sha256.Sum256([]byte(c.token))
	return hex.EncodeToString(sum[:])
}

type sessionTicket struct {
	AccessToken string
	BaseURL     string
	ExpiresAt   time.Time
}

var (
	sessMu    sync.Mutex
	sessCache = map[string]*sessionTicket{}
)

var httpClient = &http.Client{Timeout: 30 * time.Second}

func ensureSessionFor(cred *credential) (*sessionTicket, error) {
	key := cred.key()
	sessMu.Lock()
	defer sessMu.Unlock()
	cutoff := time.Now().Add(time.Minute)
	for id, ticket := range sessCache {
		if !ticket.ExpiresAt.After(cutoff) {
			delete(sessCache, id)
		}
	}
	if t := sessCache[key]; t != nil {
		return t, nil
	}
	return mintLocked(cred, key)
}

func mintLocked(cred *credential, key string) (*sessionTicket, error) {
	req, err := http.NewRequest(http.MethodPost, cred.region.Origin+"/api/desktop-sessions", bytes.NewReader([]byte("{}")))
	if err != nil {
		return nil, err
	}
	req.Header.Set("authorization", "Bearer "+cred.token)
	req.Header.Set("content-type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return nil, fmt.Errorf("desktop-sessions HTTP %d", resp.StatusCode)
	}
	var out struct {
		AccessToken string `json:"access_token"`
		BaseURL     string `json:"base_url"`
		ExpiresAtMS int64  `json:"expires_at_ms"`
		TTLMS       int64  `json:"ttl_ms"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("parse desktop-sessions: %w", err)
	}
	if out.AccessToken == "" || out.BaseURL == "" {
		return nil, errors.New("desktop-sessions returned empty token/base_url")
	}
	exp := time.UnixMilli(out.ExpiresAtMS)
	if out.ExpiresAtMS == 0 {
		exp = time.Now().Add(time.Duration(out.TTLMS) * time.Millisecond)
	}
	t := &sessionTicket{AccessToken: out.AccessToken, BaseURL: strings.TrimRight(out.BaseURL, "/"), ExpiresAt: exp}
	sessCache[key] = t
	return t, nil
}

func invalidateSession(cred *credential) {
	sessMu.Lock()
	delete(sessCache, cred.key())
	sessMu.Unlock()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func clientHeaders() map[string]string {
	return map[string]string{
		"X-QwenWork-Version":         clientVersion,
		"X-QwenWork-Release-Version": releaseVersion,
		"X-QwenWork-Build":           clientBuild,
		"X-QwenWork-Platform":        "win",
		"X-QwenWork-Arch":            "x64",
	}
}
