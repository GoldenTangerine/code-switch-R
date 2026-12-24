/**
 * @name: 编程套餐查询
 * @Descripttion: 按官方地址和套餐识别查询端点，校验并转换多窗口额度。
 * @version: 1.0.0
 * @Author: sm
 * @Date: 2026-12-24 10:44:12
 * @LastEditTime: 2026-12-24 10:44:12
 * @FilePath: services/providerquota_plans.go
 */
package services

import (
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func planHost(host, domain string) bool {
	return host == domain || strings.HasSuffix(host, "."+domain)
}

func planPath(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

// 配置可能来自导入或手动选择，发送凭据前再次核对域名和套餐入口。
func planEndpoint(provider string, u *url.URL) string {
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	path := strings.ToLower(u.EscapedPath())
	switch provider {
	case "mimo":
		if planHost(host, "token-plan-cn.xiaomimimo.com") {
			return "https://token-plan-cn.xiaomimimo.com/v1/platform/token_plan"
		}
	case "zenmux":
		if planHost(host, "zenmux.ai") && u.Scheme == "https" {
			return u.String()
		}
	case "opencode_go":
		if planHost(host, "opencode.ai") && (planPath(path, "/zen/go") || planPath(path, "/inference/go")) {
			return "https://opencode.ai/zen/go/v1/usage"
		}
	case "ollama_cloud":
		if planHost(host, "ollama.com") {
			return "https://ollama.com/api/balance"
		}
	case "openkodo":
		if planHost(host, "api.openkodo.ai") || planHost(host, "api.openkodo.dev") {
			return "https://api.openkodo.ai/api/plugin/usage"
		}
	case "command_code":
		if planHost(host, "api.commandcode.ai") && planPath(path, "/provider") {
			return "https://api.commandcode.ai/alpha/"
		}
	case "volcengine":
		if planHost(host, "volces.com") {
			if planPath(path, "/api/plan") {
				return "GetAFPUsage"
			}
			if planPath(path, "/api/coding") {
				return "GetCodingPlanUsage"
			}
		}
	}
	return ""
}

func (s *ProviderQuotaQueryService) queryExtendedPlan(provider, baseURL, apiKey string, cfg *ProviderQuotaQueryConfig) ([]ProviderQuotaQueryItem, error) {
	apiKey = strings.TrimSpace(apiKey)
	if provider == "zhipu_team" {
		return s.queryTeamPlan(apiKey, cfg)
	}
	parsed, ok := extractProviderQuotaQueryURL(baseURL)
	if !ok || parsed.User != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return nil, fmt.Errorf("套餐查询地址无效")
	}
	target := planEndpoint(provider, parsed)
	if target == "" {
		return nil, fmt.Errorf("套餐与供应商地址不匹配")
	}
	if provider == "volcengine" {
		return s.queryVolcenginePlan(target, parsed.Hostname(), cfg)
	}
	if apiKey == "" {
		return nil, fmt.Errorf("缺少 API Key")
	}
	headers := map[string]string{"Authorization": "Bearer " + apiKey, "Accept": "application/json"}
	if provider == "command_code" {
		return s.queryCommandPlan(target, headers)
	}
	payload, err := s.getPlanJSON(provider, target, headers)
	if err != nil {
		return nil, err
	}
	return parsePlan(provider, payload)
}

func (s *ProviderQuotaQueryService) getPlanJSON(provider, target string, headers map[string]string) (map[string]any, error) {
	body, status, err := s.sendJSONRequest(http.MethodGet, target, nil, headers)
	if err != nil {
		return nil, err
	}
	switch status {
	case http.StatusUnauthorized:
		if provider == "mimo" {
			return nil, fmt.Errorf("MiMo 认证失败，请使用 Token Plan Key (HTTP 401)")
		}
		return nil, fmt.Errorf("%s 套餐查询认证失败 (HTTP 401)", provider)
	case http.StatusForbidden:
		switch provider {
		case "opencode_go":
			return nil, fmt.Errorf("OpenCode Go 未开通套餐 (HTTP 403)")
		case "ollama_cloud":
			return nil, fmt.Errorf("Ollama Cloud 账户已暂停 (HTTP 403)")
		case "mimo":
			return nil, fmt.Errorf("MiMo 地区或风控限制 (HTTP 403)")
		}
		return nil, fmt.Errorf("%s 套餐查询权限不足 (HTTP 403)", provider)
	}
	if status/100 != 2 {
		return nil, fmt.Errorf("%s 套餐查询失败 (HTTP %d)", provider, status)
	}
	obj, err := decodeProviderQuotaJSONMap(body)
	if err != nil || obj == nil {
		return nil, fmt.Errorf("%s 套餐响应格式无效", provider)
	}
	if obj["success"] == false {
		message := strings.ToLower(firstNonEmptyProviderQuotaString(obj["msg"], obj["message"]))
		if provider == "GLM Team" && glmWithoutPlan(message) {
			return nil, fmt.Errorf("GLM Team 未开通套餐")
		}
		if strings.Contains(message, "套餐已过期") || strings.Contains(message, "plan expired") {
			return nil, fmt.Errorf("%s 套餐已过期", provider)
		}
		return nil, fmt.Errorf("%s 套餐查询失败", provider)
	}
	return obj, nil
}

func (s *ProviderQuotaQueryService) queryTeamPlan(key string, cfg *ProviderQuotaQueryConfig) ([]ProviderQuotaQueryItem, error) {
	if cfg == nil || key == "" || strings.TrimSpace(cfg.TeamOrganizationID) == "" || strings.TrimSpace(cfg.TeamProjectID) == "" {
		return nil, fmt.Errorf("智谱团队套餐需要 API Key、组织 ID 和项目 ID")
	}
	payload, err := s.getPlanJSON("GLM Team", glmQuotaHostCN+"/api/monitor/usage/quota/limit?type=2", map[string]string{
		"Authorization":         key,
		"bigmodel-organization": strings.TrimSpace(cfg.TeamOrganizationID),
		"bigmodel-project":      strings.TrimSpace(cfg.TeamProjectID),
		"Content-Type":          "application/json",
		"Accept-Language":       "en-US,en",
	})
	if err != nil {
		return nil, err
	}
	limits, _ := planObject(payload["data"])["limits"].([]any)
	return checkedPlanRows("GLM Team", parseGLMTokenPlanLimits(limits))
}

func planObject(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func planTime(v any) string {
	if n, ok := quotaAmount(v); ok && n > 0 && n < 253402300800000 {
		return millisOrSecondsToISO(int64(n))
	}
	raw, _ := v.(string)
	raw = strings.TrimSpace(raw)
	if t, err := time.Parse(time.RFC3339, raw); err == nil && t.Year() > 1 {
		return raw
	}
	// MiMo 的无时区时间按 UTC 解释。
	if t, err := time.Parse(time.DateTime, raw); err == nil && t.Year() > 1 {
		return t.Format(time.RFC3339)
	}
	return ""
}

func planRow(key string, used, total float64, unit string, start, end any) ProviderQuotaQueryItem {
	mode := "count"
	if unit == "USD" {
		mode = "currency"
	}
	return ProviderQuotaQueryItem{
		Key: key, Used: math.Min(total, math.Max(0, used)), Total: total, Unit: unit,
		Active: true, ValueMode: mode, PeriodStart: planTime(start), NextReset: planTime(end),
	}
}

func checkedPlanRows(provider string, rows []ProviderQuotaQueryItem) ([]ProviderQuotaQueryItem, error) {
	if len(rows) == 0 {
		return nil, fmt.Errorf("%s 套餐响应未返回有效额度", provider)
	}
	for _, row := range rows {
		if row.Total <= 0 || math.IsInf(row.Total, 0) || math.IsNaN(row.Total) || math.IsInf(row.Used, 0) || math.IsNaN(row.Used) {
			return nil, fmt.Errorf("%s 套餐响应额度无效", provider)
		}
	}
	return rows, nil
}

func parsePlan(provider string, obj map[string]any) ([]ProviderQuotaQueryItem, error) {
	var rows []ProviderQuotaQueryItem
	switch provider {
	case "mimo":
		quota, period := planObject(obj["quota"]), planObject(obj["period"])
		total, valid := quotaAmount(quota["total_credits"])
		used, ok := quotaAmount(quota["used_credits"])
		if !ok {
			remaining, found := quotaAmount(quota["remaining_credits"])
			used, ok = total-remaining, found
		}
		if valid && total > 0 && ok {
			rows = append(rows, planRow("monthly", used, total, "Credits", period["start_at"], period["end_at"]))
		}
	case "zenmux":
		if obj["success"] != true {
			return nil, fmt.Errorf("ZenMux 套餐查询失败")
		}
		data := planObject(obj["data"])
		for _, pair := range [][2]string{{"quota_5_hour", "five_hour"}, {"quota_7_day", "weekly"}} {
			m := planObject(data[pair[0]])
			used, ok := quotaAmount(m["used_value_usd"])
			total, valid := quotaAmount(m["max_value_usd"])
			if ok && valid && total > 0 {
				rows = append(rows, planRow(pair[1], used, total, "USD", nil, m["resets_at"]))
			} else if pct, ok := quotaAmount(m["usage_percentage"]); ok {
				rows = append(rows, planRow(pair[1], pct*100, 100, "%", nil, m["resets_at"]))
			}
		}
	case "opencode_go":
		usage := planObject(obj["usage"])
		for _, pair := range [][2]string{{"rolling", "five_hour"}, {"weekly", "weekly"}, {"monthly", "monthly"}} {
			m := planObject(usage[pair[0]])
			if pct, ok := quotaAmount(m["percent"]); ok {
				var reset any
				if pct > 0 {
					reset = m["resetsAt"]
				}
				rows = append(rows, planRow(pair[1], pct, 100, "%", nil, reset))
			}
		}
	case "ollama_cloud":
		included := planObject(obj["included"])
		total, valid := quotaAmount(included["allowance_usd"])
		if left, ok := quotaAmount(included["balance_usd"]); ok && valid && total > 0 {
			period := planObject(included["period"])
			rows = append(rows, planRow("monthly", total-left, total, "USD", period["from"], period["until"]))
			break
		}
		for _, pair := range [][2]string{{"session", "five_hour"}, {"weekly", "weekly"}} {
			m := planObject(included[pair[0]])
			if pct, ok := quotaAmount(m["remaining_percent"]); ok {
				rows = append(rows, planRow(pair[1], 100-pct, 100, "%", nil, m["resets_at"]))
			}
		}
		if len(rows) == 0 && valid && total <= 0 {
			return nil, fmt.Errorf("Ollama Cloud 未开通套餐")
		}
	case "openkodo":
		if included, ok := quotaAmount(obj["credits_included_micros"]); ok && included <= 0 {
			return nil, fmt.Errorf("OpenKodo 未开通套餐")
		}
		for _, keys := range [][3]string{{"window_5h_used_pct", "resets_5h_at", "five_hour"}, {"window_7d_used_pct", "resets_7d_at", "weekly"}, {"plan_used_pct", "period_end", "monthly"}} {
			if pct, ok := quotaAmount(obj[keys[0]]); ok {
				rows = append(rows, planRow(keys[2], pct, 100, "%", nil, obj[keys[1]]))
			}
		}
	}
	return checkedPlanRows(provider, rows)
}
