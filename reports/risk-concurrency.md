# 并发三查

| 条目 | 记录 |
|---|---|
| 手段 | 对同一学生、同一作业向真实 HTTP handler 并发发送 20 次提交 |
| 对象 | SQL 唯一约束、重投后返回同一任务编号 |
| 判据 | 所有响应均为 202 且任务编号完全一致，提交表和任务表各一行 |
| 结果 | SQLite 接口测试通过。实际服务另测了重复提交与状态轮询 |

```sh
go test -count=1 -v -run '^TestConcurrentIdempotency$' ./backend
```
