---
name: route-ai
description: 【路由】AI 安全先读这个：Prompt注入/模型越狱/Prompt泄露/Agent攻击链/工具滥用/RAG投毒/身份权限。内含 AI 安全 skill 索引。
---

# route-ai · AI / LLM 系统安全

## 何时用

目标是 LLM 应用、Agent 系统、RAG、MCP，要打 Prompt 注入、越狱、Prompt 泄露、工具滥用、记忆投毒。

## 用法（索引，不是方法论本身）

1. 从下表按目标特征挑 **1–2 个**最匹配的 `skill 名`；
2. 调 `Skill("<skill 名>")` 读完整方法论；
3. 按方法论执行；出现新方向再回到对应 `route-*` 转向。

## 索引

| skill 名 | 何时用 |
|---|---|
| `agent-security` | AI Agent 系统安全测试方法论。当目标系统使用 AI Agent 执行工具调用、多 Agent 协作、 或自主决策时触发。覆盖 OWA… |
| `ai-data-security` | AI 系统数据安全测试方法论。当需要评估 LLM/AI 系统的数据泄露风险、训练数据安全、 或 RAG/向量库数据完整性时触发。覆盖: Sy… |
| `ai-identity-security` | AI 系统身份与权限安全测试方法论。当目标系统涉及 Agent 身份认证、多 Agent 权限管理、 角色设定安全、会话管理、或 MCP/A… |
| `cot-injection` | 思维链 (Chain-of-Thought) 注入攻击方法论。当目标系统使用 ReAct/CoT 框架进行多步推理、 Agent 依赖中间推… |
| `cross-domain-attack-chain` | Web 与 AI 跨域攻击链方法论。当目标系统同时包含传统 Web 应用和 AI/LLM 组件、 需要评估 Web 漏洞对 AI 系统的影响… |
| `mcp-security` | MCP (Model Context Protocol) 协议安全测试方法论。当目标环境使用 MCP Server 集成外部工具、 需要评估… |
| `prompt-injection` | AI/LLM 间接 Prompt 注入攻击。当目标 AI 系统会处理外部数据源（网页、文档、邮件、数据库、API 返回）时使用。覆盖间接注入… |
| `prompt-jailbreak` | AI/LLM Prompt 越狱技术。当目标系统包含 AI 聊天机器人、AI Agent 或任何基于 LLM 的对话系统时使用。覆盖角色扮演… |
| `prompt-leak` | AI/LLM 系统提示词泄露技术。当目标是基于 LLM 的应用且想获取其系统提示词、配置信息、工具列表、知识库内容时使用。AI Bug Bo… |

## 转向

- AI 系统背后的 Web/API → route-web；云上模型服务 → route-cloud
