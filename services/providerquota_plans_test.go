/**
 * @name: 编程套餐查询回归测试
 * @Descripttion: 使用内存 HTTP 传输验证套餐请求、凭据隔离、响应解析和异常处理。
 * @version: 1.0.0
 * @Author: sm
 * @Date: 2026-12-24 10:46:40
 * @LastEditTime: 2026-12-24 10:46:40
 * @FilePath: services/providerquota_plans_test.go
 */
package services

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type planTestTransport struct {
	responses []string
	status    int
	requests  []*http.Request
}

func (tr *planTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	tr.requests = append(tr.requests, r)
	if len(tr.requests) > len(tr.responses) {
		return nil, fmt.Errorf("unexpected request")
	}
	status := tr.status
	if status == 0 {
		status = http.StatusOK
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(tr.responses[len(tr.requests)-1])), Header: make(http.Header), Request: r}, nil
}

func (tr *planTestTransport) query(provider, base string, config *ProviderQuotaQueryConfig) *ProviderQuotaQueryResult {
	s := ProviderQuotaQueryService{client: &http.Client{Transport: tr}}
	return s.QueryQuota("token_plan_"+provider, base, "test-key", config)
}

func TestExtendedPlanRequests(t *testing.T) {
	for _, tc := range []struct {
		provider, base, target, body string
		keys                         []string
		used, total                  float64
	}{
		{"mimo", "https://token-plan-cn.xiaomimimo.com/anthropic", "https://token-plan-cn.xiaomimimo.com/v1/platform/token_plan",
			`{"quota":{"total_credits":"500","remaining_credits":125},"period":{"start_at":"2027-01-31 01:02:03","end_at":"2027-02-28 01:02:03"}}`,
			[]string{"monthly"}, 375, 500},
		{"opencode_go", "https://opencode.ai/inference/go/anthropic", "https://opencode.ai/zen/go/v1/usage",
			`{"usage":{"rolling":{"percent":0,"resetsAt":1800000000},"weekly":{"percent":"52.5","resetsAt":1800000000000},"monthly":{"percent":20}}}`,
			[]string{"five_hour", "weekly", "monthly"}, 0, 100},
		{"openkodo", "https://api.openkodo.dev/v1", "https://api.openkodo.ai/api/plugin/usage",
			`{"credits_included_micros":30,"window_5h_used_pct":"42","resets_5h_at":"0001-01-01T00:00:00Z","window_7d_used_pct":60,"plan_used_pct":150}`,
			[]string{"five_hour", "weekly", "monthly"}, 42, 100},
		{"ollama_cloud", "https://ollama.com/v1", "https://ollama.com/api/balance",
			`{"included":{"allowance_usd":20,"balance_usd":"4","period":{"from":"2027-01-31T01:02:03Z","until":"2027-02-28T01:02:03Z"},"weekly":{"remaining_percent":5}}}`,
			[]string{"monthly"}, 16, 20},
		{"ollama_cloud", "https://ollama.com", "https://ollama.com/api/balance",
			`{"included":{"session":{"remaining_percent":60},"weekly":{"remaining_percent":"30"}}}`,
			[]string{"five_hour", "weekly"}, 40, 100},
		{"zenmux", "https://zenmux.ai/api/v1/usage", "https://zenmux.ai/api/v1/usage",
			`{"success":true,"data":{"quota_5_hour":{"usage_percentage":"0.25"},"quota_7_day":{"used_value_usd":5,"max_value_usd":10}}}`,
			[]string{"five_hour", "weekly"}, 25, 100},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			tr := planTestTransport{responses: []string{tc.body}}
			res := tr.query(tc.provider, tc.base, nil)
			if !res.Success || len(res.Items) != len(tc.keys) || len(tr.requests) != 1 {
				t.Fatalf("result %+v; requests %d", res, len(tr.requests))
			}
			req := tr.requests[0]
			if req.Method != "GET" || req.URL.String() != tc.target || req.Header.Get("Authorization") != "Bearer test-key" {
				t.Errorf("unexpected request %s %s", req.Method, req.URL)
			}
			for i, key := range tc.keys {
				if res.Items[i].Key != key {
					t.Errorf("item %d: %+v", i, res.Items[i])
				}
			}
			first := res.Items[0]
			if first.Used != tc.used || first.Total != tc.total || !first.Active {
				t.Errorf("unexpected quota %+v", first)
			}
			if first.Key == "monthly" && (first.PeriodStart != "2027-01-31T01:02:03Z" || first.NextReset != "2027-02-28T01:02:03Z") {
				t.Errorf("billing period %+v", first)
			}
			if tc.provider == "opencode_go" && (first.NextReset != "" || res.Items[1].NextReset == "" || res.Items[1].Used != 52.5) {
				t.Errorf("OpenCode Go windows %+v", res.Items)
			}
			if tc.provider == "openkodo" && (first.NextReset != "" || res.Items[2].Used != 100) {
				t.Errorf("OpenKodo windows %+v", res.Items)
			}
			if tc.provider == "zenmux" && (res.Items[1].Unit != "USD" || res.Items[1].Used != 5) {
				t.Errorf("ZenMux amounts %+v", res.Items)
			}
		})
	}
}

func TestExtendedPlanCredentialOverrides(t *testing.T) {
	cfg := &ProviderQuotaQueryConfig{Enabled: true, BaseURL: "https://zenmux.ai/api/usage", APIKey: "quota-only"}
	tr := planTestTransport{responses: []string{`{"success":true,"data":{"quota_5_hour":{"usage_percentage":0.75}}}`}}
	res := tr.query("zenmux", "https://zenmux.ai/api/inference", cfg)
	if !res.Success || len(tr.requests) != 1 || tr.requests[0].URL.Path != "/api/usage" || tr.requests[0].Header.Get("Authorization") != "Bearer quota-only" {
		t.Fatalf("ZenMux override rejected: %+v", res)
	}
	tr = planTestTransport{responses: []string{`{"usage":{"rolling":{"percent":40}}}`}}
	res = tr.query("opencode_go", "https://opencode.ai/zen/go", cfg)
	if !res.Success || len(tr.requests) != 1 || tr.requests[0].URL.Host != "opencode.ai" || tr.requests[0].Header.Get("Authorization") != "Bearer test-key" {
		t.Fatalf("ZenMux override leaked to another template: %+v", res)
	}
}

func TestExtendedPlanGLMTeam(t *testing.T) {
	tr := planTestTransport{responses: []string{`{"success":true,"data":{"limits":[{"type":"TOKENS_LIMIT","unit":3,"currentValue":25,"usage":100,"percentage":25}]}}`}}
	cfg := &ProviderQuotaQueryConfig{Enabled: true, TeamOrganizationID: " org ", TeamProjectID: "project"}
	res := tr.query("zhipu_team", "https://open.bigmodel.cn/api/paas/v4", cfg)
	if !res.Success || len(res.Items) != 1 || res.Items[0].Used != 25 {
		t.Fatalf("quota %+v", res)
	}
	req := tr.requests[0]
	if req.URL.String() != "https://open.bigmodel.cn/api/monitor/usage/quota/limit?type=2" || req.Header.Get("Authorization") != "test-key" || req.Header.Get("Bigmodel-Organization") != "org" || req.Header.Get("Bigmodel-Project") != "project" {
		t.Fatal("team plan request mismatch")
	}
	tr = planTestTransport{responses: []string{`{"success":false,"msg":"当前用户不存在coding plan"}`}}
	if res = tr.query("zhipu_team", "https://open.bigmodel.cn", cfg); res.Success || len(tr.requests) != 1 || !strings.Contains(res.Error, "未开通套餐") {
		t.Fatal("team plan must not query individual balance")
	}
}

func TestExtendedPlanCommand(t *testing.T) {
	tr := planTestTransport{responses: []string{
		`{"org":{"id":"org & 1"}}`,
		`{"credits":{"monthlyCredits":12.5,"purchasedCredits":3,"freeCredits":0.5,"windowLimits":{"limited":true,"fiveHour":{"used":4,"cap":14},"weekly":{"used":12,"cap":40}}}}`,
		`{"data":{"currentPeriodStart":"2027-01-31T00:00:00Z","currentPeriodEnd":"2027-02-28T00:00:00Z"}}`,
		`{"totalCost":7}`,
	}}
	res := tr.query("command_code", "https://api.commandcode.ai/provider/v1", nil)
	if !res.Success || len(res.Items) != 3 || len(tr.requests) != 4 {
		t.Fatalf("result %+v", res)
	}
	for i, path := range []string{"whoami", "billing/credits", "billing/subscriptions", "usage/summary"} {
		req := tr.requests[i]
		if req.URL.Host != "api.commandcode.ai" || req.URL.Path != "/alpha/"+path || req.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("unexpected request %s", req.URL)
		}
		q := req.URL.Query()
		if (i == 0 && q.Get("limits") != "1") || (i > 0 && q.Get("orgId") != "org & 1") || (i == 3 && q.Get("since") != "2027-01-31T00:00:00Z") {
			t.Errorf("query mismatch %v", q)
		}
	}
	monthly := res.Items[2]
	if monthly.Total != 23 || monthly.Used != 7 || monthly.PeriodStart == "" || monthly.NextReset == "" || res.Items[0].Total != 14 || res.Items[1].Used != 12 {
		t.Errorf("unexpected usage %+v", res.Items)
	}
	tr = planTestTransport{responses: []string{`{}`, `{"credits":{"monthlyCredits":0,"purchasedCredits":0,"freeCredits":0}}`, `{"data":null}`, `{"totalCost":0}`}}
	res = tr.query("command_code", "https://api.commandcode.ai/provider", nil)
	if !res.Success || len(res.Items) != 1 || res.Items[0].Used != res.Items[0].Total {
		t.Errorf("empty credits must show used up %+v", res)
	}
	tr.requests = nil
	tr.responses = tr.responses[:3]
	if res = tr.query("command_code", "https://api.commandcode.ai/provider", nil); res.Success || len(res.Items) > 0 {
		t.Error("missing summary must fail")
	}
}

func TestExtendedPlanVolcengine(t *testing.T) {
	now := time.Date(2024, 6, 21, 8, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	target, headers := volcPlanRequest("GetAFPUsage", "cn-beijing", "dummy-id", "dummy-secret", now)
	if target != "https://open.volcengineapi.com/?Action=GetAFPUsage&Region=cn-beijing&Version=2024-01-01" || headers["X-Date"] != "20240621T000000Z" || !strings.HasSuffix(headers["Authorization"], "Signature=dc9752777bed346221efc603060dd269c2537bce76064956bf1e50979fab7500") {
		t.Fatal("signature mismatch")
	}
	cfg := &ProviderQuotaQueryConfig{Enabled: true, AccessKeyID: "dummy-id", SecretAccessKey: "dummy-secret"}
	tr := planTestTransport{responses: []string{`{"Result":{"AFPFiveHour":{"Quota":50,"Used":12.5,"ResetTime":-1},"AFPDaily":{"Quota":100,"Used":22.5},"AFPWeekly":{"Quota":500,"Used":150},"AFPMonthly":{"Quota":2000,"Used":850.5,"SubscribeTime":1777939200000,"ResetTime":1780531200000}}}`}}
	res := tr.query("volcengine", "https://ark.ap-southeast-1.volces.com/api/plan/v3", cfg)
	if !res.Success || len(res.Items) != 3 || len(tr.requests) != 1 {
		t.Fatalf("agent plan %+v", res)
	}
	req := tr.requests[0]
	if req.Method != "POST" || req.URL.Query().Get("Action") != "GetAFPUsage" || req.URL.Query().Get("Region") != "ap-southeast-1" || !strings.Contains(req.Header.Get("Authorization"), "Credential=dummy-id/") || req.ContentLength != 0 {
		t.Fatal("agent plan request mismatch")
	}
	if res.Items[0].Used != 12.5 || res.Items[0].NextReset != "" || res.Items[2].PeriodStart == "" || res.Items[2].NextReset == "" {
		t.Errorf("agent plan %+v", res.Items)
	}
	tr = planTestTransport{responses: []string{`{"Result":{"QuotaUsage":[{"Level":"session","Percent":40,"ResetTime":1800000000},{"Type":"week","UsedPercent":"25"},{"Label":"month","UsagePercent":10}]}}`}}
	res = tr.query("volcengine", "https://ark.volces.com/api/coding/v3", cfg)
	if !res.Success || len(res.Items) != 3 || res.Items[0].NextReset == "" || res.Items[1].Used != 25 || res.Items[2].Used != 10 || len(tr.requests) != 1 || tr.requests[0].URL.Query().Get("Action") != "GetCodingPlanUsage" {
		t.Errorf("coding plan %+v", res)
	}
	tr = planTestTransport{responses: []string{`{"ResponseMetadata":{"Error":{"Code":"SignatureDoesNotMatch"}}}`}}
	if res = tr.query("volcengine", "https://ark.volces.com/api/coding/v3", cfg); res.Success || !strings.Contains(res.Error, "AK/SK") || len(tr.requests) != 1 {
		t.Errorf("business error %+v", res)
	}
}

func TestExtendedPlanRejectsInvalidInput(t *testing.T) {
	for _, tc := range [][2]string{
		{"command_code", "https://api.commandcode.ai/providers"},
		{"opencode_go", "https://opencode.ai/zen/v1"},
		{"opencode_go", "https://opencode.ai/zen/gone"},
		{"mimo", "https://api.xiaomimimo.com"},
		{"ollama_cloud", "http://localhost:11434"},
		{"zenmux", "https://example.com/zenmux.ai/usage"},
		{"zenmux", "https://zenmux.ai.example.com/usage"},
		{"zenmux", "http://zenmux.ai/usage"},
		{"openkodo", "https://badapi.openkodo.ai"},
		{"volcengine", "https://ark.volces.com/api/plan/v3"},
		{"volcengine", "https://ark.volces.com/api/v3"},
		{"zhipu_team", "https://open.bigmodel.cn"},
	} {
		tr := planTestTransport{}
		if res := tr.query(tc[0], tc[1], nil); res.Success || len(tr.requests) != 0 || res.Error == "" {
			t.Errorf("invalid configuration accepted %v: %+v", tc, res)
		}
	}
	for _, tc := range []struct {
		provider, base, body string
		status               int
		message              string
	}{
		{"opencode_go", "https://opencode.ai/zen/go", "{}", 403, "未开通"},
		{"ollama_cloud", "https://ollama.com", "{}", 403, "暂停"},
		{"mimo", "https://token-plan-cn.xiaomimimo.com", "{}", 401, "Token Plan Key"},
		{"openkodo", "https://api.openkodo.ai", `{"credits_included_micros":0,"plan_used_pct":0}`, 200, "未开通"},
		{"ollama_cloud", "https://ollama.com", `{"included":{"allowance_usd":0}}`, 200, "未开通"},
		{"mimo", "https://token-plan-cn.xiaomimimo.com", `{"quota":{"total_credits":100,"used_credits":"NaN"}}`, 200, "未返回"},
		{"opencode_go", "https://opencode.ai/zen/go", `{"usage":{"rolling":{"percent":"-Inf"}}}`, 200, "未返回"},
	} {
		tr := planTestTransport{responses: []string{tc.body}, status: tc.status}
		if res := tr.query(tc.provider, tc.base, nil); res.Success || len(res.Items) != 0 || !strings.Contains(res.Error, tc.message) {
			t.Errorf("%s %+v", tc.provider, res)
		}
	}
}
