# 权限三查

| 条目 | 记录 |
|---|---|
| 手段 | 用 A 班、B 班和匿名身份调用讲义、作业、工具和审计端点 |
| 对象 | SQL 班级限定、角色限定、会话和浏览器跨站请求 |
| 判据 | 未登录为 401、学生访问教师入口为 403，跨班直接读取返回 404，跨班检索无他班结果 |
| 结果 | SQLite 接口测试和实际演示服务的跨班反例均通过。老师的批改要点未出现在学生列表 |

```sh
go test -count=1 -v -run 'TestSecurityBoundary|TestKnowledgeAndSession|TestNoRawTeacherRubric' ./backend
```
