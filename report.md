# CampusClaw 项目报告

- **项目** 面向班级教学的可追溯答疑与错题复习系统
- **仓库** [GitHub 私有仓库](https://github.com/ONKIALL26/campusclaw)
- **演示录屏** [在北大网盘观看或下载 CampusClaw 验收演示](https://disk.pku.edu.cn/link/AA2688619119824A0F8453C383109009AF)。全长 2 分 43 秒，含中文配音与字幕，00:34 起展示 GitHub Actions 实测日志。免登录、免提取码，有效至北京时间 2027 年 1 月 7 日 20:52。
- **Compose 云端验收** GitHub 托管 Ubuntu 运行器在独立分支 `ci-compose-acceptance`（提交 `05ead77`）运行 `make compose-test`，作业用时 2 分 36 秒并通过。HTTP 业务验收通过，容器重启后仍可读到任务和讲义。[GitHub 作业](https://github.com/ONKIALL26/campusclaw/actions/runs/48058774002/job/147451074324) · [原始步骤日志](reports/compose-actions.txt)
- **组内计划分工** 侯爵负责规约与验收场景，裴志远负责开发和部署，常何小丫负责验收。最终个人贡献以实际提交、评审和试用记录为准。
- **公网地址** [CampusClaw 教师和学生登录入口](https://web-campusclaw-acceptance.staxa.app/)。教师登录名为 `acceptance-teacher`，密码单独交付。部署与公网验收结果见[操作记录](reports/hosted.md)。

## 1 一句话介绍

CampusClaw 帮助班级教师发布讲义、布置作业并复核评分，让学生能从有出处的答疑进入自己的错题复习。

## 2 AI 写了什么

代码与 OpenSpec 由 Codex Harness 辅助生成。其他 AI 产出包括核查规则 [AGENTS.md](AGENTS.md) 和 [.cursor/rules/review.mdc](.cursor/rules/review.mdc)、接口与验收用例 [backend/acceptance_test.go](backend/acceptance_test.go) 和 [apitest/cases/](apitest/cases/)、评审记录 [reports/review-01.md](reports/review-01.md) 至 [reports/review-03.md](reports/review-03.md)、压测脚本 [scripts/bench.py](scripts/bench.py)、命令编排 [Makefile](Makefile) 和部署说明 [README.md](README.md)。七类核查的问题、手段和判据均在根目录 [AGENTS.md](AGENTS.md)。

## 3 审核记录

三份记录依次说明启动竞态、前端依赖审计与引用弱相关，见 [reports/review-01.md](reports/review-01.md)、[reports/review-02.md](reports/review-02.md)、[reports/review-03.md](reports/review-03.md)。本地已执行静态检查、测试和依赖审计。组员交叉审核、远程受保护分支的合入记录待实际提交时补齐。

## 4 高风险三查

并发投递复用同一任务，见 [reports/risk-concurrency.md](reports/risk-concurrency.md)。故障注入后提交和任务一同回滚，见 [reports/risk-transaction.md](reports/risk-transaction.md)。班级和教师权限反例通过，见 [reports/risk-authz.md](reports/risk-authz.md)。每份记录有可复跑命令。

## 5 门禁与演示

验证命令依次为 `make check` 和 `make check-security`。本地先红后绿记录见 [reports/gate-red-green.md](reports/gate-red-green.md)。使用 `make compose-test` 在 Docker 环境验收启动和持久化。MySQL/Qdrant 原生验证和本地 HTTP 验收见 [reports/verification.md](reports/verification.md)。本地演示走讲义引用、异步批改、教师复核和错题复习。公网教师登录、班级隔离、讲义检索、真实模型答疑、自动批改、教师复核、错题复习和告警均已实测。重启后保留讲义及批改记录。Compose 云端验收已通过。其余远程门禁及真人试用记录待补。

## 6 复盘

讲义查询最初扫描整张表。使用面向班级和创建时间的索引后，在同一脚本和参数下缩短了检索时延。前后吞吐、P95、错误率以及提交和轮询开销见 [reports/bench.md](reports/bench.md)。本次返工补了班级与创建时间索引，并重建两套同分布的测试库，重新测量三个端点。本机 SQLite、8 并发、3 万份他班讲义下，检索 P95 从 69.73 ms 降到 29.62 ms；提交接收与任务查询在同轮测量中略慢。
