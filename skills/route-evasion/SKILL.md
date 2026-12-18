---
name: route-evasion
description: 【路由】免杀先读这个：C2框架/Shellcode生成/加载器/内存免杀/EDR绕过。内含免杀专项 skill 索引。
---

# route-evasion · 免杀对抗

## 何时用

需要绕过 AV/EDR，做 Shellcode 生成、加载器、C2 框架配置、内存免杀。

## 用法（索引，不是方法论本身）

1. 从下表按目标特征挑 **1–2 个**最匹配的 `skill 名`；
2. 调 `Skill("<skill 名>")` 读完整方法论；
3. 按方法论执行；出现新方向再回到对应 `route-*` 转向。

## 索引

| skill 名 | 何时用 |
|---|---|
| `c2-evasion-methodology` | C2框架免杀方法论：分析 C2 源码、搜索检测规则(YARA/Sigma/Snort)、逐规则分析、修改源码绕过检测。当遇到 YARA/Si… |
| `evasion-research` | GitHub 安全研究方法论：搜索 GitHub 上的免杀/Loader/C2 技术仓库，分析代码模式，提取新技术入库。当知识库中没有针对当… |
| `evasion-technique-integrate` | 免杀技术整合：将免杀技术（API 混淆、字符串加密、Syscall、反调试、AMSI 绕过等）植入已有 Loader 代码。当需要向已有 L… |
| `shellcode-loader-generate` | Shellcode Loader 组合生成：从知识库选择 storage/allocator/copier/executor 四类组件组合生… |

## 转向

- 投递到目标 → route-postexploit；要 C2 工具 → route-tool
