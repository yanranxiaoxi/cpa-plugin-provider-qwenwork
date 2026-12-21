package cpa

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestQuotaWindow(t *testing.T) {
	now := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		quota, date string
		fraction    float64
		reset       string
	}{
		{`{"remaining":25,"total":100}`, "2027-01-07", 0.25, "2027-01-07T00:00:00+08:00"},
		{`{"remaining":0,"total":100}`, "2026-12-19T11:00:00Z", 0, "2026-12-19T11:00:00Z"},
		{`{"remaining":40,"total":100}`, "2026-01-01", 0.4, ""},
		{`{"remaining":40,"total":100}`, "", 0.4, ""},
	} {
		var account accountContext
		if err := json.Unmarshal([]byte(`{"data":{"quota":`+tc.quota+`,"plan":{"next_refresh_date":"`+tc.date+`"}}}`), &account); err != nil {
			t.Fatal(err)
		}
		result, err := quotaResult("Pro", account, walletsResponse{}, now)
		if err != nil || len(result.Groups) != 1 || len(result.Groups[0].Buckets) != 1 {
			t.Fatalf("missing quota window: %v", err)
		}
		bucket := result.Groups[0].Buckets[0]
		if bucket.RemainingFraction != tc.fraction || bucket.ResetTime != tc.reset {
			t.Errorf("unexpected window %+v", bucket)
		}
	}
}

func TestMonthlyDatesWithoutLimit(t *testing.T) {
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	var wallets walletsResponse
	if err := json.Unmarshal([]byte(`{"data":{"monthly_credits":{"total_balance":80},"active_wallets":{"wallets":[{"balance":25,"valid_to":"2026-12-23"},{"balance":80,"valid_to":"2027-01-08T16:00:00Z"}]}}}`), &wallets); err != nil {
		t.Fatal(err)
	}
	var acct accountContext
	due := "2027-02-10"
	acct.Data.Plan.NextDueDate = &due
	check := func(want ...string) {
		t.Helper()
		result, err := quotaResult("Pro", acct, wallets, now)
		var got []string
		for _, m := range result.Summary {
			got = append(got, fmt.Sprintf("%s=%g%s", m.Label, m.Value, m.Unit))
		}
		if err != nil || len(result.Groups) != 0 || result.Subscription.TierName != "Pro" || fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("unexpected quota: %q %v", got, err)
		}
	}
	wantDue := "套餐到期 2027-02-10 00:00=51.7天后"
	check("月度积分=80积分", "月度积分有效至 2027-01-09 00:00=19.7天后", wantDue)
	wallets.Data.ActiveWallets.Wallets[0].Balance = wallets.Data.MonthlyCredits.TotalBalance
	check("月度积分=80积分", wantDue)
	refresh := "2027-01-10 09:30:00"
	acct.Data.Plan.NextRefreshDate = &refresh
	check("月度积分=80积分", "下次刷新 2027-01-10 09:30=21.1天后", wantDue)
	wallets.Data.MonthlyCredits.TotalBalance = new(float64)
	check("月度积分=0积分", "下次刷新 2027-01-10 09:30=21.1天后", wantDue)
}

func TestBalancesDoNotInventWindows(t *testing.T) {
	var wallets walletsResponse
	if err := json.Unmarshal([]byte(`{"data":{"monthly_credits":{"total_balance":80},"daily_credits":{"total_balance":0}}}`), &wallets); err != nil {
		t.Fatal(err)
	}
	result, err := quotaResult("Pro", accountContext{}, wallets, time.Now())
	if err != nil || len(result.Groups) != 0 || len(result.Summary) != 2 || result.Summary[0].Value != 0 || result.Summary[1].Value != 80 {
		t.Fatalf("unexpected summary: %+v %v", result, err)
	}
	if _, err := quotaResult("Pro", accountContext{}, walletsResponse{}, time.Now()); err == nil {
		t.Fatal("missing quota must not look like zero")
	}
}

func TestEnterprisePoolCapsRemaining(t *testing.T) {
	var acct accountContext
	raw := `{"data":{"quota":{"total":2000,"used":1.5211,"remaining":216.5172}}}`
	if err := json.Unmarshal([]byte(raw), &acct); err != nil {
		t.Fatal(err)
	}
	result, err := quotaResult("Pro", acct, walletsResponse{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	for _, m := range result.Summary {
		got[m.Key] = m.Value
	}
	b := result.Groups[0].Buckets[0]
	if got["remaining"] != 216.52 || got["personal"] != 1998.48 || got["total"] != 2000 ||
		!strings.Contains(b.Description, "企业积分池") || b.RemainingFraction > 0.11 {
		t.Fatalf("unexpected pooled quota %+v %+v", got, b)
	}
	// Without a pool cap, no extra tag is shown.
	raw = `{"data":{"quota":{"total":2000,"used":100,"remaining":1900}}}`
	if err := json.Unmarshal([]byte(raw), &acct); err != nil {
		t.Fatal(err)
	}
	result, _ = quotaResult("Pro", acct, walletsResponse{}, time.Now())
	for _, m := range result.Summary {
		if m.Key == "personal" {
			t.Fatal("personal tag shown without a pool cap")
		}
	}
}
