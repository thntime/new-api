# 交付记录

- 渠道自动禁用连续失败窗口：功能提交 `e89c529b7`；按渠道/Key 在进程内存统计滑动窗口，默认 10 分钟、1 次（1 即旧的立即禁用）。
- CI 修复：`c6cf599d3` 补分组筛选测试的 `/api/option/` mock；完整前端 287 files / 3308 tests 通过。
- Release 修复：`7ad9408dd` 将 macOS 构建固定到 `macos-15` 并移除无效的 `update_release_body`。
- 最新 main 与 `origin/main`：`7ad9408dd`；CI `50770981461`、Release `50770981356`、Build Docker Image `50770981396` 均 success。
- 最新发布：`v1.0.0-rc.53-202612211733`，含 Linux amd64/arm64、macOS、Windows 安装包及三平台校验文件。
- 2026-12-22 10:00 核对：生产 `/api/status` 返回该版本；DB `AutomaticDisableFailureCount=3`，窗口未设置按默认 10 分钟。

## UpdateChannel 应用服务抽取
- 目标：把渠道更新写流程移出 Gin handler，HTTP 契约改用独立 DTO，行为与凭据安全不变。
- 顺序：先补回归测试锁住响应和保留语义，再抽 DTO 与应用入口，最后做正反向验证。
- 最大风险：写流程依赖 Gin 上下文与 controller helper；锁内写入、权限判断和副作用顺序不能漂移。
- 任务 0：HEAD `7ad9408dd`；原工作区只有用户改动的 `PROGRESS.md`；Go 1.26.12 下 22 个顶层测试 PASS、0 FAIL。
- 任务 1：新增 `TestUpdateChannelContractAndStoredValues`，锁住 33 个响应字段、空 key、缺省值保留及敏感配置保留；定向基线 23 PASS、0 FAIL。
- 任务 2：UpdateChannel handler 只解码 DTO、调用 `service.UpdateChannel`、映射错误/响应与记审计；写事务、校验、权限、锁、缓存与脱敏下沉到 `service/channel_update*.go`。
- 任务 3：定向 23 PASS / 0 FAIL / 0 SKIP；服务入口 1 项、service 全包与 dto 全包通过；`go vet` 通过；`gofmt -l` 无输出；`git diff --check` 成功。
- 反向验证：临时移除响应前的 key 清空，契约测试按预期失败并暴露 `sk-secret-value`；还原后定向测试与检查恢复全绿。
- 范围：只改白名单文件，原有测试零改动；未 commit、未 push、未打 tag、未部署；无受阻项。

## 删除 CodeBuddy 接入方式 + 渠道 ID 可改
- 理解的目标：彻底移除 CodeBuddy 的接入方式；所有渠道编辑时可改 ID，并原子迁移日志、额度、任务、能力等引用，按 channels 判冲突。
- 顺序：先删接入方式，再实现后端改名服务与测试，最后接前端编辑与缓存刷新。
- 最大风险：logs.other JSON 跨行引用、三库事务与自增序列、旧测试断言与接口契约。
- 任务 0（2026-12-23）：HEAD 9b4a368fe，工作区干净；Go 1.26.12，Bun 1.3.14；5 组定向 Go 测试、channels 66 files/644 tests、bun run build 均通过；bun run typecheck 基线失败（Bun 无 check）。三库 DSN 未配置，后续准备临时库。
- 任务 1（完成）：删除 CodeBuddy 的 `codebuddy_region` 字段/校验、`GetTaskPlatform` 的 media/raccoon→workbuddy_video 分支、编辑抽屉的 Access Mode UI；存量 settings 的旧 marker 仍可解析并在下次保存清掉；7 个 locale 删除 5 个仅该项使用的 key，相关旧测试改为回归断言。`model`/`relay`/`relaykit/dto` 定向测试与前端 CodeBuddy 5 tests 通过。
- 任务 2（完成）：`ChannelUpdateRequest` 增加 `new_id`；新增 `ValidateChannelIDRename`/`RenameChannelID`，拒绝非正数/同值/已有渠道 ID，以 channels 表判冲突，主库事务内删目标旧引用、迁移 abilities/logs/quota_data/tasks/midjourneys、改 options 与 logs.other（含顶层 legacy channel_id）、重建 abilities、修正 PostgreSQL 序列；冲突 409、非法 400、独立日志库/ClickHouse 写前拒绝；保存成功后清渠道缓存并重载 options。新增三库矩阵（冲突前后全表指纹一致）、非法/不支持、事务回滚测试，均通过。
- 任务 3（完成）：编辑态显示 Channel ID 输入（正整数），仅 ID 改变时发送 `new_id`，创建不发送；缺少 sensitive 权限不发送；成功后用响应 id 失效列表与新详情、移除旧详情并关抽屉；空值/非法值拦截。新增表单与抽屉回归测试，`bun run test src/features/channels` 67 files / 645 tests 通过（基线 644）。
- 验证：SQLite 3.50.4、MariaDB 11.8.9-MariaDB-0+deb13u1、PostgreSQL 17.12（Debian 17.12-0+deb13u1）；`TestUpdateChannelRenameMatrix` 三子测试 PASS、0 skip，`TestUpdateChannelRejectsInvalidOrUnsupportedChannelIDRename`、`TestRenameChannelIDRollsBackOnFailure` PASS；`go test ./service -count=1`（含三库 DSN）通过；`go test ./relay`、`relaykit/dto` 全包通过；`go vet ./service ./model ./relay ./controller ./dto` 无输出；`bun run build` 通过；改动前端文件 oxlint 0 warning / 0 error。
- 反向验证：临时去掉 CodeBuddy 旧 settings 清理 → 前端 legacy 测试失败；临时去掉 logs.channel_id 迁移 → 三库矩阵 sqlite 失败；临时跳过 logs.other 重写 → sqlite 失败；临时跳过 PostgreSQL 序列修正 → postgres 子测试失败；临时去掉 DB.Transaction 包裹 → 回滚测试失败。全部还原后复跑对应定向测试、三库矩阵与前端测试恢复全绿。
- 说明：`bun run typecheck` 为已知基线失败（Bun 无 `check` 子命令）；`go test ./model`、`./controller` 全包在当前 Windows 临时库有与本次无关的既有失败（迁移/临时目录清理/OAuth 超时），本次相关定向用例、service 全包与 relay/relaykit 全包通过。未 commit、未 push、未打 tag、未部署；无受阻项。

## 数据看板输入/输出 Token 统计
- 任务 0（2026-12-25）：HEAD `ff49f1cef`，工作区干净；Go 看板统计基线 3 通过，前端看板基线 60 通过；Bun 1.3.14 无 `check`，改用 `bunx bun@1.4.4 run typecheck`；本机无 `TEST_MYSQL_DSN`/`TEST_POSTGRES_DSN`，三库真库待验证。
- 理解的目标：把 `prompt_tokens`/`completion_tokens` 写入 `quota_data`，在模型分析页总 Token 后显示输入、输出两张卡，并使新数据两卡之和等于总 Token。
- 顺序：先补后端写入、缓存合并、累加与查询，再补前端统计与卡片，最后跑正反向验证并更新记录。
- 最大风险：漏掉缓存合并或数据库累加路径；旧数据无分项被误显示为 0；三库真库验证可能受环境限制。
- 任务 1（完成）：`QuotaData`、`QuotaDataLogParams` 增加 `PromptTokens`/`CompletionTokens`（JSON `prompt_tokens`/`completion_tokens`，`int64`，`gorm:"default:0"`）；`RecordConsumeLog` 写入两者，`LogQuotaData`、`logQuotaDataCache`、`increaseQuotaData` 三条路径均累加，四个聚合查询都带 `sum(...)`。新增 `model/usedata_test.go` 覆盖 `RecordConsumeLog` 接线、同小时缓存合并、保存后再写入的数据库累加、四个查询合计，以及旧表 `AutoMigrate` 加列且保留旧行。
- 任务 2（完成）：`QuotaDataItem` 增加分项字段；`calculateDashboardStats` 汇总输入/输出并返回 `hasCompleteTokenBreakdown`；模型分析页总 Token 后新增「Input Tokens」「Output Tokens」两张卡，旧行缺分项时两张卡显示 `—`，网格改为 `grid-cols-2 sm:grid-cols-3 lg:grid-cols-5 xl:grid-cols-9`。新增 `stats.test.ts` 和 `log-stat-cards.test.tsx`。
- 验证：精确验收命令 `go test ./model -run 'TestQuotaData|TestLogQuotaData' -count=1` 5 个顶层用例通过（含 `TestQuotaDataAutoMigrate/sqlite` 子测）、0 skip；宽匹配 `QuotaData|LogQuotaData` 7 个顶层用例通过。`go vet ./model` 通过；`gofmt -l` 无输出。`bun run test -- src/features/dashboard` 9 文件 / 66 测试通过（基线 60，新增 6）。`bunx bun@1.4.4 run typecheck` 通过；`bunx bun@1.4.4 run build` 通过；6 个前端改动文件 oxlint 0 error（2 个原有 warning）。生产 CSS 已生成 `grid-cols-9` 规则。
- 反向验证：临时把 `RecordConsumeLog` 的 `PromptTokens` 改成传 `CompletionTokens`，定向测试失败（expected 80，actual 20）；还原后全绿。临时去掉 `totalPromptTokens` 的累加，`stats.test.ts` 与 `log-stat-cards.test.tsx` 各失败 1 项；还原后全绿。复核补强：删掉 `hasTokenBreakdownFields` 判断 → 新 stats 用例失败（expected true to be false），还原 4/4 通过；把新 Go 用例期望 0 改 1 → `TestQuotaDataTaskBillingLeavesTokenBreakdownZero` FAIL（expected 1，actual 0），还原精确命令全绿。
- 复核补强（2026-12-25）：完成条件里的带 `Test` 前缀正则原来只匹配 3 个顶层，未达 ≥5；已将新接线用例改名 `TestQuotaDataRecordConsumeLogWritesPromptCompletion`，并补 `TestQuotaDataTaskBillingLeavesTokenBreakdownZero`（任务计费无分项 → TokenUsed/PromptTokens/CompletionTokens 全 0）。`hasCompleteTokenBreakdown` 增补字段存在性判断，旧零 token 行缺 `prompt_tokens`/`completion_tokens` 时也判 false 显示 `—`，补了 stats 用例。
- 受阻：本机无 `TEST_MYSQL_DSN`/`TEST_POSTGRES_DSN`，三库真库只实际跑了 SQLite；已建 `BLOCKED.md`，未宣称三库通过。复核时 GitHub API 显示远端 main 和 `v1.0.0-rc.53-202612251601` tag 已指向 `ef9b30493`（本机 origin/main 仍 `ff49f1cef`，本轮没有执行 push/tag/部署，也没有删除远端引用）；补强改动仍只在本机。
