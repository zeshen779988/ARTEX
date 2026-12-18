---
name: route-mobile
description: 【路由】移动端先读这个：Android/iOS 逆向、加固脱壳、Frida hook、协议加密还原、本地密钥、小程序。内含移动端 skill 索引。
---

# route-mobile · 移动端渗透

## 何时用

目标是 Android APK 或 iOS IPA，要做逆向、脱壳、Frida hook、协议还原、本地密钥提取。

## 用法（索引，不是方法论本身）

1. 从下表按目标特征挑 **1–2 个**最匹配的 `skill 名`；
2. 调 `Skill("<skill 名>")` 读完整方法论；
3. 按方法论执行；出现新方向再回到对应 `route-*` 转向。

## 索引

| skill 名 | 何时用 |
|---|---|
| `android-app-pentesting` | Android 应用渗透测试方法论。涵盖 APK 静态分析（反编译/代码审计/Manifest分析）、动态分析（Frida Hook/SSL… |
| `ios-exploiting` | iOS 系统级漏洞利用方法论。涵盖 iOS 内核漏洞利用（UAF/堆溢出/类型混淆）、Safari/WebKit 漏洞利用、PAC 绕过、沙… |
| `ios-pentesting` | iOS 应用渗透测试方法论。涵盖 IPA 静态分析（反编译/Plist分析/二进制检查）、动态分析（Frida/Objection/Cycr… |
| `wechat-miniprogram-pentesting` | 微信小程序渗透测试方法论。覆盖 .wxapkg 解包与源码还原、前端代码审计（密钥硬编码/接口清单/加密逻辑）、接口越权（客户端可控状态位/… |

## 转向

- 后端 API → route-web；要工具 → route-tool
