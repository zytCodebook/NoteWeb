# P1-A 原型验证记录

2026-11-30。Windows 11 build 26200 的 C:、E: 本地 NTFS，以及 Ubuntu WSL2 `6.18.33.2-microsoft-standard-WSL2` 的 Linux 本地 ext4。Go `1.26.6`，amd64，Go Unicode 数据 `15.0.0`。原型使用一次性目录，与已有用户样例和运行服务隔离。三个环境的原型回放均退出 0。Windows 回放同时验证了应拒绝的 Go 折叠方案。

## 实测结果

| 验证项 | Windows NTFS | Ubuntu ext4 |
|---|---|---|
| `P1-FS-01` 根和路径边界 | 文件身份区分同级、重叠和重复目录。`os.Root` 读取合法 Markdown，并拒绝父级越界和指向同级的 junction。junction 在读取文件数据前可见，tag 为 `0xa0000003`。C: 上的 8.3 别名能被 OS 解析到同一文件，但目录枚举仅有长名称。E: 未生成短名，跳过该子例。 | 内部文件可读，父级越界和绝对 symlink 无法读取。普通子目录与根共享 `statx` mount ID。同设备 bind mount 可通过普通 `os.Root` 打开，`statx` 能区分，带 `RESOLVE_NO_XDEV` 的 `openat2` 在打开前拒绝。 |
| `P1-FS-01` 云占位 | Cloud Files API 在一次性 NTFS 同步根下创建了实际的 4,096 字节离线占位文件。两个卷上的目录枚举和 `Root.Lstat` 都返回 `0x00400020`。属性查询报告 tag `0`，`CfGetPlaceholderInfo` 确认检查前后本地数据均为 0 字节。同步根测试完已注销。 | 不适用。 |
| `P1-FS-02` 文件名和 v2 编码 | v2 的 NUL 分隔字节和版本变化后的哈希检查通过。两卷均能同时创建 `ᲀ.md` / `В.md` 和 `𐐨.md` / `𐐀.md`，文件 ID 不同。Go `unicode.ToUpper` 将每组折叠为同一值，淘汰该候选。`CompareStringOrdinal` 在七个样例上与实际卷一致。系统 UTF-16 大写表在每卷的 1,190 组 BMP 样例上与实际卷一致，分别用时 2.66 秒和 1.53 秒。 | v2 编码、版本变化后的哈希和七组不等文件名均通过，支持该 ext4 样例的字节精确候选。 |
| `P1-WRITE-01` 写入锁原语 | `LockFileEx` 拒绝第二个独立进程。终止持锁进程后，第三个进程复用仍存在的锁文件并成功获得锁。 | `flock` 通过同一流程。 |
| `P1-APP-01` 私有数据与发布原语 | 目录 DACL 保护了用户和 SYSTEM 的访问边界，暂存文件与置换后的文件保有该限制。刷新暂存内容后终止子进程，旧目录记录完整。完成 `MoveFileEx` 置换后终止子进程，新记录完整。缺少暂存文件的置换保留现有记录，从复制的记录字节可以恢复。 | 目录 `0700`、文件 `0600`。`rename` 后刷新父目录，进程中断和恢复检查与 Windows 同样通过。 |

## 实现约束与待补证据

- Windows 路径检查还需识别 `OFFLINE`、`RECALL_ON_OPEN` 和 `RECALL_ON_DATA_ACCESS`，其中可能只有目录枚举提供召回标记。保留禁止访问 reparse 条目的既定规则。当前证据覆盖 Cloud Files API 生成的离线文件，生产目录树、逐段访问与目录占位回归仍待验证。 [Windows 文件属性](https://learn.microsoft.com/en-us/windows/win32/fileio/file-attribute-constants) · [占位文件查询](https://learn.microsoft.com/en-us/windows/win32/api/cfapi/nf-cfapi-cfgetplaceholderinfo)
- Windows 系统大写表的 SHA-256 为 `41c26bc7a12bdaeb26025c93118697c7e3ef81ee048b00fe5cce2a472e0e0742`。该指纹仅标识这次运行的系统表。句柄绑定、目录大小写标志和普通权限读取结果见下一节。ReFS、网络卷、折叠等价性和真实索引版本漂移仍缺证据。 [NTFS 保留文件](https://learn.microsoft.com/openspecs/windows_protocols/ms-fscc/b04c3bd0-79dc-4e58-b8ed-74f19fc2ea0a) · [折叠版本 ADR](../../docs/adr/0002-filesystem-authority.md#amendment-3--versioned-path-folding)
- 写入锁与目录发布已验证到原语层。仍需接入 `serve` 和维护命令验证同一实例的锁竞争、未知目录格式拒绝及真实迁移恢复，并验证断电恢复。浏览器渲染、实库以及工作区注册到读取的产品链路尚待执行。 [Phase 1 计划](../../docs/PLAN-PHASE1.md#3-risk-validation)

## P1-FS-02 · Windows 运行时判定

2026-11-30 使用非提升 Windows 令牌复跑 `TestWindowsRegisteredRootVolumeBinding` 和 `TestWindowsUpperTableCandidate`，C:、E: 两次运行均退出 0。每卷的测试根与普通子目录从句柄返回相同的 NTFS 卷 GUID 和卷序列号、不同的文件 ID。两次运行的卷 GUID 路径 SHA-256 前缀分别为 `2d96cf121d9f` 和 `fdb4b0198836`，确认测试位于不同卷。两卷均在私有临时子目录打开大小写敏感标志，随后用仅读属性的句柄确认父子目录在同卷上报告不同的大小写模式。生产应用只需查询该标志。 [原型代码](../../scripts/p1a-probes/probe_windows_test.go) · [目录大小写标志](https://learn.microsoft.com/windows-hardware/drivers/ddi/ntifs/ns-ntifs-_file_case_sensitive_information)

两卷各 1,190 组样例再次通过，系统表指纹未变。使用从根句柄取得的卷 GUID 定位卷内 `$UpCase` 后，普通读取在两卷均返回访问拒绝，原型报告“未确认”。卷信息查询接口提供卷与文件系统信息，其公开返回结构没有大写表或指纹。现有证据不足以启用依赖折叠等价性的索引及规范路径键写入。 [卷信息接口](https://learn.microsoft.com/windows/win32/api/fileapi/nf-fileapi-getvolumeinformationbyhandlew) · [NTFS 卷数据结构](https://learn.microsoft.com/windows/win32/api/winioctl/ns-winioctl-ntfs_volume_data_buffer)

| 待验证情形 | 判定和应有行为 |
|---|---|
| 从注册根识别卷 | 用已验证的根目录句柄查询文件系统类型、卷 GUID、卷序列号和根文件 ID。测试证据应绑定到该卷，盘符仅供显示。另查根及参与路径键的各级目录的大小写标志。卷信息、目录标志或卷绑定无法取得时，结果为未确认。 [句柄的卷 GUID 路径](https://learn.microsoft.com/windows/win32/api/fileapi/nf-fileapi-getfinalpathnamebyhandlew) · [文件 ID](https://learn.microsoft.com/windows/win32/api/winbase/ns-winbase-file_id_info) · [目录大小写标志](https://learn.microsoft.com/windows-hardware/drivers/ddi/ntifs/ns-ntifs-_file_case_sensitive_information) |
| 以普通权限确认折叠 | 原型需证明卷表与候选一致，或给出能证明获准名称范围内等价的普通权限方法。记录卷标识、系统表指纹和验证覆盖范围。已有两卷样例可用于发现不匹配。样例通过、同为 NTFS 或系统表指纹相同都只能作为辅助证据。只读注册目录无需写探针。 [只读注册约束](../../docs/adr/0005-workspace-registration-and-containment.md#read-only-workspaces) |
| 不一致、未确认或版本漂移 | 注入候选差异、权限拒绝、卷或根变化和目录大小写模式变化，分别确认受影响索引停止参与查询和更新，索引发布及依赖规范路径键的写入暂停。保留原路径、草稿和已有索引以供恢复。具备逐段边界验证条件时，仍可用安全枚举和根内读取浏览已有工作区。 |
| 恢复 | 重新确认当前卷与目录策略后再选择折叠实现。若已记录的 profile 或 `FOLD_VERSION` 不匹配，重建并一并发布 profile、版本、索引行和 generation。核对重建前旧键未被使用，原路径与草稿仍可恢复。 [版本化折叠 ADR](../../docs/adr/0002-filesystem-authority.md#amendment-3--versioned-path-folding) |

### BMP 扩展回放与读取原型

以非提升令牌在 C:、E: 分别运行 `TestWindowsNTFSBMPConformance`，两次均退出 0。测试在同卷一次性目录用固定长前缀和扩展名对 63,447 个可用 BMP 字符逐一尝试独占创建。比较候选表预期的类与文件系统实际的创建结果。随后用文件身份核对每个已存在别名。两个卷均得到 62,474 个独立条目和 973 个同身份别名。C: 生成及检查用时 33.442 秒，含清理 58.92 秒。E: 分别为 24.873 秒和 42.78 秒。样例目录已由测试清理。配对以 BMP 单字符位点为限，不涵盖所有补充平面序列和命名上下文。 [NTFS 大写表](https://learn.microsoft.com/openspecs/windows_protocols/ms-fscc/b04c3bd0-79dc-4e58-b8ed-74f19fc2ea0a)

这项测试扩大了两个已测卷的证据范围。它需要同卷可写临时目录，耗时也超出了普通注册适合承担的检查。本轮仅将其作为可选离线诊断。直接读取 `$UpCase` 仍受权限限制。普通权限下，针对任意注册卷的折叠启用条件仍待定。按既定规则，在卷规则无法确认时，保留原路径和草稿，停止使用受影响索引和规范路径键写入。 [版本化折叠 ADR](../../docs/adr/0002-filesystem-authority.md#amendment-3--versioned-path-folding)

原型 `TestWindowsReadEnumeratedSpelling` 从 `os.Root` 的目录枚举取实际名称打开现有普通文件。两组会被 Go 大写折叠合并的文件各自返回正确内容。该证据支持把基于已枚举名称的只读浏览与索引启用分开。本轮阅读实现与验证见下节。 [工作区访问设计](../../docs/DESIGN-WORKSPACE-ACCESS.md#3-api-path-validation-relative-input-every-request)

复跑扩展用例时，在下面 Windows 命令构建后使用 `DK_P1A_PROBE_NTFS_BMP=1`，每次运行先确认 `TEMP` 位于目标 NTFS 卷且该目录可写。只读枚举原型可以单独运行。

```powershell
$env:DK_P1A_PROBE_NTFS_BMP = '1'
& $probeExe '-test.v' '-test.run=^TestWindows(NTFSBMPConformance|ReadEnumeratedSpelling|RegisteredRootVolumeBinding)$' '-test.timeout=180s'
Remove-Item Env:DK_P1A_PROBE_NTFS_BMP
```

## P1-A 阅读链路验收

2026-11-30，用新构建的内嵌前端二进制，在独立回环端口及私有应用目录启动服务。独立 MySQL 容器使用 Gate B 固定镜像，实测版本 `8.4.13`，显式迁移后 `/healthz` 为 `ok`。测试沿用此前的 `workspace/README.md`、`workspace/nested/inside.md` 和同级 `sibling/outside.md` 样例。 [固定镜像](../2026-11-28-gate-b/mysql-fixture.json)

| 操作 | 观察结果 |
|---|---|
| 在 Edge 通过 `/knowledge` 注册样例目录并展开 `nested` | 本地 `catalog.json` 出现唯一的工作区记录，树中有 `README.md` 和 `nested/inside.md`。 |
| 打开 `README.md`，分别点击 `Outside` 和 `Inside` | `Outside` 显示拒绝提示，浏览器未向目标发请求。直接请求 `../sibling/outside.md` 返回 `400 E_PATH_INVALID`。`Inside` 显示目标 Markdown 的标题和内容。 |
| 停止独立 MySQL 容器，保持服务进程 | `/healthz` 返回 `degraded`、`db=down` 和 `db_unavailable`。通过新 Edge 会话再次展开目录、打开文档并检查两个链接。提交新注册请求得到 `503 E_DB_UNAVAILABLE`。 |
| MySQL 停止期间重启隔离服务 | 同一工作区 ID 仍存在，读取 `nested/inside.md` 成功，`catalog.json` 的 SHA-256 与断开前相同。 |

Windows 的冻结安装、类型检查、前端构建、`go test -count=1 ./...`、`go vet ./...` 和 `go build ./...` 均通过。`TestWorkspaceReadsWithoutMySQL` 在 Windows 和 WSL Linux 均通过，覆盖精确名称、嵌套工作区拒绝、Markdown 链接和目录记录恢复。测试容器、应用进程和隔离目录已清理。正式服务的 8080 端口未用于本轮复验。索引路径键启用、版本漂移恢复和完整 P1-A 验收仍待完成。

### 独立复验

用本轮重新构建的嵌入式二进制复跑 Windows HTTP 链路，使用相同固定镜像、独立临时 MySQL 和私有应用目录。显式迁移、健康启动、只读注册、目录树、工作区内链接及其目标、越界 `400 E_PATH_INVALID`、非法 UTF-8 `422 E_DOCUMENT_UNSUPPORTED` 均通过。停库后读接口返回 200，新增注册返回 `503 E_DB_UNAVAILABLE`。停库期间重启服务后仍能读取同一工作区，目录记录 SHA-256 一致。独立实例已清理。前端类型检查、构建及 Go test、vet、build 均复跑通过。浏览器点击及 WSL Linux 结果采用上一节的已有证据。

最小阅读链路通过。完整 `P1-FS-01` 仍需在应用入口验证平台边界和错误码。当前 `ErrBoundary` 统一返回 `E_PATH_OUTSIDE_ROOT`，与工作区设计对根内 reparse 条目要求 `E_PATH_REPARSE` 存在差异。完整 `P1-A` 按计划继续验收工作台入口、阅读大纲、渲染策略和最近阅读位置。

## P1-A 入口、渲染与最近阅读复验

2026-11-30 在 Windows NTFS 及 WSL Linux 临时文件系统运行应用路由回归。测试经本地会话注册工作区，调用目录树和文档 API。 [应用入口用例](../../scripts/p1a-probes/probe_test.go)

| 用例 | 实测结果 |
|---|---|
| Windows junction | 根内目标返回 `400 E_PATH_REPARSE`。同级越界目标返回 `400 E_PATH_OUTSIDE_ROOT`。目录树隐藏两个 junction，实际子目录可读。 |
| NTFS 8.3 别名 | 精确名称阅读器返回 `404 E_NOT_FOUND`。目录枚举中的实际长名称读取成功。 |
| Windows 离线占位 | 目录树省略占位文件，直接读取返回 `400 E_PATH_OUTSIDE_ROOT`。请求前后本地驻留均为 0 字节。 |
| WSL Linux 同设备 bind mount | 应用的目录树和文档请求均返回 `400 E_PATH_OUTSIDE_ROOT`。父树省略挂载目录。 |
| P1-RENDER-01 | Edge 渲染本地 PNG、代码高亮、Mermaid 流程图和时序图。错误图表显示源码。原始 HTML、SVG 和远程图像保持惰性，未观察到目标请求或脚本执行。危险 URL 被拒绝，缺失链接在当前文档内提示。标题跳转、滚动高亮、侧栏切换及无标题时隐藏大纲均通过。源 Markdown 的 SHA-256 保持一致。 |
| 最近阅读和写入门控 | MySQL 8.4.13 正常时保存标题锚点及 180 像素偏移。重启隔离服务后，从工作台恢复同一章节和偏移。携带未验证路径键的写入返回 `409 E_PATH_KEY_UNAVAILABLE`。停止 MySQL 后仍能恢复阅读，位置更新返回 `503 E_DB_UNAVAILABLE`，`reading.json` 的 SHA-256 保持一致。 |

前端冻结安装、类型检查、生产构建，以及 Windows Go 测试、`vet` 和构建通过。Vite 报告两个按需加载的 Mermaid 分块各超过 500 kB。测试容器和隔离服务已清理。P1-FS-02 的卷规则确认、规范路径键启用和索引漂移恢复仍待验证。

## P1-FS-02 路径键应用回归

2026-12-01 在普通 PowerShell 完成 `go test -count=1 ./...` 和 `go vet ./...`，并通过
Linux amd64 交叉构建。E: 上的卷与精确文件名探针通过。应用卷探针在普通权限读取
`$UpCase` 被拒绝后返回未确认。

`TestPathIndexDriftAndRecovery` 用内存索引驱动实际应用路由。它验证未确认状态和
profile、fold version、generation 漂移阻止索引行查询及更新，也验证精确路径的树、
文档、图片和阅读位置仍可访问。失败的重建保留原有状态。重新确认并发布下一代后，
索引查询、更新和新键写入恢复，旧键仍被拒绝，Markdown 和阅读记录保持原有字节。

MySQL 事务复验入口为
`go test -count=1 -v -run '^TestMySQLBootstrap$/^F3_fresh_schema$/^path_index_transactions$' ./internal/httpapi`。
该用例需要已配置的 `DEVKNOWLEDGE_TEST_MYSQL_DSN` 和独立 MySQL 8.4 测试库。
本轮 Docker Linux 引擎不可用，本机 MySQL 服务为 8.0，因此实库事务用例待复验。

## 复验

在仓库根目录运行。原型由独立构建标签控制，工作区外使用测试进程创建的一次性目录。Cloud Files 注册需要当前用户具备在临时目录注册同步根的权限。 [原型代码](../../scripts/p1a-probes)

```powershell
New-Item -ItemType Directory -Force .devknowledge/p1a-probes/work | Out-Null
go test -tags p1aprobes -c -o .devknowledge/p1a-probes/windows.test.exe ./scripts/p1a-probes
$probeExe = (Resolve-Path .devknowledge/p1a-probes/windows.test.exe).Path
& $probeExe '-test.v' '-test.count=1' '-test.timeout=40s'
# Run only the volume binding and uppercase table probes with a non-elevated token.
# & $probeExe '-test.v' '-test.count=1' '-test.run=^TestWindows(RegisteredRootVolumeBinding|UpperTableCandidate)$'
# Point TEMP and TMP to the NTFS test folder on E: for the second run.
$env:TEMP = (Resolve-Path .devknowledge/p1a-probes/work).Path
$env:TMP = $env:TEMP
& $probeExe '-test.v' '-test.count=1' '-test.timeout=40s'
```

Linux 使用同一 Go 源构建并在 WSL 的 Linux 本地 ext4 运行。`mount --bind` 需要测试环境内的挂载权限。构建命令在单独的 PowerShell 会话执行。

```powershell
$env:GOOS = 'linux'
$env:GOARCH = 'amd64'
$env:CGO_ENABLED = '0'
go test -tags p1aprobes -c -o .devknowledge/p1a-probes/linux.test ./scripts/p1a-probes
```

```bash
set -eu
fixture=$(mktemp -d /var/tmp/dk-p1a-XXXXXX)
cleanup() {
  if mountpoint -q "$fixture/root/bind"; then umount "$fixture/root/bind"; fi
  rm -f "$fixture/linux.test"
  rmdir "$fixture/root/bind" "$fixture/root" "$fixture/source" "$fixture"
}
trap cleanup EXIT
mkdir -p "$fixture/root/bind" "$fixture/source"
cp /mnt/e/Study/Go/NoteWeb/.devknowledge/p1a-probes/linux.test "$fixture/linux.test"
chmod 755 "$fixture/linux.test"
mount --bind "$fixture/source" "$fixture/root/bind"
TMPDIR="$fixture" DK_P1A_PROBE_BIND_ROOT="$fixture/root" \
  "$fixture/linux.test" -test.v -test.count=1 -test.timeout=30s
```
