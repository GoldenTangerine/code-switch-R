<!--
@name: 恢复 Linux 标签发布并保留手动构建
@Descripttion: 记录两个构建入口共用 Linux 工作流及发布产物验证。
@version: 1.0.0
@Author: sm
@Date: 2026-12-24 13:03:05
@LastEditTime: 2026-12-24 13:03:05
@FilePath: doc/changes/2026-12-24-1303-linux-release-and-manual.md
-->

# 恢复 Linux 标签发布并保留手动构建

变更时间为 2026-12-24 13:03:05（Asia/Shanghai，UTC+8）。

## 涉及范围

GitHub Actions 的 Release 与 Build Linux 工作流、README 下载及构建说明。

## 变更内容

- 推送版本标签后，Release 调用 Build Linux，使用触发发布的提交和标签版本。三平台构建成功后统一发布，Linux 不重复触发。
- 恢复 AppImage、DEB、RPM 及对应 SHA256 校验文件，恢复 latest.json 的 Linux 条目和发布页安装说明。
- 继续支持手动选择分支或指定已有版本标签。手动运行仅生成 linux-amd64 运行产物，不创建或更新 Release。

## 验证结果

通过 YAML 解析、触发器与依赖检查、Bash 语法检查和版本输入测试。使用模拟三平台产物执行发布文件收集、更新清单和下载说明生成，核对 Linux 上传的六个文件与发布步骤一致，校验清单中的 AppImage 文件名与 SHA256。未触发实际构建。
