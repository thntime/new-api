# 受阻项

- 三库真库验证未完成：本机没有 `TEST_MYSQL_DSN`、`TEST_POSTGRES_DSN`，也没有可用的本地 MySQL/PostgreSQL 服务；本次 `go test ./model -run 'TestQuotaData|TestLogQuotaData' -count=1` 只实际跑了 SQLite。MySQL/PostgreSQL 的迁移子测试已按环境变量接入，但未运行，不能宣称三库通过。
