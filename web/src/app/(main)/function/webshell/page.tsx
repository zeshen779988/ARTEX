"use client";

import * as React from "react";

import {
  BugIcon,
  CheckIcon,
  ClipboardCopyIcon,
  DownloadIcon,
  KeyRoundIcon,
  Loader2Icon,
  PlugZapIcon,
  PlusIcon,
  RefreshCwIcon,
  ShieldIcon,
  TerminalIcon,
  Trash2Icon,
} from "lucide-react";
import { toast } from "sonner";

import { SessionWorkbench } from "@/app/(main)/intranet/_components/session-workbench";
import { PageHeader } from "@/components/page-header";
import { SectionEmpty } from "@/components/section-empty";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Separator } from "@/components/ui/separator";
import { Textarea } from "@/components/ui/textarea";
import { api } from "@/lib/api";
import { toneClasses } from "@/lib/status";
import type { ShellSession, WebshellPayload, WebshellPayloadSpec } from "@/lib/types";
import { cn } from "@/lib/utils";

function fmtTime(s?: string) {
  if (!s) return "—";
  const d = new Date(s);
  if (Number.isNaN(d.getTime())) return "—";
  return d.toLocaleString("zh-CN", { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" });
}

// 会话存活软徽章：存活=success、失连=neutral（圆点+软徽章，与严重度 chip 形态区分）。
function StatusBadge({ status }: { status: string }) {
  const alive = status === "alive";
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1.5 rounded-md border px-2 py-0.5 font-medium text-xs",
        alive ? toneClasses.green : toneClasses.neutral,
      )}
    >
      <span className={cn("size-1.5 rounded-full", alive ? "bg-success" : "bg-muted-foreground")} />
      {alive ? "存活" : "失连"}
    </span>
  );
}

export default function WebShellPage() {
  const [specs, setSpecs] = React.useState<WebshellPayloadSpec[]>([]);
  const [sessions, setSessions] = React.useState<ShellSession[]>([]);
  const [loadingSessions, setLoadingSessions] = React.useState(false);
  const [workbench, setWorkbench] = React.useState<ShellSession | null>(null);

  // ---- 连接 ----
  const [url, setUrl] = React.useState("");
  const [lang, setLang] = React.useState("auto");
  const [password, setPassword] = React.useState("cmd");
  const [secret, setSecret] = React.useState("");
  const [connecting, setConnecting] = React.useState(false);
  const [lastProbe, setLastProbe] = React.useState<string | null>(null);

  // ---- 生成马体 ----
  const [genLang, setGenLang] = React.useState("php");
  const [genPassword, setGenPassword] = React.useState("cmd");
  const [genObfuscate, setGenObfuscate] = React.useState(false);
  const [generating, setGenerating] = React.useState(false);
  const [payload, setPayload] = React.useState<WebshellPayload | null>(null);
  const [copied, setCopied] = React.useState(false);

  const isEnc = (v: string) => v === "phpenc" || v === "jspenc";

  const loadSessions = React.useCallback(() => {
    setLoadingSessions(true);
    api
      .shellSessions()
      .then(setSessions)
      .catch((e) => toast.error("会话列表加载失败：" + (e as Error).message))
      .finally(() => setLoadingSessions(false));
  }, []);

  React.useEffect(() => {
    api
      .webshellPayloads()
      .then(setSpecs)
      .catch(() => {
        // 类型清单拉不到时用内置的固定列表兜底，页面仍可连接已有马。
        setSpecs([]);
      });
    loadSessions();
  }, [loadSessions]);

  async function connect() {
    const target = url.trim();
    if (!target) {
      toast.error("请填写 webshell 地址");
      return;
    }
    setConnecting(true);
    setLastProbe(null);
    try {
      const r = await api.connectWebshell({
        url: target,
        lang,
        password: password.trim() || undefined,
        secret: isEnc(lang) ? secret.trim() || password.trim() : undefined,
      });
      setLastProbe(r.message ?? null);
      toast.success(`已连接会话 #${r.id}${r.kind ? " · " + r.kind : ""}`);
      loadSessions();
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setConnecting(false);
    }
  }

  async function generate() {
    setGenerating(true);
    setCopied(false);
    try {
      const p = await api.webshellPayload(genLang, isEnc(genLang) ? "" : genPassword, genObfuscate);
      setPayload(p);
      if (p.key_b64) {
        setSecret(p.key_b64);
        setLang(p.lang);
        toast.success("加密马已生成，密钥已自动填入下方连接区");
      }
    } catch (e) {
      toast.error("生成失败：" + (e as Error).message);
    } finally {
      setGenerating(false);
    }
  }

  async function copyPayload() {
    if (!payload) return;
    try {
      await navigator.clipboard.writeText(payload.content);
      setCopied(true);
      toast.success("马体已复制");
    } catch {
      toast.error("复制失败，请手动全选");
    }
  }

  function downloadPayload() {
    if (!payload) return;
    const blob = new Blob([payload.content], { type: "text/plain;charset=utf-8" });
    const a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = payload.filename;
    a.click();
    URL.revokeObjectURL(a.href);
  }

  const aliveCount = sessions.filter((s) => s.status === "alive").length;

  return (
    <div className="flex flex-1 flex-col gap-4 md:gap-5">
      <PageHeader
        title="WebShell"
        description="生成马体 → 上传到目标 → 填地址直接连成会话，连上即可执行命令、浏览与读写文件"
        badges={
          <Badge variant="outline" className="font-mono text-xs tabular-nums">
            会话 {sessions.length} · 存活 {aliveCount}
          </Badge>
        }
        actions={
          <Button size="sm" variant="outline" onClick={loadSessions} disabled={loadingSessions}>
            <RefreshCwIcon className={cn(loadingSessions && "animate-spin")} /> 刷新
          </Button>
        }
      />

      <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]">
        {/* ---- 生成马体 ---- */}
        <Card className="gap-0 py-0">
          <CardHeader className="border-b py-3">
            <CardTitle className="flex items-center gap-2 text-sm">
              <BugIcon className="size-4 text-muted-foreground" /> 生成马体
            </CardTitle>
            <CardDescription className="text-xs">
              选类型 → 生成 → 复制或下载；上传到目标任意可写 Web 目录后即可连接
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-3 pt-4">
            <div className="grid gap-1.5">
              <Label className="text-[11px] text-muted-foreground">马体类型</Label>
              <Select value={genLang} onValueChange={setGenLang}>
                <SelectTrigger className="h-9">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {(specs.length > 0
                    ? specs
                    : [
                        { lang: "php", label: "PHP 一句话（eval）", kind: "eval", ext: "php", desc: "" },
                        { lang: "phpcmd", label: "PHP 命令马（system）", kind: "cmd", ext: "php", desc: "" },
                        { lang: "jsp", label: "JSP 命令马", kind: "cmd", ext: "jsp", desc: "" },
                        { lang: "aspx", label: "ASPX 命令马", kind: "cmd", ext: "aspx", desc: "" },
                        { lang: "phpenc", label: "PHP 加密马（AES）", kind: "enc", ext: "php", desc: "" },
                        { lang: "jspenc", label: "JSP 加密马（AES）", kind: "enc", ext: "jsp", desc: "" },
                      ]
                  ).map((s) => (
                    <SelectItem key={s.lang} value={s.lang}>
                      {s.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {specs.find((s) => s.lang === genLang)?.desc && (
                <p className="text-muted-foreground text-[11px] leading-relaxed">
                  {specs.find((s) => s.lang === genLang)?.desc}
                </p>
              )}
            </div>

            {!isEnc(genLang) && (
              <div className="grid gap-1.5">
                <Label htmlFor="gen-pass" className="text-[11px] text-muted-foreground">
                  连接密码（POST 字段名）
                </Label>
                <Input
                  id="gen-pass"
                  value={genPassword}
                  onChange={(e) => setGenPassword(e.target.value)}
                  placeholder="cmd"
                  className="h-9 font-mono"
                />
              </div>
            )}

            {genLang === "phpenc" && (
              <div className="flex items-center gap-2 text-xs">
                <Checkbox id="gen-obf" checked={genObfuscate} onCheckedChange={(v) => setGenObfuscate(v === true)} />
                <Label htmlFor="gen-obf" className="text-xs font-normal">
                  轻度混淆（拆分高特征字符串字面量）
                </Label>
              </div>
            )}

            <div className="flex items-center gap-2">
              <Button size="sm" onClick={generate} disabled={generating}>
                {generating ? <Loader2Icon className="animate-spin" /> : <PlusIcon />}
                生成
              </Button>
              {payload && (
                <>
                  <Button size="sm" variant="outline" onClick={copyPayload}>
                    {copied ? <CheckIcon /> : <ClipboardCopyIcon />} 复制
                  </Button>
                  <Button size="sm" variant="outline" onClick={downloadPayload}>
                    <DownloadIcon /> 下载
                  </Button>
                  <span className="text-muted-foreground ml-auto font-mono text-[11px]">{payload.filename}</span>
                </>
              )}
            </div>

            {payload && (
              <>
                <Separator />
                <div className="grid gap-1.5">
                  <Label className="text-[11px] text-muted-foreground">马体内容</Label>
                  <Textarea
                    readOnly
                    value={payload.content}
                    className="h-56 resize-none font-mono text-[11px] leading-relaxed"
                  />
                </div>
                {payload.key_b64 && (
                  <div className="grid gap-1.5">
                    <Label className="flex items-center gap-1 text-[11px] text-muted-foreground">
                      <KeyRoundIcon className="size-3" /> 会话密钥 key_b64（连接时必须一致）
                    </Label>
                    <Input readOnly value={payload.key_b64} className="h-8 font-mono text-[11px]" />
                  </div>
                )}
                {payload.hint && <p className="text-muted-foreground text-[11px]">{payload.hint}</p>}
              </>
            )}
          </CardContent>
        </Card>

        {/* ---- 连接 ---- */}
        <Card className="gap-0 py-0">
          <CardHeader className="border-b py-3">
            <CardTitle className="flex items-center gap-2 text-sm">
              <PlugZapIcon className="size-4 text-muted-foreground" /> 连接 WebShell
            </CardTitle>
            <CardDescription className="text-xs">
              填入马体地址；类型留「自动探测」即可，连上后下方会话列表点开就是终端和文件管理
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-3 pt-4">
            <div className="grid gap-1.5">
              <Label htmlFor="ws-url" className="text-[11px] text-muted-foreground">
                地址
              </Label>
              <Input
                id="ws-url"
                value={url}
                onChange={(e) => setUrl(e.target.value)}
                placeholder="http://target.com/upload/cache_a1b2c3.php"
                className="h-9 font-mono text-xs"
                onKeyDown={(e) => e.key === "Enter" && connect()}
              />
            </div>
            <div className="grid gap-1.5">
              <Label className="text-[11px] text-muted-foreground">类型</Label>
              <Select value={lang} onValueChange={setLang}>
                <SelectTrigger className="h-9">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="auto">自动探测</SelectItem>
                  {(specs.length > 0
                    ? specs
                    : [
                        { lang: "php", label: "PHP 一句话（eval）", kind: "", ext: "", desc: "" },
                        { lang: "phpcmd", label: "PHP 命令马", kind: "", ext: "", desc: "" },
                        { lang: "jsp", label: "JSP 命令马", kind: "", ext: "", desc: "" },
                        { lang: "aspx", label: "ASPX 命令马", kind: "", ext: "", desc: "" },
                        { lang: "phpenc", label: "PHP 加密马", kind: "", ext: "", desc: "" },
                        { lang: "jspenc", label: "JSP 加密马", kind: "", ext: "", desc: "" },
                      ]
                  ).map((s) => (
                    <SelectItem key={s.lang} value={s.lang}>
                      {s.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="ws-pass" className="text-[11px] text-muted-foreground">
                {isEnc(lang) ? "会话密钥 key_b64" : "连接密码"}
              </Label>
              <Input
                id="ws-pass"
                type={isEnc(lang) ? "text" : "password"}
                value={isEnc(lang) ? secret || password : password}
                onChange={(e) => (isEnc(lang) ? setSecret(e.target.value) : setPassword(e.target.value))}
                placeholder={isEnc(lang) ? "生成加密马时返回的 key_b64" : "cmd"}
                className="h-9 font-mono text-xs"
                onKeyDown={(e) => e.key === "Enter" && connect()}
              />
            </div>
            <Button size="sm" onClick={connect} disabled={connecting}>
              {connecting ? <Loader2Icon className="animate-spin" /> : <PlugZapIcon />}
              连接
            </Button>
            {lastProbe && <p className="rounded bg-muted px-2 py-1.5 text-[11px] leading-relaxed">{lastProbe}</p>}
            <p className="text-muted-foreground flex items-start gap-1.5 text-[11px] leading-relaxed">
              <ShieldIcon className="mt-0.5 size-3 shrink-0" />
              连接会对目标发一次无害探针（随机哨兵），探测失败会如实报错、不会伪造成功；命中操作者设定的禁区目标会被拒绝。
            </p>
          </CardContent>
        </Card>
      </div>

      {/* ---- 会话列表 ---- */}
      <Card className="gap-0 py-0">
        <CardHeader className="border-b py-3">
          <CardTitle className="flex items-center gap-2 text-sm">
            <TerminalIcon className="size-4 text-muted-foreground" /> 已连接会话
          </CardTitle>
          <CardDescription className="text-xs">点任意一行打开工作台：命令终端 + 文件管理</CardDescription>
        </CardHeader>
        <CardContent className="p-0">
          {sessions.length === 0 ? (
            <SectionEmpty
              icon={TerminalIcon}
              title="还没有会话"
              description="生成马体上传后，在上面填地址连接即可。"
            />
          ) : (
            <div className="divide-y">
              {sessions.map((s) => (
                <div key={s.id} className="flex flex-wrap items-center gap-2 px-4 py-2.5 text-sm">
                  <button
                    type="button"
                    className="min-w-0 flex-1 text-left hover:text-primary"
                    onClick={() => setWorkbench(s)}
                  >
                    <span className="flex flex-wrap items-center gap-2">
                      <code className="font-mono text-xs">#{s.id}</code>
                      <span className="truncate font-mono text-xs">{s.url}</span>
                    </span>
                  </button>
                  {s.lang && (
                    <Badge variant="outline" className="font-mono text-[11px]">
                      {s.lang}
                    </Badge>
                  )}
                  {s.platform && (
                    <Badge variant="outline" className="text-[11px]">
                      {s.platform}
                    </Badge>
                  )}
                  <StatusBadge status={s.status} />
                  <span className="w-28 shrink-0 text-right font-mono text-[11px] text-muted-foreground">
                    {fmtTime(s.last_beat)}
                  </span>
                  <Button size="sm" variant="ghost" className="h-7 px-2 text-xs" onClick={() => setWorkbench(s)}>
                    <TerminalIcon className="size-3.5" /> 打开
                  </Button>
                  <Button
                    size="sm"
                    variant="ghost"
                    className="text-destructive h-7 px-2 text-xs"
                    onClick={() => {
                      api
                        .deleteSession(s.id)
                        .then(() => {
                          toast.success(`会话 #${s.id} 已删除`);
                          loadSessions();
                        })
                        .catch((e) => toast.error("删除失败：" + (e as Error).message));
                    }}
                  >
                    <Trash2Icon className="size-3.5" />
                  </Button>
                </div>
              ))}
            </div>
          )}
        </CardContent>
      </Card>

      {/* 工作台：沿用内网页的终端 + 文件管理组件 */}
      <SessionWorkbench
        session={workbench}
        onOpenChange={(open: boolean) => !open && setWorkbench(null)}
        onDeleted={loadSessions}
      />
    </div>
  );
}
