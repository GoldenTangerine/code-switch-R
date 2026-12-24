/**
 * @name: 供应商额度缓存测试
 * @Descripttion: 覆盖手动开关、并发取消、缓存隔离和提前停用。
 * @version: 1.0.0
 * @Author: sm
 * @Date: 2026-12-24 10:44:40
 * @LastEditTime: 2026-12-24 10:44:40
 * @FilePath: services/providerquotacache_test.go
 */
package services

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestQuotaManualOnlyBlocksTrayAndBackground(t *testing.T) {
	var balance atomic.Int64
	balance.Store(6)
	automation, providers, _, settings := newQuotaAutomationServiceForTest(t, true, &balance)
	defer providers.Stop()
	p := Provider{ID: 41, Name: "quota", Enabled: true, APIURL: "https://api.deepseek.com/v1", APIKey: "sample", ProviderQuotaQueryType: "balance", ProviderQuotaQueryConfig: &ProviderQuotaQueryConfig{Enabled: true, AutoQueryInterval: 5, BalanceThreshold: 10}}
	if err := providers.SaveProviders("codex", []Provider{p}); err != nil {
		t.Fatal(err)
	}
	cfg, _ := settings.GetAppSettings()
	cfg.ProviderQuotaManualOnly = true
	if _, err := settings.SaveAppSettings(cfg); err != nil {
		t.Fatal(err)
	}
	tray := NewTraySnapshotService(providers, nil, settings, nil, nil, automation.queryService, nil)
	load := func() []TraySnapshotQuota {
		return tray.loadQuotas(context.Background(), "codex", trayProviderInput{provider: p}, time.Now())
	}
	if len(load()) != 0 || len(automation.CheckProviderQuotaAutomatically("codex", "41").Items) != 0 {
		t.Fatal("manual-only startup requested quota")
	}
	manual := automation.CheckProviderQuota("codex", "41")
	if !manual.StateChanged || !manual.QuotaAutoDisabled {
		t.Fatalf("threshold missed: %+v", manual)
	}
	balance.Store(25)
	if items := load(); len(items) != 1 || items[0].Total != 6 {
		t.Fatalf("manual result not reused by tray: %+v", items)
	}
	if result := automation.checkQuotaMode("codex", "41", quotaRecovery); result.StateChanged || result.Items[0].Total != 6 {
		t.Fatalf("manual-only recovery queried remotely: %+v", result)
	}
	p.APIKey = "replacement"
	if len(load()) != 0 {
		t.Fatal("old key cached under new identity")
	}
	manual = automation.CheckProviderQuota("codex", "41")
	if !manual.StateChanged || manual.QuotaAutoDisabled {
		t.Fatalf("manual refresh failed to restore provider: %+v", manual)
	}
}

func TestQuotaMergeCancelAndHistory(t *testing.T) {
	var calls atomic.Int32
	start, finish := make(chan struct{}), make(chan struct{})
	query := NewProviderQuotaQueryService()
	query.client = &http.Client{Transport: quotaAutomationRoundTripperFunc(func(req *http.Request) (*http.Response, error) {
		status := 200
		if calls.Add(1) == 1 {
			close(start)
			select {
			case <-finish:
			case <-req.Context().Done():
				return nil, req.Context().Err()
			}
		} else {
			status = 503
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"balance_infos":[{"currency":"CNY","total_balance":42}]}`))}, nil
	})}
	get := func(ctx context.Context, mode quotaQueryMode, key string) *ProviderQuotaQueryResult {
		return query.cachedQuota(ctx, "balance", "https://api.deepseek.com/v1", key, nil, mode)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tray, card := make(chan *ProviderQuotaQueryResult, 1), make(chan *ProviderQuotaQueryResult, 1)
	go func() { tray <- get(ctx, quotaScheduled, "sample") }()
	<-start
	go func() { card <- get(context.Background(), quotaManual, "sample") }()
	deadline := time.Now().Add(time.Second)
	for {
		query.cache.mu.Lock()
		joined := false
		for _, f := range query.cache.flights {
			joined = f.waiters == 2
		}
		query.cache.mu.Unlock()
		if joined {
			break
		}
		if time.Now().After(deadline) {
			close(finish)
			t.Fatal("requests not merged")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if (<-tray).Success {
		t.Fatal("cancelled caller should have exited")
	}
	close(finish)
	first := <-card
	if !first.Success || len(first.Items) != 1 || first.Items[0].Total != 42 {
		t.Fatalf("shared request cancelled: %+v", first)
	}
	first.Items[0].Total = 100
	cached := get(context.Background(), quotaScheduled, "sample")
	if calls.Load() != 1 || cached.Items[0].Total != 42 {
		t.Fatal("cache miss or mutable shared response")
	}
	stale := get(context.Background(), quotaManual, "sample")
	if stale.Success || stale.Error == "" || stale.QueriedAt != first.QueriedAt || len(stale.Items) != 1 || stale.Items[0].Total != 42 {
		t.Fatalf("expected read-only stale result: %+v", stale)
	}
	if other := get(context.Background(), quotaManual, "other"); len(other.Items) > 0 {
		t.Fatal("reused stale result across credentials")
	}
}

func TestQuotaProtectionThresholds(t *testing.T) {
	cfg := &ProviderQuotaQueryConfig{FiveHourThreshold: 95, WeeklyThreshold: 80, BalanceThreshold: 10}
	for _, tc := range []struct {
		name  string
		items []ProviderQuotaQueryItem
		want  bool
	}{
		{"five", []ProviderQuotaQueryItem{{Key: "five_hour", Used: 95, Total: 100}}, true},
		{"week", []ProviderQuotaQueryItem{{Key: "weekly", Used: 79, Total: 100}}, false},
		{"period not wallet", []ProviderQuotaQueryItem{{Key: "monthly", ValueMode: "currency", Used: 1, Total: 2}}, false},
		{"wallet", []ProviderQuotaQueryItem{{Label: "CNY", Unit: "CNY", ValueMode: "currency", Total: 2}, {Label: "USD", Unit: "USD", ValueMode: "currency", Total: 15}}, false},
		{"key", []ProviderQuotaQueryItem{{Key: "balance", ValueMode: "currency", Total: 30}, {Key: "key_limit", ValueMode: "currency", Total: 3}}, true},
		{"unlimited", []ProviderQuotaQueryItem{{Key: "key_limit", Unlimited: true, ValueMode: "currency"}}, false},
	} {
		if exhausted, valid := quotaItemsReachedThreshold(tc.items, cfg); !valid || exhausted != tc.want {
			t.Errorf("%s: got %v/%v", tc.name, exhausted, valid)
		}
	}
}
