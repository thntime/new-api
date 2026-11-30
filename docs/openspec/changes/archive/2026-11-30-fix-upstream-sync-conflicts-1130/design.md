# 设计：修复 Sync Upstream 合并冲突（issue #25）

## 合并策略

### 修改/删除文件（保持本地删除）

`.agents/skills/i18n-translate/SKILL.md`、`.agents/skills/shadcn-ui/SKILL.md`、`.agents/skills/vercel-react-best-practices/SKILL.md`、`CLAUDE.md` 均为本地在 `cdc8d1104` 有意删除、上游后续修改。合并结果保持删除：skill 文件用 `git rm` 标记；`CLAUDE.md` 是本地 `.gitignore` 忽略的旧文件，用 `git rm --cached` 只从索引移除，保留工作区文件。

### `common/endpoint_type.go`

取并集：保留本地 `ChannelTypeCommandCode`、`ChannelTypeCline`、`ChannelTypeCodeBuddy` 三个 case，加入上游 `ChannelTypeDeepSeek` case；不改变任何已有分支的端点列表。

### `service/channel_select.go`

保留本地新增的 fallback 池、descent 锚点、`CacheGetRandomSatisfiedChannelWithPriority` 与亲和偏移语义，吸收上游对同一函数的结构重构：

- 保留本地包装函数 `CacheGetRandomSatisfiedChannel` 与 `CacheGetRandomSatisfiedChannelWithPriority(param, priorityRetry)` 签名。
- auto 分支：沿用上游的 `lookupErr` / `groupErr` 错误传播与 `return candidate, autoGroup, nil` 提前返回；候选查询在 `downward && anchorGroup == autoGroup` 时走 `GetRandomSatisfiedChannelDescending`，否则走 `GetRandomSatisfiedChannel`；层索引继续用 `max(priorityRetry-retryOffset, 0)`，跨组切换时重置 `retryOffset` 与 ctx offset。
- 非 auto 分支：保留 `AffinityAdjustedRetry` 与 descent 分支；成功后调用 `rememberDescentAnchor` 再返回。
- `SelectChannelForRequest`：保留本地 fallback 分支与 `HasFallbackChannels` 事件；同时采用上游的 `IsModelConfiguredForGroups` 结果区分 404 `MsgDistributorModelNotFound` 与 503 `MsgDistributorNoAvailableChannel`。fallback 尝试优先于最终错误返回。
- 不改动 `service/channel_affinity.go` 的 offset/descent 规则；descent 模式下 offset 仍恒为 0，避免双重偏移。

### `pricing-sync.test.tsx`

保留上游重写的阶梯表达式测试与新增用例（`SyncPriceCell`、`getSyncExpressionPricing`、locale 阈值），保留本地新增的时间条件表达式回退测试与 legacy 价格转换测试；若上游 helper 签名或 `UpstreamRatioSync` 行为变化导致本地用例不适用，按当前实现调整断言，不删除本地覆盖的场景。

### 7 个 locale JSON

逐语言取两侧键集并集：按本地（ours）顺序，上游独有键插到其前一个键之后；共有键取值冲突采用上游译文。写入后在 `web/` 运行 `bun run i18n:sync` 归一，并检查 `_reports/_sync-report.json`。

## 验证

- 后端：根模块、`relaykit/`、`tokenkit/`、`pluginkit/` 分别执行 `GOWORK=off go vet ./...`，退出码均为 0；修改的 Go 文件执行 `gofmt -l` 无输出。
- 前端：在 `web/` 执行可用的类型检查命令（`./node_modules/.bin/tsgo -b` 或 `bunx tsc -b`），并运行 `src/features/system-settings/__tests__/pricing-sync.test.tsx`。
- i18n：`bun run i18n:sync` 连续运行两次，第二次工作区无变化；报告 7 个语言 `missingCount=0`、`extrasCount=0`。
- 合并完整性：`git diff --name-only --diff-filter=U` 为空，工作区无 `<<<<<<<` / `>>>>>>>` 标记。

## 风险与回退

- `service/channel_select.go` 是本次唯一有行为语义的冲突：fallback 分支、跨组状态机与上游错误传播必须同时成立。若验证失败，按上游/本地的原始 diff 逐段回退到已确认的一侧，再补另一侧的最小改动。
- 合并尚未提交前可用 `git merge --abort` 回到 `3c73c019f`；已提交但未推送时用 `git reset --hard 3c73c019f` 回退（仅在用户确认后）。
