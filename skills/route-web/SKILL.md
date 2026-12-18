---
name: route-web
description: 【路由】Web 渗透先读这个：SQL注入/XSS/SSRF/SSTI/文件上传/反序列化/XXE/LFI/RCE/WAF绕过/HTTP走私/竞态/供应链。内含 Web 专项 skill 索引。
---

# route-web · Web 漏洞利用
   
## 何时用

目标是 Web 应用/API，有 HTTP 接口、表单、登录、文件上传、参数回显，要打注入/XSS/SSRF/SSTI/反序列化/WAF 绕过/HTTP 走私/竞态。

## 用法（索引，不是方法论本身）

1. 从下表按目标特征挑 **1–2 个**最匹配的 `skill 名`；
2. 调 `Skill("<skill 名>")` 读完整方法论；
3. 按方法论执行；出现新方向再回到对应 `route-*` 转向。

## 索引

| skill 名 | 何时用 |
|---|---|
| `ai-infrastructure-attack` | AI/ML 基础设施安全测试。当目标涉及 Jupyter Notebook/JupyterHub/JupyterLab、MLflow、Ray… |
| `api-fuzz` | REST/GraphQL API 安全测试方法论。当目标有 API 端点（/api/、JSON 响应）、Swagger/OpenAPI 文档… |
| `binary-exploitation-methodology` | 二进制漏洞利用基础方法论。涵盖漏洞识别（栈溢出/堆溢出/格式化字符串/UAF）、保护机制分析（ASLR/NX/Stack Canary/PI… |
| `binary-exploitation-tools` | 二进制漏洞利用工具集参考。涵盖调试工具（GDB/GEF/pwndbg/r2）、利用开发框架（pwntools/ROPgadget/one_g… |
| `business-logic-attack` | Web 应用业务逻辑漏洞检测与利用。当目标有支付/交易/订单/优惠券/积分/余额/充值/转账/购物车等商业功能时使用。当发现用户注册/登录/… |
| `cache-poisoning-smuggling` | Web 缓存投毒和 HTTP 请求走私。当目标使用 CDN/反向代理/缓存层（Cloudflare/Varnish/Nginx）、或有前后端… |
| `command-injection-methodology` | OS命令注入的检测、利用、盲注和输出绕过。当目标有Ping/Traceroute/DNS查询等网络工具、参数传入shell命令时使用。包含分… |
| `crypto-web-attack` | Web 应用中的密码学攻击。当发现 Padding Oracle 错误信息、CBC 模式加密的 Token、可预测的随机数/Token、哈希… |
| `deserialization-methodology` | 不安全反序列化漏洞利用。当发现 Base64 编码的 Cookie/参数、Python pickle 数据、PHP serialized 字… |
| `expression-language-injection` | 表达式语言(EL)注入方法论。当目标使用 Spring(SpEL)、Struts2(OGNL)、Confluence(OGNL)、JSP/J… |
| `file-upload-methodology` | 任意文件上传的检测、绕过和利用。当目标有上传功能(头像、附件、导入)、multipart表单、文件管理接口时使用。包含扩展名/Content… |
| `graphql-methodology` | GraphQL API 安全测试。当发现 /graphql 端点、POST JSON 查询、GraphQL Playground/Explo… |
| `http-host-header-attacks` | HTTP Host Header 攻击方法论。当目标存在密码重置、缓存机制、反向代理、虚拟主机、重定向功能时使用。覆盖密码重置投毒(Host… |
| `http-smuggling-advanced` | HTTP 请求走私高级利用方法论。扩展 cache-poisoning-smuggling 的走私部分。当已确认存在 CL.TE/TE.CL… |
| `information-disclosure-methodology` | Web 应用敏感信息泄露检测与利用。当发现 .git/.svn 目录、备份文件路径(.bak/.zip/.tar.gz)、.env 配置文件… |
| `java-deserialization-methodology` | Java 反序列化漏洞检测与利用。当目标是 Java 应用（Tomcat/Spring/WebLogic/JBoss/Jenkins）、发现… |
| `ldap-injection` | LDAP 注入检测与利用。当目标有 LDAP 认证入口（企业登录/SSO/统一认证）、发现 389/636/3268/3269 端口、URL… |
| `lfi-rfi-methodology` | 本地文件包含(LFI)/远程文件包含(RFI)/任意文件读取的检测和利用。当目标有文件包含参数(page/file/include/lang… |
| `nosql-injection` | NoSQL 注入检测与利用。当目标使用 MongoDB/CouchDB 等 NoSQL 数据库、登录表单使用 JSON body 提交、或参… |
| `ot-ics-attack` | OT/ICS 工控系统攻击方法论。当目标涉及 SCADA/DCS/PLC 系统、发现 Modbus/DNP3/OPC UA/EtherNet… |
| `php-bypass` | PHP 安全特性绕过：disable_functions 和 open_basedir 限制突破。当已获取 webshell 但命令执行函数… |
| `php-type-juggling` | PHP 类型杂耍（Type Juggling）和 Magic Hash 攻击方法论。当目标是 PHP 应用且存在密码比较、哈希校验、认证逻辑… |
| `privilege-escalation-web` | Web 应用层权限提升。当 Web 应用存在用户注册/登录、角色权限管理、API 参数传输用户身份信息时使用。覆盖 Mass Assignm… |
| `prototype-pollution-exploit` | JavaScript 原型链污染漏洞利用方法论。当目标为 Node.js 应用、使用 lodash/jQuery/深拷贝函数、接收 JSON… |
| `python-prototype-pollution` | Python 原型链污染（属性注入/Class Pollution）检测与利用。当目标为 Python Web 应用（Flask/Sanic… |
| `python-web-debug` | Python Web 框架 Debug 模式利用。当目标是 Flask/Django/FastAPI/Tornado 应用且开启了 Debu… |
| `race-condition-exploit` | 竞态条件漏洞利用方法论。当目标有余额/积分操作、优惠券兑换、限量库存、频率限制、多步骤工作流（注册/密码重置/MFA）时使用。核心技术：HT… |
| `sql-injection-methodology` | SQL注入检测、利用、绕过的完整方法论。当目标有表单提交、登录页面、搜索功能、数据查询接口时使用。包含POST参数完整性检查、EXTRACT… |
| `ssrf-methodology` | 服务端请求伪造(SSRF)的检测与利用方法论。当目标有 URL 获取/预览/导入功能、PDF 生成、Webhook、远程图片加载、RSS 导… |
| `ssti-methodology` | 服务端模板注入(SSTI)的检测、引擎识别和利用。当目标是Flask/Jinja2/Django/Twig/Mako/Pug应用、存在用户输… |
| `subdomain-takeover` | 子域名接管检测与利用方法论。当目标存在悬挂 CNAME/NS/MX 记录指向已停用的云资源、过期第三方服务或未认领 SaaS 租户时使用。覆… |
| `supply-chain-attack` | 软件供应链攻击方法论。当目标使用 npm/PyPI/Maven 等包管理器、有私有仓库、使用 CI/CD Pipeline 时使用。覆盖 D… |
| `supply-chain-audit` | 供应链安全审计与攻击。当指纹识别发现 WordPress/Jenkins/Struts/Django 等已知框架、或发现 /package.… |
| `waf-bypass-methodology` | WAF 绕过统一方法论。当漏洞利用 payload 被 WAF 拦截返回 403/406 时使用，覆盖 F5、网宿（ChinaNetCent… |
| `web-vuln-scan` | 单目标 Web 深度漏洞扫描策略。当已知目标 URL、需要对一个 Web 应用进行深度漏洞测试时使用。与 recon-full（资产发现）不… |
| `webshell-deploy` | Webshell 部署与利用方法论。当漏洞利用需要上传/写入 webshell 到目标服务器时使用。覆盖 JSP/PHP/ASPX webs… |
| `webshell-management` | Webshell 部署后的 CLI 交互与深度利用。当 webshell 已经上传成功、需要通过 curl/python 执行命令、传输文件… |
| `websocket-attack` | WebSocket 安全测试。当目标使用 ws:// 或 wss:// 协议、页面 JS 中有 new WebSocket() 调用、或发现… |
| `xslt-injection` | XSLT 注入测试方法论。当目标存在用户可控的 XSLT/样式表输入、XML 转换端点、报表生成器、XML→HTML 转换器时使用。覆盖处理… |
| `xss-methodology` | 反射型/存储型/DOM XSS 的检测、利用和绕过。当 Web 应用有用户输入回显（搜索/评论/表单/URL参数）、或发现存储型内容输出点时… |
| `xxe-injection-methodology` | XML外部实体注入(XXE)的检测与利用方法论。当目标有 XML 解析、SOAP API、文件上传（DOCX/XLSX/SVG）、或任何接受… |

## 转向

- 认证授权问题 → route-auth；拿到 shell → route-postexploit；域环境 → route-lateral
