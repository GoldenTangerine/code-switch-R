/**
 * @name: Command Code 套餐查询
 * @Descripttion: 按组织和订阅周期汇总账户积分与限额。
 * @version: 1.0.0
 * @Author: sm
 * @Date: 2026-12-24 10:44:37
 * @LastEditTime: 2026-12-24 10:44:37
 * @FilePath: services/providerquota_plans_command.go
 */
package services

import (
	"fmt"
	"net/url"
)

func (s *ProviderQuotaQueryService) queryCommandPlan(base string, headers map[string]string) ([]ProviderQuotaQueryItem, error) {
	query := func(path string) (map[string]any, error) {
		return s.getPlanJSON("Command Code", base+path, headers)
	}
	identity, err := query("whoami?limits=1")
	if err != nil {
		return nil, err
	}
	params := url.Values{}
	if orgID, ok := planObject(identity["org"])["id"].(string); ok && orgID != "" {
		params.Set("orgId", orgID)
	}
	withParams := func(path string) string {
		if len(params) == 0 {
			return path
		}
		return path + "?" + params.Encode()
	}
	credits, err := query(withParams("billing/credits"))
	if err != nil {
		return nil, err
	}
	sub, err := query(withParams("billing/subscriptions"))
	if err != nil {
		return nil, err
	}
	period := planObject(sub["data"])
	if start, ok := period["currentPeriodStart"].(string); ok && start != "" {
		params.Set("since", start)
	}
	summary, err := query(withParams("usage/summary"))
	if err != nil {
		return nil, err
	}
	return commandPlanRows(credits, period, summary)
}

func commandPlanRows(payload, period, summary map[string]any) ([]ProviderQuotaQueryItem, error) {
	credits := planObject(payload["credits"])
	spent, ok := quotaAmount(summary["totalCost"])
	if !ok || spent < 0 {
		return nil, fmt.Errorf("Command Code 套餐响应消费金额无效")
	}
	var balance float64
	found := false
	for _, key := range []string{"monthlyCredits", "purchasedCredits", "freeCredits"} {
		if credits[key] == nil {
			continue
		}
		amount, valid := quotaAmount(credits[key])
		if !valid {
			return nil, fmt.Errorf("Command Code 套餐响应积分余额无效")
		}
		balance += max(0, amount)
		found = true
	}
	if !found {
		return nil, fmt.Errorf("Command Code 套餐响应缺少积分余额")
	}
	windows := planObject(payload["windowLimits"])
	if windows == nil {
		windows = planObject(credits["windowLimits"])
	}
	var rows []ProviderQuotaQueryItem
	if windows["limited"] == true {
		for _, pair := range [][2]string{{"fiveHour", "five_hour"}, {"weekly", "weekly"}} {
			w := planObject(windows[pair[0]])
			used, hasUsed := quotaAmount(w["used"])
			cap, hasCap := quotaAmount(w["cap"])
			if hasUsed && hasCap && cap > 0 {
				rows = append(rows, planRow(pair[1], used, cap, "Credits", nil, w["resetAt"]))
			}
		}
	}
	// 已到期且本期没有消费时，空积分池按已耗尽显示。
	monthly := planRow("monthly", spent, spent+balance, "Credits", period["currentPeriodStart"], period["currentPeriodEnd"])
	if monthly.Total == 0 {
		monthly.Used = 100
		monthly.Total = 100
		monthly.Unit = "%"
	}
	rows = append(rows, monthly)
	return checkedPlanRows("Command Code", rows)
}
