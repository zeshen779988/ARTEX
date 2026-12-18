---
name: route-code-audit
description: 【路由】代码审计先读这个：PHP/Java 体系审计，覆盖注入/文件/序列化/认证/框架/利用链。内含审计专项 skill 索引。
---

# route-code-audit · 代码审计

## 何时用

拿到了源码（PHP/Java/Go/Node/Python），要找注入、文件操作、反序列化、认证缺陷、框架漏洞与利用链。

## 用法（索引，不是方法论本身）

1. 从下表按目标特征挑 **1–2 个**最匹配的 `skill 名`；
2. 调 `Skill("<skill 名>")` 读完整方法论；
3. 按方法论执行；出现新方向再回到对应 `route-*` 转向。

## 索引

| skill 名 | 何时用 |
|---|---|
| `java-audit-pipeline` | Java 白盒源码安全审计总方法论。当需要对 Java 项目进行完整的源码安全审计、 或需要系统化的白盒漏洞挖掘流程时触发。 覆盖 5 阶段… |
| `java-auth-config-audit` | Java 源码认证与配置安全审计。当在 Java 白盒审计中需要检测认证绕过、权限缺陷或安全配置问题时触发。 覆盖 6 类风险: 认证绕过(… |
| `java-exploit-chain` | Java 白盒审计漏洞利用链组装。当需要将 Java 审计中发现的多个漏洞组合为完整攻击路径、 或需要评估 Maven/Gradle 依赖中… |
| `java-file-audit` | Java 源码文件操作类漏洞审计。当在 Java 白盒审计中需要检测文件相关漏洞时触发。 覆盖 5 类文件风险: 任意文件上传(Multip… |
| `java-framework-audit` | Java 框架特定漏洞源码审计。当在 Java 白盒审计中需要检测框架层面的已知漏洞模式时触发。 覆盖 5 大框架/组件: Spring 全… |
| `java-frontend-audit` | Java 源码前端安全类漏洞审计。当在 Java 白盒审计中需要检测前端安全漏洞时触发。 覆盖 5 类风险: XSS(JSP/Thymele… |
| `java-injection-audit` | Java 源码注入类漏洞审计。当在 Java 白盒审计中需要检测注入类漏洞时触发。 覆盖 6 种注入: SQL 注入(JDBC/MyBati… |
| `java-serialization-audit` | Java 源码序列化类漏洞审计。当在 Java 白盒审计中需要检测序列化/反序列化相关漏洞时触发。 覆盖 3 类风险: Java 原生反序列… |
| `php-audit-pipeline` | PHP 白盒源码安全审计总方法论。当需要对 PHP 项目进行完整的源码安全审计、 或需要系统化的白盒漏洞挖掘流程时触发。 覆盖 5 阶段审计… |
| `php-auth-config-audit` | PHP 源码认证、配置与逻辑类漏洞审计。当在 PHP 白盒审计中需要检测认证绕过、 权限控制、安全配置、密码学误用或业务逻辑漏洞时触发。 覆… |
| `php-exploit-chain` | PHP 审计漏洞链组装方法论。当已完成各分类漏洞审计、需要评估多个漏洞组合利用的可行性时触发。 覆盖: 文件写入→文件包含→RCE 链、反序… |
| `php-file-audit` | PHP 源码文件操作类漏洞审计。当在 PHP 白盒审计中需要检测文件相关漏洞时触发。 覆盖 5 类文件风险: 任意文件上传(类型绕过/路径穿… |
| `php-framework-audit` | PHP 框架特定安全审计。当在 PHP 白盒审计中已识别目标使用特定框架、 需要检查框架特有安全机制和常见配置缺陷时触发。 覆盖 6 大框架… |
| `php-frontend-audit` | PHP 源码前端交互类漏洞审计。当在 PHP 白盒审计中需要检测前端安全相关漏洞时触发。 覆盖 5 类前端风险: XSS(反射/存储/DOM… |
| `php-injection-audit` | PHP 源码注入类漏洞审计。当在 PHP 白盒审计中需要检测注入类漏洞时触发。 覆盖 6 种注入: SQL 注入(PDO/MySQLi/OR… |
| `php-serialization-audit` | PHP 源码序列化与模板类漏洞审计。当在 PHP 白盒审计中需要检测反序列化、XML 解析或模板注入漏洞时触发。 覆盖 3 类风险: PHP… |

## 转向

- 审出漏洞要利用 → route-web；要写报告 → route-general
