# Tasks

## 1. 合并与冲突解决

- [x] 1.1 复现并确认冲突：确认 `HEAD=3c73c019f`、`upstream/main=04dfcbb71`、merge-base `8542c9d6`；`git merge-tree --write-tree --name-only main upstream/main` 列出 14 个冲突文件且与 issue #25 一致 <!-- comet-task:c84fd4ab-9a2b-4e94-abe0-edfb0998dfdf -->
- [x] 1.2 暂存 `AGENTS.md` 未提交改动后执行 `git merge --no-edit upstream/main`，确认实际冲突文件与 issue 清单一致 <!-- comet-task:00c4781c-7371-41db-9658-b7e9dc8b911c -->
- [x] 1.3 解决 4 个修改/删除文件：保持本地删除；`CLAUDE.md` 用 `git rm --cached` 只移除索引并保留工作区忽略文件；验收：`git diff --name-only --diff-filter=U` 不再包含这 4 个文件 <!-- comet-task:22a95e5f-4c21-48a7-9034-44618ba455d7 -->
- [x] 1.4 解决 `common/endpoint_type.go`：保留本地 CommandCode / Cline / CodeBuddy case，加入上游 DeepSeek case；验收：`gofmt -l common/endpoint_type.go` 无输出 <!-- comet-task:654e6a71-c910-4c6d-a3bf-548a497b5a54 -->
- [x] 1.5 解决 `service/channel_select.go`：保留本地 fallback / descent / 亲和偏移与 `CacheGetRandomSatisfiedChannelWithPriority`，吸收上游 `lookupErr` / `groupErr` 提前返回与 `IsModelConfiguredForGroups` 404/503 语义；验收：`go build ./...` 与相关 service 测试通过 <!-- comet-task:694211d8-557b-4217-807f-ed1771303911 -->
- [x] 1.6 解决 `web/src/features/system-settings/__tests__/pricing-sync.test.tsx`：保留上游阶梯表达式测试与本地时间条件表达式、legacy 转换用例；验收：该测试文件全部通过 <!-- comet-task:cfb381c1-01ed-4d61-ad66-afd26da070d2 -->
- [x] 1.7 解决 7 个 locale JSON：键集并集、共有键取上游译文；在 `web/` 运行 `bun run i18n:sync`；验收：`_reports/_sync-report.json` 中 7 个语言 `missingCount=0`、`extrasCount=0`，再次运行工作区无变化 <!-- comet-task:f880261b-1d38-426d-b905-1597682827a4 -->

## 2. 合并结果验证

- [x] 2.1 根模块、`relaykit/`、`tokenkit/`、`pluginkit/` 分别执行 `GOWORK=off go vet ./...`，退出码均为 0 <!-- comet-task:28f8cc6c-7547-4be9-8689-41c246f11234 -->
- [x] 2.2 在 `web/` 执行可用的类型检查命令并通过；`pricing-sync.test.tsx` 通过；修改的 Go 文件 `gofmt -l` 无输出 <!-- comet-task:f67cb8bf-afae-4f20-8af7-260e821d0bd2 -->

## 3. 交付准备

- [x] 3.1 生成合并提交，把 `.git/rr-cache` 新增记录复制到 `.github/rerere-cache/` 并折入同一提交；恢复 stash 的 `AGENTS.md` 改动；验收：`git log --oneline -1` 为 merge commit，`git diff --name-only --diff-filter=U` 为空 <!-- comet-task:55abcc5d-2190-4c51-9e05-65cae3571437 -->

## Workflow follow-up

交付不在 build 任务范围，由归档阶段执行并记录：

- 推送 `origin/main`，确认 `git rev-parse origin/main` 等于本地 `HEAD`
- 关闭 issue #25，确认 `gh issue view 25 --repo thntime/new-api --json state` 返回 `CLOSED`
