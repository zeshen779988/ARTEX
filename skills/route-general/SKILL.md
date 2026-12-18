---
name: route-general
description: 【路由】综合类先读这个：渗透报告生成/供应链审计/移动后端API/硬件物理安全。内含综合 skill 索引。
---

# route-general · 综合（报告 / 供应链 / 硬件）

## 何时用

要写渗透报告、做供应链审计、移动后端 API 梳理，或涉及硬件/物理安全。

## 用法（索引，不是方法论本身）

1. 从下表按目标特征挑 **1–2 个**最匹配的 `skill 名`；
2. 调 `Skill("<skill 名>")` 读完整方法论；
3. 按方法论执行；出现新方向再回到对应 `route-*` 转向。

## 索引

| skill 名 | 何时用 |
|---|---|
| `efficiency-rules` | 渗透测试效率规则。防止盲目枚举、工具阻塞等低效行为，确保在有限时间内最大化漏洞发现数量。当开始渗透测试、发现扫描工具运行时间过长、陷入盲目爆… |
| `firmware-analysis` | 固件安全分析方法论。涵盖固件获取（从设备/下载/UART/JTAG）、固件解包与文件系统提取（binwalk/firmware-mod-ki… |
| `judge-ctf` | CTF flag 评判检查清单。当需要判断 CTF 挑战是否完成（flag 是否已获取）、分析攻击失败原因、或为下一步攻击提供精确指导时使用… |
| `judge-pentest` | Penetration testing evaluation checklist for the decision Agent. Evalu… |
| `local-resources` | 本地资源库导航——字典库(Dic)、Payload库、POC库的结构和使用方法。当需要使用 ffuf/spray 目录爆破、密码爆破、或构造… |
| `red-team-assessment` | 红队评估全流程方法论。当开始一个完整的渗透测试项目/红队评估、需要从侦察到报告的完整流程编排时使用。适用于外网打点、安全评估项目、定期渗透测… |
| `report-generate` | 渗透测试报告生成。当完成安全评估需要输出正式报告时使用。覆盖报告结构模板、风险评级标准（CVSS）、漏洞描述写法、修复建议规范。适用于正式渗… |

## 转向

- 按报告里的发现回到对应技术域
