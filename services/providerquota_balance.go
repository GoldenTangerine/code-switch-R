/**
 * @name: 官方余额解析
 * @Descripttion: 校验钱包、独立限额和套餐窗口，区分无数据与余额耗尽。
 * @version: 1.0.0
 * @Author: sm
 * @Date: 2026-12-24 10:41:33
 * @LastEditTime: 2026-12-24 10:41:33
 * @FilePath: services/providerquota_balance.go
 */
package services

import (
	"fmt"
	"math"
	"net/http"
	"strings"
)

func quotaAmount(v any) (float64, bool) {
	n, ok := floatFromAnyOk(v)
	return n, ok && !math.IsNaN(n) && !math.IsInf(n, 0)
}

func glmWithoutPlan(msg string) bool {
	msg = strings.ToLower(msg)
	if !strings.Contains(strings.NewReplacer(" ", "", "_", "", "-", "").Replace(msg), "codingplan") {
		return false
	}
	for _, word := range []string{"不存在", "没有", "未开通", "not exist", "not found", "not have", "doesn't have", "no coding plan", "not subscribed"} {
		if strings.Contains(msg, word) {
			return true
		}
	}
	return false
}

func miniMaxWindow(m map[string]any, key string) (float64, float64, error) {
	prefix := "current_" + key + "_"
	status := floatFromAny(m[prefix+"status"])
	if key == "weekly" && status == 3 {
		return 0, 0, nil
	}
	if key == "weekly" && status == 2 {
		return 100, 0, nil
	}
	if v := m[prefix+"remaining_percent"]; v != nil {
		if n, ok := quotaAmount(v); ok && n >= 0 && n <= 100 {
			return 100, n, nil
		}
		return 0, 0, fmt.Errorf("MiniMax %s 百分比无效", key)
	}
	total, ok := quotaAmount(m[prefix+"total_count"])
	if !ok || total <= 0 {
		return 0, 0, nil
	}
	left, ok := quotaAmount(m[prefix+"usage_count"])
	if !ok || left < 0 || left > total {
		return 0, 0, fmt.Errorf("MiniMax %s 剩余额度无效", key)
	}
	return total, left, nil
}

func (s *ProviderQuotaQueryService) queryExtraBalance(t providerQuotaBalanceTarget, key string) ([]ProviderQuotaQueryItem, error) {
	path := map[string]string{"GLM": "/api/biz/account/query-customer-account-report", "OpenRouter": "/api/v1/key", "mimo": "/v1/platform/balance", "88api": "/api/usage/token/"}[t.Provider]
	auth := "Bearer " + key
	if t.Provider == "GLM" {
		auth = key
	}
	body, status, err := s.sendJSONRequest(http.MethodGet, t.BaseURL+path, nil, map[string]string{"Authorization": auth, "Accept": "application/json", "Accept-Language": "en-US,en"})
	if err != nil {
		return nil, err
	}
	if status == 401 || status == 403 {
		return buildProviderQuotaAuthFailureItems(t.Provider, status), nil
	}
	if status/100 != 2 {
		return nil, fmt.Errorf("%s 余额查询失败 (HTTP %d)", t.Provider, status)
	}
	obj, err := decodeProviderQuotaJSONMap(body)
	if err != nil {
		return nil, fmt.Errorf("%s 余额响应格式无效", t.Provider)
	}
	return parseExtraBalance(t, obj)
}

func parseExtraBalance(t providerQuotaBalanceTarget, obj map[string]any) ([]ProviderQuotaQueryItem, error) {
	bad := fmt.Errorf("%s 余额字段缺失或无效", t.Provider)
	data, wrapped := obj["data"].(map[string]any)
	if !wrapped {
		data = obj
	}
	row := func(id, label, unit string, total, used float64) ProviderQuotaQueryItem {
		return ProviderQuotaQueryItem{Key: id, Label: label, Unit: unit, Total: math.Max(0, total), Used: used, Active: true, ValueMode: "currency"}
	}
	var rows []ProviderQuotaQueryItem
	switch t.Provider {
	case "GLM":
		if obj["success"] == false {
			return nil, bad
		}
		amount, ok := quotaAmount(data["availableBalance"])
		if data["availableBalance"] == nil {
			amount, ok = quotaAmount(data["balance"])
		}
		if !ok {
			return nil, bad
		}
		unit, label := "CNY", "Zhipu GLM"
		if t.BaseURL == glmQuotaHostIntl {
			unit, label = "USD", "Z.ai"
		}
		rows = append(rows, row("balance", label, unit, amount, 0))
	case "mimo":
		infos, _ := obj["balance_infos"].([]any)
		for _, v := range infos {
			m, _ := v.(map[string]any)
			total, ok := quotaAmount(m["total_available"])
			frozen, valid := quotaAmount(m["frozen_balance"])
			if !ok || (!valid && m["frozen_balance"] != nil) || frozen < 0 {
				return nil, bad
			}
			unit := firstNonEmptyProviderQuotaString(m["currency"], "CNY")
			rows = append(rows, row("mimo_"+unit, "Xiaomi MiMo", unit, total-frozen, 0))
		}
	case "88api":
		if obj["code"] != true || !wrapped {
			return nil, bad
		}
		const scale = 500000
		if data["user_quota"] != nil {
			wallet, _ := data["user_quota"].(map[string]any)
			amount, ok := quotaAmount(wallet["total_available"])
			if !ok {
				return nil, bad
			}
			rows = append(rows, row("balance", "88API", "CNY", amount/scale, 0))
		}
		if data["unlimited_quota"] == false {
			left, ok := quotaAmount(data["total_available"])
			used, valid := quotaAmount(data["total_used"])
			if !ok || (!valid && data["total_used"] != nil) || used < 0 {
				return nil, bad
			}
			rows = append(rows, row("key_limit", "88API Key", "CNY", math.Max(0, left)/scale+used/scale, used/scale))
		}
		if len(rows) == 0 {
			return nil, fmt.Errorf("请在 88API 控制台开启允许查询用户额度")
		}
	case "OpenRouter":
		used, ok := quotaAmount(data["usage"])
		if !ok || used < 0 {
			return nil, bad
		}
		it := row("key_limit", "OpenRouter Key", "USD", 0, used)
		if data["limit"] == nil && data["limit_remaining"] == nil {
			it.Unlimited = true
		} else {
			total, valid := quotaAmount(data["limit"])
			left, validLeft := quotaAmount(data["limit_remaining"])
			if !valid || !validLeft || total < 0 || left > total || math.IsInf(total-left, 0) {
				return nil, bad
			}
			it.Total = total
			it.Used = total - left
		}
		rows = append(rows, it)
	}
	if len(rows) == 0 {
		return nil, bad
	}
	return rows, nil
}
