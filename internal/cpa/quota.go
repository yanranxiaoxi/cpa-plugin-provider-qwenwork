package cpa

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"

	"gitlab.soraharu.com/XiaoXi/cpa-plugin-provider-qwenwork/internal/pluginapi"
)

type accountContext struct {
	Data struct {
		Plan struct {
			Name            string  `json:"name"`
			NextRefreshDate *string `json:"next_refresh_date"`
		} `json:"plan"`
		Quota struct {
			Remaining *float64 `json:"remaining"`
			Total     *float64 `json:"total"`
		} `json:"quota"`
	} `json:"data"`
}

type walletBalance struct {
	TotalBalance *float64 `json:"total_balance"`
}

type walletsResponse struct {
	Data struct {
		DailyCredits    walletBalance `json:"daily_credits"`
		LongtermCredits walletBalance `json:"longterm_credits"`
		MonthlyCredits  walletBalance `json:"monthly_credits"`
	} `json:"data"`
}

func fetchJSON(p *Plugin, cred *credential, url string, out any) error {
	req, err := http.NewRequestWithContext(p.ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("authorization", "Bearer "+cred.token)
	req.Header.Set("accept", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	return json.Unmarshal(body, out)
}

func fetchQuotaData(p *Plugin, cred *credential) (accountContext, walletsResponse, error) {
	var acct accountContext
	var wallets walletsResponse
	if err := fetchJSON(p, cred, defaultOrigin+"/api/v1/adapter/user/account-context?include=user,plan,quota", &acct); err != nil {
		return acct, wallets, fmt.Errorf("查询账户失败: %w", err)
	}
	if err := fetchJSON(p, cred, defaultOrigin+"/api/v1/adapter/user/wallets", &wallets); err != nil {
		return acct, walletsResponse{}, nil
	}
	return acct, wallets, nil
}

func (p *Plugin) handleQuotaIdentifier() (any, error) {
	return rpcIdentifierResponse{Identifier: ProviderID, Identifiers: []string{ProviderID}, CredentialProviders: []string{ProviderID}}, nil
}

func (p *Plugin) handleQuotaDescribe() (any, error) {
	return pluginapi.QuotaDescribeResponse{
		SupportedProviders: []string{ProviderID},
		DisplayName:        "千问办公额度",
		SupportsReset:      false,
	}, nil
}

func (p *Plugin) handleQuotaFetch(raw []byte) (any, error) {
	var req pluginapi.QuotaFetchRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, fmt.Errorf("decode quota.fetch: %w", err)
	}
	cred, err := credentialFromStorage(req.StorageJSON)
	if err != nil {
		return nil, fmt.Errorf("凭据不可用: %w", err)
	}
	acct, wallets, err := fetchQuotaData(p, cred)
	if err != nil {
		return nil, err
	}
	planName := acct.Data.Plan.Name
	if planName == "" {
		planName = "千问办公"
	}
	return quotaResult(planName, acct, wallets, time.Now())
}

func quotaResult(plan string, acct accountContext, wallets walletsResponse, now time.Time) (pluginapi.QuotaFetchResponse, error) {
	result := pluginapi.QuotaFetchResponse{Subscription: &pluginapi.QuotaSubscription{Plan: plan, TierName: plan}}
	add := func(key, label string, balance *float64) {
		if balance != nil {
			result.Summary = append(result.Summary, pluginapi.QuotaMetric{Key: key, Label: label, Value: math.Round(*balance*100) / 100, Unit: "积分", Format: "number"})
		}
	}
	q := acct.Data.Quota
	add("remaining", "可用总额", q.Remaining)
	add("total", "总额度", q.Total)
	add("daily", "每日积分", wallets.Data.DailyCredits.TotalBalance)
	add("monthly", "月度积分", wallets.Data.MonthlyCredits.TotalBalance)
	add("longterm", "长期积分", wallets.Data.LongtermCredits.TotalBalance)
	if len(result.Summary) == 0 {
		return result, fmt.Errorf("平台未返回积分数据")
	}
	// A wallet balance is not its spending limit. Never derive a limit from a local peak.
	if q.Total != nil && *q.Total > 0 && q.Remaining != nil && *q.Remaining >= 0 && *q.Remaining <= *q.Total {
		b := pluginapi.QuotaBucket{Window: "套餐积分", RemainingFraction: *q.Remaining / *q.Total, Description: fmt.Sprintf("剩余 %.2f / %.2f 积分", *q.Remaining, *q.Total)}
		if date := acct.Data.Plan.NextRefreshDate; date != nil {
			if reset, ok := parseQuotaTime(*date, time.FixedZone("CST", 8*3600)); ok && reset.After(now) {
				b.ResetTime = reset.Format(time.RFC3339)
			}
		}
		result.Groups = []pluginapi.QuotaGroup{{Buckets: []pluginapi.QuotaBucket{b}}}
	}
	return result, nil
}

func parseQuotaTime(raw string, cstZone *time.Location) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	if t, err := time.ParseInLocation("2006-01-02", s, cstZone); err == nil {
		return t, true
	}
	return time.Time{}, false
}
