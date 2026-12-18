---
name: route-lateral
description: 【路由】横向移动先读这个：AD域攻击/Kerberos/委派/ADCS/NTLM中继/ACL滥用/口令喷洒/DCSync/数据库横向。内含横向专项 skill 索引。
---

# route-lateral · 横向移动 / 域渗透

## 何时用

已有域内或内网立足点，要做 AD 域攻击、Kerberoasting、委派、ACL 滥用、NTLM 中继、数据库横向。

## 用法（索引，不是方法论本身）

1. 从下表按目标特征挑 **1–2 个**最匹配的 `skill 名`；
2. 调 `Skill("<skill 名>")` 读完整方法论；
3. 按方法论执行；出现新方向再回到对应 `route-*` 转向。

## 索引

| skill 名 | 何时用 |
|---|---|
| `ad-acl-abuse` | Active Directory ACL 滥用攻击方法论。当 BloodHound 发现 GenericAll/WriteDACL/Writ… |
| `ad-delegation-attack` | Kerberos 委派攻击（非约束/约束/RBCD）。当 BloodHound 发现委派配置、或已获取有 SPN 的服务账号/机器账号控制权… |
| `ad-domain-attack` | Active Directory 域环境攻击全链路。当目标主机在域环境中（systeminfo 显示 Domain 非 WORKGROUP）… |
| `ad-persistence` | AD 域环境持久化技术。当已获取域管/本地管理员权限、需要建立持久访问以确保重启或密码更改后仍能回到目标环境时使用。覆盖主机级持久化（计划任… |
| `ad-trust-attack` | 域信任关系攻击。当目标存在多域/多林环境时使用。包含父子域提权（Golden Ticket + ExtraSid）、跨林攻击（SID His… |
| `adcs-certipy-attack` | Active Directory Certificate Services (ADCS) 证书攻击。当发现域内有 CA 服务器、ADCS W… |
| `cred-spray` | 凭据喷洒与复用攻击。当已收集到用户名/密码/哈希后，需要验证凭据在其他服务/主机上是否有效时使用。覆盖密码喷洒策略（避免锁定）、凭据复用检测… |
| `database-lateral-pivot` | 数据库横向移动与跨库攻击。当已获取一个数据库权限（PostgreSQL/MySQL/MSSQL）需要横向到其他数据库或内网服务时使用。覆盖 … |
| `exchange-attack` | Microsoft Exchange 邮件服务器攻击方法论。当发现 OWA(Outlook Web App) 登录页面、Exchange 管… |
| `internal-recon` | 内网信息收集与拓扑绘制。当已突破边界获取到内网立足点后使用。覆盖存活主机发现、端口扫描、服务识别、关键基础设施定位（域控/数据库/邮件/文件… |
| `kerberoast-attack` | Kerberoasting 与 AS-REP Roasting 完整攻击方法论。当拥有任意域用户凭据（Kerberoasting）或发现无需… |
| `kerberos-advanced-attack` | 高级 Kerberos 协议攻击技术集合。当基础 Kerberoasting/AS-REP Roasting 和委派攻击不够用时，使用本技能… |
| `lateral-movement` | 横向移动技术。当已获取凭据（密码/哈希/密钥/票据）需要从当前主机移动到其他主机时使用。覆盖 SSH、RDP、WMI、PSExec、PTH、… |
| `multi-layer-network` | 多层网络渗透与隧道搭建。当需要从 DMZ 跳转到内网、跨网段渗透、或目标在多层防火墙/网络分区后面时使用。覆盖代理搭建(frp/chisel… |
| `network-poisoning-attack` | 内网渗透中的网络层投毒和协议欺骗攻击方法论。当需要通过网络投毒获取 NTLM 认证、实现中间人攻击时使用。覆盖 ARP 投毒、DHCP 投毒… |
| `ntlm-relay-attack` | NTLM 中继攻击方法论。当目标网络存在 NTLM 认证、可以触发 SMB/HTTP 认证请求、或获取到 NetNTLM Hash 时使用。… |
| `oa-system-attack` | 国产 OA/内网系统漏洞利用。当在内网发现致远(Seeyon)、泛微(Weaver/E-cology)、用友(Yonyou/NC/U8)、蓝… |
| `sccm-mecm-attack` | 针对 Microsoft SCCM/MECM (Configuration Manager) 的攻击方法论。当内网发现 SCCM 站点服务器… |

## 转向

- 要提权/持久化 → route-postexploit；要工具 → route-tool
