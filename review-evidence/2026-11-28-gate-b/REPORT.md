# Gate B 工程引导验证报告

2026-11-28，Windows 和 Ubuntu WSL 均通过工程骨架的自动检查。项目负责人转交了 DeepSeek Harness（DSH）的只读审阅结论，未发现 blocking 或 major 问题。2026-11-30，负责人复验通过并批准 Gate B。 [签核记录](approval.json)

| 任务 | 验证结果 |
|---|---|
| B1 配置与编译 | Go 构建和 `go vet` 通过。已核对 `os.Root` API 断言。无效配置返回可读错误，`MODE=cloud` 非零退出。 |
| B2 本地 HTTP | Host、Origin、CSRF、Cookie、会话值不外泄、保留路径和数据库不可用时的写入拦截均通过测试。 |
| B3 显式迁移 | F1 返回只读降级状态。F2 的空库经 `migrate status` 和启动后仍为零表。F3 显式迁移后返回 `status=ok`、`db=up`、`schema=current`。落后、失败遗留和超前的版本由单元用例核对。 |
| B4 前端 | 仅使用 pnpm 锁文件。冻结安装、类型检查、生产构建和 Vite 健康代理通过。Windows Edge 的隔离冒烟确认数据库不可用时嵌入页面实时显示「只读」。[渲染后的 DOM](edge-smoke-dom.txt) · [校验结果](edge-smoke.json) |
| B5 嵌入产物 | 从没有 `web/dist` 的目录启动二进制。验证 HTML、JS、CSS 及 MIME 类型。资源字节与构建输出一致，缺失资源返回 404。 |
| B6 测试与日志 | 单元、实库、启动前后日志路径检查及源码和构建产物的凭据扫描通过。 |
| B7 复验 | 两个平台均从同一份 56 文件的干净导出运行。下列 JSON 记录逐项命令、输出、退出码和文件哈希。 |

[Windows 完整报告](windows.json) · [Ubuntu WSL 完整报告](posix.json) · [MySQL 镜像及隔离验证记录](mysql-fixture.json)

## 可复验信息

- 两个平台使用 Go 1.26.6、Node.js 24.16.0 和 Corepack 启动的 pnpm 12.23.0。`go.mod` 保持 Go 1.25 系列的 API 基线，依赖要求最低补丁版本 1.25.11。
- MySQL 使用 Docker 官方 8.4.13 镜像，按摘要固定。两平台分别使用独立的回环容器和 `dk_verify` 测试库。测试库和容器已清理。
- Ubuntu 访问 Windows 挂载盘时，前端类型检查或 Go 构建曾超时。最终在 Linux 本地文件系统运行全量验证。启动验证后修改了本地临时外层脚本，导致该脚本退出时报错。仓库内验证器已先写出通过的 JSON。两个 Linux 残留临时目录已补清理并核验。
- 运行 `node scripts/verify-gate-b.mjs` 可复验自动检查。使用私下配置的 `DEVKNOWLEDGE_TEST_MYSQL_DSN` 使测试可创建、使用并清理专用的 `dk_verify` 库。

受测源清单 SHA-256 `6701a322af40abb506ab07711354c228251649b0ea8d29ab9ed9cf098f87951e`。
复算 Windows 和 Ubuntu 的受测源清单时，从原始归档取 `docs/DECISION-LEDGER.md`，从负责人复验归档取 `README.md` 和 `docs/PLAN-PHASE0.md`，其余 53 个文件取自工作区。逐项对照两份 JSON 中的 SHA-256。 [原始台账归档](reviewed-context.zip) · [负责人复验归档](owner-replay-context-20261130.zip)

## DSH 只读审阅与发现处置

DSH 的独立运行通过了 Go 构建、`go vet`、单元测试和前端类型检查。该次运行未配置 MySQL DSN，跳过了实库用例。实库证据为两平台既有完整报告中的 F2 和 F3。

| 审阅项 | 严重度 | 处置与证据 | 处理人 | 状态 |
|---|---|---|---|---|
| 第 1 项 · Edge 证据 | minor | Codex 重跑了本地 Edge 冒烟，归档了渲染 DOM、哈希和断言。复验脚本及输出作为 56 文件清单之外的补充证据。 [复验脚本](edge-smoke.mjs) · [校验结果](edge-smoke.json) | Codex | `fixed` |
| 第 2 项 · 归档范围 | minor | 已明确说明 `reviewed-context.zip` 只保存受测台账。按两份报告的清单复算了全部 56 个文件。 | Codex | `fixed` |
| 第 3 项 · 本地临时状态 | minor | 已清理审阅中指出的临时导出和两个浏览器配置目录，也删去本轮旧的验收辅助脚本。依赖缓存、下载的工具链及 `gate-b-*.json` 保留在已忽略的 `.devknowledge/` 内，正式证据位于本目录。 | Codex | `fixed` |
| 第 4 项 · 随机数读取 | nit | 从 Go 1.24 起，`crypto/rand.Read` 在随机源读取失败时会直接终止进程。项目最低版本为 Go 1.25.11，两处调用已有失败即停止的行为。 [Go 1.24 发布说明](https://go.dev/doc/go1.24#crypto/rand) | Codex | `disputed` |

## 负责人复验与签核

负责人于 2026-11-30 在 Windows 上从干净导出运行 `node scripts/verify-gate-b.mjs`。14 项检查全部通过，包括 MySQL 空库与显式迁移两项实库测试。56 个文件与 2026-11-28 的清单相比，仅决策台账的审阅记录有更新。 [负责人复验报告](owner-replay-20261130-174707.json)

批准的源清单 SHA-256 为 `eca77525fd2d0e1278d71807594d60d3da2b23241ad8f955bf1d41be2676083a`。复算时，从负责人复验归档取 `README.md`、`docs/DECISION-LEDGER.md` 和 `docs/PLAN-PHASE0.md` 的签核前原始字节，其余文件取自工作区。 [负责人复验归档](owner-replay-context-20261130.zip)

负责人在当前对话明确批准 Gate B，Phase 0 完成。 [签核记录](approval.json) · [阶段计划](../../docs/PLAN-PHASE0.md#11-approval-record)
