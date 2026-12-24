/**
 * @name: 火山方舟套餐查询
 * @Descripttion: 签名请求火山控制面并解析 Agent Plan 或 Coding Plan。
 * @version: 1.0.0
 * @Author: sm
 * @Date: 2026-12-24 10:45:10
 * @LastEditTime: 2026-12-24 10:45:10
 * @FilePath: services/providerquota_plans_volcengine.go
 */
package services

import (
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const volcPlanHost = "open.volcengineapi.com"

// 火山签名 V4 要求这里的请求头顺序保持一致，POST 使用空请求体。
func volcPlanRequest(action, region, ak, sk string, now time.Time) (string, map[string]string) {
	query := url.Values{"Action": {action}, "Region": {region}, "Version": {"2024-01-01"}}.Encode()
	stamp := now.UTC().Format("20060102T150405Z")
	day := stamp[:8]
	const signed = "host;x-date;x-content-sha256;content-type"
	const contentType = "application/json; charset=utf-8"
	emptyHash := fmt.Sprintf("%x", sha256.Sum256(nil))
	canonical := fmt.Sprintf("POST\n/\n%s\nhost:%s\nx-date:%s\nx-content-sha256:%s\ncontent-type:%s\n\n%s\n%s", query, volcPlanHost, stamp, emptyHash, contentType, signed, emptyHash)
	scope := day + "/" + region + "/ark/request"
	signText := fmt.Sprintf("HMAC-SHA256\n%s\n%s\n%x", stamp, scope, sha256.Sum256([]byte(canonical)))
	key := []byte(sk)
	for _, part := range []string{day, region, "ark", "request", signText} {
		h := hmac.New(sha256.New, key)
		h.Write([]byte(part))
		key = h.Sum(nil)
	}
	return "https://" + volcPlanHost + "/?" + query, map[string]string{
		"X-Date": stamp, "X-Content-Sha256": emptyHash, "Content-Type": contentType,
		"Authorization": fmt.Sprintf("HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%x", ak, scope, signed, key),
	}
}

func (s *ProviderQuotaQueryService) queryVolcenginePlan(action, host string, cfg *ProviderQuotaQueryConfig) ([]ProviderQuotaQueryItem, error) {
	if cfg == nil || strings.TrimSpace(cfg.AccessKeyID) == "" || strings.TrimSpace(cfg.SecretAccessKey) == "" {
		return nil, fmt.Errorf("火山方舟套餐需要 AccessKey ID 和 Secret Access Key")
	}
	region := "cn-beijing"
	for _, part := range strings.Split(strings.ToLower(host), ".") {
		if strings.HasPrefix(part, "cn-") || strings.HasPrefix(part, "ap-") {
			region = part
			break
		}
	}
	target, headers := volcPlanRequest(action, region, strings.TrimSpace(cfg.AccessKeyID), strings.TrimSpace(cfg.SecretAccessKey), time.Now())
	body, status, err := s.sendJSONRequest(http.MethodPost, target, nil, headers)
	if err != nil {
		return nil, err
	}
	payload, parseErr := decodeProviderQuotaJSONMap(body)
	failure := planObject(payload["ResponseMetadata"])["Error"]
	if failure == nil {
		failure = payload["Error"]
	}
	code, _ := planObject(failure)["Code"].(string)
	authError := status == 401 || status == 403
	for _, hint := range []string{"auth", "signature", "denied", "forbidden", "credential", "token"} {
		if strings.Contains(strings.ToLower(code), hint) {
			authError = true
			break
		}
	}
	if authError {
		return nil, fmt.Errorf("火山方舟认证失败，请检查 AK/SK 和权限 (HTTP %d)", status)
	}
	if status/100 != 2 || failure != nil {
		return nil, fmt.Errorf("火山方舟 %s 查询失败 (HTTP %d)", action, status)
	}
	if parseErr != nil {
		return nil, fmt.Errorf("火山方舟套餐响应格式无效")
	}
	result := planObject(payload["Result"])
	if result == nil {
		result = payload
	}
	if action == "GetAFPUsage" {
		return volcAgentRows(result)
	}
	return volcCodingRows(result)
}

func volcAgentRows(result map[string]any) ([]ProviderQuotaQueryItem, error) {
	var rows []ProviderQuotaQueryItem
	for _, pair := range [][2]string{{"AFPFiveHour", "five_hour"}, {"AFPWeekly", "weekly"}, {"AFPMonthly", "monthly"}} {
		w := planObject(result[pair[0]])
		total, valid := quotaAmount(w["Quota"])
		used, ok := quotaAmount(w["Used"])
		if !valid || total <= 0 || !ok {
			continue
		}
		var start any
		if pair[1] == "monthly" {
			start = w["SubscribeTime"]
		}
		rows = append(rows, planRow(pair[1], used, total, "", start, w["ResetTime"]))
	}
	return checkedPlanRows("Agent Plan", rows)
}

func volcCodingRows(result map[string]any) ([]ProviderQuotaQueryItem, error) {
	var usage []any
	for _, field := range []string{"QuotaUsage", "Usages", "Details"} {
		if v, ok := result[field].([]any); ok {
			usage = v
			break
		}
	}
	var rows []ProviderQuotaQueryItem
	for _, value := range usage {
		w := planObject(value)
		level := firstNonEmptyProviderQuotaString(w["Level"], w["Type"], w["Period"], w["Label"], w["Window"])
		var key string
		switch strings.ToLower(level) {
		case "session", "5h", "fivehour", "five_hour", "rolling_5h":
			key = "five_hour"
		case "weekly", "week", "7d":
			key = "weekly"
		case "monthly", "month":
			key = "monthly"
		default:
			continue
		}
		end := w["ResetTime"]
		if end == nil {
			end = w["ResetTimestamp"]
		}
		for _, field := range []string{"Percent", "UsedPercent", "UsagePercent"} {
			if pct, ok := quotaAmount(w[field]); ok {
				rows = append(rows, planRow(key, pct, 100, "%", nil, end))
				break
			}
		}
	}
	return checkedPlanRows("Coding Plan", rows)
}
