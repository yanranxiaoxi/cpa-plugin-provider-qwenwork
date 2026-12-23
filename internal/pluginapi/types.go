// Package pluginapi contains only the CPA wire fields used by this provider.
package pluginapi

import (
	"net/http"
	"time"
)

type Metadata struct{ Name, Version, Author, GitHubRepository, Logo string }
type AuthParseRequest struct {
	FileName string
	RawJSON  []byte
}
type AuthLoginStartRequest struct{ Provider string }
type AuthLoginPollRequest struct{ State string }
type AuthRefreshRequest struct {
	AuthID      string
	StorageJSON []byte
}
type AuthRefreshResponse struct {
	Auth             AuthData
	NextRefreshAfter time.Time
}
type AuthModelRequest struct {
	StorageJSON []byte
	Metadata    map[string]any
}
type ModelResponse struct {
	Provider string
	Models   []ModelInfo
}
type ExecutorRequest struct {
	AuthID, AuthProvider, Model, Format   string
	Stream                                bool
	OriginalRequest, Payload, StorageJSON []byte
}
type QuotaFetchRequest struct {
	StorageJSON []byte `json:"storage_json"`
}

const ExecutorModelScopeOAuth ExecutorModelScope = "oauth"

type ExecutorModelScope string
type ModelInfo struct {
	ID                         string
	Object                     string
	Created                    int64
	OwnedBy                    string
	Type                       string
	DisplayName                string
	Name                       string
	Version                    string
	Description                string
	InputTokenLimit            int64
	OutputTokenLimit           int64
	SupportedGenerationMethods []string
	ContextLength              int64
	MaxCompletionTokens        int64
	SupportedParameters        []string
	SupportedInputModalities   []string
	SupportedOutputModalities  []string
	Thinking                   *ThinkingSupport `json:",omitempty"`
}
type ThinkingSupport struct {
	Levels      []string
	ZeroAllowed bool
}
type AuthData struct {
	Provider         string
	ID               string
	FileName         string
	Label            string
	Prefix           string
	ProxyURL         string
	Disabled         bool
	StorageJSON      []byte
	Metadata         map[string]any
	Attributes       map[string]string
	NextRefreshAfter time.Time
}
type AuthParseResponse struct {
	Handled bool
	Auth    AuthData
	Auths   []AuthData
}
type AuthProviderEntry struct {
	Identifier string `json:"identifier"`
	Name       string `json:"name,omitempty"`
	Logo       string `json:"logo,omitempty"`
}
type AuthLoginStartResponse struct {
	Provider  string
	URL       string
	State     string
	ExpiresAt time.Time
	Metadata  map[string]any
}
type AuthLoginStatus string

const (
	AuthLoginStatusPending AuthLoginStatus = "pending"
	AuthLoginStatusSuccess AuthLoginStatus = "success"
	AuthLoginStatusError   AuthLoginStatus = "error"
)

type AuthLoginPollResponse struct {
	Status  AuthLoginStatus
	Message string
	Auth    AuthData
	Auths   []AuthData
}
type ExecutorResponse struct {
	Payload  []byte
	Headers  http.Header
	Metadata map[string]any
}
type QuotaDescribeResponse struct {
	SupportedProviders []string `json:"supported_providers,omitempty"`
	DisplayName        string   `json:"display_name,omitempty"`
	SupportsReset      bool     `json:"supports_reset,omitempty"`
}
type QuotaSubscription struct {
	Plan     string `json:"plan,omitempty"`
	TierName string `json:"tierName,omitempty"`
	TierID   string `json:"tierId,omitempty"`
}
type QuotaGroup struct {
	DisplayName string        `json:"displayName,omitempty"`
	Buckets     []QuotaBucket `json:"buckets,omitempty"`
}
type QuotaBucket struct {
	Window            string  `json:"window,omitempty"`
	RemainingFraction float64 `json:"remainingFraction"`
	ResetTime         string  `json:"resetTime,omitempty"`
	Description       string  `json:"description,omitempty"`
}
type QuotaMetric struct {
	Key      string  `json:"key"`
	Label    string  `json:"label"`
	Value    float64 `json:"value"`
	Unit     string  `json:"unit,omitempty"`
	Format   string  `json:"format,omitempty"`
	Currency string  `json:"currency,omitempty"`
}

type QuotaFetchResponse struct {
	Subscription       *QuotaSubscription `json:"subscription,omitempty"`
	Summary            []QuotaMetric      `json:"summary,omitempty"`
	ServerTimeOffsetMs int64              `json:"serverTimeOffsetMs,omitempty"`
	Groups             []QuotaGroup       `json:"groups,omitempty"`
}
