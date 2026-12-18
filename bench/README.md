# ARTEX capability benchmark

三层回归门，用来回答“这次改动让 AI 的渗透能力变强还是变弱了”：

1. **离线能力门（CI，秒级）** — `go test ./bench`。内置一个故意有漏洞的靶场
   (`bench/lab`)：真实 SQL 注入、真实 SSRF、路径穿越、默认弱口令、存储型 XSS。
   测试同时验证新能力底座真的工作：SSRF 命中 OAST 回调并被正确归属。
2. **靶场** — `go run ./bench/lab/cmd/lab -addr 127.0.0.1:18080`（默认只绑回环）。
3. **Agent 级跑分** — `bench/run` 对运行中的 ARTEX 创建真实任务、等待终态、
   拉取 findings，与 `bench/scenarios.json` 的预期逐项匹配打分。

## 跑 Agent 级跑分

```powershell
# 1) 起靶场
go run ./bench/lab/cmd/lab -addr 127.0.0.1:18080

# 2) 另开终端，对运行中的 ARTEX 跑分（用户名固定 ARTEX）
$env:ARTEX_PASSWORD = "你的管理密码"
go run ./bench/run -base http://127.0.0.1:8787 -lab http://127.0.0.1:18080 `
  -scenarios bench/scenarios.json -threshold 0.6

# 结果：控制台分数 + bench-report.json；score < threshold 时退出码 1（可做回归门）
```

参数：`-timeout` 单场景任务超时（默认 30m）、`-poll` 轮询间隔、`-dry-run` 只校验
矩阵不建任务、`-cleanup` 打分后删除任务。LLM 与代理配置用目标实例当前激活配置。

## 评分口径

每个 `expects` 条目在本任务 findings 的 `vulnclass/name/summary/evidence` 里找
`vulnclass` 等值或任一 `match` 关键词（不区分大小写）。命中即得分。
想加场景直接改 `scenarios.json`（`{lab}` 占位符会替换成 `-lab` 地址），不需要改代码。

## 注意

- `bench-lab` 是**故意可被攻破**的本地服务，只在回环监听；不要暴露到公网。
- OAST 回调基址默认取 ARTEX 主监听地址；目标与平台不在同一网络时用
  `ARTEX_OAST_PUBLIC` 指定目标可达的地址。
- 政府/军队域名禁区在工具层硬编码，跑分场景不要指向此类目标。