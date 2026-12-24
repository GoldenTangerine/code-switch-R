/**
 * @name: 官方余额回归测试
 * @Descripttion: 模拟官方响应，验证查询路由、异常数据和耗尽语义。
 * @version: 1.0.0
 * @Author: sm
 * @Date: 2026-12-24 10:47:33
 * @LastEditTime: 2026-12-24 10:47:33
 * @FilePath: services/providerquota_balance_test.go
 */
package services

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type balanceTransport func(*http.Request) (*http.Response, error)

func (f balanceTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func mockQuotaQueries(t *testing.T, responses ...string) *ProviderQuotaQueryService {
	t.Helper()
	n := 0
	client := &http.Client{Transport: balanceTransport(func(r *http.Request) (*http.Response, error) {
		if n >= len(responses) {
			t.Errorf("unexpected request %s", r.URL)
			return nil, io.EOF
		}
		response := responses[n]
		n++
		path, body, _ := strings.Cut(response, " ")
		if r.URL.Host+r.URL.Path != path || r.URL.Scheme != "https" {
			t.Errorf("expected %s, got %v", path, r.URL)
		}
		status := 200
		if body == "403" {
			status = 403
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}
	t.Cleanup(func() {
		if n != len(responses) {
			t.Errorf("got %d requests, expected %d", n, len(responses))
		}
	})
	return &ProviderQuotaQueryService{client: client}
}

func TestExtendedBalance(t *testing.T) {
	for _, tc := range []struct {
		name, url string
		responses []string
		rows      int
		remaining float64
		exhausted bool
	}{
		{"deepseek wallets", "api.deepseek.com", []string{`api.deepseek.com/user/balance {"balance_infos":[{"currency":"USD","total_balance":"0"},{"currency":"CNY","total_balance":"99.99"}]}`}, 1, 99.99, false},
		{"empty wallets", "api.deepseek.com", []string{`api.deepseek.com/user/balance {"is_available":false,"balance_infos":[{"currency":"USD","total_balance":"0"},{"currency":"CNY","total_balance":0}]}`}, 2, 0, true},
		{"frozen", "api.xiaomimimo.com", []string{`api.xiaomimimo.com/v1/platform/balance {"balance_infos":[{"total_available":"52.5","frozen_balance":"2.25"}]}`}, 1, 50.25, false},
		{"wallet and key", "cn.88api.net", []string{`cn.88api.net/api/usage/token/ {"code":true,"data":{"user_quota":{"total_available":5000000},"unlimited_quota":false,"total_available":0,"total_used":500000}}`}, 2, 10, true},
		{"key window", "openrouter.ai", []string{"openrouter.ai/api/v1/credits 403", `openrouter.ai/api/v1/key {"data":{"usage":500,"limit":"35","limit_remaining":"20"}}`}, 1, 20, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := mockQuotaQueries(t, tc.responses...).QueryQuota("balance", "https://"+tc.url+"/v1", "test", nil)
			if !r.Success || len(r.Items) != tc.rows || !r.Items[0].Active || r.Items[0].Total-r.Items[0].Used != tc.remaining {
				t.Fatalf("%+v", r)
			}
			if exhausted, valid := quotaItemsExhausted(r.Items); !valid || exhausted != tc.exhausted {
				t.Fatalf("unexpected automation %+v", r)
			}
		})
	}
	r := mockQuotaQueries(t, "openrouter.ai/api/v1/credits 403", `openrouter.ai/api/v1/key {"usage":34,"limit":null}`).QueryQuota("balance", "https://openrouter.ai", "test", nil)
	if len(r.Items) != 1 || !r.Items[0].Unlimited || r.Items[0].Used != 34 {
		t.Fatal(r)
	}
}

func TestOfficialBalanceInvalid(t *testing.T) {
	for _, url := range []string{"http://88api.ai", "88api.net", "https://relay.invalid/openrouter.ai", "https://api.deepseek.com.invalid", "https://invalid/?host=api.novita.ai"} {
		if _, err := resolveProviderQuotaBalanceTarget(url); err == nil {
			t.Error(url)
		}
	}
	for host, resp := range map[string]string{
		"api.deepseek.com":   `/user/balance {"balance_infos":[{}]}`,
		"api.stepfun.ai":     `/v1/accounts {"balance":"NaN"}`,
		"api.siliconflow.cn": `/v1/user/info {"data":{}}`,
		"api.novita.ai":      `/v3/user/balance {"availableBalance":"Infinity"}`,
		"openrouter.ai":      `/api/v1/credits {"data":{"total_credits":10}}`,
		"88api.ai":           `/api/usage/token/ {"code":true,"data":{"unlimited_quota":true}}`,
	} {
		r := mockQuotaQueries(t, strings.Replace(host, "stepfun.ai", "stepfun.com", 1)+resp).QueryQuota("balance", "https://"+host, "test", nil)
		if r.Success || len(r.Items) > 0 || r.Error == "" {
			t.Error(host, r)
		}
	}
}

func TestOfficialPlansRegionalAndWindows(t *testing.T) {
	if got := resolveProviderQuotaQueryTargetBaseURL(ProviderQuotaQueryTypeTokenPlanKimi, "https://api.kimi.ai/coding"); got != "https://api.kimi.ai" {
		t.Fatal(got)
	}
	r := mockQuotaQueries(t, `open.bigmodel.cn/api/monitor/usage/quota/limit {"success":false,"msg":"当前用户不存在coding plan"}`, `open.bigmodel.cn/api/biz/account/query-customer-account-report {"data":{"availableBalance":"10","balance":12}}`).QueryQuota("token_plan_glm", "https://open.bigmodel.cn", "test", nil)
	if !r.Success || len(r.Items) != 1 || r.Items[0].Total != 10 || r.Items[0].Unit != "CNY" {
		t.Fatal(r)
	}
	r = mockQuotaQueries(t, `api.minimax.io/v1/api/openplatform/coding_plan/remains {"model_remains":[{"model_name":"video"},{"model_name":"general","current_interval_remaining_percent":75,"current_weekly_status":2,"current_weekly_remaining_percent":0}]}`).QueryQuota("token_plan_minimax", "https://api.minimax.io", "test", nil)
	if !r.Success || len(r.Items) != 2 || r.Items[0].Used != 25 || r.Items[1].Used != 100 {
		t.Fatal(r)
	}
}

func TestOfficialPlansKimiRatios(t *testing.T) {
	result := mockQuotaQueries(t, `api.kimi.ai/coding/v1/usages {"usage":{"limit":40,"remaining":20},"usages":{"limit_5h":{"used_ratio":0.75},"limit_7d":{"used_ratio":0},"limit_month_total":{"used_ratio":"0.25"},"limit_month_code":{"used_ratio":1}}}`).QueryQuota("token_plan_kimi", "https://api.kimi.ai/coding", "test", nil)
	if len(result.Items) != 4 || result.Items[0].Used != 75 || result.Items[1].Used != 20 || result.Items[2].Used != 25 || result.Items[3].Used != 100 {
		t.Fatal(result)
	}
}

func TestOfficialBalanceConfigInterval(t *testing.T) {
	for input, expected := range map[string]int{`{"enabled":true}`: 5, `{"enabled":true,"autoIntervalMinutes":7}`: 7, `{"enabled":true,"autoQueryInterval":0}`: 0, `{"enabled":true,"autoQueryInterval":11}`: 11} {
		var config ProviderQuotaQueryConfig
		if err := json.Unmarshal([]byte(input), &config); err != nil || !config.Enabled || config.AutoQueryInterval != expected {
			t.Fatalf("unmarshal %s: %+v %v", input, config, err)
		}
		encoded, err := json.Marshal(config)
		if err != nil || json.Unmarshal(encoded, &config) != nil || config.AutoQueryInterval != expected {
			t.Fatalf("round trip %s: %+v", input, config)
		}
	}
}
