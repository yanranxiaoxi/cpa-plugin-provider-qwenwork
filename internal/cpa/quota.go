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
			NextDueDate     *string `json:"next_due_date"`
		} `json:"plan"`
		Quota struct {
			Remaining *float64 `json:"remaining"`
			Total     *float64 `json:"total"`
			Used      *float64 `json:"used"`
		} `json:"quota"`
	} `json:"data"`
}

type walletBalance struct {
	TotalBalance *float64 `json:"total_balance"`
}

type walletsResponse struct {
	Data struct {
		ActiveWallets struct {
			Wallets []struct {
				Balance *float64 `json:"balance"`
				ValidTo string   `json:"valid_to"`
			} `json:"wallets"`
		} `json:"active_wallets"`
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
	if err := fetchJSON(p, cred, cred.region.Origin+"/api/v1/adapter/user/account-context?include=user,plan,quota", &acct); err != nil {
		return acct, wallets, fmt.Errorf("查询账户失败: %w", err)
	}
	if err := fetchJSON(p, cred, cred.region.Origin+"/api/v1/adapter/user/wallets", &wallets); err != nil {
		return acct, walletsResponse{}, nil
	}
	return acct, wallets, nil
}

func (p *Plugin) handleQuotaIdentifier() (any, error) {
	return rpcIdentifierResponse{Identifier: ProviderID, Identifiers: providerIDs(), CredentialProviders: providerIDs()}, nil
}

func (p *Plugin) handleQuotaDescribe() (any, error) {
	return pluginapi.QuotaDescribeResponse{
		SupportedProviders: providerIDs(),
		DisplayName:        "QwenWork (千问办公) 额度",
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
		planName = cred.region.Name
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
	// Enterprise plans cap "remaining" by the shared pool, so it can be far below
	// total - used, which is the personal estimate the web page shows.
	var personal float64
	pooled := q.Total != nil && q.Used != nil && q.Remaining != nil
	if pooled {
		personal = *q.Total - *q.Used
		pooled = personal-*q.Remaining > 0.01
	}
	if pooled {
		add("personal", "个人剩余", &personal)
	}
	add("total", "总额度", q.Total)
	add("daily", "每日积分", wallets.Data.DailyCredits.TotalBalance)
	zone := time.FixedZone("CST", 8*3600)
	future := func(date *string) time.Time {
		if date != nil {
			if t, ok := parseQuotaTime(*date, zone); ok && t.After(now) {
				return t
			}
		}
		return time.Time{}
	}
	refresh := future(acct.Data.Plan.NextRefreshDate)
	due := future(acct.Data.Plan.NextDueDate)
	add("monthly", "月度积分", wallets.Data.MonthlyCredits.TotalBalance)
	add("longterm", "长期积分", wallets.Data.LongtermCredits.TotalBalance)
	if len(result.Summary) == 0 {
		return result, fmt.Errorf("平台未返回积分数据")
	}
	// Each date is its own tag: CPAMC summary values are numeric, so the value is days left.
	date := func(key, label string, t time.Time) {
		if !t.IsZero() {
			days := math.Round(t.Sub(now).Hours()/24*10) / 10
			result.Summary = append(result.Summary, pluginapi.QuotaMetric{Key: key, Label: label + " " + t.In(zone).Format("2006-01-02 15:04"), Value: days, Unit: "天后", Format: "number"})
		}
	}
	date("refresh", "下次刷新", refresh)
	if refresh.IsZero() {
		date("wallet_expiry", "月度积分有效至", monthlyExpiry(wallets, now, zone))
	}
	if !due.Equal(refresh) {
		date("plan_due", "套餐到期", due)
	}
	// A wallet balance is not its spending limit. Never derive a limit from a local peak.
	if q.Total != nil && *q.Total > 0 && q.Remaining != nil && *q.Remaining >= 0 && *q.Remaining <= *q.Total {
		b := pluginapi.QuotaBucket{Window: "套餐积分", RemainingFraction: *q.Remaining / *q.Total, Description: fmt.Sprintf("剩余 %.2f / %.2f 积分", *q.Remaining, *q.Total)}
		if pooled {
			b.Description = fmt.Sprintf("实际可用 %.2f / %.2f 积分（企业积分池紧张，个人剩余 %.2f）", *q.Remaining, *q.Total, personal)
		}
		if !refresh.IsZero() {
			b.ResetTime = refresh.Format(time.RFC3339)
		}
		result.Groups = []pluginapi.QuotaGroup{{DisplayName: "套餐积分", Buckets: []pluginapi.QuotaBucket{b}}}
	}
	return result, nil
}

// Only show a unique balance match. Expiration does not guarantee renewal.
func monthlyExpiry(wallets walletsResponse, now time.Time, zone *time.Location) time.Time {
	monthly := wallets.Data.MonthlyCredits.TotalBalance
	if monthly == nil || *monthly <= 0 {
		return time.Time{}
	}
	for _, other := range []*float64{wallets.Data.DailyCredits.TotalBalance, wallets.Data.LongtermCredits.TotalBalance} {
		if other != nil && math.Abs(*other-*monthly) < 0.005 {
			return time.Time{}
		}
	}
	var expiry time.Time
	for _, w := range wallets.Data.ActiveWallets.Wallets {
		if w.Balance == nil || math.Abs(*w.Balance-*monthly) >= 0.005 {
			continue
		}
		t, ok := parseQuotaTime(w.ValidTo, zone)
		if !ok || !t.After(now) {
			continue
		}
		if !expiry.IsZero() && !t.Equal(expiry) {
			return time.Time{}
		}
		expiry = t
	}
	return expiry
}

func parseQuotaTime(raw string, cstZone *time.Location) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	for _, layout := range []string{"2006-01-02", "2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, cstZone); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}
