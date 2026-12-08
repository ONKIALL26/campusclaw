# CampusClaw 班级学习工作台

面向班级教师和学生，提供可查出处的答疑、异步作业批改和错题复习。仓库独立实现课程示范流程，使用 React、Go、OpenSpec 和 Docker Compose。

## 本地体验

电脑已装 Docker Compose 时，在仓库根目录执行：

```sh
docker compose up -d --build --wait
```

访问 http://127.0.0.1:8080/。登录页可以填充演示账号，然后点击登录。A 班教师是 `teacher`，A 班学生是 `student`，B 班学生是 `student-b`，B 班教师是 `teacher-b`。本地演示密码统一为 `CampusDemo26!`。演示数据库独立保存，不用于真实班级数据。

无需 Docker 的开发方式使用 Go 1.26、Node.js 24、npm、Python 3 和 Make：

```sh
npm ci --prefix frontend
make demo
```

此方式使用 SQLite、本地向量计算和独立 MCP 进程。默认没有模型密钥，问答和评分均明确标为演示模式。如果当前机器已完成构建，可以直接执行 `sh scripts/demo.sh` 启动现有构建产物。

## 跑通核心流程

1. 用 A 班教师登录。发布一份 TXT/Markdown 讲义并发布一项未来截止的作业。在「助手与技能」发现两项 MCP 工具，启用班级服务并勾选绑定后保存。
2. 用 A 班学生登录。检索讲义、在助手输入「幂函数求导」、点出处查看高亮原文，然后提交作业，观察任务状态并打开批改结果。
3. 教师把分数复核为 80 以下。学生在「错题复习」选日期、用错题讲解技能得到提示并记录再次作答。教师把分数提高至 80 或以上后，错题退出活动清单。
4. B 班账号可访问本班资源。用验收脚本检验 B 班读取 A 班讲义返回 404，以及 A 班提交任务能从 pending 进入 running、succeeded。

## 验证与交付

```sh
npm ci --prefix frontend
make check
make check-security
make compose-test
```

`make check` 执行 Go 静态检查、自动化测试、55% 语句覆盖率门禁和前端生产构建。`make check-security` 验证安全反例、运行 Go 可达漏洞扫描和 npm 审计，检查常见明文凭据模式。`make compose-test` 在独立的 Compose 测试项目中走 HTTP 链路并验证重启后的数据。它使用临时卷，默认测试端口是 18080。

使用临时本地演示数据库时，可单独运行 `python3 apitest/cases/live.py`。该脚本会新增测试讲义和作业，并触发一次告警。用例与规约对应关系在 `apitest/cases/README.md`。要测真实 MySQL/Qdrant，可在独立测试数据库和向量库配置 `TEST_MYSQL_DSN` 与 `TEST_QDRANT_URL` 后执行：

```sh
go test -count=1 -v -run '^TestMySQLQdrantIntegration$' ./backend
```

性能复跑在构建后执行 `python3 scripts/bench.py`。自动化验收原始输出和可复核记录放在 `reports/`，期末报告草案见 `report.md`。

## 公网入口与部署

无自有服务器时，仓库包含 [Render 免费公网验收方案](deploy/render.md)。该方案为老师提供平台自带 HTTPS 网址，包含真实模型、MySQL 兼容持久库及容器内的 Qdrant、MCP。

当前方案前端与 API 使用同一个 HTTPS 域名。GitHub Pages 可以给项目简介或提供跳转链接。应用后端、Nginx、MySQL、Qdrant 和 MCP 由容器主机运行。可以使用主机或托管平台提供的 HTTPS 地址，自定义域名是可选项。

1. 在容器主机从 `.env.example` 复制出 `.env`，用随机值设置独立的 `MYSQL_PASSWORD`、`MYSQL_ROOT_PASSWORD` 和 `MCP_TOKEN`。为班级配置授权的大模型网关 `LLM_BASE_URL`、`LLM_API_KEY`、`LLM_MODEL`。网关地址填到 `/v1`，例如 `https://example.invalid/v1`。
2. 使用与演示隔离的 Compose 项目启动。绑定只在服务器本机开放，将供应商的 HTTPS 反向代理连到 8080 并保留原始 Host。公开登录时要求 HTTPS，因为生产配置的会话 Cookie 为 Secure。
3. 通过应用容器创建至少 2 个班级和对应班级账号。用环境变量传密码，例如先在当前 shell 设置 `ACCOUNT_PASSWORD`，然后执行下方命令。不要把真实密码放入仓库。现有班级使用相同的 `CLASS_ID`。

```sh
export REVISION="$(git rev-parse HEAD)"
docker compose -p campusclaw-prod -f compose.yaml -f compose.deploy.yaml up -d --build --wait
docker compose -p campusclaw-prod -f compose.yaml -f compose.deploy.yaml exec \
  -e ACCOUNT_PASSWORD app campusclaw add-user class-a '高等数学 A 班' teacher-a 'A 班教师' teacher
```

正式验收前记录公网 URL、部署提交号、教师与学生验收方式。在仓库主干保护里启用 `make check`、`make check-security` 和 Compose 验证为必过检查，并要求组员交叉审核。容器镜像的 `org.opencontainers.image.revision`标签与部署提交关联。

## 数据与实现边界

MySQL 保存账号、讲义、作业、复习和审计。Qdrant 保存按班级过滤的特征向量。检索按词项和向量分数混合排序，索引暂时不可用时，从 SQL 中读取本班原文片段并本地计算。主流程对 TXT/Markdown 讲义生效。异步任务用持久化任务表与 Go worker，重复提交、失败重试、教师改分和过期任务租约均有相应判据。运行面板的告警由本班教师查看，密钥和工具令牌由服务端环境注入。
