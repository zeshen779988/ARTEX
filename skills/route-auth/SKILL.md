---
name: route-auth
description: 【路由】认证授权先读这个：JWT伪造/OAuth-SSO/IDOR越权/CORS/CSRF/Cookie分析/会话劫持/密码重置。内含认证专项 skill 索引。
---

# route-auth · 认证与授权绕过

## 何时用

目标有登录、JWT、OAuth/SSO、Cookie/Session、IDOR 越权、CORS、CSRF 等认证授权机制。

## 用法（索引，不是方法论本身）

1. 从下表按目标特征挑 **1–2 个**最匹配的 `skill 名`；
2. 调 `Skill("<skill 名>")` 读完整方法论；
3. 按方法论执行；出现新方向再回到对应 `route-*` 转向。

## 索引

| skill 名 | 何时用 |
|---|---|
| `401-403-bypass` | 401/403 访问拒绝绕过与 Spring MVC .do 鉴权绕过方法论。当遇到管理后台、API 端点返回 401/403 Forbid… |
| `captcha-bypass-methodology` | 图片验证码/点击式验证码（click captcha）绕过与识别方法论。当目标登录、注册、密码重置、短信发送等接口存在图片验证码、点击验证码… |
| `cookie-analysis` | Session cookie 分析与伪造方法论。当发现 Web 应用使用 cookie 进行认证、需要判断 cookie 类型并选择伪造方法… |
| `cors-misconfiguration` | CORS 跨域配置错误检测与利用。当目标 API 返回 Access-Control-Allow-Origin 响应头、需要跨域访问敏感数据… |
| `csrf-methodology` | CSRF 跨站请求伪造检测与利用。当目标表单/API 缺少 CSRF Token、使用 Cookie 认证、有敏感操作（修改密码/转账/绑定… |
| `idor-methodology` | IDOR 不安全直接对象引用与未授权访问检测与利用。当 API/URL 中出现 user_id、account、订单号、文件名等可预测标识符… |
| `jwt-attack-methodology` | JWT Token 攻击方法论。当响应头/Cookie 中出现 eyJ 开头的字符串（三段式 base64，Header.Payload.S… |
| `mobile-backend` | 移动 App 后端 API 安全测试。当目标是移动应用的后端接口、发现 /api/v1/ 等移动端 API 路径、或需要测试 App 与服务… |
| `oauth-sso-attack` | OAuth 2.0 / SSO / OpenID Connect 认证流程攻击。当目标有「使用 Google/GitHub/微信 登录」按钮… |
| `password-reset-methodology` | 密码重置与用户注册/越权修改方法论。当目标存在忘记密码/密码重置、验证码回显、校验绕过、任意用户密码修改、越权注册（registersysu… |

## 转向

- 绕过登录后 → route-web 继续打业务；要工具 → route-tool
