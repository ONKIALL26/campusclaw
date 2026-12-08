# 公网版发布前验证

`render.yaml` 固定 Render Free Web Service。镜像里包含 React、Go 和 Qdrant，MCP 仅在容器内监听。Go 只允许以开启证书校验的 TLS 连接持久化 MySQL 兼容库以及 HTTPS 模型网关。三组公网验收账号由部署环境生成独立口令。

本地以真实 MySQL 8.0 和 Qdrant 1.17.1 运行 hosted 模式，通过 HTTPS 代理完整执行 `apitest/cases/live.py --hosted`。模型端为临时 HTTPS 测试替身，外部模型仍需在真实部署后验证。实际输出见 `reports/hosted-smoke.txt`。接口覆盖了跨班拒绝、私有 MCP、Qdrant 入库、流式答疑、异步批改、错题复习、告警以及重启后的数据保留。

`make check`、`make check-security` 和 Blueprint YAML 结构校验均通过。在本地 TiDB 8.5.4 与 Qdrant 1.17.1 上另跑了真实数据库集成测试，覆盖建表索引、向量写入、班级隔离和批改，见 `reports/hosted-tidb.txt`。Render 的构建、公开 HTTPS 地址以及 TiDB 云实例还没有实际验证。
