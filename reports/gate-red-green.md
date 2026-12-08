# 本地门禁先红后绿

本次练习在一次性项目副本中运行。待恢复的通过版本是实施提交 `fcaee54` 中的 `backend/acceptance_test.go`。

| 阶段 | 实际操作 | 结果 |
|---|---|---|
| 红 | 把测试中对新会话令牌的长度断言从 64 暂改为 63，执行 `make check` | 断言发现真实长度 64，测试停止，Make 退出 2，日志在 `reports/gate-red.txt` |
| 绿 | 恢复实施提交中的测试文件，重新执行 `make check` | 用例、60.1% 语句覆盖率和前端构建均通过，Make 退出 0，日志在 `reports/check.txt` |

```sh
sh scripts/gate-demo.sh
```

断言变更未进入主干。这里验证了本地门禁失败会返回非零，以及恢复后回绿。实际 GitHub PR 拦截、组员审核及远程运行编号待仓库启用主干保护后填写。
