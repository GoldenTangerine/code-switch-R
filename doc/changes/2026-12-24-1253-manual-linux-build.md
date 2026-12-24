<!--
@name: Linux 改为手动打包
@Descripttion: 记录标签发布范围、手动构建入口和验证结果。
@version: 1.0.0
@Author: sm
@Date: 2026-12-24 12:53:07
@LastEditTime: 2026-12-24 12:53:07
@FilePath: doc/changes/2026-12-24-1253-manual-linux-build.md
-->

# Linux 改为手动打包

变更时间为 2026-12-24 12:53:07（Asia/Shanghai，UTC+8）。

## 涉及范围

GitHub Actions 的 Release 和 Build Linux 工作流，以及 README 下载和构建说明。

## 变更内容

- 推送 `v*` 标签只构建 macOS 和 Windows。发布任务依赖这两项，附件、更新清单和下载说明同步移除 Linux 产物。
- Linux 仅通过 `workflow_dispatch` 手动触发。默认构建当前选定的提交并从 version_service.go 读取版本，也可指定已有版本标签。
- 保留 GTK3、AppImage、DEB、RPM 和 SHA256 校验文件。运行产物为 `linux-amd64`，工作流只读仓库内容，不更新 Release。
- 减少自动构建任务无法保证 GitHub 为 macOS 分配运行器。旧标签重跑仍使用当时的工作流。

## 验证结果

两份 YAML 解析、触发条件和任务依赖检查通过。Linux 和发布步骤的 Bash 语法、默认分支版本、指定标签及错误输入检查通过。仅使用模拟 macOS 和 Windows 产物执行附件准备、更新清单和发布说明生成，核对清单中的三个平台均有对应文件。未创建标签或触发实际构建。
