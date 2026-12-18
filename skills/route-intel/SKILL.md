---
name: route-intel
description: 【路由】威胁情报先读这个：IOC对抗/APT模拟/威胁猎杀规避/情报溯源。内含情报专项 skill 索引。
---

# route-intel · 威胁情报

## 何时用

要做 IOC 对抗、APT 模拟、威胁猎杀规避、情报溯源。

## 用法（索引，不是方法论本身）

1. 从下表按目标特征挑 **1–2 个**最匹配的 `skill 名`；
2. 调 `Skill("<skill 名>")` 读完整方法论；
3. 按方法论执行；出现新方向再回到对应 `route-*` 转向。

## 索引

| skill 名 | 何时用 |
|---|---|
| `apt-emulation` | APT 模拟与情报驱动红队方法论。基于已知 APT 组织的 TTP（MITRE ATT&CK）设计红队行动计划。当需要模拟特定威胁组织、设计… |
| `ioc-analysis` | IOC（失陷指标）分析与对抗方法论。蓝队视角：如何收集、富化、关联 IOC 进行威胁猎杀。红队视角：如何避免自身基础设施和工具产生可识别的 … |
| `threat-hunting-evasion` | 威胁猎杀原理与规避方法论。理解蓝队如何主动猎杀（Hypothesis-driven / IOC-driven / Analytics-dri… |

## 转向

- APT 技战术落地 → route-postexploit / route-lateral
