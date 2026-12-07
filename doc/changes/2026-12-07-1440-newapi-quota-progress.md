<!--
@name: 额度卡片进度条展示变更
@Descripttion: 记录同时返回已用量与总量的货币额度（如 NewAPI）从余额卡片改为进度条展示的实现、影响范围与验证结果。
@version: 1.0.0
@Author: sm
@Date: 2026-12-07 14:40:00
@LastEditTime: 2026-12-07 14:40:00
@FilePath: doc/changes/2026-12-07-1440-newapi-quota-progress.md
-->

# 额度卡片进度条展示变更

变更时间为 2026-12-07 14:40:00（Asia/Shanghai，UTC+08:00）。

涉及范围包括供应商首页额度卡片与托盘的额度分类逻辑。

发布版本为 v2.12.5，同步各平台构建元数据和版本更新说明。

## 问题背景

NewAPI 模板的查询脚本会同时返回 `used`、`total` 和 `remaining`，但前端把“无重置时间的货币额度”统一归为余额卡片。余额卡片只渲染剩余金额，悬停提示也只有“剩余”，因此已用量和总量在界面上看不到。

后端 `services/providerquotaqueryservice.go` 保留了 `total` 与 `used`，数据链路本身没有丢字段，问题只出在前端分类与渲染。

## 变更内容

- `frontend/src/components/Main/utils/providerQuotaCardDisplay.ts` 新增 `hasProviderQuotaTrackedUsage`：当 `used > 0`、`total > 0` 且非不限额时返回 `true`。
- `isProviderQuotaBalanceItem` 排除上述条件，满足时不再归入余额卡片，改走进度条区域。进度条、百分比与“已用 / 总量”提示复用既有逻辑，无需修改组件。
- 托盘共享快照的分类函数同样使用该判断，托盘中的 NewAPI 额度同步显示为进度条。
- 改为进度条后，余额面板的“更新时间”与“刷新额度”按钮随之消失，这是回归。修复方式：`ProviderCard.vue` 中，进度条区域在存在带 `queriedAt` 的额度项时（远程查询结果）渲染同样的更新时间与刷新按钮，行内布局与独立布局各一处。
- 进度条额度项的悬浮提示在远程货币额度且无重置倒计时时改用 `quotaTooltipWithRemaining` 文案，同时显示已用、总量与剩余，中英文 locale 同步新增。
- 单元测试更新：余额类 fixture 明确 `used: 0`，新增“有已用与总量走进度条”和“不限额保持余额卡片”两条用例。`ProviderCard.test.ts` 新增远程 used/total 额度保留刷新入口与剩余、纯余额项不渲染进度条刷新行的用例。

## 影响范围

- 同时返回已用量与总量的其他货币源也会改为进度条，例如 OpenRouter。
- 仅返回剩余额度的官方余额源（如 DeepSeek、SiliconFlow、StepFun）保持余额卡片。
- NewAPI 新账号 `used` 为 0 时仍显示余额卡片，用量从 0 变为大于 0 后切换为进度条。
- 联动的 codenotch 读取的是 Go 端 `services/traysnapshotservice.go` 写出的 `displayKind`。本次未修改 Go 端判定，因此 codenotch 中 NewAPI 仍按余额显示剩余。若需统一，需改 Go 端判定，codenotch 无需改代码。

## 验证结果

- `pnpm test:unit` 通过（78 个文件，609 个用例）。
- `pnpm exec vue-tsc --noEmit` 通过。
- 未运行 lint，未执行构建，未在桌面应用中手动验证卡片与托盘的实际显示。
