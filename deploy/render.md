# CampusClaw 公网验收部署

Render 免费 Web Service 在新加坡运行前端、Go API、后台批改、MCP 和 Qdrant。MCP 和 Qdrant 只监听容器内环回地址。TiDB Cloud Starter 的 MySQL 兼容数据库持久化账号、讲义、提交、批改、审计和复习记录。Render 重启后，Qdrant 由保存的讲义片段自动重建。Render 提供带 HTTPS 的 `onrender.com` 网址。

## 部署配置

1. 建立专用的 TiDB Cloud Starter 免费 MySQL 兼容实例，尽量选 AWS 新加坡。为项目使用单独的数据库，例如 `campusclaw`，并从服务的 Connect 页面取用 Go MySQL DSN。连接模式为公网 TLS，核对 DSN 以 `tls=true` 启用证书校验。
2. 在 Render 导入私有 GitHub 仓库的 `render-deploy` 分支和其中的 `render.yaml`。只向 Render 授权此项目仓库。Blueprint 的服务类型为 Docker Web Service，方案为 Free，公开端口和 HTTPS 由 Render 分配。
3. 在 Render 的环境变量界面填写 `DB_DSN`，以及授权的 OpenAI 兼容服务 `LLM_BASE_URL`、`LLM_API_KEY`、`LLM_MODEL`。地址一般以 `/v1` 结尾。若用 Groq 免费计划，地址为 `https://api.groq.com/openai/v1`，模型选账户当前可用的聊天模型。课程已提供网关时也可填写该网关。连接串与 API 密钥只保存在 Render 的服务环境中。
4. Render 为 MCP 及三个验收账号自动生成相互独立的密钥和口令。新实例第 1 次启动会初始化样例班级、讲义和作业。重新部署或休眠不重置现有账号。用户可以从自己的 Render 环境设置读取验收口令并私下交给老师。

| 角色 | 登录名 | Render 环境变量 |
|---|---|---|
| A 班教师 | `acceptance-teacher` | `ACCEPTANCE_TEACHER_PASSWORD` |
| A 班学生 | `acceptance-student` | `ACCEPTANCE_STUDENT_PASSWORD` |
| B 班学生 | `acceptance-student-b` | `ACCEPTANCE_B_STUDENT_PASSWORD` |

## 公网验证

首次冷启动可以用 Render 分配的网址访问 `/healthz`，确认数据库和容器内的 Qdrant 就绪。之后用验收账号检查登录、权限、MCP、实时模型答疑和异步批改。下列命令会创建合成验收记录，终端提示输入验收口令时会隐藏输入。

```sh
python3 apitest/cases/live.py --hosted --url "${CAMPUSCLAW_PUBLIC_URL}"
```

一次成功的发布编号、实测日期和网址应写入 `report.md`。在 Render 重启后，可加 `--read-only` 复核讲义和任务仍在。免费 Web 服务在 15 分钟无访问后会休眠，重新访问通常约一分钟启动；建议验收时预留这段启动时间。平台免费套餐与可用模型以账户操作时的界面为准。

`render-deploy` 仅作为 Render 的构建分支。项目完整 Git 历史与 GitHub Actions 定义在工作区本地仓库。
