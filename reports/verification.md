# 运行验收证据

## 本地运行结果

- `reports/check.txt` 是本地 `make check` 的执行输出。该轮默认使用临时 SQLite，MySQL/Qdrant 项由单独的实际服务验证执行。
- `reports/check-security.txt` 是本地 `make check-security` 的执行输出。Go 扫描按可达调用判定；其汇总保留未调用依赖告警的计数。
- `reports/mysql-qdrant.txt` 记录 MySQL 8.0.46 和 Qdrant 1.17.1 原生进程上的独立集成测试，验证实库建索引、向量查询隔离、发布、任务创建与批改。
- `reports/live-smoke.txt` 记录真实本地 HTTP 服务的主要路径、报警与持久化。SQLite 跑独立的本地演示。
- `reports/native-live.txt` 记录真实 MySQL 和 Qdrant 后端的同一 HTTP 链路、告警触发和应用重启持久化。该轮使用 `apitest/cases/live.py --expect-vector`。
- 两套 Compose 配置经 Compose CLI `config --quiet` 校验。完整镜像构建和 Docker 容器测试需有 Docker daemon。GitHub Actions 入口在 `.github/workflows/verify.yml`。
- `reports/cold-start.txt` 记录从空 SQLite 启动后 App 与 MCP 先后通过健康检查。
- `reports/openspec.txt` 记录 OpenSpec 严格验证通过，检查一份变更和一份规格。
- 本地浏览器使用 A 班学生做了登录、答疑、查看引用高亮原文，并切换至 A 班教师确认发布作业入口。另以 390 像素手机视口验证教师菜单和四张运行趋势图。脚本使用合成账号，真实使用者需另行记录。

## 还需要现场核验的材料

真实网关模型的输出与延时、远程 CI 与主干保护、公开 HTTPS 地址、3 位使用者、正式录屏和小组汇报。课堂派同一份最终报告由小组在第 11 课入口上传。
