# CampusClaw 工程与验收规则

从 `openspec/specs/classroom/spec.md` 读取场景，再写实现和测试；每个变更在本组代码评审中提供用例、范围与失败状态。固定教师最终评分优先、班级权限服务端判定、模型输出不直接给标准答案三条规则。不要把未经审核的代码推到受保护主干分支。以报告里能访问的路径、命令、输出与提交证据判定完成。

| 类别 | 核查问题 | 手段与判据 |
|---|---|---|
| 接口入口 | 非法输入、未登录、跨班、角色方法分别怎样响应 | 跑 `TestKnowledgeAndSession`、`TestSecurityBoundary`、`TestNoRawTeacherRubric` 和 `apitest/cases/live.py`，检查 400/401/403/404 |
| 业务逻辑 | 教师改分会被覆盖吗，活动错题与最新评分一致吗 | AI 对照 HW-01/REVIEW-01 自审，复跑 `TestGradeLifecycleAndTeacherPriority` |
| 数据库 | 并发投递和失败回滚有副作用吗 | `TestConcurrentIdempotency`、`TestTransactionRollsBack`，同一作业只生成一项任务，失败没有孤立数据，重试成功 |
| 公共函数 | 空值、格式、长度和片段有边界覆盖吗 | `make check` 中 coverage 门禁与服务单测，后端语句覆盖率至少 55%，另外复核应用输入边界 |
| 错误处理 | 检索未命中、停用、模型断流、工具连接失败是否可见 | API 用例检查提示和状态，结合 `TestSkillFailureAlert` 验证告警 |
| 安全 | 跨班、账号角色、CSRF、密钥和依赖是否正确 | `make check-security` 安全反例、Go 漏洞扫描、npm 审计和凭据模式扫描。高危为 0 |
| 性能 | 并发、吞吐与 P95 在同口径下有何变化 | `scripts/bench.py` 记录提交、轮询和检索的吞吐/P95/错误率。峰值依据实测并说明环境 |
