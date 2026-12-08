# 场景与用例

| 规约 | 快速接口或集成测试 | 真实服务复跑 |
|---|---|---|
| CLASS-01 | TestKnowledgeAndSession、TestSecurityBoundary、TestNoRawTeacherRubric | live.py |
| KNOW-01 | TestKnowledgeAndSession、TestMCPAndStreaming | live.py |
| AI-01 | TestMCPAndStreaming、TestSkillFailureAlert | live.py |
| HW-01 | TestConcurrentIdempotency、TestTransactionRollsBack、TestGradeLifecycleAndTeacherPriority | live.py |
| REVIEW-01 | TestGradeLifecycleAndTeacherPriority | live.py |
| OPS-01 | TestSkillFailureAlert、TestMySQLQdrantIntegration | live.py 和 Compose 重启核验 |

`live.py` 会创建演示讲义、作业和操作记录，仅使用可丢弃的本地演示数据库。

移动浏览器使用同一组 API。打开页面菜单、登录后提交一项演示作业并观察状态，再切换 B 班账号验证班级隔离。CLI 端到端用例分别覆盖登录令牌、202、状态轮询和跨班 404。
