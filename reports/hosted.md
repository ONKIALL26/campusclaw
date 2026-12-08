# CampusClaw 公网部署与验收记录

2026 年 12 月 8 日，[公网工作台](https://web-campusclaw-acceptance.staxa.app/) 已在 Staxa Free 上线。教师浏览器登录、真实模型答疑与作业批改均已验证。以下先记录发布前的本地验证，再列出实际部署过程和公网结果。

## 发布前的本地验证

`render.yaml` 固定 Render Free Web Service。镜像里包含 React、Go 和 Qdrant，MCP 仅在容器内监听。Go 只允许以开启证书校验的 TLS 连接持久化 MySQL 兼容库以及 HTTPS 模型网关。三组公网验收账号由部署环境生成独立口令。

本地以真实 MySQL 8.0 和 Qdrant 1.17.1 运行 hosted 模式，通过 HTTPS 代理完整执行 `apitest/cases/live.py --hosted`。模型端为临时 HTTPS 测试替身，该次验证使用测试模型。实际输出见 `reports/hosted-smoke.txt`。接口覆盖了跨班拒绝、私有 MCP、Qdrant 入库、流式答疑、异步批改、错题复习、告警以及重启后的数据保留。

`make check`、`make check-security` 和 Blueprint YAML 结构校验均通过。在本地 TiDB 8.5.4 与 Qdrant 1.17.1 上另跑了真实数据库集成测试，覆盖建表索引、向量写入、班级隔离和批改，见 `reports/hosted-tidb.txt`。这些结果来自本机环境；下面的 Staxa 记录包含后续公网实测。

## 公网部署操作记录

以下按本次在 Chrome 里的操作顺序记录。GitHub 保存代码，Render 运行网站，TiDB 保存业务数据，硅基流动提供答疑和批改使用的模型。老师最终只需打开托管平台分配的网址，用 CampusClaw 的教师账号登录。

| 步骤 | 实际操作 | 如何核对 |
|---|---|---|
| 1. 准备代码 | 将 Docker 部署版本推送到私有仓库 `ONKIALL26/campusclaw` 的 `render-deploy` 分支。 | 分支提交以 `ec7d9a0` 开头，包含 `deploy/render.Dockerfile`。 |
| 2. 建数据库 | 在 TiDB Cloud 新建专用 Starter 实例 `campusclaw-acceptance`，选择 AWS 新加坡，月消费上限设为 0 美元。 | 实例已可用。在 **Connect** 选 Public Endpoint、`main`、数据库 `test`、驱动 Go。此处的 `test` 位于本项目专用实例中。 |
| 3. 建网站表单 | 在 Render 连接 GitHub 仓库。Blueprint 入口要求银行卡验证，实际改从 **New → Web Service** 进入，填写服务名 `campusclaw-acceptance`、分支 `render-deploy`、Docker、新加坡、Free。 | 核对价格为每月 0 美元。根目录留空，Dockerfile 路径填 `./deploy/render.Dockerfile`，构建目录填 `.`，健康检查路径填 `/healthz`，自动部署选 Off。 |
| 4. 接入数据库和验收账号 | 把 TiDB 的 Go 连接串填入 Render 的 `DB_DSN`，将 TLS 参数设为 `tls=true`。填写 `DB_DRIVER=mysql`、`COOKIE_SECURE=1`、`DEMO_MODE=0`。用各行的 **Generate** 分别生成 MCP 令牌和三个验收账号的口令。 | 教师登录名是 `acceptance-teacher`，对应 `ACCEPTANCE_TEACHER_PASSWORD`。数据库密码供服务连接 TiDB 使用。 |
| 5. 接入模型 | Render 表单已填接口地址 `https://api.siliconflow.cn/v1` 和模型 `Qwen/Qwen3.5-4B`。登录硅基流动后，打开 **API 密钥** 页面，控制台显示须先完成实名认证。 | 用户完成实名认证后，页面显示已认证，**新建 API 密钥** 按钮可用。 |
| 6. 填入模型密钥 | 在硅基流动 **API 密钥 → 新建 API 密钥** 输入描述 `CampusClaw Render`。创建后，把仅显示一次的密钥直接填入 Render 的 `LLM_API_KEY`。 | 已核对配置项填写成功。三个验收账号的初始口令另存在本机仅当前用户可读的文件中。 |
| 7. 提交 Render | 确认选中的单选项是 **Free，$0/month**，点击 **Deploy web service**。 | 页面弹出 **Add Card**，提示将发起 1 美元临时预授权。此步骤停在验证弹窗，尚未得到公网网址。 |
| 8. 改用免绑卡托管 | 用户选择免绑卡平台。Back4app Web Deployment 的 Free 套餐支持 GitHub 和 Docker，每月 0 美元，规格为 0.25 CPU、256 MB 内存。经用户同意，点击 **Sign up with Github** 注册。 | 免费规格见[平台价格页](https://www.back4app.com/pricing/container-as-a-service)。实际可用性以部署后健康检查和教师登录为准。 |

### Back4app 登录排查

GitHub 授权页显示读取邮箱地址的权限。点击授权后，Back4app 的登录回调显示 `Failed to fetch`。从首页的 **Log in → Continue with Github** 再试，出现同样的错误。随后从首页进入 **Continue with email**，浏览器自动通过 Cloudflare 安全验证，显示姓名、邮箱、密码和 **Get Started**。提交邮箱注册后，表单也显示 `Failed to fetch`。两种方式均未进入控制台。页面没有给出密码或邮箱格式错误，现有信息不足以定位到具体网络环节。项目密钥尚未提交给 Back4app。

### 核对免绑卡的备用平台

在本机 Chrome 打开 Railway 的登录页和首页，两次都显示 `ERR_TIMED_OUT`。随后打开 Staxa 注册页，确认页面能显示 GitHub 登录按钮和免绑卡说明。Staxa 免费套餐每个自然月共 100 小时运行时间，用尽后暂停到下月。见[免费套餐限制](https://staxa.dev/support/articles/plans-and-limits)。

### Staxa 实际部署

1. 用 GitHub 注册 Staxa。注册按钮首次显示 Clerk 错误，从 **Sign in → GitHub** 进入，选择当前账号后返回 Staxa，同意条款并进入控制台。控制台显示 **Free plan**。
2. 进入 **Settings → GitHub → Install the GitHub App**。GitHub 中选择 **Only select repositories**，只勾选 `ONKIALL26/campusclaw`。确认只读代码、元数据及邮箱后安装。回到 Staxa，页面显示连接了 1 个仓库。
3. 进入 **New tenant**，名称填 `campusclaw-acceptance`，服务名填 `web`。选择 `render-deploy` 分支，将根目录留空，Dockerfile 路径指定为 `deploy/render.Dockerfile`。该文件已包含 React、Go 和 Qdrant。端口填 `8080`，健康检查填 `/healthz`，资源选 Small。数据库页保留 **No database / Bring your own**，继续使用 TiDB。
4. 进入 **Environment → web → Paste .env**，在服务级别填入 12 个变量，其中包括 `PORT=8080`。页面把数据库连接串、MCP 令牌、模型密钥及三个验收账号口令标成 6 项 secret。报告只记录变量名。
5. 在 **Review** 复核 1 个服务、免费规格、部署分支和 HTTP 健康检查，点 **Create tenant and deploy**。首版完成构建、启动和健康检查，控制台显示 Live。
6. 从服务页打开 [CampusClaw 公网工作台](https://web-campusclaw-acceptance.staxa.app)。外部 HTTPS 请求首页返回 200，`/healthz` 返回 `{"ready":true}`。在 Chrome 用 `acceptance-teacher` 登录后，出现「教师空间」和「高等数学 · A 班 · 教师工作台」。
7. 从公网测试学生检索、教师发布和跨班读取拒绝。首轮遇到平台入口短暂返回 503，复测这些操作通过。答疑能返回讲义引用和 MCP 工具信息，首次未返回模型正文。为当前硅基流动模型关闭默认思考输出、限定回复长度，并给评分请求指定 JSON 格式。后端测试通过后推送 `6d3e159`，点 **Deploy latest** 发布。
8. 在第二版公网服务发起真实提问，实测 21.2 秒收到完整回答，返回 4 条讲义来源。另一轮请求未收到模型响应，运行日志确认请求达到原先 23 秒时限。将模型请求上限放宽到 60 秒，并同步调整服务响应与批改任务的时限。后端测试和 `go vet` 均通过，部署分支提交为 `2734c20`。

9. 公网自动批改在提交后依次返回 `pending → running → succeeded`。教师改分、错题复习和再次改分均通过。测试时平台入口曾短暂返回 HTTP 503；当时容器仍显示 Live。打开 **Services → web → Health check**，将平台 HTTP 探针调为首页 `/`，点 **Save & Restart**。Go 在初始化数据库和向量服务后才开始监听。另用 `/healthz` 检查数据库和向量服务可用性。重启后以三个角色运行 `--read-only`，已复核讲义与已批改作业仍存在。

10. 在最终配置上重新运行完整公网验收脚本，六组检查在同一次运行中全部通过，退出码为 0。脚本在告警测试结束后恢复答疑技能。重启专项检查也通过。以下是 2026 年 12 月 8 日的实测输出。

```text
PASS 登录、班级隔离与审计（未登录 401，B 班读取 A 班讲义 404）
PASS 教师发布、学生检索、本班原文及教师接口权限
PASS 两项 MCP 工具发现、启用绑定和真实 HTTP 调用；学习助手返回流式内容和来源
PASS 提交返回 202，相同提交复用任务：pending → running → succeeded
PASS 教师改分、错题复习、再次作答和改分后的错题同步
PASS 技能停用及故障告警触发
PASS 重启后保留任务和讲义
```

![公网教师工作台](staxa-teacher-dashboard.jpg)

### 上线后怎样复核

从 Staxa 的 **Services → web → URL** 复制分配的 HTTPS 地址，先访问其 `/healthz` 检查依赖是否就绪，再从网站首页用教师账号登录。用合成的课程数据走一次答疑和批改，才能验证真实模型调用。完整验收命令及三个角色的登录名见[部署说明](../deploy/render.md)。
