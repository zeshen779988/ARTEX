"use client";

import * as React from "react";

import {
  ActivityIcon,
  AlertTriangleIcon,
  ArrowRightIcon,
  CheckCircle2Icon,
  CircleSlashIcon,
  ClockIcon,
  FingerprintIcon,
  GlobeIcon,
  InfoIcon,
  KeyRoundIcon,
  Loader2Icon,
  NetworkIcon,
  PlugZapIcon,
  RotateCcwIcon,
  SaveIcon,
  ShieldCheckIcon,
  TerminalIcon,
  WifiOffIcon,
} from "lucide-react";
import { toast } from "sonner";

import { PageHeader } from "@/components/page-header";
import { ToneDot } from "@/components/status-badge";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Separator } from "@/components/ui/separator";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { api } from "@/lib/api";
import type { LLMProfile, Settings } from "@/lib/types";
import { cn } from "@/lib/utils";

// 常见 VPN / 代理客户端的默认混合端口。点一下就填，省得去客户端里翻。
const QUICK_PORTS: { label: string; port: string; note: string }[] = [
  { label: "Clash / Mihomo", port: "7890", note: "混合端口（HTTP + SOCKS5 同口）" },
  { label: "v2rayN", port: "10809", note: "默认 HTTP 入站端口" },
  { label: "Surge", port: "6152", note: "HTTP 代理端口" },
  { label: "纯 SOCKS5", port: "1080", note: "只走 SOCKS5 时用" },
];

type EgressResult = {
  ok: boolean;
  ip?: string;
  direct_ip?: string;
  ip_changed?: boolean;
  latency_ms?: number;
  via?: string;
  proxy?: string;
  direct?: boolean;
  error?: string;
};

function fmtLatency(ms?: number) {
  if (ms === undefined) return "—";
  if (ms < 1000) return `${ms} ms`;
  return `${(ms / 1000).toFixed(2)} s`;
}

// 只做展示用的「端口是否像本机地址」判断，不做校验（校验在后端）。
function portOf(v: string) {
  const m = v.trim().match(/(\d{2,5})\s*$/);
  return m ? m[1] : "";
}

// EgressResultBody 渲染出口实测的四种状态：测试中 / 未测 / 成功 / 失败。
// 拆成独立组件而不是嵌套三元，纯粹是为了让这段 JSX 读起来不费劲。
function EgressResultBody({ testing, result }: { testing: boolean; result: EgressResult | null }) {
  if (testing) {
    return (
      <div className="flex items-center gap-2 p-4 text-muted-foreground text-xs">
        <Loader2Icon className="size-3.5 animate-spin" />
        正在拨号并回显出口 IP（直连基线并行探测）…
      </div>
    );
  }
  if (!result) {
    return (
      <div className="flex items-center gap-2 p-4 text-muted-foreground text-xs">
        <InfoIcon className="size-3.5" /> 还没测过。点上方「测试出口」，或保存后自动测一次。
      </div>
    );
  }
  if (!result.ok) {
    return (
      <div className="flex items-start gap-2 bg-destructive/5 p-4 text-xs leading-relaxed">
        <WifiOffIcon className="mt-0.5 size-3.5 shrink-0 text-destructive" />
        <div className="min-w-0">
          <div className="font-medium text-destructive">出口不可用</div>
          <code className="mt-1 block break-all font-mono text-[11px] text-muted-foreground">{result.error}</code>
          <p className="mt-1.5 text-muted-foreground">
            常见原因：客户端没启动、端口填错、客户端只开了 SOCKS5 而这里按 http 拨；需要 SOCKS5 时把地址写成{" "}
            <code className="font-mono">socks5://127.0.0.1:端口</code>。
          </p>
        </div>
      </div>
    );
  }
  const changed = result.ip_changed !== false;
  return (
    <div className="divide-y">
      <div className="grid gap-3 p-4 sm:grid-cols-3">
        <div>
          <div className="text-[11px] text-muted-foreground">直连 IP</div>
          <code className="font-mono text-sm">{result.direct_ip ?? "—"}</code>
        </div>
        <div>
          <div className="text-[11px] text-muted-foreground">经代理出口 IP</div>
          <code className={cn("font-mono font-semibold text-sm", changed ? "text-success" : "text-warning")}>
            {result.direct ? "（直连测试）" : (result.ip ?? "—")}
          </code>
        </div>
        <div>
          <div className="text-[11px] text-muted-foreground">往返耗时</div>
          <span className="flex items-center gap-1 font-mono text-sm tabular-nums">
            <ClockIcon className="size-3.5 text-muted-foreground" />
            {fmtLatency(result.latency_ms)}
          </span>
        </div>
      </div>
      <div
        className={cn(
          "flex items-start gap-2 px-4 py-2.5 text-xs leading-relaxed",
          changed ? "bg-success/5 text-success" : "bg-warning/5 text-warning",
        )}
      >
        {changed ? (
          <>
            <CheckCircle2Icon className="mt-0.5 size-3.5 shrink-0" />
            <span>
              出口已切换，模型请求从 <code className="font-mono">{result.ip}</code> 出网
              {result.via && (
                <>
                  （回显源 <code className="font-mono">{result.via.replace("https://", "")}</code>）
                </>
              )}
              。
            </span>
          </>
        ) : (
          <>
            <AlertTriangleIcon className="mt-0.5 size-3.5 shrink-0" />
            <span>
              出口 IP 与直连一致 —— 代理<b>没有真正生效</b>
              。检查客户端是否在监听该端口、是否开了「直连 / 绕过局域网」规则，或目标域名走了 DIRECT 策略。
            </span>
          </>
        )}
      </div>
    </div>
  );
}

export default function VPNPage() {
  const [saved, setSaved] = React.useState("");
  const [input, setInput] = React.useState("");
  const [loaded, setLoaded] = React.useState(false);
  const [saving, setSaving] = React.useState(false);
  const [testing, setTesting] = React.useState(false);
  const [result, setResult] = React.useState<EgressResult | null>(null);
  const [profiles, setProfiles] = React.useState<LLMProfile[]>([]);
  const [settings, setSettings] = React.useState<Settings | null>(null);

  const load = React.useCallback(() => {
    api
      .settings()
      .then((s) => {
        setSettings(s);
        const v = s.vpn_egress_proxy ?? "";
        setSaved(v);
        setInput(v);
      })
      .catch((e) => toast.error(`读取配置失败：${(e as Error).message}`))
      .finally(() => setLoaded(true));
    api
      .llmProfiles()
      .then(setProfiles)
      .catch(() => setProfiles([]));
  }, []);

  React.useEffect(load, [load]);

  const dirty = input.trim() !== saved.trim();

  const save = React.useCallback(
    (next?: string) => {
      const value = (next ?? input).trim();
      setSaving(true);
      api
        .setSettings({ vpn_egress_proxy: value })
        .then((s) => {
          setSettings(s);
          const v = s.vpn_egress_proxy ?? "";
          setSaved(v);
          setInput(v);
          setResult(null);
          toast.success(v ? "已保存 · 模型请求经此出口出网" : "已清除 · 模型请求改为直连");
        })
        .catch((e) => toast.error(`保存失败：${(e as Error).message}`))
        .finally(() => setSaving(false));
    },
    [input],
  );

  // 实测：同时给「直连 IP」与「经代理 IP」，两者不同才说明出口真的换了。
  const test = React.useCallback(
    (proxy?: string) => {
      const value = (proxy ?? input).trim();
      setTesting(true);
      setResult(null);
      api
        .testEgressIP(value)
        .then((r) => {
          setResult(r);
          if (!r.ok) {
            toast.error(`测试失败：${r.error || "未知错误"}`);
            return;
          }
          if (r.ip_changed === false) {
            toast.warning("出口 IP 与直连相同 —— 代理可能没生效");
          } else {
            toast.success(`出口 IP：${r.ip}`);
          }
        })
        .catch((e) => toast.error(`测试失败：${(e as Error).message}`))
        .finally(() => setTesting(false));
    },
    [input],
  );

  // 自己填了代理的模型配置会绕过本项。
  const overriding = profiles.filter((p) => (p.proxy ?? "").trim() !== "");
  const active = saved.trim() !== "";
  const activePort = portOf(saved);

  return (
    <div className="flex flex-1 flex-col gap-4 md:gap-6">
      {/* ── 页头 ─────────────────────────────────────────────── */}
      <PageHeader
        title="VPN 管理"
        description="配置本机 VPN / 代理客户端的出口端口，模型的出站请求经它出网；目标扫描与搜索不受影响"
        badges={
          <>
            <Badge variant="outline" className="gap-1.5 text-xs">
              <ToneDot tone={active ? "green" : "neutral"} />
              {active ? "已启用" : "未启用 · 模型直连"}
            </Badge>
            {active && activePort && (
              <Badge variant="outline" className="font-mono text-xs tabular-nums">
                :{activePort}
              </Badge>
            )}
          </>
        }
      />

      {/* ── 出口链路示意 ─────────────────────────────────────── */}
      <Card className="gap-0 py-0">
        <CardContent className="flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-3">
          <span className="flex items-center gap-1.5 text-muted-foreground text-xs">
            <TerminalIcon className="size-3.5" />
            模型请求
          </span>
          <ArrowRightIcon className="size-3.5 text-muted-foreground/50" />
          <span
            className={cn(
              "flex items-center gap-1.5 rounded-md border px-2 py-1 text-xs",
              active ? "border-primary/30 bg-primary/5 text-primary" : "border-dashed text-muted-foreground",
            )}
          >
            {active ? <PlugZapIcon className="size-3.5" /> : <CircleSlashIcon className="size-3.5" />}
            {active ? saved : "直连"}
          </span>
          <ArrowRightIcon className="size-3.5 text-muted-foreground/50" />
          <span className="flex items-center gap-1.5 text-muted-foreground text-xs">
            <GlobeIcon className="size-3.5" />
            模型服务端
          </span>
          <span className="mx-1 hidden text-muted-foreground/50 sm:inline">·</span>
          <span className="flex items-center gap-1.5 text-muted-foreground text-xs">
            <FingerprintIcon className="size-3.5" />
            对端看到的 IP
            {result?.ok && result.ip ? (
              <code className="font-mono text-foreground">{result.ip}</code>
            ) : (
              <span className="text-muted-foreground">待实测</span>
            )}
          </span>
        </CardContent>
      </Card>

      <div className="grid gap-4 lg:grid-cols-[minmax(0,3fr)_minmax(0,2fr)] lg:items-start">
        {/* ── 左：配置 + 测试 ────────────────────────────────── */}
        <div className="flex min-w-0 flex-col gap-4">
          <Card className="gap-0 py-0">
            <CardHeader className="border-b py-3">
              <CardTitle className="flex items-center gap-2 text-sm">
                <PlugZapIcon className="size-4 text-primary" />
                出口端口
                {dirty && (
                  <Badge variant="outline" className="ml-1 text-[11px] text-warning">
                    未保存
                  </Badge>
                )}
              </CardTitle>
              <CardDescription className="text-xs">
                在本机开好 VPN / 代理客户端，把它监听在回环上的<b>混合端口</b>填进来即可。留空 = 模型直连。
              </CardDescription>
            </CardHeader>
            <CardContent className="flex flex-col gap-3 pt-4">
              <div className="grid gap-1.5">
                <Label htmlFor="vpn-port" className="text-[11px] text-muted-foreground">
                  端口 / 地址
                </Label>
                <div className="flex flex-wrap items-center gap-2">
                  <Input
                    id="vpn-port"
                    autoComplete="off"
                    placeholder="7890（留空 = 模型直连）"
                    value={input}
                    disabled={!loaded || saving}
                    onChange={(e) => setInput(e.target.value)}
                    onKeyDown={(e) => e.key === "Enter" && dirty && save()}
                    className="h-9 min-w-56 flex-1 font-mono text-sm"
                  />
                  <Button size="sm" onClick={() => save()} disabled={!loaded || saving || !dirty}>
                    {saving ? <Loader2Icon className="animate-spin" /> : <SaveIcon />} 保存
                  </Button>
                  <Button size="sm" variant="outline" onClick={() => test()} disabled={!loaded || testing}>
                    {testing ? <Loader2Icon className="animate-spin" /> : <ActivityIcon />} 测试出口
                  </Button>
                  {dirty && (
                    <Tooltip>
                      <TooltipTrigger asChild>
                        <Button size="sm" variant="ghost" onClick={() => setInput(saved)} disabled={saving}>
                          <RotateCcwIcon />
                        </Button>
                      </TooltipTrigger>
                      <TooltipContent side="bottom">放弃修改</TooltipContent>
                    </Tooltip>
                  )}
                </div>
                <p className="text-[11px] text-muted-foreground leading-relaxed">
                  支持裸端口 <code className="font-mono">7890</code>、<code className="font-mono">127.0.0.1:7890</code>
                  、<code className="font-mono">socks5://127.0.0.1:7890</code>、
                  <code className="font-mono">http://192.168.1.9:8080</code>
                </p>
              </div>

              <div className="flex flex-wrap items-center gap-1.5">
                <span className="text-[11px] text-muted-foreground">常用端口：</span>
                {QUICK_PORTS.map((q) => (
                  <Tooltip key={q.port}>
                    <TooltipTrigger asChild>
                      <Button
                        type="button"
                        size="sm"
                        variant={input.trim() === q.port ? "secondary" : "outline"}
                        className="h-6 px-2 text-[11px]"
                        onClick={() => setInput(q.port)}
                        disabled={!loaded || saving}
                      >
                        {q.label}
                        <span className="ml-1 font-mono text-muted-foreground">{q.port}</span>
                      </Button>
                    </TooltipTrigger>
                    <TooltipContent side="bottom">{q.note}</TooltipContent>
                  </Tooltip>
                ))}
              </div>
            </CardContent>
          </Card>

          {/* ── 出口实测结果 ───────────────────────────────── */}
          <Card className="gap-0 py-0">
            <CardHeader className="border-b py-3">
              <CardTitle className="flex items-center gap-2 text-sm">
                <FingerprintIcon className="size-4 text-primary" />
                出口实测
              </CardTitle>
              <CardDescription className="text-xs">
                经当前填写的地址请求一次公网 IP 回显，同时取一条直连基线做对照 —— 两者不同才说明出口真的换了。
              </CardDescription>
            </CardHeader>
            <CardContent className="p-0">
              <EgressResultBody testing={testing} result={result} />
            </CardContent>
          </Card>
        </div>

        {/* ── 右：生效状态 + 范围 + 例外 ─────────────────────── */}
        <div className="flex min-w-0 flex-col gap-4">
          <Card className="gap-0 py-0">
            <CardHeader className="border-b py-3">
              <CardTitle className="flex items-center gap-2 text-sm">
                <ShieldCheckIcon className="size-4 text-primary" />
                当前生效
              </CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-3 pt-4">
              <div className="flex items-center justify-between gap-3">
                <span className="text-muted-foreground text-xs">模型出口</span>
                {active ? (
                  <code className="truncate font-mono text-xs">{saved}</code>
                ) : (
                  <span className="text-muted-foreground text-xs">直连（未配置）</span>
                )}
              </div>

              <Separator />

              {/* 三个代理各管一段：这里把边界写死，避免「以为走了 VPN」。 */}
              <div className="grid gap-2 text-xs">
                <div className="flex items-start gap-2">
                  <KeyRoundIcon className="mt-0.5 size-3.5 shrink-0 text-primary" />
                  <p className="text-muted-foreground leading-relaxed">
                    <b className="text-foreground">模型请求</b> → 走本页配置的出口
                    {active ? "" : "（当前直连）"}
                  </p>
                </div>
                <div className="flex items-start gap-2">
                  <NetworkIcon className="mt-0.5 size-3.5 shrink-0 text-success" />
                  <p className="text-muted-foreground leading-relaxed">
                    <b className="text-foreground">目标扫描 / 探测 / curl</b> → 走
                    <code className="mx-1 font-mono">系统配置 → 全局代理</code>
                    {settings?.global_proxy ? (
                      <span className="font-mono text-foreground">{settings.global_proxy}</span>
                    ) : (
                      <span>（当前直连）</span>
                    )}
                  </p>
                </div>
                <div className="flex items-start gap-2">
                  <GlobeIcon className="mt-0.5 size-3.5 shrink-0 text-info" />
                  <p className="text-muted-foreground leading-relaxed">
                    <b className="text-foreground">联网搜索</b> → 走<code className="mx-1 font-mono">网络搜索代理</code>
                    {settings?.web_search_proxy ? (
                      <span className="font-mono text-foreground">{settings.web_search_proxy}</span>
                    ) : (
                      <span>（当前直连）</span>
                    )}
                  </p>
                </div>
              </div>

              <Separator />

              <div className="flex items-center justify-between gap-2">
                <span className="text-[11px] text-muted-foreground leading-relaxed">
                  保存后立即重建 provider，下一轮对话即换出口
                </span>
                <Button
                  size="sm"
                  variant="outline"
                  className="h-7 shrink-0 px-2 text-[11px]"
                  onClick={() => test(saved)}
                  disabled={!loaded || testing}
                >
                  <ActivityIcon /> 验证当前
                </Button>
              </div>
            </CardContent>
          </Card>

          <Card className="gap-0 py-0">
            <CardHeader className="border-b py-3">
              <CardTitle className="flex items-center gap-2 text-sm">
                <AlertTriangleIcon className="size-4 text-warning" />
                绕过本项的配置
                {overriding.length > 0 && (
                  <Badge variant="secondary" className="ml-1 text-[10px]">
                    {overriding.length}
                  </Badge>
                )}
              </CardTitle>
              <CardDescription className="text-xs">
                这些模型配置自带代理，优先级高于本页，它们的请求不会走上面的出口。
              </CardDescription>
            </CardHeader>
            <CardContent className="p-0">
              {overriding.length === 0 ? (
                <p className="flex items-center gap-2 p-4 text-muted-foreground text-xs">
                  <CheckCircle2Icon className="size-3.5 text-success" />
                  没有配置自带代理，所有模型请求都按上面的出口走。
                </p>
              ) : (
                <div className="divide-y">
                  {overriding.map((p) => (
                    <div key={String(p.id)} className="grid gap-1 px-4 py-2 text-xs">
                      <div className="flex items-center gap-2">
                        <span className="min-w-0 flex-1 truncate">{p.name}</span>
                        {p.is_default && (
                          <Badge variant="secondary" className="text-[11px]">
                            默认
                          </Badge>
                        )}
                        {p.format && (
                          <Badge variant="outline" className="text-[11px]">
                            {p.format}
                          </Badge>
                        )}
                      </div>
                      <code className="truncate font-mono text-[11px] text-muted-foreground">{p.proxy}</code>
                    </div>
                  ))}
                </div>
              )}
            </CardContent>
          </Card>
        </div>
      </div>
    </div>
  );
}
