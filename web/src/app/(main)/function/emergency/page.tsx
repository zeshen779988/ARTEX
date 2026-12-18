"use client";

import * as React from "react";

import {
  ActivityIcon,
  AlertTriangleIcon,
  BanIcon,
  CrosshairIcon,
  GlobeIcon,
  PauseIcon,
  PlayIcon,
  RadarIcon,
  RefreshCwIcon,
  ShieldAlertIcon,
  SirenIcon,
  TargetIcon,
  TimerIcon,
  UsersIcon,
  ZapIcon,
} from "lucide-react";
import { toast } from "sonner";

import { PageHeader } from "@/components/page-header";
import { SeverityBadge } from "@/components/severity-badge";
import { StatusBadge } from "@/components/status-badge";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Progress } from "@/components/ui/progress";
import { ScrollArea } from "@/components/ui/scroll-area";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { api, sseUrl } from "@/lib/api";
import type { AttackEvent, AttackSource, AttackTarget, ERResponse } from "@/lib/types";
import { cn } from "@/lib/utils";

// ── 工具函数 ─────────────────────────────────────────────────────────────────

function fmtTS(ts: number): string {
  if (!ts) return "—";
  return new Date(ts * 1000).toLocaleTimeString("zh-CN", { hour12: false });
}

function fmtRel(ts: number): string {
  if (!ts) return "—";
  const s = Math.max(0, Math.floor(Date.now() / 1000) - ts);
  if (s < 60) return `${s} 秒前`;
  if (s < 3600) return `${Math.floor(s / 60)} 分钟前`;
  if (s < 86400) return `${Math.floor(s / 3600)} 小时前`;
  return `${Math.floor(s / 86400)} 天前`;
}

function sevText(sev: string): string {
  switch (sev) {
    case "critical":
      return "严重";
    case "high":
      return "高危";
    case "medium":
      return "中危";
    case "low":
      return "低危";
    default:
      return sev || "—";
  }
}

// 攻击方向 → 视觉标识（颜色 token + 图标）。
const DIR_META: Record<string, { icon: typeof ZapIcon; cls: string; label: string }> = {
  injection: { icon: ZapIcon, cls: "text-severity-critical", label: "注入" },
  deser: { icon: ShieldAlertIcon, cls: "text-severity-critical", label: "反序列化/RCE" },
  file: { icon: AlertTriangleIcon, cls: "text-severity-high", label: "文件/路径" },
  auth: { icon: UsersIcon, cls: "text-warning", label: "认证爆破" },
  web: { icon: GlobeIcon, cls: "text-info", label: "Web 漏洞" },
  recon: { icon: RadarIcon, cls: "text-severity-low", label: "侦察探测" },
  other: { icon: ActivityIcon, cls: "text-muted-foreground", label: "其他" },
};

function dirMeta(dir: string) {
  return DIR_META[dir] ?? DIR_META.other;
}

// ── 小组件 ───────────────────────────────────────────────────────────────────

function KpiCard({
  label,
  value,
  sub,
  icon: Icon,
  tone = "primary",
}: {
  label: string;
  value: React.ReactNode;
  sub?: React.ReactNode;
  icon: typeof ZapIcon;
  tone?: "primary" | "danger" | "warn" | "ok" | "info";
}) {
  const toneCls = {
    primary: "bg-primary/10 text-primary",
    danger: "bg-destructive/10 text-destructive",
    warn: "bg-warning/10 text-warning",
    ok: "bg-success/10 text-success",
    info: "bg-info/10 text-info",
  }[tone];
  return (
    <Card size="sm">
      <CardContent className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <div className="text-muted-foreground text-xs font-medium">{label}</div>
          <div className="mt-1 text-2xl font-semibold tracking-tight tabular-nums">{value}</div>
          {sub && <div className="mt-1 text-muted-foreground text-xs">{sub}</div>}
        </div>
        <div className={cn("flex size-9 shrink-0 items-center justify-center rounded-lg", toneCls)}>
          <Icon className="size-4.5" />
        </div>
      </CardContent>
    </Card>
  );
}

function DirBadge({ dir, count }: { dir: string; count?: number }) {
  const m = dirMeta(dir);
  const Icon = m.icon;
  return (
    <span className="inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 text-[11px] font-medium">
      <Icon className={cn("size-3", m.cls)} />
      <span>{m.label}</span>
      {count != null && <span className="text-muted-foreground tabular-nums">×{count}</span>}
    </span>
  );
}

function SevDot({ sev }: { sev: string }) {
  const cls =
    sev === "critical"
      ? "bg-severity-critical"
      : sev === "high"
        ? "bg-severity-high"
        : sev === "medium"
          ? "bg-severity-medium"
          : "bg-severity-low";
  return <span className={cn("inline-block size-2 rounded-full", cls)} title={sevText(sev)} />;
}

// ── 页面 ─────────────────────────────────────────────────────────────────────

export default function EmergencyPage() {
  const [data, setData] = React.useState<ERResponse | null>(null);
  const [loading, setLoading] = React.useState(true);
  const [error, setError] = React.useState("");
  const [live, setLive] = React.useState<AttackEvent[]>([]);
  const [streamOk, setStreamOk] = React.useState(false);
  const [busy, setBusy] = React.useState<string>("");
  const [tick, setTick] = React.useState(0);
  const liveRef = React.useRef<HTMLDivElement | null>(null);

  const load = React.useCallback(async () => {
    try {
      const r = await api.emergencyResponse();
      setData(r);
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setLoading(false);
    }
  }, []);

  // 初始加载 + 15s 轮询（SSE 推送实时事件，轮询兜底快照聚合）。
  React.useEffect(() => {
    load();
    const t = setInterval(load, 15000);
    return () => clearInterval(t);
  }, [load, tick]);

  // SSE 实时事件流（ticket 一次性；断开后重连需换票）。
  React.useEffect(() => {
    // 截图/离线调试：?nosse=1 时不建立长连接（避免阻塞静态预览的虚拟时间）。
    if (typeof window !== "undefined" && new URLSearchParams(window.location.search).has("nosse")) return;
    let es: EventSource | null = null;
    let closed = false;
    let retry: ReturnType<typeof setTimeout> | null = null;
    const connect = async () => {
      try {
        const url = await sseUrl("/api/emergency/stream");
        if (closed) return;
        es = new EventSource(url);
        es.addEventListener("attack", (ev) => {
          try {
            const e = JSON.parse((ev as MessageEvent).data) as AttackEvent;
            setLive((prev) => [e, ...prev].slice(0, 200));
          } catch {
            // ignore malformed frames
          }
        });
        es.onopen = () => setStreamOk(true);
        es.onerror = () => {
          setStreamOk(false);
          es?.close();
          if (!closed) retry = setTimeout(connect, 3000);
        };
      } catch {
        setStreamOk(false);
        if (!closed) retry = setTimeout(connect, 5000);
      }
    };
    connect();
    return () => {
      closed = true;
      if (retry) clearTimeout(retry);
      es?.close();
    };
  }, []);

  const act = async (key: string, fn: () => Promise<unknown>) => {
    setBusy(key);
    try {
      await fn();
      toast.success("处置动作已执行");
      setTick((x) => x + 1);
    } catch (e) {
      toast.error("处置失败：" + (e instanceof Error ? e.message : String(e)));
    } finally {
      setBusy("");
    }
  };

  const summary = data?.summary;
  const coverage = data?.coverage;
  const recent = React.useMemo(() => {
    const fromSnap = data?.recent ?? [];
    const merged = [...live, ...fromSnap];
    const seen = new Set<string>();
    return merged.filter((e) => (seen.has(e.id) ? false : (seen.add(e.id), true))).slice(0, 100);
  }, [live, data?.recent]);

  const maxDir = Math.max(1, ...(data?.attack_dirs ?? []).map((d) => d.count));
  const maxTimeline = Math.max(1, ...(data?.timeline ?? []).map((p) => p.total));

  return (
    <div className="space-y-4">
      <PageHeader
        title="应急响应"
        description="攻击大屏：实时记录每个 IP 的攻击方向与攻击定位，突发情况一键处置。"
        badges={
          <>
            <Badge variant={streamOk ? "default" : "secondary"} className="gap-1">
              <span
                className={cn(
                  "inline-block size-1.5 rounded-full",
                  streamOk ? "bg-success motion-safe:animate-pulse" : "bg-muted-foreground",
                )}
              />
              {streamOk ? "实时流已连接" : "实时流重连中"}
            </Badge>
            {coverage?.traffic_enabled ? (
              <Badge variant="outline" className="gap-1">
                <ActivityIcon className="size-3" />
                流量录制开启
              </Badge>
            ) : (
              <Badge variant="outline" className="gap-1 text-warning">
                <AlertTriangleIcon className="size-3" />
                流量录制关闭
              </Badge>
            )}
          </>
        }
        actions={
          <Button variant="outline" size="sm" onClick={() => setTick((x) => x + 1)} disabled={loading}>
            <RefreshCwIcon className={cn("size-4", loading && "animate-spin")} />
            刷新
          </Button>
        }
        stats={
          <>
            <span>
              最近更新 <strong>{data ? fmtTS(data.generated_at) : "—"}</strong>
            </span>
            {coverage?.hint && <span className="text-warning">{coverage.hint}</span>}
          </>
        }
      />

      {error && (
        <Card className="border-destructive/40">
          <CardContent className="flex items-center gap-2 py-4 text-destructive text-sm">
            <AlertTriangleIcon className="size-4" />
            快照加载失败：{error}
            <Button variant="outline" size="sm" className="ml-auto" onClick={() => setTick((x) => x + 1)}>
              重试
            </Button>
          </CardContent>
        </Card>
      )}

      {/* KPI */}
      <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6">
        <KpiCard label="攻击事件" value={summary?.events ?? 0} icon={ZapIcon} tone="danger" sub={`近 30 分钟 ${data?.timeline?.reduce((s, p) => s + p.total, 0) ?? 0}`} />
        <KpiCard label="攻击源 IP" value={summary?.sources ?? 0} icon={UsersIcon} tone="warn" sub="按源地址聚合" />
        <KpiCard label="被攻击目标" value={summary?.targets ?? 0} icon={TargetIcon} tone="info" sub={`受控 ${coverage?.tracked_ips ?? 0} · 未受控 ${coverage?.untracked_ips ?? 0}`} />
        <KpiCard label="需应急目标" value={summary?.escalated ?? 0} icon={SirenIcon} tone="danger" sub="活跃且高危/严重" />
        <KpiCard label="攻击定位依据" value={summary?.findings ?? 0} icon={CrosshairIcon} tone="primary" sub="关联漏洞条目" />
        <KpiCard label="活跃任务" value={summary?.active_tasks ?? 0} icon={TimerIcon} tone="ok" sub="运行/暂停中" />
      </div>

      <Tabs defaultValue="overview" className="space-y-4">
        <TabsList>
          <TabsTrigger value="overview">攻击态势</TabsTrigger>
          <TabsTrigger value="sources">攻击源 IP</TabsTrigger>
          <TabsTrigger value="events">实时事件</TabsTrigger>
          <TabsTrigger value="findings">攻击定位依据</TabsTrigger>
        </TabsList>

        {/* ── 攻击态势 ── */}
        <TabsContent value="overview" className="space-y-4">
          <div className="grid gap-4 lg:grid-cols-3">
            {/* 目标卡片 */}
            <Card className="lg:col-span-2">
              <CardHeader className="pb-2">
                <CardTitle className="flex items-center gap-2 text-sm">
                  <TargetIcon className="size-4 text-primary" />
                  被攻击目标
                  <span className="text-muted-foreground text-xs font-normal">按事件数排序</span>
                </CardTitle>
              </CardHeader>
              <CardContent className="p-0">
                {(data?.targets ?? []).length === 0 ? (
                  <div className="p-8 text-center text-muted-foreground text-sm">
                    {coverage?.traffic_enabled
                      ? "暂无攻击事件。流量录制已开启，代理流量会被实时归类到此处。"
                      : "暂无攻击事件。开启「系统配置 → 流量捕获」后，流量将实时进入大屏。"}
                  </div>
                ) : (
                  <ScrollArea className="max-h-[420px]">
                    <div className="space-y-2 p-3">
                      {(data?.targets ?? []).map((t) => (
                        <TargetCard
                          key={t.target}
                          t={t}
                          busy={busy}
                          onBlock={(ip) => act(`block:${ip}`, () => api.emergencyAction("block_source", { source: ip }))}
                          onNote={(ip, note) => act(`note:${ip}`, () => api.emergencyNote(ip, note, "note"))}
                        />
                      ))}
                    </div>
                  </ScrollArea>
                )}
              </CardContent>
            </Card>

            {/* 右侧：方向分布 + 时间线 */}
            <div className="space-y-4">
              <Card>
                <CardHeader className="pb-2">
                  <CardTitle className="flex items-center gap-2 text-sm">
                    <RadarIcon className="size-4 text-primary" />
                    攻击方向分布
                  </CardTitle>
                </CardHeader>
                <CardContent className="space-y-2.5">
                  {(data?.attack_dirs ?? []).length === 0 ? (
                    <div className="text-muted-foreground text-xs">暂无数据</div>
                  ) : (
                    (data?.attack_dirs ?? []).map((d) => {
                      const m = dirMeta(d.key);
                      const Icon = m.icon;
                      return (
                        <div key={d.key} className="space-y-1">
                          <div className="flex items-center justify-between text-xs">
                            <span className="flex items-center gap-1.5">
                              <Icon className={cn("size-3.5", m.cls)} />
                              {d.label}
                            </span>
                            <span className="text-muted-foreground tabular-nums">{d.count}</span>
                          </div>
                          <Progress value={(d.count / maxDir) * 100} className="h-1.5" />
                        </div>
                      );
                    })
                  )}
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-2">
                  <CardTitle className="flex items-center gap-2 text-sm">
                    <ActivityIcon className="size-4 text-primary" />
                    近 30 分钟攻击节奏
                  </CardTitle>
                </CardHeader>
                <CardContent>
                  {(data?.timeline ?? []).length === 0 ? (
                    <div className="text-muted-foreground text-xs">暂无数据</div>
                  ) : (
                    <div className="flex h-28 items-end gap-1">
                      {(data?.timeline ?? []).map((p) => (
                        <Tooltip key={p.ts}>
                          <TooltipTrigger asChild>
                            <div className="flex h-full flex-1 flex-col justify-end gap-0.5">
                              <div
                                className="rounded-sm bg-primary/70"
                                style={{ height: `${Math.max(4, (p.total / maxTimeline) * 100)}%` }}
                              />
                            </div>
                          </TooltipTrigger>
                          <TooltipContent>
                            <div className="text-xs">
                              {p.label} · 共 {p.total}（严重 {p.critical} / 高危 {p.high}）
                            </div>
                          </TooltipContent>
                        </Tooltip>
                      ))}
                    </div>
                  )}
                </CardContent>
              </Card>
            </div>
          </div>

          {/* 活跃任务处置 */}
          <Card>
            <CardHeader className="pb-2">
              <CardTitle className="flex items-center gap-2 text-sm">
                <TimerIcon className="size-4 text-primary" />
                活跃任务（突发时可暂停/恢复）
              </CardTitle>
              <CardDescription className="text-xs">
                任务正在对目标发起自动化攻击时，可在此一键暂停以止损，恢复后继续。
              </CardDescription>
            </CardHeader>
            <CardContent className="p-0">
              {(data?.tasks ?? []).length === 0 ? (
                <div className="p-6 text-center text-muted-foreground text-sm">当前没有运行中或暂停中的任务</div>
              ) : (
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>任务</TableHead>
                      <TableHead>状态</TableHead>
                      <TableHead className="text-right">操作</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {(data?.tasks ?? []).map((t) => (
                      <TableRow key={t.id}>
                        <TableCell className="font-medium">
                          <span className="font-mono text-muted-foreground text-xs">#{t.id}</span> {t.name || "未命名任务"}
                        </TableCell>
                        <TableCell>
                          <StatusBadge domain="task" value={t.status} dot pulse={t.status === "running"} />
                        </TableCell>
                        <TableCell className="text-right">
                          {t.status === "running" ? (
                            <Button
                              size="sm"
                              variant="outline"
                              disabled={busy === `pause:${t.id}`}
                              onClick={() =>
                                act(`pause:${t.id}`, () => api.emergencyAction("pause_task", { task_id: t.id }))
                              }
                            >
                              <PauseIcon className="size-3.5" />
                              暂停
                            </Button>
                          ) : (
                            <Button
                              size="sm"
                              variant="outline"
                              disabled={busy === `resume:${t.id}`}
                              onClick={() =>
                                act(`resume:${t.id}`, () => api.emergencyAction("resume_task", { task_id: t.id }))
                              }
                            >
                              <PlayIcon className="size-3.5" />
                              恢复
                            </Button>
                          )}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              )}
            </CardContent>
          </Card>
        </TabsContent>

        {/* ── 攻击源 IP ── */}
        <TabsContent value="sources">
          <Card>
            <CardHeader className="pb-2">
              <CardTitle className="flex items-center gap-2 text-sm">
                <UsersIcon className="size-4 text-primary" />
                攻击源画像
                <span className="text-muted-foreground text-xs font-normal">按事件数排序 · 可标记封禁</span>
              </CardTitle>
            </CardHeader>
            <CardContent className="p-0">
              {(data?.sources ?? []).length === 0 ? (
                <div className="p-8 text-center text-muted-foreground text-sm">暂无攻击源</div>
              ) : (
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>源 IP</TableHead>
                      <TableHead>事件</TableHead>
                      <TableHead>最高严重度</TableHead>
                      <TableHead>攻击方向</TableHead>
                      <TableHead>攻击定位</TableHead>
                      <TableHead>目标</TableHead>
                      <TableHead>最近</TableHead>
                      <TableHead className="text-right">处置</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {(data?.sources ?? []).map((s) => (
                      <TableRow key={s.ip}>
                        <TableCell className="font-mono text-xs">
                          <span className="inline-flex items-center gap-1.5">
                            <SevDot sev={s.max_severity} />
                            {s.ip}
                            {s.blocked && (
                              <Badge variant="destructive" className="gap-0.5 px-1 py-0 text-[10px]">
                                <BanIcon className="size-2.5" />
                                已封禁
                              </Badge>
                            )}
                          </span>
                        </TableCell>
                        <TableCell className="tabular-nums">{s.event_count}</TableCell>
                        <TableCell>
                          <SeverityBadge value={s.max_severity} />
                        </TableCell>
                        <TableCell>
                          <div className="flex flex-wrap gap-1">
                            {Object.entries(s.directions).map(([d, n]) => (
                              <DirBadge key={d} dir={d} count={n} />
                            ))}
                          </div>
                        </TableCell>
                        <TableCell>
                          <div className="flex flex-wrap gap-1">
                            {Object.entries(s.techniques)
                              .slice(0, 4)
                              .map(([tech, n]) => (
                                <span key={tech} className="rounded bg-muted px-1.5 py-0.5 text-[11px]">
                                  {tech} ×{n}
                                </span>
                              ))}
                          </div>
                        </TableCell>
                        <TableCell className="max-w-[220px] truncate font-mono text-xs">
                          {s.targets.join(", ") || "—"}
                        </TableCell>
                        <TableCell className="text-muted-foreground text-xs whitespace-nowrap">
                          {fmtRel(s.last_ts)}
                        </TableCell>
                        <TableCell className="text-right">
                          {s.blocked ? (
                            <span className="text-muted-foreground text-xs">已封禁</span>
                          ) : (
                            <Button
                              size="sm"
                              variant="outline"
                              disabled={busy === `block:${s.ip}`}
                              onClick={() =>
                                act(`block:${s.ip}`, () => api.emergencyAction("block_source", { source: s.ip }))
                              }
                            >
                              <BanIcon className="size-3.5" />
                              标记封禁
                            </Button>
                          )}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              )}
            </CardContent>
          </Card>
        </TabsContent>

        {/* ── 实时事件 ── */}
        <TabsContent value="events">
          <Card>
            <CardHeader className="pb-2">
              <CardTitle className="flex items-center gap-2 text-sm">
                <ZapIcon className="size-4 text-primary" />
                实时攻击事件
                <span className="text-muted-foreground text-xs font-normal">
                  SSE 推送 + 快照回放 · 共 {recent.length} 条
                </span>
              </CardTitle>
            </CardHeader>
            <CardContent className="p-0" ref={liveRef}>
              {recent.length === 0 ? (
                <div className="p-8 text-center text-muted-foreground text-sm">暂无事件</div>
              ) : (
                <ScrollArea className="max-h-[560px]">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>时间</TableHead>
                        <TableHead>源 IP</TableHead>
                        <TableHead>目标</TableHead>
                        <TableHead>方向</TableHead>
                        <TableHead>攻击定位</TableHead>
                        <TableHead>请求</TableHead>
                        <TableHead>严重度</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {recent.map((e) => (
                        <TableRow key={e.id}>
                          <TableCell className="font-mono text-muted-foreground text-xs whitespace-nowrap">
                            {fmtTS(e.ts)}
                          </TableCell>
                          <TableCell className="font-mono text-xs">{e.source_ip || "—"}</TableCell>
                          <TableCell className="max-w-[200px] truncate font-mono text-xs">{e.target}</TableCell>
                          <TableCell>
                            <DirBadge dir={e.direction} />
                          </TableCell>
                          <TableCell className="text-xs">{e.tech}</TableCell>
                          <TableCell className="max-w-[220px] truncate font-mono text-xs">
                            <span className="text-muted-foreground">{e.method}</span> {e.path}
                            <span className="text-muted-foreground"> → {e.status}</span>
                          </TableCell>
                          <TableCell>
                            <SeverityBadge value={e.severity} />
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                </ScrollArea>
              )}
            </CardContent>
          </Card>
        </TabsContent>

        {/* ── 攻击定位依据 ── */}
        <TabsContent value="findings">
          <Card>
            <CardHeader className="pb-2">
              <CardTitle className="flex items-center gap-2 text-sm">
                <CrosshairIcon className="size-4 text-primary" />
                攻击定位依据（漏洞条目）
                <span className="text-muted-foreground text-xs font-normal">共 {data?.findings?.length ?? 0} 条</span>
              </CardTitle>
            </CardHeader>
            <CardContent className="p-0">
              {(data?.findings ?? []).length === 0 ? (
                <div className="p-8 text-center text-muted-foreground text-sm">暂无漏洞条目</div>
              ) : (
                <ScrollArea className="max-h-[560px]">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>漏洞</TableHead>
                        <TableHead>严重度</TableHead>
                        <TableHead>类型</TableHead>
                        <TableHead>状态</TableHead>
                        <TableHead>任务</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {(data?.findings ?? []).map((f) => (
                        <TableRow key={f.id}>
                          <TableCell className="max-w-[360px] truncate text-sm">{f.name}</TableCell>
                          <TableCell>
                            <SeverityBadge value={f.severity} />
                          </TableCell>
                          <TableCell className="text-muted-foreground text-xs">{f.vulnclass}</TableCell>
                          <TableCell>
                            <StatusBadge domain="finding" value={f.status} />
                          </TableCell>
                          <TableCell className="font-mono text-muted-foreground text-xs">
                            {f.task_id ? `#${f.task_id}` : "—"}
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                </ScrollArea>
              )}
            </CardContent>
          </Card>
        </TabsContent>
      </Tabs>
    </div>
  );
}

// ── 目标卡片 ─────────────────────────────────────────────────────────────────

function TargetCard({
  t,
  busy,
  onBlock,
  onNote,
}: {
  t: AttackTarget;
  busy: string;
  onBlock: (ip: string) => void;
  onNote: (ip: string, note: string) => void;
}) {
  const statusTone =
    t.status === "active"
      ? "border-destructive/50 bg-destructive/5"
      : t.status === "cooling"
        ? "border-warning/40"
        : "border-border";
  return (
    <div className={cn("rounded-lg border p-3 transition-colors", statusTone)}>
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-mono font-semibold text-sm">{t.target}</span>
        {t.untracked && (
          <Badge variant="outline" className="gap-1 text-warning text-[10px]">
            <AlertTriangleIcon className="size-2.5" />
            未受控资产
          </Badge>
        )}
        {t.escalated && (
          <Badge variant="destructive" className="gap-1 text-[10px]">
            <SirenIcon className="size-2.5" />
            需应急
          </Badge>
        )}
        <span className="ml-auto text-muted-foreground text-xs whitespace-nowrap">{fmtRel(t.last_ts)}</span>
      </div>

      <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
        <span>
          事件 <strong className="text-foreground tabular-nums">{t.event_count}</strong>
        </span>
        <span>
          源 IP <strong className="text-foreground tabular-nums">{t.source_count}</strong>
        </span>
        <span className="flex items-center gap-1">
          最高 <SeverityBadge value={t.max_severity} />
        </span>
        {t.findings > 0 && (
          <span>
            漏洞 <strong className="text-foreground tabular-nums">{t.findings}</strong>
          </span>
        )}
        <span>
          状态 <span className="text-foreground">{t.status === "active" ? "活跃" : t.status === "cooling" ? "冷却" : "平静"}</span>
        </span>
      </div>

      <div className="mt-2 flex flex-wrap gap-1">
        {Object.entries(t.directions).map(([d, n]) => (
          <DirBadge key={d} dir={d} count={n} />
        ))}
      </div>

      {t.sources.length > 0 && (
        <div className="mt-2 flex flex-wrap items-center gap-1.5 border-t pt-2">
          <span className="text-muted-foreground text-[11px]">攻击源：</span>
          {t.sources.slice(0, 6).map((s) => (
            <span key={s.ip} className="inline-flex items-center gap-1 rounded bg-muted px-1.5 py-0.5 font-mono text-[11px]">
              {s.ip}
              <span className="text-muted-foreground">×{s.event_count}</span>
              {s.blocked ? (
                <BanIcon className="size-3 text-destructive" />
              ) : (
                <button
                  type="button"
                  className="text-muted-foreground hover:text-destructive"
                  title="标记封禁"
                  disabled={busy === `block:${s.ip}`}
                  onClick={() => onBlock(s.ip)}
                >
                  <BanIcon className="size-3" />
                </button>
              )}
            </span>
          ))}
          {t.sources.length > 6 && (
            <span className="text-muted-foreground text-[11px]">+{t.sources.length - 6}</span>
          )}
        </div>
      )}
    </div>
  );
}
