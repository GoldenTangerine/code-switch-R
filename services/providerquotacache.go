/**
 * @name: 供应商额度共享缓存
 * @Descripttion: 统一托盘、后台与卡片的额度查询并保留最近的有效读数。
 * @version: 1.0.0
 * @Author: sm
 * @Date: 2026-12-24 10:44:40
 * @LastEditTime: 2026-12-24 10:44:40
 * @FilePath: services/providerquotacache.go
 */
package services

import (
	"context"
	"sync"
	"time"
)

type quotaQueryMode uint8

func (as *AppSettingsService) quotaManualOnly() bool {
	if as == nil {
		return false
	}
	settings, ok := as.snapshot.Load().(AppSettings)
	return !ok || settings.ProviderQuotaManualOnly
}

const (
	quotaManual quotaQueryMode = iota
	quotaScheduled
	quotaRecovery
	quotaCacheOnly
)

type providerQuotaCache struct {
	mu      sync.Mutex
	entries map[string]quotaCacheEntry
	flights map[string]*quotaFlight
}

type quotaCacheEntry struct {
	result  *ProviderQuotaQueryResult
	checked time.Time
}

type quotaFlight struct {
	done    chan struct{}
	waiters int
	cancel  context.CancelFunc
	result  *ProviderQuotaQueryResult
}

func newProviderQuotaCache() *providerQuotaCache {
	return &providerQuotaCache{entries: make(map[string]quotaCacheEntry), flights: make(map[string]*quotaFlight)}
}

func copyQuotaResult(r *ProviderQuotaQueryResult) *ProviderQuotaQueryResult {
	cloned := *r
	cloned.Items = append([]ProviderQuotaQueryItem{}, r.Items...)
	return &cloned
}

func (e quotaCacheEntry) fresh(mode quotaQueryMode, config *ProviderQuotaQueryConfig, now time.Time) bool {
	if e.result == nil || mode == quotaManual {
		return false
	}
	if mode == quotaCacheOnly {
		return true
	}
	if mode == quotaScheduled && config != nil && config.AutoQueryInterval == 0 {
		return true
	}
	ttl := 5 * time.Minute
	if config != nil && config.AutoQueryInterval > 0 {
		ttl = time.Duration(min(config.AutoQueryInterval, 1440)) * time.Minute
	}
	if !e.result.Success {
		ttl = 30 * time.Second
	}
	if mode == quotaRecovery {
		ttl = 2 * time.Second
	}
	if now.Sub(e.checked) >= ttl {
		return false
	}
	for _, item := range e.result.Items {
		if item.NextReset == "" {
			continue
		}
		if reset, err := time.Parse(time.RFC3339, item.NextReset); err == nil && reset.After(e.checked) && !reset.After(now) {
			return false
		}
	}
	return true
}

func (s *ProviderQuotaQueryService) cachedQuota(ctx context.Context, queryType, apiURL, apiKey string, config *ProviderQuotaQueryConfig, mode quotaQueryMode) *ProviderQuotaQueryResult {
	kind := normalizeProviderQuotaQueryType(queryType)
	config = normalizeProviderQuotaQueryConfig(config, kind)
	query := *s
	query.ctx = ctx
	// 被动采样永远从本地读取，避免缓存掩盖新请求携带的额度。
	if kind == ProviderQuotaQueryTypeTokenPlanClaudePassive || kind == ProviderQuotaQueryTypeTokenPlanCodexPassive || kind == ProviderQuotaQueryTypeNone || (config != nil && !config.Enabled) {
		return query.requestQuota(queryType, apiURL, apiKey, config)
	}
	c := s.cache
	if c == nil {
		c = newProviderQuotaCache()
	}
	key := quotaAutomationConfigFingerprint(string(kind), apiURL, apiKey, config)
	c.mu.Lock()
	entry := c.entries[key]
	if entry.fresh(mode, config, time.Now()) {
		c.mu.Unlock()
		return copyQuotaResult(entry.result)
	}
	if mode == quotaCacheOnly {
		c.mu.Unlock()
		return &ProviderQuotaQueryResult{QueryType: queryType, Items: []ProviderQuotaQueryItem{}}
	}
	flight := c.flights[key]
	if flight == nil {
		// 托盘关闭时只取消自己等待的请求；卡片还在等待时不能中止共享请求。
		workerCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
		query.ctx = workerCtx
		flight = &quotaFlight{done: make(chan struct{}), cancel: cancel}
		c.flights[key] = flight
		go func() {
			defer cancel()
			result := query.requestQuota(queryType, apiURL, apiKey, config)
			c.complete(key, flight, result)
		}()
	}
	flight.waiters++
	c.mu.Unlock()
	select {
	case <-flight.done:
		return copyQuotaResult(flight.result)
	case <-ctx.Done():
		c.mu.Lock()
		flight.waiters--
		if flight.waiters == 0 && c.flights[key] == flight {
			delete(c.flights, key)
			flight.cancel()
		}
		c.mu.Unlock()
		return &ProviderQuotaQueryResult{QueryType: queryType, Error: ctx.Err().Error()}
	}
}

func (c *providerQuotaCache) complete(key string, flight *quotaFlight, result *ProviderQuotaQueryResult) {
	c.mu.Lock()
	defer c.mu.Unlock()
	defer close(flight.done)
	flight.result = result
	if c.flights[key] != flight {
		return
	}
	delete(c.flights, key)
	previous := c.entries[key].result
	problem := result.Error
	if len(result.Items) == 1 && result.Items[0].InvalidMessage != "" {
		problem = result.Items[0].InvalidMessage
	}
	if problem != "" && previous != nil && len(previous.Items) > 0 && previous.Items[0].InvalidMessage == "" {
		// 旧读数仅供展示，自动停用和恢复不能使用刷新失败的数据。
		result = copyQuotaResult(previous)
		result.Success = false
		result.Error = problem
		flight.result = result
	}
	// 首次失败没有可共享的读数。保留调用方自身的重试间隔，避免仅手动的卡片永久缓存失败。
	if len(result.Items) == 0 {
		return
	}
	if len(c.entries) >= 256 && previous == nil {
		oldestKey := ""
		var oldest time.Time
		for k, v := range c.entries {
			if oldestKey == "" || v.checked.Before(oldest) {
				oldestKey, oldest = k, v.checked
			}
		}
		delete(c.entries, oldestKey)
	}
	c.entries[key] = quotaCacheEntry{result: result, checked: time.Now()}
}
