# ARTEX 部署交付说明（Windows 本地版）

> 部署时间：2026-12-09
> 部署位置：`E:\Pentest\tools\artex-ymh`
> 版本：artex-ymh（panda0x123 fork，基于上游 Autumn-27/ARTEX v0.3.10，跟进至 v0.3.12）

---

## 一、访问方式（桌面客户端 + 免登录）

| 项 | 值 |
|---|---|
| 桌面程序 | **`ARTEX 渗透平台`**（桌面快捷方式，双击打开独立窗口） |
| 程序本体 | `E:\Pentest\tools\artex-desktop\ARTEX.exe` |
| 网页访问 | http://127.0.0.1:8787 （备用，浏览器直接开也行） |
| 内网访问 | http://192.168.110.175:8787 |
| 流量录制代理 | 127.0.0.1:8788（仅本机） |
| 登录 | **已关闭**，打开就是主界面，用户名显示 `local` |

### 已关闭的两道门

| 原先 | 现在 | 关闭方式 |
|---|---|---|
| 伪装门控（nginx 假页面 + 入口口令） | 已关，`/` 直接进控制台 | 环境变量 `ARTEX_GATE=off` |
| JWT 登录（管理员密码） | 已关，API 免 token | 后端 `ARTEX_NO_AUTH=1` + 前端构建期 `NEXT_PUBLIC_NO_AUTH=1` |

> ⚠️ **注意暴露面**：现在是「监听 `0.0.0.0` + 无认证」。同网段（192.168.110.0/24）任何人访问 `http://192.168.110.175:8787` 都能直接进控制台，并能调用全部 API（含执行工具、读凭据库）。
> 如果只在单机用，把 `run-artex.bat` 里的 `-addr 0.0.0.0:8787` 改成 `127.0.0.1:8787` 即可；但改完反弹 shell / 隧道就收不到回连了。
> 想恢复登录：见第六节。

---

## 一·补、桌面客户端（原生窗口，不是浏览器）

### 形态

不是网页快捷方式，是一个**真正的 Windows 桌面程序**：独立窗口、自带标题栏和图标、任务栏独立图标、无地址栏、无标签页、无浏览器工具栏。

| 项 | 值 |
|---|---|
| 程序目录 | `E:\Pentest\tools\artex-desktop` |
| 主程序 | `ARTEX.exe`（56 KB） |
| 依赖 DLL | `Microsoft.Web.WebView2.Core.dll` / `.WinForms.dll` / `WebView2Loader.dll`（共 916 KB） |
| 快捷方式 | `C:\Users\Administrator\Desktop\ARTEX 渗透平台.lnk` |
| 运行时 | Windows 自带的 .NET Framework 4.8 + WebView2 Runtime（本机已装 156.0.4314.50） |
| 内存占用 | 约 37 MB |

### 技术实现

C# WinForms + WebView2（Edge 内核）宿主：

- 启动时先探测 `127.0.0.1:8787`，没起就 `Start-ScheduledTask ARTEX-Platform` 拉起后端，轮询最多 20 秒
- 后端就绪后用 WebView2 加载平台界面，全屏铺满窗口
- 启动画面是深色 ARTEX 标题页，加载完成后自动隐藏
- `window.open` 的外链改由系统浏览器打开，不污染应用窗口
- 关闭窗口不影响后端（后端是独立计划任务，正在跑的内网任务不会中断）
- 单实例互斥：重复双击不会开第二个窗口
- 启动过程写日志到 `artex-desktop\desktop.log`

**已实测**：杀掉后端进程 + 关闭窗口 → 重新启动程序 → 3 秒内自动拉起后端并加载主界面。

### 重新编译（改了 Program.cs 之后）

```bash
cd /e/Pentest/tools/artex-desktop
# 必须先关掉正在运行的窗口，否则 exe 被占用无法覆盖
CSC="/c/Windows/Microsoft.NET/Framework64/v4.0.30319/csc.exe"
"$CSC" -nologo -target:winexe -platform:x64 -optimize+ \
  -out:ARTEX.exe -win32icon:"E:\Pentest\tools\artex-ymh\artex.ico" \
  -r:System.dll -r:System.Core.dll -r:System.Windows.Forms.dll -r:System.Drawing.dll \
  -r:"lib\Microsoft.Web.WebView2.Core.dll" -r:"lib\Microsoft.Web.WebView2.WinForms.dll" \
  Program.cs
```

> 注意 csc 参数用 `-` 前缀而不是 `/`，否则 Git Bash 会把 `/nologo` 当成路径转换掉。

### 旧方案的残留

`open-artex.bat`（浏览器版启动器）仍保留在 `artex-ymh` 目录，作为命令行备用入口，但桌面快捷方式已改指向桌面程序。

---

## 二、进程与自启

| 组件 | 形态 | 自启 |
|---|---|---|
| ARTEX 主程序 | Windows 计划任务 `ARTEX-Platform`（SYSTEM，开机启动） | ✅ 开机自启，崩溃后 1 分钟内重试 3 次 |
| PostgreSQL 16.9 | Windows 服务 `artex-pg`（自动启动） | ✅ 开机自启 |

### 常用运维命令

```powershell
# 查看状态
Get-ScheduledTask -TaskName ARTEX-Platform | Select TaskName,State
Get-Service artex-pg | Select Name,Status
Get-Process artex

# 重启 ARTEX
Stop-Process -Name artex -Force
Start-ScheduledTask -TaskName ARTEX-Platform

# 重启数据库
Restart-Service artex-pg

# 看实时日志
Get-Content E:\Pentest\tools\artex-ymh\artex.log -Tail 50 -Wait
```

### 目录结构

```
E:\Pentest\tools\artex-ymh\
├── artex.exe              主程序（39MB，前端已内嵌）
├── config.json            数据库连接配置
├── run-artex.bat          启动包装（计划任务调用）
├── artex.log              运行日志
├── data\                  运行时数据（jwt.key / gate.key / gate.path / tools）
│   ├── gate.path          当前门控入口路径
│   └── tools\             外部工具（见第四节）
├── skills\                Agent 技能包
├── .deploy-backup\        本次部署修改的原始文件备份
└── .deploy-check\         部署验证脚本与截图
```

---

## 三、后门审计结论

**结论：未发现后门。** 审计覆盖 788 个文件、415 个 Go 源文件、150 个 TSX 前端文件。

| 审计项 | 方法 | 结果 |
|---|---|---|
| 硬编码外连 | 扫描全部 `http.Get/Post/NewRequest` 与 URL 字面量 | 仅 OpenAI / Anthropic 官方 API（用户可配）与 GitHub 自更新接口 |
| 遥测 / 埋点 | 搜 telemetry、analytics、sentry、posthog、gtag、上报 | 无 |
| 硬编码凭据 | 正则匹配 password/secret/token 赋值 | 仅字段名常量（`CredPassword = "password"`），无后门账号 |
| 命令注入后门 | 全部 5 处 `exec.Command` 人工核对 | 无 `curl|bash`、无 `nc` 回连、无 base64 解码执行 |
| 混淆载荷 | 扫 80+ 字符 base64 长串 | 无 |
| 认证实现 | 读 `server/auth.go` | 标准 bcrypt（DefaultCost），无万能密码、无绕过分支 |
| 自更新链 | 读 `selfupdate/` | **加分项**：强制 HTTPS + 域名白名单（含 `github.com.evil.com` 这类后缀伪装拒绝）+ minisign 签名校验 + 换装前 SHA256 |
| 二进制附件 | 分析 `session/ldpreload_x86_64.so`（8.5KB） | freestanding syscall 的 LD_PRELOAD 钩子，只做命令记录，`strings` 仅 `ARTEXLDPATHv1`，无网络调用 |
| npm 依赖 | 检查 `package.json` scripts | 无 postinstall 恶意脚本（仅 husky prepare） |
| Go 依赖 | 核对 go.mod | 全部主流包（pgx / jwt / mitmproxy / dnsx / crypto），无野包 |

**关于 `redhaze.top`**：代码里搜到 9 处，全部位于 `sidequestion/validation-*.json` 的测试记录中，是作者自建靶场，不是代码回连地址。

**AGPL-3.0**：本项目为 AGPL-3.0，允许修改与自用；二次分发需同样开源。

---

## 四、已部署工具

### 隧道三件套（内网渗透核心，全部可用）

| 工具 | 版本/平台 | 路径 |
|---|---|---|
| chisel | 1.10.1 / windows-amd64 | `data/tools/chisel` |
| suo5 | v0.9.0 / windows-amd64 | `data/tools/suo5` |
| suo5-payloads | jsp / php / aspx | `data/tools/suo5-payloads/` |

### 军火库（11/14 就绪）

| 工具 | 状态 | 说明 |
|---|---|---|
| fscan | ✅ | 内网综合扫描（端口/服务/弱口令） |
| naabu | ✅ | 端口扫描 |
| httpx | ✅ | HTTP 探活与指纹 |
| katana | ✅ | Web 爬虫 |
| ligolo-agent / ligolo-proxy | ✅ | TUN 组网隧道 |
| mimikatz | ✅ 2.2.0 | Windows 凭据提取 |
| laZagne | ✅ 2.4.6 | 本机密码批量提取 |
| impacket | ✅ 0.13.1（70 个工具） | wmiexec / psexec / secretsdump / smbexec / atexec / ntlmrelayx / GetUserSPNs / ticketer … |
| pypykatz | ✅ 0.6.13 | 离线解析 LSASS dump |
| peass | ✅ | winPEASx64.exe + linpeas.sh |
| penelope | ✅ | 反弹 shell handler |
| gogo | ❌ 缺失 | 仅 Linux 二进制，Windows 跑不了；用 fscan/naabu 替代 |
| nxc (NetExec) | ❌ 缺失 | 依赖 `netifaces`，Python 3.14 无预编译轮子且需 MSVC 编译；**能力已由 impacket 的 psexec/wmiexec/smbexec/secretsdump 完整覆盖** |

### 补齐方式（如需）

```bash
cd E:\Pentest\tools\artex-ymh\data\tools
# 放入对应文件即可，路径见 packaging/tools-manifest.json
# 校验：cd .. && cd .. && .\artex.exe doctor
```

---

## 五、本次对源码的修改（4 个文件）

全部原始文件备份在 `.deploy-backup/`。

### 1. `server/webui_embed.go`（根路由分流）

**原因**：上游根路由 `(external)/page.tsx` 用的是服务端 `redirect()`，而 Next.js 静态导出（`NEXT_EXPORT=1`）不会执行它，导致 `/` 返回一个 `__next_error__` 空壳。

**改动**：根路径改为返回轻量分流页。免登录模式直接跳 `/function/tasks`；否则读 `localStorage.artex_token` 决定去主界面还是 `/login`。

### 2. `server/auth.go`（免登录开关）

新增 `noAuthEnabled()`：读环境变量 `ARTEX_NO_AUTH`，非空且不为 `off/0/false/no` 时生效。`requireAuth` 在开关打开时直接放行，跳过 JWT 校验。

只关认证这一层，门控、scope 约束、拦截规则各自独立，不受影响。

### 3. `web/src/lib/auth.ts` + `web/src/lib/api.ts`（前端守卫放行）

构建期常量 `NEXT_PUBLIC_NO_AUTH=1` 时，`getToken()` 返回占位值 `no-auth` 让客户端路由守卫放行；`getCurrentUser()` 返回本地操作员身份（界面右上角显示 `local`）。

### 4. `run-artex.bat`（启动参数）

新增两行：
```bat
set "ARTEX_GATE=off"
set "ARTEX_NO_AUTH=1"
```

---

## 六、如何恢复登录认证

三步，缺一不可（前端是构建期常量，必须重新编译）。

**第 1 步**：改 `run-artex.bat`，注释掉这两行
```bat
rem set "ARTEX_GATE=off"
rem set "ARTEX_NO_AUTH=1"
```

**第 2 步**：不带 `NEXT_PUBLIC_NO_AUTH` 重新构建前端
```bash
cd /e/Pentest/tools/artex-ymh/web
rm -rf .next out
export NEXT_EXPORT=1
unset NODE_OPTIONS
npx next build
```

**第 3 步**：重新嵌入并编译
```bash
cd /e/Pentest/tools/artex-ymh
rm -rf server/webui/dist && mkdir -p server/webui
cp -r web/out server/webui/dist
export PATH="/e/Pentest/tools/go1.27/go/bin:$PATH"
CGO_ENABLED=0 go build -tags embedui -trimpath -ldflags "-s -w" -o artex.exe ./cmd/artex
```

然后重启计划任务。恢复后入口是 `data/gate.path` 里记录的路径（或重新生成），管理员密码仍是 `Artex@2026#Sec`。

> 想彻底回到上游原版行为：把 `.deploy-backup/` 里的 4 个 `.orig` 文件覆盖回去，再按上面第 2、3 步重编译即可。

---

## 七、默认 LLM 配置（已配好，开箱即用）

`系统 → LLM` 里已有激活配置 `NeoRouter · DeepSeek V4 Pro`（星标 + “已激活”），无需再填 Key。

| 项 | 当前值 |
|---|---|
| 协议 | OpenAI Chat Completions |
| 模型 | `deepseek-v4-pro`（DeepSeek V4 Pro） |
| Base URL | `https://api.neorouter.ai/v1` |
| API Key | `sk-org-12HRGM7N58Fw7Jb5dORzl04wYVZvSFXx8EQGQ`（UI 只显示尾号 `…EQGQ`） |
| 上下文窗口 | `1000` K = **1M**（UI 上限） |
| 单次输出上限 | `393216` token = **384K** |
| 思考强度 | `reasoning_effort = max` |
| 思考开关 | 不发送（由强度字段激活思考） |
| 限速 | 10 次/秒，600 次/分钟 |
| 流式 | 开启 |
| 优先级 | 100（激活配置恒为第 1 顺位） |
| 链路实测 | `POST /api/llm/test` → `{"ok":true,"model":"deepseek-v4-pro","reply":"OK"}`，延迟 13.6s |

用户提供的 `https://api.neorouter.aisk-org-…` 是「域名 + Key」粘在一起的形式，直接当域名会 NXDOMAIN；拆成 `api.neorouter.ai` 与 `sk-org-…` 后才能正常调用。

> 重建方法：profile 存在 PostgreSQL `artex` 库，`POST /api/llm/profiles` 建完再 `POST /api/llm/profiles/active` 带 `{"id":1}` 激活（仅 `is_default:true` 不会立刻生效到运行中的 engine）。请求体备份在 `.deploy-check/llm-profile.json`。

---

## 八、首次使用建议顺序

1. **建公司/资产范围**：`资产` 页建公司，填 root_domain / IP / CIDR。Agent 只能碰 scope 内的目标。
3. **配拦截规则**（可选）：`系统 → 拦截规则`，限制危险工具调用；`审批记录` 看审批流。
4. **开任务**：`任务` 页新建，写目标与目标描述，planner 会自动编排。
5. **内网渗透**：拿到立足点后进 `内网` 页，看会话 / 隧道 / 凭据三个页签与拓扑图。

### 内网渗透链路（对应代码模块）

```
外网突破 → webshell 立足点（session/，PHP/JSP/ASPX）
        → 隧道建立（tunnel/：chisel 反向 / suo5 无出网 / ligolo TUN）
        → 内网侦察（session_recon，被动）
        → 横向移动（impacket psexec/wmiexec + fscan/naabu）
        → 凭据收割（mimikatz/laZagne/pypykatz → credentials 表，AES-GCM 加密存储）
        → 任务级 MITM 留痕（intercept/，流量进 traffic/）
```

---

## 九、故障排查

| 现象 | 原因 | 处理 |
|---|---|---|
| 双击快捷方式没反应 | 计划任务被禁用，或 bat 被拦 | 手动跑 `open-artex.bat` 看报错；`Get-ScheduledTask ARTEX-Platform` 确认 State=Ready/Running |
| 打开后还是登录页 | 前端产物是旧版（没带 `NEXT_PUBLIC_NO_AUTH`） | 按第六节第 2、3 步重新构建前端 |
| 访问 8787 只看到 nginx 欢迎页 | 服务还在用旧参数启动（门控未关） | 确认 `run-artex.bat` 里有 `ARTEX_GATE=off`，重启计划任务 |
| 502 upstream connect failed | 你的系统代理在拦 localhost | 浏览器/curl 对 127.0.0.1 加 no-proxy |
| 页面能开但 Agent 不干活 | 默认 LLM profile 被删/停用，或 Key 过期 | `系统 → LLM` 确认 `NeoRouter · DeepSeek V4 Pro` 仍带星标，点「测试连接」验证 |
| 反弹 shell 连不回来 | `ARTEX_CALLBACK_ADDR` 不对，或防火墙拦 8787 | 改 `run-artex.bat` 里的 IP；放行入站 8787 |
| 隧道 Deploy 报"二进制缺失" | tools 路径没对上 | `artex.exe doctor` 看具体路径 |

---

## 十、AboutSecurity 知识库接入（249 skill + 字典 + 漏洞库 + 工具）

[wgpsec/AboutSecurity](https://github.com/wgpsec/AboutSecurity) 已完整落到 **`D:\AboutSecurity`**（约 1.06 GB），
249 个 skill 已扁平化装入 ARTEX，并按 agent 职责分配可见性。

### 目录

| 路径 | 内容 |
|---|---|
| `D:\AboutSecurity\skills\` | 249 个 skill（三级分类：exploit 76 / tool 44 / cloud 27 / lateral 18 / code-audit 16 / postexploit 14 / ctf 14 / ai-security 9 / recon 6 / general 6 / mobile 4 / evasion 4 / dfir 4 / threat-intel 3 / malware 3 / hardware 1） |
| `D:\AboutSecurity\Dic\` | 305 个字典文件（auth / network / port / regular / web，含 `_meta.yaml`） |
| `D:\AboutSecurity\Payload\` | 攻击载荷（sqli/xss/ssrf/xxe/lfi/rce/upload/reverse-shell…） |
| `D:\AboutSecurity\Vuln\` | 664 条结构化漏洞数据（middleware 437 条为主） |
| `D:\AboutSecurity\tools\cli\` | 112 个独立 CLI（E 盘工具链副本） |
| `D:\AboutSecurity\tools\internal\` | 6666 个文件：chisel/suo5/ligolo/fscan/impacket/mimikatz/peass… |
| `D:\AboutSecurity\.llm\deepseek-profile.json` | 当前激活 LLM profile 副本（1M / 384K / effort=max） |
| `D:\AboutSecurity\.artex\sync-skills.ps1` | 扁平化同步脚本（可重复执行） |
| `D:\AboutSecurity\README-ARTEX.md` | 该目录的完整使用说明 |

### skill 装入结果

ARTEX 内现有 **261 个 skill**（原有 12 + AboutSecurity 249），`/system/skills` 页面可见全部 261 条。

| Agent | skill 数 | 范围 |
|---|---|---|
| worker / auto / pentest | 261 | 全部 |
| retester / verifier | 122 | exploit + tool + api-recon |
| worker.intranet | 61 | lateral + postexploit + dfir + 内网工具 + chains-ad/pivot/priv |
| planner | 18 | recon + general + threat-intel |
| mainagent / reporter | 7 | general + scopesentry |
| goals | 0 | 不需要 |

### 关键改动：抬高 skill 清单上限（norma 本地补丁）

上游 norma v0.3.8 的 `maxSkillListingChars = 8000`、描述按**字节**截断。
261 个 skill 的完整清单是 80,281 字节，按原上限会导致 **224 个 skill 只剩名字、没有描述**，
模型基本发现不了它们；而且按字节截断中文会产生半个字符的乱码。

补丁（`third_party/norma/skill/skill.go`）：

```go
maxSkillListingChars = 200000 // 原 8000
maxSkillDescChars    = 150    // 原 500，且改为按 rune 截断
```

```go
// 原：desc = desc[:maxSkillDescChars] + "…"（按字节切，中文会乱码）
if r := []rune(desc); len(r) > maxSkillDescChars {
    desc = string(r[:maxSkillDescChars]) + "…"
}
```

`go.mod` 加：

```
replace github.com/Autumn-27/norma => ./third_party/norma
```

实测结果（`go test -run TestLocalListingBudget`）：`skills=261 listing_chars=80281 described=261 name_only=0`，
UTF-8 校验通过。代价是每个 agent 请求的 system prompt 增加约 80 KB（≈30K token），
DeepSeek V4 Pro 的 1M 上下文完全覆盖。

### 顺带修复

`skills/scopesentry/SKILL.md` 原 frontmatter 写成了 `---` 空行 + `## name:` 二级标题，
导致解析出的 description 为空（模型看不到这个 skill 的用途）。已改为标准 frontmatter，
name 用目录名 `scopesentry`。原文件备份在 `.deploy-backup/scopesentry-SKILL.md.orig`。

### 更新方式

```powershell
cd D:\AboutSecurity
git pull
powershell -NoProfile -ExecutionPolicy Bypass -File .artex\sync-skills.ps1
```

脚本只补新增 skill，不覆盖 ARTEX 同名 skill；`-Force` 强制覆盖。skill 是运行时读盘的，
同步后无需重启后端，下一次 agent 装配即生效。

### 路由层：让 agent 精准读到对应 skill（三级披露）

**问题**：261 个 skill 平铺在一个清单里，模型要么不调用、要么挑错、要么一次塞一堆无关的。
实测（修复前）worker 跑一个 Web 意图，根本没有调用 `Skill` 工具，直接凭经验开干。

**方案**：三级渐进披露，越靠前越强制。

**第 1 级 · 系统提示强制规则**（写进 agent prompt，`version 2`）

worker / worker.intranet / pentest 的 prompt 开头注入「方法论优先（强制 · 动手前第一件事）」：
一张意图特征 → 路由名的对照表，加四条硬约束（不查路由=违规、单次最多 3 个、只加载同域、转向时再查）。
planner 注入「规划时标注方法论域」——每条意图的 description 必须写明走哪个 `route-*`；
mainagent / retester / verifier 各自注入精简版。原文备份在 `.deploy-backup/prompts/*.md.orig`。

**第 2 级 · 清单开头的路由提示**（改 norma `listing()`）

278 条清单太长，`route-*` 混在中间看不见。在清单最前面插一段：

```
【先查路由】本技能库按域索引。动手前先用 Skill("route-<域>") 取该域的专项清单，
再从中挑 1-2 个具体 skill 加载。可用域：route-ai, route-auth, route-cloud, ...
```

**第 3 级 · 17 个路由 skill**（`skills/route-*/SKILL.md`）

每个路由是一张索引表：`skill 名 | 何时用`，外加「转向」指引（如 Web 打点后 → route-postexploit）。
路由本身不含方法论，只负责把人送到正确的门口。生成脚本 `.deploy-check/gen-routers.py`，源在 `D:\AboutSecurity\.artex\routers\`。

| 路由 | 覆盖 | 数量 |
|---|---|---|
| `route-web` | 注入/XSS/SSRF/SSTI/上传/反序列化/WAF绕过/HTTP走私/竞态/二进制 | 41 |
| `route-tool` | nmap/nuclei/sqlmap/ffuf/hashcat/impacket/nxc/msf… | 44 |
| `route-cloud` | AWS/阿里云/腾讯云/Azure/K8s/Docker/Serverless | 27 |
| `route-network` | SMB/FTP/LDAP/RDP/数据库端口/中间件 | 25 |
| `route-lateral` | AD域/Kerberos/委派/ADCS/NTLM中继/ACL滥用 | 18 |
| `route-code-audit` | PHP/Java 审计、利用链 | 16 |
| `route-postexploit` | Linux/Windows 提权、持久化、凭据、工具投递 | 14 |
| `route-ctf` | Web/逆向/PWN/密码/取证/AI 赛题 | 14 |
| `route-auth` | JWT/OAuth-SSO/IDOR/CORS/CSRF/Cookie | 10 |
| `route-ai` | Prompt注入/越狱/Agent攻击链/RAG投毒 | 9 |
| `route-recon` | 子域/指纹/JS接口/泄露面/OSINT | 6 |
| `route-general` | 报告/供应链/硬件 | 7 |
| `route-evasion` / `route-dfir` / `route-mobile` | 免杀 / 取证 / 移动端 | 各 4 |
| `route-malware` / `route-intel` | 样本分析 / 威胁情报 | 各 3 |

**实测证据**（任务 `skill-route-selftest`，Web 意图，已删除）

`skill_usage` 表记录的真实调用顺序：

```
1 | route-web                  | worker | intent 2
2 | sql-injection-methodology  | worker | intent 2
```

worker 自己写回的事实：「① Skill("route-web") 成功返回 Web 域 skill 索引表（约 50 个 skill，含转向指引）；
② 从索引按"登录表单/SQL 注入"特征选取 Skill("sql-injection-methodology")，成功返回 Phase 0–4 完整方法论」。
**只加载了 2 个，没有读任何无关域。** 清单总量 62,442 字节（约 20K token），278 条全部保留描述。

### 回滚

```powershell
# 1) 恢复后端二进制（原始未打补丁版，无 norma 改动）
Copy-Item E:\Pentest\tools\artex-ymh\artex.exe.bak-20261209-014926 E:\Pentest\tools\artex-ymh\artex.exe -Force

# 2) 恢复 scopesentry 的 frontmatter
Copy-Item E:\Pentest\tools\artex-ymh\.deploy-backup\scopesentry-SKILL.md.orig E:\Pentest\tools\artex-ymh\skills\scopesentry\SKILL.md -Force

# 3) 恢复 agent 提示词（原版备份在 .deploy-backup\prompts\）
#    用 PUT /api/agents/{key}/prompt，body {"template":"<原文件内容>","note":"rollback"}
#    涉及：worker / worker.intranet / pentest / planner / mainagent / retester / verifier

# 4) 移除路由层与 AboutSecurity skill（保留原有 12 个）
Remove-Item -Recurse -Force E:\Pentest\tools\artex-ymh\skills\route-*
#    其余 249 个按名称白名单清理，或直接在 /system/skills 页面删除

# 5) 移除 norma 本地补丁
Remove-Item -Recurse -Force E:\Pentest\tools\artex-ymh\third_party\norma
#    再从 go.mod 删掉 replace github.com/Autumn-27/norma => ./third_party/norma
```

---

## 十一、终端作战台（`ARTEX` 命令）

在任意终端输入 `ARTEX` 就进入交互式作战台，直接说需求，agent 开打。

```text
    ╔═══════════════════════════════════════╗
    ║   A R T E X   ·   终端作战台          ║
    ╚═══════════════════════════════════════╝

后端 http://127.0.0.1:8787 ✓   模型 deepseek-v4-pro (ctx 1000K) ✓
现有任务 0 个
输入需求回车开打；/help 看命令；/quit 退出

art> 对 http://target.com 做 web 渗透，重点 SQL 注入
▸ 任务 #4 已创建
  种子意图已下发，worker 开跑

  ── 实时输出中，按 Enter 回到输入 ──
── 第 0 轮目标拆解 ──
21:52:40 [planner] 🔧 set_constraints {"constraints":[...]}
21:52:41 [planner] 🔧 set_goals {"goals":[...]}
21:52:49 [planner] 📋 已完成目标拆解与约束登记
21:53:01 [work#1] 🔧 Skill {"name": "route-web"}
21:53:01 [work#1]   ↳ Skill "route-web" loaded
21:53:14 [work#1] 💬 路由表已拿到，最匹配 sql-injection-methodology
21:53:14 [work#1] 🔧 Skill {"name": "sql-injection-methodology"}
```

### 组成

| 文件 | 作用 |
|---|---|
| `E:\Pentest\bin\ARTEX.cmd` | 启动器（`E:\Pentest\bin` 已在 PATH） |
| `E:\Pentest\tools\artex-ymh\cli\artex_cli.py` | 主程序，**纯标准库**（urllib/json/threading/msvcrt），无第三方依赖 |

Python 优先级：`%LOCALAPPDATA%\Programs\Python\Python314\python.exe` → 313 → 312 → PATH 里的 `python`。

### 交互命令

| 命令 | 作用 |
|---|---|
| `/status` | 当前任务状态（目标进度、token） |
| `/findings` | 列出已确认漏洞 |
| `/tasks` | 列出全部任务 |
| `/stop` `/resume` | 暂停 / 恢复当前任务 |
| `/new` | 结束当前上下文，下次输入建新任务 |
| `/plan` | 切换「先规划再执行」（默认直接下发种子意图） |
| `/think` | 显示/隐藏模型思考过程 |
| `/usage` | 显示/隐藏 token 统计 |
| `/open` | 打印 Web 控制台地址 |
| `/quit` | 退出（任务在后台继续跑） |

### 命令行参数

```bat
ARTEX --list              列出全部任务
ARTEX --task 3            跟踪已有任务，实时输出
ARTEX -g "对 x 做渗透"     创建任务并跑到结束（适合脚本/批处理）
```

### 实现要点

1. **后端自愈**：启动先探 `/api/health`，失败则 `Start-ScheduledTask ARTEX-Platform` 并轮询 25 秒。
2. **实时输出**走 `GET /api/exploration/activity/stream?task=<id>&since=<seq>`（SSE，`id:` + `data:` 帧），断线自动重连并带游标续传。
3. **输入不被输出打乱**：`Console` 类在 `input()` 期间把 SSE 事件排队，回车后统一刷出；任务创建后自动进入**观察模式**（SSE 实时打印），按 Enter 回到输入。
4. **任务终态自动收口**：观察模式每 3 秒探一次任务状态，completed/failed/stopped 时打印汇总并返回提示符。
5. **事件渲染**：`round` 分隔线、`tool_use` 🔧、`tool_result` ↳（错误 ✗ 标红）、`text`/`result` 💬/📋、`thinking`/`usage` 默认折叠。
6. **代理规避**：所有请求走 `ProxyHandler({})`，避免系统代理拦 localhost。

### 已实测

`ARTEX` 输入需求 → 任务 #3 创建 → planner 拆解并登记约束 → `work#1` 调 `route-web` → `sql-injection-methodology`，
全程流式输出在终端可见；`--list` / `--task` 均正常。测试任务已删除。

---

## 十二、完整卸载

```powershell
Remove-Item E:\Pentest\bin\ARTEX.cmd -Force -ErrorAction SilentlyContinue   # 终端作战台启动器
Stop-Process -Name artex -Force -ErrorAction SilentlyContinue
Unregister-ScheduledTask -TaskName ARTEX-Platform -Confirm:$false
Stop-Service artex-pg; (Get-WmiObject Win32_Service -Filter "Name='artex-pg'").Delete()
Remove-Item -Recurse -Force E:\Pentest\tools\artex-ymh
Remove-Item -Recurse -Force E:\Pentest\tools\pg16
Remove-Item -Recurse -Force E:\Pentest\tools\go1.27
```
