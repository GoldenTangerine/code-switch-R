package services

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	claudeSettingsDir               = ".claude"
	claudeSettingsFileName          = "settings.json"
	claudeBackupFileName            = "code-switch.back.settings.json"
	claudeProxyAuthValue            = "code-switch-r"
	claudeAuthTokenEnvKey           = "ANTHROPIC_AUTH_TOKEN"
	claudeAPIKeyEnvKey              = "ANTHROPIC_API_KEY"
	claudeSubagentModelEnvKey       = "CLAUDE_CODE_SUBAGENT_MODEL"
	claudeSubagentTransitionInject  = "inject"
	claudeSubagentTransitionRestore = "restore"
)

type ClaudeProxyStatus struct {
	Enabled bool   `json:"enabled"`
	BaseURL string `json:"base_url"`
}

type ClaudeSettingsService struct {
	relayAddr             string
	appSettings           *AppSettingsService
	subagentModelRequired bool
	mu                    sync.Mutex
}

func NewClaudeSettingsService(relayAddr string, appSettings *AppSettingsService) *ClaudeSettingsService {
	return &ClaudeSettingsService{relayAddr: relayAddr, appSettings: appSettings}
}

func claudeProxyAuthEnvKey(authField string) string {
	if normalizeClaudeProxyAuthField(authField) == claudeProxyAuthFieldAPIKey {
		return claudeAPIKeyEnvKey
	}
	return claudeAuthTokenEnvKey
}

func applyClaudeProxyAuthEnv(env map[string]interface{}, authField string) {
	delete(env, claudeAuthTokenEnvKey)
	delete(env, claudeAPIKeyEnvKey)
	env[claudeProxyAuthEnvKey(authField)] = claudeProxyAuthValue
}

func normalizeClaudeProviderAuthType(authType string) string {
	normalized := strings.ToLower(strings.TrimSpace(authType))
	switch normalized {
	case "", "bearer", strings.ToLower(claudeAuthTokenEnvKey):
		return "bearer"
	case "x-api-key", strings.ToLower(claudeAPIKeyEnvKey):
		return "x-api-key"
	default:
		return strings.TrimSpace(authType)
	}
}

func resolveProviderAuthHeader(apiKey string, authType string) (string, string) {
	authTypeRaw := strings.TrimSpace(authType)
	switch strings.ToLower(authTypeRaw) {
	case "x-api-key":
		return "x-api-key", apiKey
	case "", "bearer":
		return "Authorization", "Bearer " + apiKey
	default:
		if strings.EqualFold(authTypeRaw, "custom") {
			return "Authorization", apiKey
		}
		return authTypeRaw, apiKey
	}
}

func claudeProviderAuthEnvKey(authType string) (string, bool) {
	switch normalizeClaudeProviderAuthType(authType) {
	case "bearer":
		return claudeAuthTokenEnvKey, true
	case "x-api-key":
		return claudeAPIKeyEnvKey, true
	default:
		return "", false
	}
}

func applyClaudeProviderAuthEnv(env map[string]interface{}, apiKey string, authType string) bool {
	authEnvKey, supported := claudeProviderAuthEnvKey(authType)
	if !supported {
		return false
	}
	delete(env, claudeAuthTokenEnvKey)
	delete(env, claudeAPIKeyEnvKey)
	env[authEnvKey] = apiKey
	return true
}

func (css *ClaudeSettingsService) proxyAuthField() string {
	if css.appSettings == nil {
		return claudeProxyAuthFieldAuthToken
	}
	settings, err := css.appSettings.GetAppSettings()
	if err != nil {
		return claudeProxyAuthFieldAuthToken
	}
	return normalizeClaudeProxyAuthField(settings.ClaudeProxyAuthField)
}

func (css *ClaudeSettingsService) ProxyStatus() (ClaudeProxyStatus, error) {
	css.mu.Lock()
	defer css.mu.Unlock()
	return css.proxyStatusLocked()
}

func (css *ClaudeSettingsService) SetSubagentModelRequired(required bool) error {
	css.mu.Lock()
	defer css.mu.Unlock()
	css.subagentModelRequired = required

	status, err := css.proxyStatusLocked()
	if err != nil || !status.Enabled {
		return err
	}
	stateExists, err := ProxyStateExists("claude")
	if err != nil || !stateExists {
		return err
	}
	return css.enableProxyWithAuthField(css.proxyAuthField())
}

func captureClaudeSubagentModelBaseline(state *ProxyState, env map[string]interface{}) {
	if state == nil {
		return
	}
	if value, exists := env[claudeSubagentModelEnvKey]; exists {
		original := anyToString(value)
		state.OriginalSubagentModel = &original
	}
	state.InjectedSubagentModel = claudeManagedSubagentModel
}

func claudeSubagentModelMatchesBaseline(state *ProxyState, env map[string]interface{}) bool {
	value, exists := env[claudeSubagentModelEnvKey]
	if state.OriginalSubagentModel == nil {
		return !exists
	}
	return exists && anyToString(value) == *state.OriginalSubagentModel
}

func reconcileClaudeSubagentModelEnv(env map[string]interface{}, state *ProxyState, required bool) bool {
	if state == nil {
		return false
	}
	injected := strings.TrimSpace(state.InjectedSubagentModel)
	if injected == "" {
		injected = claudeManagedSubagentModel
		state.InjectedSubagentModel = injected
	}
	current, exists := env[claudeSubagentModelEnvKey]
	currentValue := anyToString(current)
	baselineMatches := claudeSubagentModelMatchesBaseline(state, env)

	switch state.SubagentModelTransition {
	case claudeSubagentTransitionInject:
		if exists && currentValue == injected {
			state.SubagentModelManaged = true
		} else if baselineMatches {
			state.SubagentModelManaged = false
		} else {
			state.SubagentModelManaged = false
			state.SubagentModelUserOverridden = true
		}
		state.SubagentModelTransition = ""
	case claudeSubagentTransitionRestore:
		if baselineMatches {
			state.SubagentModelManaged = false
		} else if exists && currentValue == injected {
			state.SubagentModelManaged = true
		} else {
			state.SubagentModelManaged = false
			state.SubagentModelUserOverridden = true
		}
		state.SubagentModelTransition = ""
	}

	if state.SubagentModelManaged && (!exists || currentValue != injected) {
		state.SubagentModelManaged = false
		state.SubagentModelUserOverridden = true
	}
	if required {
		if state.SubagentModelManaged || state.SubagentModelUserOverridden {
			return false
		}
		if !claudeSubagentModelMatchesBaseline(state, env) {
			state.SubagentModelUserOverridden = true
			return false
		}
		env[claudeSubagentModelEnvKey] = injected
		state.SubagentModelManaged = true
		return true
	}
	if !state.SubagentModelManaged {
		return false
	}
	if state.OriginalSubagentModel != nil {
		env[claudeSubagentModelEnvKey] = *state.OriginalSubagentModel
	} else {
		delete(env, claudeSubagentModelEnvKey)
	}
	state.SubagentModelManaged = false
	return true
}

func claudeSubagentTransition(nextManaged bool, envChanged bool) string {
	if !envChanged {
		return ""
	}
	if nextManaged {
		return claudeSubagentTransitionInject
	}
	return claudeSubagentTransitionRestore
}

func (css *ClaudeSettingsService) proxyStatusLocked() (ClaudeProxyStatus, error) {
	status := ClaudeProxyStatus{Enabled: false, BaseURL: css.baseURL()}
	settingsPath, _, err := css.paths()
	if err != nil {
		return status, err
	}
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return status, nil
		}
		return status, err
	}
	// 使用 map[string]any 宽容解析，避免 env 中非字符串值导致整体解析失败
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		return status, nil
	}
	env, _ := payload["env"].(map[string]any)
	if env == nil {
		return status, nil
	}
	// 将 env 值转为字符串进行比较（nil 时返回空字符串）
	baseURLVal := anyToString(env["ANTHROPIC_BASE_URL"])
	baseURL := css.baseURL()
	// 只检查 base_url 是否指向本地代理，因为：
	// 1. base_url 是决定代理是否生效的关键字段
	// 2. auth_token 可能被 Claude CLI 覆盖，但不影响代理功能
	// 去除尾随斜杠以避免用户手动编辑时的小差异导致状态误判
	enabled := strings.EqualFold(
		strings.TrimSuffix(strings.TrimSpace(baseURLVal), "/"),
		strings.TrimSuffix(strings.TrimSpace(baseURL), "/"),
	)
	status.Enabled = enabled
	return status, nil
}

func (css *ClaudeSettingsService) EnableProxy() error {
	css.mu.Lock()
	defer css.mu.Unlock()
	return css.enableProxyWithAuthField(css.proxyAuthField())
}

func (css *ClaudeSettingsService) enableProxyWithAuthField(authField string) error {
	settingsPath, backupPath, err := css.paths()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o755); err != nil {
		return err
	}

	// 幂等化检查：状态文件存在则视为已启用，不覆盖基线
	stateExists, err := ProxyStateExists("claude")
	if err != nil {
		return err
	}

	// 读取现有配置（最小侵入模式：保留用户的其他配置）
	var existingData map[string]interface{}
	fileExisted := false
	if _, statErr := os.Stat(settingsPath); statErr == nil {
		fileExisted = true
		content, readErr := os.ReadFile(settingsPath)
		if readErr != nil {
			return readErr
		}
		// 仅首次启用时创建备份，避免重复 Enable 覆盖基线
		if !stateExists {
			if err := os.WriteFile(backupPath, content, 0o600); err != nil {
				return err
			}
		}
		// 解析现有配置（仅当文件非空时）
		if len(content) > 0 {
			if err := json.Unmarshal(content, &existingData); err != nil {
				// JSON 解析失败，使用空配置继续（备份已保存）
				fmt.Printf("[警告] settings.json 格式无效，已备份到 %s，将使用空配置: %v\n", backupPath, err)
				existingData = make(map[string]interface{})
			}
		}
		if existingData == nil {
			existingData = make(map[string]interface{})
		}
	} else if errors.Is(statErr, os.ErrNotExist) {
		// 文件不存在，使用空配置
		existingData = make(map[string]interface{})
	} else {
		// 其他 stat 错误（权限等），返回错误避免意外覆盖
		return fmt.Errorf("无法读取 settings.json: %w", statErr)
	}

	var proxyState *ProxyState
	// 首次启用：记录启用前的关键字段基线到状态文件
	if !stateExists {
		envRaw, _ := existingData["env"].(map[string]interface{})
		state := &ProxyState{
			TargetPath:        settingsPath,
			FileExisted:       fileExisted,
			EnvExisted:        envRaw != nil,
			InjectedBaseURL:   css.baseURL(),
			InjectedAuthToken: claudeProxyAuthValue,
			InjectedAuthField: normalizeClaudeProxyAuthField(authField),
		}
		if envRaw == nil {
			envRaw = make(map[string]interface{})
		}
		if envRaw != nil {
			if v, ok := envRaw["ANTHROPIC_BASE_URL"]; ok {
				s := anyToString(v)
				state.OriginalBaseURL = &s
			}
			if v, ok := envRaw[claudeAuthTokenEnvKey]; ok {
				s := anyToString(v)
				state.OriginalAuthToken = &s
			}
			if v, ok := envRaw[claudeAPIKeyEnvKey]; ok {
				s := anyToString(v)
				state.OriginalAPIKey = &s
			}
		}
		captureClaudeSubagentModelBaseline(state, envRaw)
		if err := SaveProxyState("claude", state); err != nil {
			return err
		}
		proxyState = state
	} else if state, loadErr := LoadProxyState("claude"); loadErr == nil {
		if state.Version < proxyStateVersion {
			envRaw, _ := existingData["env"].(map[string]interface{})
			if envRaw == nil {
				envRaw = make(map[string]interface{})
			}
			if state.Version < 2 {
				if v, ok := envRaw[claudeAPIKeyEnvKey]; ok {
					s := anyToString(v)
					state.OriginalAPIKey = &s
				}
			}
			if state.Version < 3 {
				captureClaudeSubagentModelBaseline(state, envRaw)
			}
		}
		state.Version = proxyStateVersion
		state.InjectedAuthField = normalizeClaudeProxyAuthField(authField)
		state.InjectedSubagentModel = claudeManagedSubagentModel
		if err := SaveProxyState("claude", state); err != nil {
			return err
		}
		proxyState = state
	}

	// 仅更新代理相关字段，保留其他配置（如 model, alwaysThinkingEnabled, enabledPlugins）
	env, ok := existingData["env"].(map[string]interface{})
	if !ok {
		env = make(map[string]interface{})
	}
	applyClaudeProxyAuthEnv(env, authField)
	env["ANTHROPIC_BASE_URL"] = css.baseURL()
	subagentEnvChanged := reconcileClaudeSubagentModelEnv(env, proxyState, css.subagentModelRequired)
	existingData["env"] = env
	if proxyState != nil {
		proxyState.SubagentModelTransition = claudeSubagentTransition(
			proxyState.SubagentModelManaged,
			subagentEnvChanged,
		)
		if err := SaveProxyState("claude", proxyState); err != nil {
			return err
		}
	}

	// 原子写入
	if err := AtomicWriteJSON(settingsPath, existingData); err != nil {
		return err
	}
	if proxyState != nil && proxyState.SubagentModelTransition != "" {
		proxyState.SubagentModelTransition = ""
		if err := SaveProxyState("claude", proxyState); err != nil {
			return err
		}
	}
	return nil
}

func (css *ClaudeSettingsService) ReapplyProxyAuthField(authField string) error {
	css.mu.Lock()
	defer css.mu.Unlock()

	status, err := css.proxyStatusLocked()
	if err != nil || !status.Enabled {
		return err
	}
	stateExists, err := ProxyStateExists("claude")
	if err != nil || !stateExists {
		return err
	}
	if _, err := LoadProxyState("claude"); err != nil {
		return fmt.Errorf("Claude 代理状态无效，跳过认证字段重写: %w", err)
	}
	return css.enableProxyWithAuthField(authField)
}

func (css *ClaudeSettingsService) ReconcileProxyAuthField() error {
	return css.ReapplyProxyAuthField(css.proxyAuthField())
}

func (css *ClaudeSettingsService) DisableProxy() error {
	css.mu.Lock()
	defer css.mu.Unlock()
	return css.disableProxyLocked()
}

func (css *ClaudeSettingsService) disableProxyLocked() error {
	settingsPath, _, err := css.paths()
	if err != nil {
		return err
	}

	// 读取当前 settings.json（保留用户在代理期间的所有编辑）
	content, err := os.ReadFile(settingsPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// 配置文件不存在，清理状态文件后返回
			return DeleteProxyState("claude")
		}
		return err
	}

	payload := make(map[string]interface{})
	if len(content) > 0 {
		if err := json.Unmarshal(content, &payload); err != nil {
			return fmt.Errorf("settings.json 解析失败，请检查文件格式: %w", err)
		}
	}
	if payload == nil {
		payload = make(map[string]interface{})
	}

	// 尝试加载状态文件
	state, stateErr := LoadProxyState("claude")
	if stateErr != nil {
		// 兜底：状态文件缺失/损坏时，仅在字段仍等于代理值时才删除
		// 避免误删用户自定义的直连配置
		env, _ := payload["env"].(map[string]interface{})
		if env == nil {
			return DeleteProxyState("claude")
		}

		changed := false
		proxyBaseURL := css.baseURL()
		currentBaseURL := anyToString(env["ANTHROPIC_BASE_URL"])
		if strings.EqualFold(
			strings.TrimSuffix(strings.TrimSpace(currentBaseURL), "/"),
			strings.TrimSuffix(strings.TrimSpace(proxyBaseURL), "/"),
		) {
			delete(env, "ANTHROPIC_BASE_URL")
			changed = true
		}
		if anyToString(env[claudeAuthTokenEnvKey]) == claudeProxyAuthValue {
			delete(env, claudeAuthTokenEnvKey)
			changed = true
		}
		if anyToString(env[claudeAPIKeyEnvKey]) == claudeProxyAuthValue {
			delete(env, claudeAPIKeyEnvKey)
			changed = true
		}
		if anyToString(env[claudeSubagentModelEnvKey]) == claudeManagedSubagentModel {
			delete(env, claudeSubagentModelEnvKey)
			changed = true
		}

		if changed {
			payload["env"] = env
			if err := AtomicWriteJSON(settingsPath, payload); err != nil {
				return err
			}
		}

		// 清理状态文件（存在但损坏时尤为重要）
		return DeleteProxyState("claude")
	}

	// 有状态文件：按基线做"手术式"恢复
	env, _ := payload["env"].(map[string]interface{})
	if env == nil {
		env = make(map[string]interface{})
	}
	if state.Version < proxyStateVersion {
		if state.Version < 2 {
			if v, ok := env[claudeAPIKeyEnvKey]; ok {
				s := anyToString(v)
				state.OriginalAPIKey = &s
			}
		}
		if state.Version < 3 {
			captureClaudeSubagentModelBaseline(state, env)
		}
		state.Version = proxyStateVersion
		if err := SaveProxyState("claude", state); err != nil {
			return err
		}
	}

	// 恢复或删除 ANTHROPIC_BASE_URL
	if state.OriginalBaseURL != nil {
		env["ANTHROPIC_BASE_URL"] = *state.OriginalBaseURL
	} else {
		delete(env, "ANTHROPIC_BASE_URL")
	}

	// 恢复或删除 ANTHROPIC_AUTH_TOKEN
	if state.OriginalAuthToken != nil {
		env[claudeAuthTokenEnvKey] = *state.OriginalAuthToken
	} else {
		delete(env, claudeAuthTokenEnvKey)
	}
	if state.OriginalAPIKey != nil {
		env[claudeAPIKeyEnvKey] = *state.OriginalAPIKey
	} else {
		delete(env, claudeAPIKeyEnvKey)
	}

	// 同时收敛可能中断的过渡状态；用户手动修改后保持其最新值。
	reconcileClaudeSubagentModelEnv(env, state, false)

	// 若 env 变空且启用前不存在 env，则移除整个 env 对象
	if len(env) == 0 && !state.EnvExisted {
		delete(payload, "env")
	} else {
		payload["env"] = env
	}

	if err := AtomicWriteJSON(settingsPath, payload); err != nil {
		return err
	}

	return DeleteProxyState("claude")
}

func (css *ClaudeSettingsService) paths() (settingsPath string, backupPath string, err error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", err
	}
	dir := filepath.Join(home, claudeSettingsDir)
	return filepath.Join(dir, claudeSettingsFileName), filepath.Join(dir, claudeBackupFileName), nil
}

func (css *ClaudeSettingsService) baseURL() string {
	return relayBaseURLFromAddr(css.relayAddr)
}

// relayBaseURLFromAddr 将代理监听地址转换为客户端可访问的基础地址（如 :18100 → http://127.0.0.1:18100）。
func relayBaseURLFromAddr(relayAddr string) string {
	addr := strings.TrimSpace(relayAddr)
	if addr == "" {
		addr = ":18100"
	}
	if strings.HasPrefix(addr, "http://") || strings.HasPrefix(addr, "https://") {
		return addr
	}
	host := addr
	if strings.HasPrefix(host, ":") {
		host = "127.0.0.1" + host
	}
	if !strings.Contains(host, "://") {
		host = "http://" + host
	}
	return host
}

// anyToString 将 any 类型安全转换为字符串，nil 返回空字符串
func anyToString(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}

func mergeClaudeCLIConfig(raw map[string]interface{}, editable map[string]interface{}) map[string]interface{} {
	next := raw
	if next == nil {
		next = make(map[string]interface{})
	}

	env, _ := next["env"].(map[string]interface{})
	if env == nil {
		env = make(map[string]interface{})
	}

	for key, value := range cloneCLIEditableMap(editable) {
		if key == "env" {
			if customEnv, ok := value.(map[string]interface{}); ok {
				for envKey, envValue := range customEnv {
					if envKey == "ANTHROPIC_BASE_URL" || envKey == claudeAuthTokenEnvKey || envKey == claudeAPIKeyEnvKey {
						continue
					}
					env[envKey] = envValue
				}
			}
			continue
		}

		next[key] = value
	}

	if len(env) > 0 {
		next["env"] = env
	}

	return next
}

// ApplySingleProvider 直连应用单一供应商（仅在代理关闭时可用）
// 将指定 provider 的配置直接写入 Claude Code 的 settings.json
func (css *ClaudeSettingsService) ApplySingleProvider(providerID int) error {
	css.mu.Lock()
	defer css.mu.Unlock()

	// 1. 检查代理状态：代理启用时禁止直连应用
	proxyStatus, err := css.proxyStatusLocked()
	if err != nil {
		return fmt.Errorf("检查代理状态失败: %w", err)
	}
	if proxyStatus.Enabled {
		return fmt.Errorf("本地代理已启用，请先关闭代理再进行直接应用")
	}

	// 2. 加载 provider 列表
	providers, err := loadProviderSnapshot("claude")
	if err != nil {
		return fmt.Errorf("加载供应商配置失败: %w", err)
	}

	// 3. 查找目标 provider
	provider, found := findProviderByID(providers, int64(providerID))
	if !found {
		return fmt.Errorf("未找到 ID 为 %d 的供应商", providerID)
	}

	if claudeAPIFormatNeedsTransform(provider.APIFormat) {
		return fmt.Errorf("供应商 '%s' 当前 API 格式仅支持托管路由，不能直接应用", provider.Name)
	}

	// 4. 验证 provider 配置
	if provider.APIURL == "" {
		return fmt.Errorf("供应商 '%s' 未配置 API 地址", provider.Name)
	}
	if provider.APIKey == "" {
		return fmt.Errorf("供应商 '%s' 未配置 API 密钥", provider.Name)
	}
	authEnvKey, directAuthSupported := claudeProviderAuthEnvKey(provider.ConnectivityAuthType)
	if !directAuthSupported {
		return fmt.Errorf("供应商 '%s' 使用自定义认证 Header，仅支持托管路由", provider.Name)
	}

	// 5. 获取配置文件路径
	settingsPath, _, err := css.paths()
	if err != nil {
		return fmt.Errorf("获取配置路径失败: %w", err)
	}

	// 6. 创建备份
	if _, err := CreateBackup(settingsPath); err != nil {
		// 备份失败不阻塞，仅记录日志
		fmt.Printf("[ClaudeSettingsService] 备份失败（非阻塞）: %v\n", err)
	}

	// 7. 读取现有配置（最小侵入模式）
	existingData := make(map[string]interface{})
	if data, readErr := os.ReadFile(settingsPath); readErr == nil && len(data) > 0 {
		if unmarshalErr := json.Unmarshal(data, &existingData); unmarshalErr != nil {
			return fmt.Errorf("settings.json 解析失败，请检查文件格式: %w", unmarshalErr)
		}
	}
	existingData = mergeClaudeCLIConfig(existingData, provider.CLIConfig)

	// 8. 仅更新代理相关字段
	env, ok := existingData["env"].(map[string]interface{})
	if !ok {
		env = make(map[string]interface{})
	}
	env["ANTHROPIC_BASE_URL"] = normalizeURLTrimSlash(provider.APIURL)
	delete(env, claudeAuthTokenEnvKey)
	delete(env, claudeAPIKeyEnvKey)
	env[authEnvKey] = provider.APIKey
	existingData["env"] = env

	// 9. 原子写入
	if err := AtomicWriteJSON(settingsPath, existingData); err != nil {
		return fmt.Errorf("写入配置失败: %w", err)
	}

	return nil
}

// GetDirectAppliedProviderID 返回当前直连应用的 Provider ID
// 通过读取 CLI 配置文件反推当前使用的 provider
// 返回值：
//   - nil: 配置指向本地代理 或 无法匹配到 provider
//   - *int64: 匹配到的 provider ID
func (css *ClaudeSettingsService) GetDirectAppliedProviderID() (*int64, error) {
	css.mu.Lock()
	defer css.mu.Unlock()

	// 1. 检查代理状态
	proxyStatus, err := css.proxyStatusLocked()
	if err != nil {
		return nil, fmt.Errorf("检查代理状态失败: %w", err)
	}
	// 代理启用时，直连状态无意义
	if proxyStatus.Enabled {
		return nil, nil
	}

	// 2. 读取当前 settings.json
	settingsPath, _, err := css.paths()
	if err != nil {
		return nil, fmt.Errorf("获取配置路径失败: %w", err)
	}

	data, err := os.ReadFile(settingsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("读取配置失败: %w", err)
	}

	var payload map[string]interface{}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, nil
	}

	env, _ := payload["env"].(map[string]interface{})
	if env == nil {
		return nil, nil
	}

	currentURL := anyToString(env["ANTHROPIC_BASE_URL"])
	if currentURL == "" {
		return nil, nil
	}

	// 3. 加载 provider 列表并匹配
	providers, err := loadProviderSnapshot("claude")
	if err != nil {
		return nil, fmt.Errorf("加载供应商配置失败: %w", err)
	}

	// 4. 按 URL + Key 匹配 provider
	for _, p := range providers {
		authEnvKey, supported := claudeProviderAuthEnvKey(p.ConnectivityAuthType)
		if !supported {
			continue
		}
		currentKey := anyToString(env[authEnvKey])
		if urlsEqualFold(p.APIURL, currentURL) && p.APIKey == currentKey {
			id := p.ID
			return &id, nil
		}
	}

	return nil, nil
}
