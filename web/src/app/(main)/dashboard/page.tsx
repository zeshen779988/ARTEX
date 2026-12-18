"use client";

import * as React from "react";

import dynamic from "next/dynamic";
import Link from "next/link";

import {
  ActivityIcon,
  ArrowUpRightIcon,
  BotIcon,
  BugIcon,
  ClockIcon,
  CrownIcon,
  FileDigitIcon,
  type LucideIcon,
  MessageSquareIcon,
  NetworkIcon,
  PlugZapIcon,
  RefreshCwIcon,
  ShieldAlertIcon,
  ShieldCheckIcon,
  TargetIcon,
  ZapIcon,
} from "lucide-react";

import { AgentLogo } from "@/components/brand-logo";
import { PageHeader } from "@/components/page-header";
import { SectionEmpty } from "@/components/section-empty";
import { SeverityBadge } from "@/components/severity-badge";
import { StatCard } from "@/components/stat-card";
import { StatusBadge } from "@/components/status-badge";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import type { ChartConfig } from "@/components/ui/chart";
import { Progress } from "@/components/ui/progress";
import { api } from "@/lib/api";
import type {
  ActiveFindingRetest,
  Activity,
  Agent,
  AutoAllowState,
  ConvTokenSummary,
  Finding,
  FindingStats,
  InterceptPending,
  LLMPoolStatus,
  LLMProfile,
  MCPServer,
  MissingSkill,
  RevEngAgent,
  ReverseSession,
  Settings,
  ShellSession,
  SkillItem,
  Stats,
  Task,
  Tool,
  TrafficExchange,
  TrafficHost,
  UsageStats,
} from "@/lib/types";
import { cn } from "@/lib/utils";

// ── 常量 ─────────────────────────────────────────────────────────────────────

// 图表取色走 chart token（ChartStyle 编译为容器内 --color-*,recharts 运行时解析）:
// 输出=chart-1 青(品牌主系列),输入=chart-2 紫(对照),缓存读=chart-3 绿(赚到)。
const dailyTrendConfig = {
  input: { label: "输入", color: "var(--chart-2)" },
  output: { label: "输出", color: "var(--chart-1)" },
  cacheRead: { label: "缓存读", color: "var(--chart-3)" },
} satisfies ChartConfig;

// recharts stays out of the dashboard's eager chunks: the chart loads when the
// usage panel first has data to draw.
const TokenBarChart = dynamic(() => import("./_components/token-bar-chart").then((m) => m.TokenBarChart), {
  ssr: false,
  loading: () => <PanelSkeleton rows={5} className="min-h-[180px] py-6" />,
});

const SEVERITIES = [
  { key: "critical", label: "严重", dot: "bg-severity-critical", text: "text-severity-critical" },
  { key: "high", label: "高危", dot: "bg-severity-high", text: "text-severity-high" },
  { key: "medium", label: "中危", dot: "bg-severity-medium", text: "text-severity-medium" },
  { key: "low", label: "低危", dot: "bg-severity-low", text: "text-severity-low" },
] as const;

const ASSET_TYPE_LABELS: Record<string, string> = {
  root_domain: "根域名",
  ip: "IP",
  subdomain: "子域名",
  app: "应用",
  service: "服务",
  endpoint: "端点",
};

// 资产分布条形按 chart-1..5 循环取色(>5 类回绕;语义见 chartPalette:青=主系列…)。
const ASSET_BAR_COLORS = [
  "bg-(--chart-1)",
  "bg-(--chart-2)",
  "bg-(--chart-3)",
  "bg-(--chart-4)",
  "bg-(--chart-5)",
] as const;

// ── 工具函数 ─────────────────────────────────────────────────────────────────

function fmtRel(ts?: string | number): string {
  if (!ts) return "—";
  const ms = Date.now() - (typeof ts === "number" ? ts * 1000 : Date.parse(ts as string));
  if (!Number.isFinite(ms) || ms < 0) return "刚刚";
  const s = Math.floor(ms / 1000);
  if (s < 60) return `${s}s 前`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m 前`;
  const h = Math.floor(m / 60);
  if (h < 24) return `${h}h 前`;
  return `${Math.floor(h / 24)}d 前`;
}

function fmtTokens(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1000) return `${(n / 1000).toFixed(1)}k`;
  return String(n);
}

function fmtCountdown(sec: number): string {
  const s = Math.max(0, Math.floor(sec));
  return `${String(Math.floor(s / 60)).padStart(2, "0")}:${String(s % 60).padStart(2, "0")}`;
}

// token 口径:Anthropic 的 input 不含缓存读(相加才是总输入),OpenAI 的 input 已含缓存。
// input >= cacheRead 视为含缓存口径,未命中 = input - cacheRead;否则视为分离口径,未命中 = input。
// 这样任何 provider 下都不会出现负数输入或 >100% 的缓存命中率。
function tokenTotals(v: { input: number; output: number; cacheRead: number }): {
  uncached: number;
  totalInput: number;
  total: number;
  hitPct: number;
} {
  const cachedIncluded = v.input >= v.cacheRead;
  const uncached = cachedIncluded ? v.input - v.cacheRead : v.input;
  const totalInput = uncached + v.cacheRead;
  return {
    uncached,
    totalInput,
    total: totalInput + v.output,
    hitPct: totalInput > 0 ? Math.round((v.cacheRead / totalInput) * 100) : 0,
  };
}

function statusColor(code: number): string {
  if (code < 300) return "text-success";
  if (code < 400) return "text-info";
  if (code < 500) return "text-warning";
  return "text-destructive";
}

function statusBg(code: number): string {
  if (code < 300) return "bg-success";
  if (code < 400) return "bg-info";
  if (code < 500) return "bg-warning";
  return "bg-destructive";
}

function workerBg(w: string): string {
  // planner 的 violet 字面量是文档化特许例外(见 src/lib/status.ts 头部)。
  if (w === "planner") return "bg-violet-500/10 text-violet-400 border-violet-500/20";
  if (w === "mainagent") return "bg-primary/10 text-primary border-primary/20";
  return "bg-info/10 text-info border-info/20";
}

const ACTIVITY_KIND_LABELS: Record<string, string> = {
  thinking: "思考",
  tool_use: "工具调用",
  tool_result: "工具结果",
  text: "文本",
  result: "结论",
  usage: "用量",
};

function activityKindLabel(kind: string): string {
  return ACTIVITY_KIND_LABELS[kind] ?? kind;
}

function settled<T>(r: PromiseSettledResult<T>): T | undefined {
  return r.status === "fulfilled" ? r.value : undefined;
}

// ── 轮询 hook:隐藏页面暂停,恢复可见立即补一次,手动刷新可触发 ───────────────

type DashboardRefresher = () => Promise<void>;
interface RefresherSet {
  current: Set<DashboardRefresher>;
}

// withTimeout 给轮询层加整体超时:任一接口挂死时也能释放 busy,下个周期继续刷新。
function withTimeout(p: Promise<void>, ms: number): Promise<void> {
  return new Promise<void>((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error("poll timeout")), ms);
    p.then(
      () => {
        clearTimeout(timer);
        resolve();
      },
      (err: unknown) => {
        clearTimeout(timer);
        reject(err);
      },
    );
  });
}

function useDashboardPoll(refreshers: RefresherSet, load: DashboardRefresher, intervalMs: number) {
  React.useEffect(() => {
    let alive = true;
    let busy = false;
    const run = async () => {
      if (!alive || busy || document.hidden) return;
      busy = true;
      try {
        await withTimeout(load(), 20000);
      } catch {
        // 单层失败/超时保留旧数据,下个周期重试
      } finally {
        busy = false;
      }
    };
    refreshers.current.add(run);
    void run();
    const timer = setInterval(() => void run(), intervalMs);
    const onVisible = () => {
      if (!document.hidden) void run();
    };
    document.addEventListener("visibilitychange", onVisible);
    return () => {
      alive = false;
      clearInterval(timer);
      document.removeEventListener("visibilitychange", onVisible);
      refreshers.current.delete(run);
    };
  }, [refreshers, load, intervalMs]);
}

// ── 小组件 ───────────────────────────────────────────────────────────────────

function LiveDot({ className }: { className?: string }) {
  return (
    <span
      className={cn(
        "inline-block size-1.5 shrink-0 animate-pulse rounded-full bg-info motion-reduce:animate-none",
        className,
      )}
    />
  );
}

type PillTone = "green" | "amber" | "red" | "blue" | "muted";

const PILL_TONES: Record<PillTone, string> = {
  green: "border-success/30 bg-success/10 text-success",
  amber: "border-warning/30 bg-warning/10 text-warning",
  red: "border-destructive/30 bg-destructive/10 text-destructive",
  blue: "border-info/30 bg-info/10 text-info",
  muted: "border-border bg-muted/30 text-muted-foreground",
};

function HealthPill({ tone, pulse, children }: { tone: PillTone; pulse?: boolean; children: React.ReactNode }) {
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1 whitespace-nowrap rounded-full border px-2 py-0.5 font-medium text-[10px] tabular-nums",
        PILL_TONES[tone],
      )}
    >
      {pulse && <span className="size-1.5 animate-pulse rounded-full bg-current motion-reduce:animate-none" />}
      {children}
    </span>
  );
}

function SectionTitle({
  icon: Icon,
  children,
  sub,
  href,
  hrefLabel,
}: {
  icon: React.ElementType;
  children: React.ReactNode;
  sub?: React.ReactNode;
  href?: string;
  hrefLabel?: string;
}) {
  return (
    <div className="mb-3 flex items-center justify-between gap-2">
      <div className="flex min-w-0 items-center gap-1.5 font-semibold text-xs">
        <Icon className="size-3.5 shrink-0 text-muted-foreground" />
        <span className="shrink-0">{children}</span>
        {sub && <span className="truncate font-normal text-[10px] text-muted-foreground">{sub}</span>}
      </div>
      {href && (
        <Link
          href={href}
          prefetch={false}
          className="flex shrink-0 items-center gap-0.5 text-[10px] text-muted-foreground hover:text-foreground"
        >
          {hrefLabel ?? "全部"} <ArrowUpRightIcon className="size-3" />
        </Link>
      )}
    </div>
  );
}

// 空态统一走共享 SectionEmpty(包 ui/empty),本页只传 icon/文案/CTA 与紧凑度 className。

// KPI 卡统一基于共享 StatCard(图标盅默认 bg-primary/10 text-primary,颜色留给状态);
// 本地壳只保留三块 dashboard 特有槽位:suffix(主数字旁小字)、extra(如严重度分布条)、booted 骨架。
function KpiCard({
  icon,
  label,
  value,
  suffix,
  sub,
  extra,
  href,
  ariaLabel,
  booted,
}: {
  icon: LucideIcon;
  label: string;
  value: React.ReactNode;
  suffix?: React.ReactNode;
  sub: React.ReactNode;
  extra?: React.ReactNode;
  href: string;
  ariaLabel: string;
  booted: boolean;
}) {
  const body = (
    <StatCard
      icon={icon}
      label={label}
      value={
        booted ? (
          <span className="flex items-baseline gap-1.5">
            {value}
            {suffix && <span className="font-normal text-muted-foreground text-xs">{suffix}</span>}
          </span>
        ) : (
          <span className="my-0.5 block h-7 w-16 animate-pulse rounded bg-muted" />
        )
      }
      sub={
        <>
          {sub}
          {extra}
        </>
      }
      className="h-full transition-colors hover:border-foreground/20"
    />
  );
  if (href.startsWith("/")) {
    return (
      <Link href={href} prefetch={false} aria-label={ariaLabel} className="block h-full">
        {body}
      </Link>
    );
  }
  return (
    <a href={href} aria-label={ariaLabel} className="block h-full">
      {body}
    </a>
  );
}

function KeyRow({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex items-center justify-between gap-2 rounded-lg border bg-muted/20 px-3 py-2">
      <span className="shrink-0 text-[10px] text-muted-foreground">{label}</span>
      <span className="min-w-0 text-right text-[10px] tabular-nums">{children}</span>
    </div>
  );
}

// PanelSkeleton 首屏占位:首次轮询返回前不闪"暂无数据"空态。
function PanelSkeleton({ rows = 4, className }: { rows?: number; className?: string }) {
  const widths = ["92%", "78%", "86%", "64%", "74%"];
  return (
    <div className={cn("flex flex-col gap-2.5", className)} aria-hidden>
      {widths.slice(0, rows).map((w) => (
        <div key={w} className="h-3.5 animate-pulse rounded bg-muted" style={{ width: w }} />
      ))}
    </div>
  );
}

function AgentHealth({ agent }: { agent: RevEngAgent }) {
  let dot = "bg-muted-foreground/40";
  let state = "未检测";
  if (!agent.enabled) {
    dot = "bg-muted-foreground/30";
    state = "已停用";
  } else if (agent.last_check_at) {
    dot = agent.last_check_ok ? "bg-success" : "bg-destructive";
    state = agent.last_check_ok ? "连接正常" : "连接失败或未登录";
  }
  return (
    <span className="inline-flex items-center gap-1" title={`${agent.name}:${state}`}>
      <AgentLogo agentKey={agent.key} className="size-4" />
      <span className="hidden max-w-20 truncate text-[10px] text-muted-foreground xl:inline">{agent.name}</span>
      <span className={cn("size-1.5 rounded-full", dot)} />
      {agent.is_primary && <CrownIcon className="size-3 text-warning" />}
    </span>
  );
}

// ── 页面 ─────────────────────────────────────────────────────────────────────

export default function DashboardPage() {
  // fast (5s)
  const [stats, setStats] = React.useState<Stats | null>(null);
  const [pending, setPending] = React.useState<InterceptPending[]>([]);
  const [activity, setActivity] = React.useState<Activity[]>([]);
  const [findingStats, setFindingStats] = React.useState<FindingStats | null>(null);
  const [recentFindings, setRecentFindings] = React.useState<Finding[]>([]);
  const [shells, setShells] = React.useState<ShellSession[]>([]);
  const [autoAllow, setAutoAllow] = React.useState<AutoAllowState | null>(null);
  const [retests, setRetests] = React.useState<ActiveFindingRetest[]>([]);
  const [llmPool, setLlmPool] = React.useState<LLMPoolStatus | null>(null);
  const [squadRunning, setSquadRunning] = React.useState(false);
  // tasks (5s, 独立签名比对)
  const [tasks, setTasks] = React.useState<Task[]>([]);
  // medium (15s)
  const [traffic, setTraffic] = React.useState<TrafficExchange[]>([]);
  const [trafficCount, setTrafficCount] = React.useState(0);
  const [trafficHosts, setTrafficHosts] = React.useState<TrafficHost[]>([]);
  const [trafficEnabled, setTrafficEnabled] = React.useState(false);
  const [cveCounts, setCveCounts] = React.useState({ total: 0, mirror: 0, critical: 0, high: 0, medium: 0, low: 0 });
  const [revAgents, setRevAgents] = React.useState<RevEngAgent[]>([]);
  const [reverseSessions, setReverseSessions] = React.useState<ReverseSession[]>([]);
  // slow (60s)
  const [settings, setSettings] = React.useState<Settings | null>(null);
  const [agents, setAgents] = React.useState<Agent[]>([]);
  const [mcpServers, setMcpServers] = React.useState<MCPServer[]>([]);
  const [skills, setSkills] = React.useState<SkillItem[]>([]);
  const [tools, setTools] = React.useState<Tool[]>([]);
  const [llmProfiles, setLlmProfiles] = React.useState<LLMProfile[]>([]);
  const [usageStats, setUsageStats] = React.useState<UsageStats | null>(null);
  const [convTokens, setConvTokens] = React.useState<ConvTokenSummary[]>([]);
  const [missingSkills, setMissingSkills] = React.useState<MissingSkill[]>([]);
  const [assetCounts, setAssetCounts] = React.useState<Record<string, number>>({});
  // token 面板状态(loadSlow 依赖 tokenDays,须先于其声明)
  const [tokenVersion, setTokenVersion] = React.useState<"old" | "new">("new");
  const [tokenTab, setTokenTab] = React.useState<number | null | "all">("all");
  const [tokenDays, setTokenDays] = React.useState<7 | 30 | 90 | 180 | 365>(30);
  const autoFallbackDone = React.useRef(false);
  // meta
  const [booted, setBooted] = React.useState(false);
  const [mediumReady, setMediumReady] = React.useState(false);
  const [slowReady, setSlowReady] = React.useState(false);
  const [updatedAt, setUpdatedAt] = React.useState(0);
  const [nowMs, setNowMs] = React.useState(() => Date.now());

  React.useEffect(() => {
    const t = setInterval(() => setNowMs(Date.now()), 1000);
    return () => clearInterval(t);
  }, []);

  const refreshers = React.useRef<Set<DashboardRefresher>>(new Set());
  const tasksSignature = React.useRef("");

  const loadTasks = React.useCallback(async () => {
    const tr = await api.tasks();
    const signature = JSON.stringify(tr.tasks);
    if (signature !== tasksSignature.current) {
      tasksSignature.current = signature;
      setTasks(tr.tasks);
    }
  }, []);

  const loadFast = React.useCallback(async () => {
    const results = await Promise.allSettled([
      api.stats(),
      api.interceptPending(),
      api.activity(undefined, { limit: 30 }),
      api.findingStats(),
      // 只取已确认发现:待确认的在行动焦点里单独提示,避免"最新发现"混入未确认漏洞。
      api.findingsPage({ page: 1, pageSize: 6, sort: "time", status: "confirmed" }),
      api.shellSessions(),
      api.getAutoAllow(),
      api.activeFindingRetests(),
      api.llmPool(),
      api.squadStatus(),
    ]);
    const [statsR, pendingR, activityR, fstatsR, fpageR, shellsR, autoR, retestR, poolR, squadR] = results;
    const statsV = settled(statsR);
    if (statsV) setStats(statsV);
    const pendingV = settled(pendingR);
    if (pendingV) setPending(pendingV);
    const activityV = settled(activityR);
    if (activityV) setActivity(activityV.items ?? []);
    const fstatsV = settled(fstatsR);
    if (fstatsV) setFindingStats(fstatsV);
    const fpageV = settled(fpageR);
    if (fpageV) setRecentFindings(fpageV.items ?? []);
    const shellsV = settled(shellsR);
    if (shellsV) setShells(shellsV);
    const autoV = settled(autoR);
    if (autoV) setAutoAllow(autoV);
    const retestV = settled(retestR);
    if (retestV) setRetests(retestV);
    const poolV = settled(poolR);
    if (poolV) setLlmPool(poolV);
    const squadV = settled(squadR);
    if (squadV) setSquadRunning(squadV.running);
    // 全部失败时不要谎报"刚更新";保留上次更新时间,首屏也保持骨架。
    if (results.some((r) => r.status === "fulfilled")) {
      setBooted(true);
      setUpdatedAt(Date.now());
    }
  }, []);

  const loadMedium = React.useCallback(async () => {
    const results = await Promise.allSettled([
      api.traffic(0, 50),
      api.trafficHosts(),
      api.cveList({ size: 1 }),
      api.cveList({ severity: "CRITICAL", size: 1 }),
      api.cveList({ severity: "HIGH", size: 1 }),
      api.cveList({ severity: "MEDIUM", size: 1 }),
      api.cveList({ severity: "LOW", size: 1 }),
      api.revengAgents(),
      api.reverseSessions(),
    ]);
    const [trafR, hostsR, cveAllR, cveCritR, cveHighR, cveMedR, cveLowR, revR, rsR] = results;
    const trafV = settled(trafR);
    if (trafV) {
      setTraffic(trafV.exchanges ?? []);
      setTrafficCount(trafV.count ?? trafV.exchanges?.length ?? 0);
      setTrafficEnabled(Boolean(trafV.enabled));
    }
    const hostsV = settled(hostsR);
    if (hostsV) setTrafficHosts(hostsV.hosts ?? []);
    const allV = settled(cveAllR);
    if (allV) {
      setCveCounts({
        total: allV.total,
        mirror: allV.mirror_total,
        critical: settled(cveCritR)?.total ?? 0,
        high: settled(cveHighR)?.total ?? 0,
        medium: settled(cveMedR)?.total ?? 0,
        low: settled(cveLowR)?.total ?? 0,
      });
    }
    const revV = settled(revR);
    if (revV) setRevAgents(revV);
    const rsV = settled(rsR);
    if (rsV) setReverseSessions(rsV);
    if (results.some((r) => r.status === "fulfilled")) setMediumReady(true);
  }, []);

  const loadSlow = React.useCallback(async () => {
    const results = await Promise.allSettled([
      api.settings(),
      api.agents(),
      api.mcpServers(),
      api.skills(),
      api.tools(),
      api.llmProfiles(),
      api.usageStats(tokenDays),
      api.conversationTokens(),
      api.missingSkills(200),
      api.assetCounts(),
    ]);
    const [settingsR, agentsR, mcpR, skillsR, toolsR, profilesR, usageR, convR, missingR, assetsR] = results;
    const settingsV = settled(settingsR);
    if (settingsV) setSettings(settingsV);
    const agentsV = settled(agentsR);
    if (agentsV) setAgents(agentsV);
    const mcpV = settled(mcpR);
    if (mcpV) setMcpServers(mcpV);
    const skillsV = settled(skillsR);
    if (skillsV) setSkills(skillsV);
    const toolsV = settled(toolsR);
    if (toolsV) setTools(toolsV);
    const profilesV = settled(profilesR);
    if (profilesV) setLlmProfiles(profilesV);
    const usageV = settled(usageR);
    if (usageV) setUsageStats(usageV);
    const convV = settled(convR);
    if (convV) setConvTokens(convV);
    const missingV = settled(missingR);
    if (missingV) setMissingSkills(missingV);
    const assetsV = settled(assetsR);
    if (assetsV) setAssetCounts(assetsV ?? {});
    if (results.some((r) => r.status === "fulfilled")) setSlowReady(true);
  }, [tokenDays]);

  useDashboardPoll(refreshers, loadTasks, 5000);
  useDashboardPoll(refreshers, loadFast, 5000);
  useDashboardPoll(refreshers, loadMedium, 15000);
  useDashboardPoll(refreshers, loadSlow, 60000);

  const refreshAll = React.useCallback(() => {
    for (const fn of refreshers.current) void fn();
  }, []);

  // ── token 面板状态(已在上方随 slow 状态声明) ────────────────────────────

  const activeProfile = llmProfiles.find((p) => p.is_default);
  const defaultProfileId = activeProfile ? Number(activeProfile.id) : null;
  const enabledTools = tools.filter((t) => t.enabled);

  const profileIdByName = React.useMemo(() => {
    const m = new Map<string, number>();
    for (const p of llmProfiles) m.set(p.name, Number(p.id));
    return m;
  }, [llmProfiles]);

  type Bucket = { input: number; output: number; cacheRead: number; cacheWrite: number; taskCount: number };

  const tokenByProfileOld = React.useMemo<Map<number | null, Bucket>>(() => {
    const m = new Map<number | null, Bucket>();
    const fold = (key: number | null, inp: number, out: number, cr: number, cw: number, addTask: boolean) => {
      const prev = m.get(key) ?? { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, taskCount: 0 };
      m.set(key, {
        input: prev.input + inp,
        output: prev.output + out,
        cacheRead: prev.cacheRead + cr,
        cacheWrite: prev.cacheWrite + cw,
        taskCount: prev.taskCount + (addTask ? 1 : 0),
      });
    };
    for (const t of tasks) {
      fold(
        t.llm_profile_id ?? defaultProfileId,
        t.tokens?.input_tokens ?? 0,
        t.tokens?.output_tokens ?? 0,
        t.tokens?.cache_read_tokens ?? 0,
        t.tokens?.cache_write_tokens ?? 0,
        true,
      );
    }
    for (const c of convTokens) {
      fold(
        c.llm_profile_id ?? defaultProfileId,
        c.input_tokens,
        c.output_tokens,
        c.cache_read_tokens,
        c.cache_write_tokens,
        false,
      );
    }
    return m;
  }, [tasks, convTokens, defaultProfileId]);

  const tokenByProfileNew = React.useMemo<Map<number | null, Bucket>>(() => {
    const m = new Map<number | null, Bucket>();
    for (const p of usageStats?.by_profile ?? []) {
      // 未匹配到现有 profile(改名/删除/空名)的用量归入独立 -1 桶,不再静默并进默认配置。
      const name = (p.profile_name ?? "").trim();
      const key = name === "" ? defaultProfileId : (profileIdByName.get(name) ?? -1);
      const prev = m.get(key) ?? { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, taskCount: 0 };
      m.set(key, {
        input: prev.input + p.input_tokens,
        output: prev.output + p.output_tokens,
        cacheRead: prev.cacheRead + p.cache_read_tokens,
        cacheWrite: prev.cacheWrite + p.cache_write_tokens,
        taskCount: prev.taskCount + p.tasks,
      });
    }
    return m;
  }, [usageStats, profileIdByName, defaultProfileId]);

  const tokenByProfile = tokenVersion === "new" ? tokenByProfileNew : tokenByProfileOld;

  // 实时计量还没有数据(刚启用/老库)时自动回退到历史口径一次。
  React.useEffect(() => {
    if (tokenVersion !== "new" || !usageStats || autoFallbackDone.current) return;
    const newTotal = usageStats.by_profile.reduce((n, p) => n + p.input_tokens + p.output_tokens, 0);
    if (newTotal > 0) return;
    const oldTotal = tasks.reduce((n, t) => n + (t.tokens?.input_tokens ?? 0) + (t.tokens?.output_tokens ?? 0), 0);
    if (oldTotal > 0) {
      autoFallbackDone.current = true;
      setTokenVersion("old");
    }
  }, [tokenVersion, usageStats, tasks]);

  const displayedTokens = React.useMemo(() => {
    if (tokenTab === "all") {
      let input = 0;
      let output = 0;
      let cacheRead = 0;
      let cacheWrite = 0;
      let taskCount = 0;
      for (const v of tokenByProfile.values()) {
        input += v.input;
        output += v.output;
        cacheRead += v.cacheRead;
        cacheWrite += v.cacheWrite;
        taskCount += v.taskCount;
      }
      return { input, output, cacheRead, cacheWrite, taskCount };
    }
    const v = tokenByProfile.get(tokenTab as number | null);
    if (!v) return { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, taskCount: 0 };
    return {
      input: v.input,
      output: v.output,
      cacheRead: v.cacheRead,
      cacheWrite: v.cacheWrite,
      taskCount: v.taskCount,
    };
  }, [tokenTab, tokenByProfile]);

  const dailyTokenDataOld = React.useMemo(() => {
    const now = new Date();
    now.setDate(now.getDate() - tokenDays);
    const cutoff = now.toISOString().slice(0, 10);
    const m = new Map<string, { input: number; output: number; cacheRead: number }>();
    const fold = (date: string, inp: number, out: number, cr: number) => {
      if (date < cutoff) return;
      const prev = m.get(date) ?? { input: 0, output: 0, cacheRead: 0 };
      m.set(date, { input: prev.input + inp, output: prev.output + out, cacheRead: prev.cacheRead + cr });
    };
    for (const t of tasks) {
      if (tokenTab !== "all" && (t.llm_profile_id ?? defaultProfileId) !== tokenTab) continue;
      if (!t.created_at) continue;
      fold(
        t.created_at.slice(0, 10),
        t.tokens?.input_tokens ?? 0,
        t.tokens?.output_tokens ?? 0,
        t.tokens?.cache_read_tokens ?? 0,
      );
    }
    for (const c of convTokens) {
      if (tokenTab !== "all" && (c.llm_profile_id ?? defaultProfileId) !== tokenTab) continue;
      if (!c.created_at) continue;
      fold(c.created_at.slice(0, 10), c.input_tokens, c.output_tokens, c.cache_read_tokens);
    }
    return [...m.entries()].sort(([a], [b]) => a.localeCompare(b)).map(([date, v]) => ({ date: date.slice(5), ...v }));
  }, [tasks, convTokens, tokenDays, tokenTab, defaultProfileId]);

  const dailyTokenDataNew = React.useMemo(() => {
    const now = new Date();
    now.setDate(now.getDate() - tokenDays);
    const cutoff = now.toISOString().slice(0, 10);
    const m = new Map<string, { input: number; output: number; cacheRead: number }>();
    for (const d of usageStats?.daily ?? []) {
      if (!d.date) continue;
      if (d.date < cutoff) continue;
      const dayName = (d.profile_name ?? "").trim();
      const dayKey = dayName === "" ? defaultProfileId : (profileIdByName.get(dayName) ?? -1);
      if (tokenTab !== "all" && dayKey !== tokenTab) continue;
      const prev = m.get(d.date) ?? { input: 0, output: 0, cacheRead: 0 };
      m.set(d.date, {
        input: prev.input + d.input_tokens,
        output: prev.output + d.output_tokens,
        cacheRead: prev.cacheRead + d.cache_read_tokens,
      });
    }
    return [...m.entries()].sort(([a], [b]) => a.localeCompare(b)).map(([date, v]) => ({ date: date.slice(5), ...v }));
  }, [usageStats, tokenDays, tokenTab, profileIdByName, defaultProfileId]);

  const dailyTokenData = tokenVersion === "new" ? dailyTokenDataNew : dailyTokenDataOld;

  // 当前页签口径(面板用) 与 全量口径(顶部 KPI 固定用,不跟页签联动)。
  const tokenBreakdown = React.useMemo(() => tokenTotals(displayedTokens), [displayedTokens]);
  const tokenAll = React.useMemo(() => {
    let input = 0;
    let output = 0;
    let cacheRead = 0;
    for (const v of tokenByProfile.values()) {
      input += v.input;
      output += v.output;
      cacheRead += v.cacheRead;
    }
    return tokenTotals({ input, output, cacheRead });
  }, [tokenByProfile]);
  const tokenTotal = tokenBreakdown.total;
  const cacheHitPct = tokenBreakdown.hitPct;

  const topTokenProfile = React.useMemo(() => {
    let best: { name: string; total: number } | null = null;
    for (const [key, v] of tokenByProfile) {
      const total = tokenTotals(v).total;
      if (total <= 0) continue;
      let name = "未绑定";
      if (key === null) {
        name = "默认";
      } else if (key === -1) {
        name = "未知/已删除配置";
      } else {
        name = llmProfiles.find((p) => Number(p.id) === key)?.name ?? `#${key}`;
      }
      if (!best || total > best.total) best = { name, total };
    }
    return best;
  }, [tokenByProfile, llmProfiles]);

  // ── 派生数据 ──────────────────────────────────────────────────────────────

  const tasksByStatus = React.useMemo(() => {
    const m: Record<string, number> = {};
    for (const t of tasks) m[t.status] = (m[t.status] ?? 0) + 1;
    return m;
  }, [tasks]);

  const runningTasks = tasksByStatus.running ?? 0;

  const abnormalTasks = React.useMemo(
    () =>
      tasks.filter((t) => t.status === "failed" || t.status === "timeout" || t.stalled || t.engine_mode === "stalled"),
    [tasks],
  );

  const sortedTasks = React.useMemo(
    () =>
      [...tasks]
        .sort((a, b) => (b.last_activity_unix ?? b.created_unix ?? 0) - (a.last_activity_unix ?? a.created_unix ?? 0))
        .slice(0, 6),
    [tasks],
  );

  const sevCounts = React.useMemo(() => {
    if (findingStats) {
      return {
        critical: findingStats.critical,
        high: findingStats.high,
        medium: findingStats.medium,
        low: findingStats.low,
      };
    }
    const m = { critical: 0, high: 0, medium: 0, low: 0 };
    for (const f of recentFindings) {
      if (f.severity in m) m[f.severity as keyof typeof m]++;
    }
    return m;
  }, [findingStats, recentFindings]);

  const findingsTotal = findingStats?.total ?? recentFindings.length;
  const findingsPending = findingStats?.pending ?? 0;

  const sortedFindings = React.useMemo(
    () => [...recentFindings].sort((a, b) => Date.parse(b.ts) - Date.parse(a.ts)).slice(0, 6),
    [recentFindings],
  );

  const recentActivity = React.useMemo(
    () =>
      [...activity]
        .filter((a) => a.kind !== "usage")
        .sort((a, b) => b.seq - a.seq)
        .slice(0, 6),
    [activity],
  );

  const aliveShells = React.useMemo(() => shells.filter((s) => s.status === "alive"), [shells]);
  const latestShell = React.useMemo(() => {
    const list = [...shells].sort((a, b) => Date.parse(b.last_beat) - Date.parse(a.last_beat));
    return list[0] ?? null;
  }, [shells]);

  const totalAssets = React.useMemo(() => Object.values(assetCounts).reduce((a, b) => a + b, 0), [assetCounts]);

  const assetByType = React.useMemo(
    () =>
      Object.entries(assetCounts)
        .filter(([, n]) => n > 0)
        .sort(([, a], [, b]) => b - a)
        .slice(0, 8),
    [assetCounts],
  );

  const assetMax = assetByType[0]?.[1] ?? 1;

  const trafficByCodes = React.useMemo(() => {
    const m: Record<number, number> = {};
    for (const e of traffic) {
      const bucket = Math.floor(e.status / 100) * 100;
      m[bucket] = (m[bucket] ?? 0) + 1;
    }
    return Object.entries(m)
      .sort(([a], [b]) => Number(a) - Number(b))
      .map(([code, n]) => ({ code: Number(code), n }));
  }, [traffic]);

  const trafficMax = Math.max(...trafficByCodes.map((x) => x.n), 1);
  const recentTraffic = [...traffic].sort((a, b) => Date.parse(b.ts) - Date.parse(a.ts)).slice(0, 3);
  const topHosts = trafficHosts
    .slice(0, 3)
    .map((h) => h.host)
    .join(" · ");

  const reverseLatest = React.useMemo(() => {
    const list = [...reverseSessions].sort((a, b) => Date.parse(b.created_at) - Date.parse(a.created_at));
    return list[0] ?? null;
  }, [reverseSessions]);
  const revReady = revAgents.filter((a) => a.enabled && a.last_check_ok).length;
  const revPrimary = revAgents.find((a) => a.is_primary);

  // 熔断只在 LLM 轮询开启时才真正阻断调用;关闭时后端仍会记录历史 tripped 状态,
  // 不能当告警展示。
  const trippedProfiles = llmPool?.enabled
    ? (llmPool.chain ?? []).filter((m) => m.state === "tripped" && !m.excluded)
    : [];
  const missingCalls = missingSkills.reduce((n, m) => n + m.calls, 0);

  const updatedSecs = updatedAt > 0 ? Math.max(0, Math.floor((nowMs - updatedAt) / 1000)) : null;

  // ── 行动焦点 ──────────────────────────────────────────────────────────────

  type AlertItem = {
    key: string;
    tone: "amber" | "red" | "blue";
    icon: React.ElementType;
    text: React.ReactNode;
    href: string;
    cta: string;
  };
  const alerts: AlertItem[] = [];
  if (pending.length > 0) {
    const head = pending[0];
    alerts.push({
      key: "pending",
      tone: "amber",
      icon: ShieldAlertIcon,
      text: (
        <>
          <strong>{pending.length}</strong> 个工具调用等待审批
          {head && (
            <span className="text-muted-foreground">
              {" "}
              · {head.tool_name}({head.agent_name})
            </span>
          )}
        </>
      ),
      href: "/system/intercept/approvals",
      cta: "去审批",
    });
  }
  if (findingsPending > 0) {
    alerts.push({
      key: "findings-pending",
      tone: "amber",
      icon: BugIcon,
      text: (
        <>
          <strong>{findingsPending}</strong> 条发现待确认
        </>
      ),
      href: "/function/findings",
      cta: "去确认",
    });
  }
  if (abnormalTasks.length > 0) {
    alerts.push({
      key: "tasks-abnormal",
      tone: "red",
      icon: ActivityIcon,
      text: (
        <>
          <strong>{abnormalTasks.length}</strong> 个任务异常或停滞
          {abnormalTasks[0] && <span className="text-muted-foreground"> · {abnormalTasks[0].description}</span>}
        </>
      ),
      href: "/function/tasks",
      cta: "查看任务",
    });
  }
  if (trippedProfiles.length > 0) {
    alerts.push({
      key: "llm-tripped",
      tone: "red",
      icon: ZapIcon,
      text: (
        <>
          LLM 熔断:{trippedProfiles.map((p) => p.name).join("、")}
          {trippedProfiles[0]?.last_error && (
            <span className="text-muted-foreground"> · {trippedProfiles[0].last_error.slice(0, 60)}</span>
          )}
        </>
      ),
      href: "/agent-config/llm",
      cta: "去处理",
    });
  }
  if (retests.length > 0) {
    alerts.push({
      key: "retests",
      tone: "blue",
      icon: ActivityIcon,
      text: (
        <>
          <strong>{retests.length}</strong> 个漏洞复测进行中
        </>
      ),
      href: "/function/findings",
      cta: "查看",
    });
  }
  if (missingSkills.length > 0) {
    alerts.push({
      key: "missing-skills",
      tone: "amber",
      icon: BotIcon,
      text: (
        <>
          技能引用缺失 {missingSkills.length} 个(共 {missingCalls} 次调用)
          <span className="text-muted-foreground">
            {" "}
            ·{" "}
            {missingSkills
              .map((m) => m.skill)
              .slice(0, 3)
              .join("、")}
          </span>
        </>
      ),
      href: "/agent-config/skills",
      cta: "去检查",
    });
  }

  const ALERT_TONES: Record<AlertItem["tone"], string> = {
    amber: "text-warning",
    red: "text-destructive",
    blue: "text-info",
  };

  // ── render ────────────────────────────────────────────────────────────────

  return (
    <div className="flex flex-1 flex-col gap-4 pb-6">
      {/* ── Header ── */}
      <PageHeader
        title="总览"
        badges={
          <>
            <HealthPill tone={stats?.llm_configured ? "green" : "muted"}>
              {stats?.llm_configured ? "LLM 已配置" : "LLM 未配置"}
            </HealthPill>
            <HealthPill tone={settings?.traffic_capture ? "blue" : "muted"} pulse={Boolean(settings?.traffic_capture)}>
              {settings?.traffic_capture ? "捕获中" : "捕获未开启"}
            </HealthPill>
            {runningTasks > 0 && <HealthPill tone="blue">运行中 {runningTasks}</HealthPill>}
            {pending.length > 0 && <HealthPill tone="amber">待审批 {pending.length}</HealthPill>}
            {trippedProfiles.length > 0 && <HealthPill tone="red">LLM 熔断 {trippedProfiles.length}</HealthPill>}
            {autoAllow?.enabled && (
              <HealthPill tone="amber" pulse>
                一键放行中 {fmtCountdown(autoAllow.expires_at - nowMs / 1000)}
              </HealthPill>
            )}
          </>
        }
        description={
          <>
            作战态势总览 · 数据每 5 秒自动刷新
            {updatedSecs !== null && updatedSecs > 15 && (
              <span className="text-warning"> · 数据可能已过期({updatedSecs}s 未更新)</span>
            )}
          </>
        }
        actions={
          <>
            <Button asChild size="sm" variant="outline">
              <Link href="/chat" prefetch={false}>
                <MessageSquareIcon /> 打开对话
              </Link>
            </Button>
            <Button asChild size="sm">
              <Link href="/function/tasks" prefetch={false}>
                <TargetIcon /> 新建任务
              </Link>
            </Button>
            <Button size="sm" variant="ghost" onClick={refreshAll} aria-label="刷新仪表盘">
              <RefreshCwIcon />
            </Button>
          </>
        }
      />

      {/* ── KPI ── */}
      <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6">
        <KpiCard
          icon={TargetIcon}
          label="活跃任务"
          value={runningTasks}
          suffix={`/ ${tasks.length}`}
          sub={
            tasks.length === 0 ? (
              "暂无任务"
            ) : (
              <span className="flex flex-wrap gap-x-2 tabular-nums">
                {(tasksByStatus.queued ?? 0) > 0 && <span className="text-warning">排队 {tasksByStatus.queued}</span>}
                {(tasksByStatus.paused ?? 0) > 0 && <span className="text-warning">暂停 {tasksByStatus.paused}</span>}
                {(tasksByStatus.done ?? 0) > 0 && <span className="text-success">完成 {tasksByStatus.done}</span>}
                {abnormalTasks.length > 0 && <span className="text-destructive">异常 {abnormalTasks.length}</span>}
              </span>
            )
          }
          href="/function/tasks"
          ariaLabel={`活跃任务 ${runningTasks} 个,共 ${tasks.length} 个,查看任务`}
          booted={booted}
        />
        <KpiCard
          icon={BugIcon}
          label="发现"
          value={findingStats ? findingsTotal : "—"}
          sub={
            <span className="flex flex-wrap items-center gap-x-2 gap-y-0.5 tabular-nums">
              {findingsTotal === 0 && <span>暂无发现</span>}
              {findingsTotal > 0 &&
                SEVERITIES.filter((s) => sevCounts[s.key] > 0).map((s) => (
                  <span key={s.key} className={cn("flex items-center gap-1", s.text)}>
                    <span className={cn("size-1.5 rounded-full", s.dot)} />
                    {s.label} {sevCounts[s.key]}
                  </span>
                ))}
              {findingsPending > 0 && <span className="text-warning">待确认 {findingsPending}</span>}
            </span>
          }
          extra={
            findingsTotal > 0 ? (
              <div className="mt-1.5 flex h-1 gap-px overflow-hidden rounded-full bg-muted">
                {SEVERITIES.map((s) => {
                  const n = sevCounts[s.key];
                  if (n <= 0) return null;
                  return <span key={s.key} className={cn("h-full", s.dot)} style={{ flexGrow: n }} />;
                })}
              </div>
            ) : undefined
          }
          href="/function/findings"
          ariaLabel={`发现 ${findingsTotal} 个,查看发现`}
          booted={booted}
        />
        <KpiCard
          icon={PlugZapIcon}
          label="WebShell 会话"
          value={aliveShells.length}
          suffix={`/ ${shells.length}`}
          sub={latestShell ? `最近心跳 ${fmtRel(latestShell.last_beat)}` : "暂无会话"}
          href="/function/webshell"
          ariaLabel={`WebShell 会话 ${aliveShells.length} 个存活,共 ${shells.length} 个`}
          booted={booted}
        />
        <KpiCard
          icon={NetworkIcon}
          label="资产节点"
          value={totalAssets}
          sub={
            assetByType.length === 0 ? (
              "暂无资产数据"
            ) : (
              <span className="flex flex-wrap gap-x-2 tabular-nums">
                {assetByType.slice(0, 2).map(([type, n]) => (
                  <span key={type}>
                    {ASSET_TYPE_LABELS[type] ?? type} {n}
                  </span>
                ))}
              </span>
            )
          }
          href="/function/assets"
          ariaLabel={`资产节点 ${totalAssets} 个,查看资产`}
          booted={booted && slowReady}
        />
        <KpiCard
          icon={ActivityIcon}
          label="流量交互"
          value={trafficCount}
          sub={
            trafficEnabled ? (
              <span className="flex items-center gap-1.5">
                <LiveDot /> 捕获中{trafficHosts.length > 0 ? ` · ${trafficHosts.length} 个主机` : ""}
              </span>
            ) : (
              "捕获未开启"
            )
          }
          href="/function/traffic"
          ariaLabel={`流量交互 ${trafficCount} 次`}
          booted={booted && mediumReady}
        />
        <KpiCard
          icon={ZapIcon}
          label="Token 用量"
          value={fmtTokens(tokenAll.total)}
          sub={`缓存命中 ${tokenAll.hitPct}% · ${fmtTokens(tokenAll.totalInput)} 入 / ${fmtTokens(tokenAll.total - tokenAll.totalInput)} 出`}
          href="#token-panel"
          ariaLabel={`Token 总用量 ${fmtTokens(tokenAll.total)},查看消耗面板`}
          booted={booted && slowReady}
        />
      </div>

      {/* ── 行动焦点(有告警才渲染) ── */}
      {alerts.length > 0 && (
        <Card className="gap-0 divide-y py-0">
          {alerts.map((a) => {
            const Icon = a.icon;
            return (
              <Link
                key={a.key}
                href={a.href}
                prefetch={false}
                className="flex items-center gap-2.5 px-4 py-2.5 transition-colors hover:bg-accent/60"
              >
                <Icon className={cn("size-3.5 shrink-0", ALERT_TONES[a.tone])} />
                <span className="min-w-0 flex-1 truncate text-[11px] tabular-nums">{a.text}</span>
                <span className="flex shrink-0 items-center gap-0.5 text-[10px] text-muted-foreground">
                  {a.cta} <ArrowUpRightIcon className="size-3" />
                </span>
              </Link>
            );
          })}
        </Card>
      )}

      {/* ── 任务 | 系统状态 ── */}
      <div className="grid grid-cols-1 items-start gap-3 lg:grid-cols-[2fr_1fr]">
        <Card className="min-w-0 gap-0 overflow-hidden py-0">
          <div className="px-4 pt-4">
            <SectionTitle
              icon={ClockIcon}
              sub={`${tasks.length} 个任务 · 按最近活动排序`}
              href="/function/tasks"
              hrefLabel="全部任务"
            >
              任务
            </SectionTitle>
          </div>
          {!booted && (
            <div className="px-4 pb-4">
              <PanelSkeleton rows={3} />
            </div>
          )}
          {booted && sortedTasks.length === 0 && (
            <div className="px-4 pb-4">
              <SectionEmpty
                icon={TargetIcon}
                title="暂无任务"
                description="创建第一个渗透任务,Agent 将自动规划与执行"
                action={
                  <Button asChild size="sm" variant="outline">
                    <Link href="/function/tasks" prefetch={false}>
                      新建任务
                    </Link>
                  </Button>
                }
                className="py-8"
              />
            </div>
          )}
          {booted && sortedTasks.length > 0 && (
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-xs">
                <thead>
                  <tr className="border-b">
                    {["任务", "状态", "进度", "最近活动"].map((h) => (
                      <th
                        key={h}
                        className={cn(
                          "px-4 py-2 text-left font-semibold text-[10px] text-muted-foreground tracking-wider",
                          h === "进度" && "hidden md:table-cell",
                          h === "最近活动" && "hidden sm:table-cell",
                        )}
                      >
                        {h}
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {sortedTasks.map((t) => {
                    const goalsPct = t.goals_total ? Math.round(((t.goals_met ?? 0) / t.goals_total) * 100) : null;
                    const stalled = Boolean(t.stalled) || t.engine_mode === "stalled";
                    return (
                      <tr key={t.id} className="border-b transition-colors last:border-0 hover:bg-accent/60">
                        <td className="max-w-xs px-4 py-2.5">
                          <Link href={`/function/tasks/detail?id=${t.id}`} className="group flex flex-col">
                            <span className="truncate font-medium group-hover:underline">{t.description}</span>
                            <span className="mt-0.5 truncate font-mono text-[10px] text-muted-foreground">{t.id}</span>
                          </Link>
                        </td>
                        <td className="px-4 py-2.5">
                          <StatusBadge domain="task" value={t.status} dot className="px-1.5 py-0 text-[10px]" />
                          {stalled && <div className="mt-0.5 text-[10px] text-destructive">停滞</div>}
                        </td>
                        <td className="hidden px-4 py-2.5 md:table-cell">
                          {goalsPct !== null ? (
                            <div className="flex items-center gap-2">
                              <Progress value={goalsPct} className="h-1 w-14" />
                              <span className="text-muted-foreground tabular-nums">
                                {t.goals_met ?? 0}/{t.goals_total}
                              </span>
                            </div>
                          ) : (
                            <span className="text-muted-foreground">—</span>
                          )}
                        </td>
                        <td className="hidden px-4 py-2.5 text-muted-foreground tabular-nums sm:table-cell">
                          {fmtRel(t.last_activity_unix ?? t.created_unix)}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </Card>

        <Card className="gap-2 p-4">
          <SectionTitle icon={ShieldCheckIcon} sub="实时">
            系统状态
          </SectionTitle>
          <KeyRow label="LLM 配置">
            <Badge
              variant="outline"
              className={cn(
                "text-[10px]",
                stats?.llm_configured
                  ? "border-success/30 bg-success/10 text-success"
                  : "border-destructive/30 bg-destructive/10 text-destructive",
              )}
            >
              {stats?.llm_configured ? "已配置" : "未配置"}
            </Badge>
            {activeProfile && (
              <span className="ml-1.5 inline-block max-w-40 truncate align-middle font-mono">
                {activeProfile.model}
              </span>
            )}
          </KeyRow>
          <KeyRow label="Agent 配置">
            <span>
              Agent {agents.length} · MCP {mcpServers.length} · 技能 {skills.length} · 工具 {enabledTools.length}/
              {tools.length}
            </span>
          </KeyRow>
          <KeyRow label="知识储备">
            <Link href="/agent-config/cve" prefetch={false} className="hover:text-foreground hover:underline">
              CVE {cveCounts.mirror || cveCounts.total} 条
            </Link>
            {(cveCounts.critical > 0 || cveCounts.high > 0) && (
              <span className="ml-1.5 text-muted-foreground">
                严 {cveCounts.critical} · 高 {cveCounts.high} · 中 {cveCounts.medium}
              </span>
            )}
          </KeyRow>
          <KeyRow label="引擎">
            <StatusBadge domain="engine" value={stats?.engine_mode ?? "idle"} className="px-1.5 py-0 text-[10px]" />
            <span className="ml-1.5 text-muted-foreground">workers {settings?.workers ?? 3}</span>
          </KeyRow>
        </Card>
      </div>

      {/* ── Token 消耗 ── */}
      <Card id="token-panel" className="scroll-mt-16 p-4">
        <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-1.5 font-semibold text-xs">
            <ZapIcon className="size-3.5 text-muted-foreground" />
            LLM Token 消耗
            <fieldset className="ml-1 flex min-w-0 gap-0.5 rounded-md border bg-muted/30 p-0.5">
              <legend className="sr-only">Token 数据口径</legend>
              {(
                [
                  { v: "new", label: "实时计量" },
                  { v: "old", label: "历史口径" },
                ] as const
              ).map(({ v, label }) => (
                <button
                  type="button"
                  key={v}
                  onClick={() => setTokenVersion(v)}
                  aria-pressed={tokenVersion === v}
                  title={
                    v === "new"
                      ? "实时计量:来自计量账本,逐次调用精确、含中断消耗"
                      : "历史口径:来自任务/会话累计统计,近似值,中断消耗不计入"
                  }
                  className={cn(
                    "whitespace-nowrap rounded px-2 py-0.5 font-medium text-[10px] transition-colors",
                    tokenVersion === v
                      ? "bg-background text-foreground shadow-sm"
                      : "text-muted-foreground hover:text-foreground",
                  )}
                >
                  {label}
                </button>
              ))}
            </fieldset>
            <span className="font-normal text-[10px] text-muted-foreground">
              {tokenVersion === "new" ? "逐次调用精确计量" : "近似统计,中断消耗不计入"}
            </span>
          </div>
          <fieldset className="flex min-w-0 flex-wrap items-center gap-1">
            <legend className="sr-only">按 LLM 配置筛选</legend>
            <button
              type="button"
              onClick={() => setTokenTab("all")}
              aria-pressed={tokenTab === "all"}
              className={cn(
                "whitespace-nowrap rounded-md px-2.5 py-1 font-medium text-[10px] transition-colors",
                tokenTab === "all"
                  ? "bg-foreground text-background"
                  : "bg-muted/30 text-muted-foreground hover:text-foreground",
              )}
            >
              全部
            </button>
            {llmProfiles.map((p) => {
              const key = Number(p.id);
              const hasData = tokenByProfile.has(key);
              return (
                <button
                  type="button"
                  key={p.id}
                  onClick={() => setTokenTab(key)}
                  aria-pressed={tokenTab === key}
                  className={cn(
                    "flex items-center gap-1 whitespace-nowrap rounded-md px-2.5 py-1 font-medium text-[10px] transition-colors",
                    tokenTab === key
                      ? "bg-foreground text-background"
                      : "bg-muted/30 text-muted-foreground hover:text-foreground",
                    !hasData && "opacity-40",
                  )}
                >
                  {p.name}
                  {p.is_default && (
                    <span
                      className={cn(
                        "rounded px-1 py-0 text-[9px]",
                        tokenTab === key ? "bg-background/20 text-background" : "bg-success/20 text-success",
                      )}
                    >
                      默认
                    </span>
                  )}
                </button>
              );
            })}
          </fieldset>
        </div>

        <div className="grid grid-cols-1 gap-6 lg:grid-cols-[230px_1fr]">
          <div className="flex flex-col gap-4">
            <div>
              <div className="text-[10px] text-muted-foreground">合计 Token 用量</div>
              <div className="mt-0.5 font-bold text-3xl tabular-nums tracking-tight">{fmtTokens(tokenTotal)}</div>
              <div className="mt-0.5 text-[10px] text-muted-foreground tabular-nums">
                {displayedTokens.taskCount} 个任务(按配置计)
                {topTokenProfile && ` · 最耗模型 ${topTokenProfile.name}(${fmtTokens(topTokenProfile.total)})`}
              </div>
            </div>

            <div className="space-y-3">
              {[
                {
                  label: "输入(未命中)",
                  value: tokenBreakdown.uncached,
                  barColor: dailyTrendConfig.input.color,
                  text: "text-(--chart-2)",
                },
                {
                  label: "缓存命中",
                  value: displayedTokens.cacheRead,
                  barColor: dailyTrendConfig.cacheRead.color,
                  text: "text-(--chart-3)",
                },
                {
                  label: "输出",
                  value: displayedTokens.output,
                  barColor: dailyTrendConfig.output.color,
                  text: "text-(--chart-1)",
                },
              ].map(({ label, value, barColor, text }) => {
                const pct = tokenTotal > 0 ? Math.max(0, (value / tokenTotal) * 100) : 0;
                return (
                  <div key={label}>
                    <div className="mb-1 flex items-center justify-between text-[10px]">
                      <span className="text-muted-foreground">{label}</span>
                      <span className={cn("font-mono font-semibold tabular-nums", text)}>{fmtTokens(value)}</span>
                    </div>
                    <div className="h-1.5 overflow-hidden rounded-full bg-muted">
                      <div
                        className="h-full rounded-full transition-all duration-500"
                        style={{ width: `${pct}%`, background: barColor }}
                      />
                    </div>
                  </div>
                );
              })}
            </div>

            <div className="flex items-center justify-between rounded-lg border bg-muted/20 px-3 py-2 text-[10px]">
              <span className="text-muted-foreground">缓存命中率</span>
              <span className={cn("font-semibold tabular-nums", cacheHitPct > 50 ? "text-success" : "text-warning")}>
                {cacheHitPct}%
              </span>
            </div>
          </div>

          <div className="flex min-h-0 flex-col">
            <div className="mb-2 flex items-center justify-between">
              <div className="flex gap-3 text-[10px] text-muted-foreground">
                {(["input", "output", "cacheRead"] as const).map((k) => (
                  <span key={k} className="flex items-center gap-1">
                    <span
                      className="inline-block size-2 rounded-sm"
                      style={{ background: dailyTrendConfig[k].color }}
                    />
                    {dailyTrendConfig[k].label}
                  </span>
                ))}
              </div>
              <fieldset className="flex min-w-0 gap-0.5 rounded-md border bg-muted/30 p-0.5">
                <legend className="sr-only">Token 时间范围</legend>
                {(
                  [
                    { days: 7, label: "7天" },
                    { days: 30, label: "30天" },
                    { days: 90, label: "3月" },
                    { days: 180, label: "6月" },
                    { days: 365, label: "一年" },
                  ] as const
                ).map(({ days, label }) => (
                  <button
                    type="button"
                    key={days}
                    onClick={() => setTokenDays(days)}
                    aria-pressed={tokenDays === days}
                    className={cn(
                      "whitespace-nowrap rounded px-2.5 py-0.5 font-medium text-[10px] transition-colors",
                      tokenDays === days
                        ? "bg-background text-foreground shadow-sm"
                        : "text-muted-foreground hover:text-foreground",
                    )}
                  >
                    {label}
                  </button>
                ))}
              </fieldset>
            </div>

            {!slowReady && <PanelSkeleton rows={5} className="min-h-[180px] py-6" />}
            {slowReady && dailyTokenData.length === 0 && (
              <SectionEmpty
                icon={ZapIcon}
                title="暂无调用记录"
                description="发起一次对话或任务后即产生用量"
                className="py-6"
              />
            )}
            {slowReady && dailyTokenData.length > 0 && (
              <TokenBarChart data={dailyTokenData} config={dailyTrendConfig} formatValue={fmtTokens} />
            )}
          </div>
        </div>
      </Card>

      {/* ── 发现 | 活动流 ── */}
      <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
        <Card className="gap-0 p-4">
          <SectionTitle
            icon={BugIcon}
            sub={findingStats ? `共 ${findingsTotal} 条 · 待确认 ${findingsPending}` : undefined}
            href="/function/findings"
          >
            最新发现
          </SectionTitle>
          {!booted && <PanelSkeleton rows={5} className="py-1" />}
          {booted && sortedFindings.length === 0 && (
            <SectionEmpty
              icon={BugIcon}
              title="尚无确认发现"
              description="任务运行后,确认的漏洞会自动汇总到这里"
              action={
                <Button asChild size="sm" variant="outline">
                  <Link href="/function/findings" prefetch={false}>
                    去发现页
                  </Link>
                </Button>
              }
              className="py-12"
            />
          )}
          {booted && sortedFindings.length > 0 && (
            <div className="divide-y">
              {sortedFindings.map((f) => (
                <div key={f.id} className="flex items-start gap-2 py-2">
                  <SeverityBadge value={f.severity} className="mt-0.5 shrink-0 px-1.5 py-0 text-[10px]" />
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="font-semibold text-[11px]">{f.vulnclass}</span>
                      {f.task_description && (
                        <span className="truncate text-[10px] text-muted-foreground">{f.task_description}</span>
                      )}
                    </div>
                    <div className="mt-0.5 line-clamp-2 text-[10px] text-muted-foreground leading-snug">
                      {f.summary}
                    </div>
                  </div>
                  <span className="shrink-0 text-[10px] text-muted-foreground tabular-nums">{fmtRel(f.ts)}</span>
                </div>
              ))}
            </div>
          )}
        </Card>

        <Card className="gap-0 p-4">
          <SectionTitle
            icon={ActivityIcon}
            sub={`最近 ${recentActivity.length} 条事件`}
            href="/function/tasks"
            hrefLabel="查看任务"
          >
            活动流
          </SectionTitle>
          {!booted && <PanelSkeleton rows={5} className="py-1" />}
          {booted && recentActivity.length === 0 && (
            <SectionEmpty
              icon={ActivityIcon}
              title="暂无活动记录"
              description="Agent 开始工作后,这里会实时滚动执行过程"
              action={
                <Button asChild size="sm" variant="outline">
                  <Link href="/function/tasks" prefetch={false}>
                    查看任务
                  </Link>
                </Button>
              }
              className="py-12"
            />
          )}
          {booted && recentActivity.length > 0 && (
            <div className="divide-y">
              {recentActivity.map((a) => (
                <div
                  key={a.seq}
                  className={cn("flex gap-2.5 py-2", a.is_error && "border-destructive/60 border-l-2 pl-2")}
                >
                  <span
                    className={cn(
                      "shrink-0 self-start rounded border px-1.5 py-0.5 font-mono text-[10px]",
                      workerBg(a.worker),
                    )}
                  >
                    {a.worker}
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="truncate text-[11px]">{a.summary}</div>
                    <div className="mt-0.5 text-[10px] text-muted-foreground">
                      {activityKindLabel(a.kind)}
                      {a.kind === "tool_use" && a.tool ? ` · ${a.tool}` : ""}
                    </div>
                  </div>
                  <span className="shrink-0 text-[10px] text-muted-foreground tabular-nums">{fmtRel(a.ts)}</span>
                </div>
              ))}
            </div>
          )}
        </Card>
      </div>

      {/* ── 资产 | 流量 | 逆向 ── */}
      <div className="grid grid-cols-1 gap-3 lg:grid-cols-3">
        <Card className="gap-0 p-4">
          <SectionTitle icon={NetworkIcon} sub="按类型" href="/function/assets" hrefLabel="全部资产">
            资产分布
          </SectionTitle>
          {!slowReady && <PanelSkeleton rows={4} className="py-1" />}
          {slowReady && assetByType.length === 0 && (
            <SectionEmpty
              icon={NetworkIcon}
              title="暂无资产数据"
              description="从资产同步导入目标,或在任务中自动发现"
              action={
                <Button asChild size="sm" variant="outline">
                  <Link href="/function/sync" prefetch={false}>
                    去同步
                  </Link>
                </Button>
              }
              className="py-8"
            />
          )}
          {slowReady && assetByType.length > 0 && (
            <div className="flex flex-col gap-2">
              {assetByType.map(([type, count], i) => (
                <div key={type} className="flex items-center gap-2 text-xs">
                  <span className="w-9 shrink-0 text-right text-[10px] text-muted-foreground">
                    {ASSET_TYPE_LABELS[type] ?? type}
                  </span>
                  <div className="h-1.5 flex-1 overflow-hidden rounded-full bg-muted">
                    <div
                      className={cn("h-full rounded-full", ASSET_BAR_COLORS[i % ASSET_BAR_COLORS.length])}
                      style={{ width: `${(count / assetMax) * 100}%` }}
                    />
                  </div>
                  <span className="w-5 text-right text-[10px] tabular-nums">{count}</span>
                </div>
              ))}
            </div>
          )}
          {slowReady && (
            <div className="mt-3 border-t pt-2.5 text-[10px] text-muted-foreground tabular-nums">
              共 {totalAssets} 节点
            </div>
          )}
        </Card>

        <Card className="gap-0 p-4">
          <SectionTitle
            icon={ActivityIcon}
            sub={mediumReady ? `最近 ${traffic.length} 条${topHosts ? ` · ${topHosts}` : ""}` : undefined}
            href="/function/traffic"
            hrefLabel="全部流量"
          >
            流量状态码
          </SectionTitle>
          {!mediumReady && <PanelSkeleton rows={4} className="py-1" />}
          {mediumReady && trafficByCodes.length === 0 && (
            <SectionEmpty
              icon={ActivityIcon}
              title="暂无流量数据"
              description="在系统配置中开启流量捕获后自动记录"
              action={
                <Button asChild size="sm" variant="outline">
                  <Link href="/system/settings" prefetch={false}>
                    去开启
                  </Link>
                </Button>
              }
              className="py-8"
            />
          )}
          {mediumReady && trafficByCodes.length > 0 && (
            <>
              <div className="mb-3 flex items-end gap-2" style={{ height: 52 }}>
                {trafficByCodes.map(({ code, n }) => (
                  <div key={code} className="flex flex-1 flex-col items-center gap-1">
                    <span className="text-[10px] text-muted-foreground tabular-nums">{n}</span>
                    <div
                      className={cn("min-h-1 w-full rounded-sm opacity-80", statusBg(code))}
                      style={{ height: Math.max(4, (n / trafficMax) * 36) }}
                    />
                    <span className={cn("font-mono text-[10px]", statusColor(code))}>{code}</span>
                  </div>
                ))}
              </div>
              <div className="border-t pt-2.5">
                <div className="mb-1.5 text-[10px] text-muted-foreground">最近请求</div>
                <div className="flex flex-col gap-1.5">
                  {recentTraffic.map((e) => (
                    <div key={e.id} className="flex items-center gap-1.5 text-[10px]">
                      <span className="shrink-0 rounded border border-border bg-muted/30 px-1 py-0 font-mono text-[10px] text-muted-foreground">
                        {e.method}
                      </span>
                      <span className="min-w-0 flex-1 truncate text-muted-foreground">
                        {e.host}
                        {e.url.replace(/^https?:\/\/[^/]+/, "").substring(0, 30)}
                      </span>
                      <span className={cn("shrink-0 font-mono text-[10px]", statusColor(e.status))}>{e.status}</span>
                    </div>
                  ))}
                </div>
              </div>
            </>
          )}
        </Card>

        <Card className="gap-0 p-4">
          <SectionTitle
            icon={BotIcon}
            sub={revPrimary ? `主指挥 ${revPrimary.name}` : undefined}
            href="/reverse"
            hrefLabel="小队群聊"
          >
            逆向工程
          </SectionTitle>
          <div className="flex items-end justify-between gap-2">
            <div>
              <div className="font-semibold text-2xl tabular-nums">{reverseSessions.length}</div>
              <div className="text-[10px] text-muted-foreground">二进制分析会话</div>
            </div>
            {squadRunning && (
              <HealthPill tone="blue" pulse>
                群聊进行中
              </HealthPill>
            )}
          </div>
          {!mediumReady && <PanelSkeleton rows={3} className="mt-2" />}
          {mediumReady && reverseLatest && (
            <Link
              href="/reverse/binary"
              prefetch={false}
              className="mt-2 flex items-center gap-1.5 rounded-lg border bg-muted/20 px-2.5 py-2 text-[10px] hover:bg-muted/40"
            >
              <FileDigitIcon className="size-3 shrink-0 text-muted-foreground" />
              <span className="min-w-0 flex-1 truncate font-mono">{reverseLatest.file_name}</span>
              <span className="shrink-0 text-muted-foreground">{fmtRel(reverseLatest.created_at)}</span>
            </Link>
          )}
          {mediumReady && !reverseLatest && (
            <Link
              href="/reverse/binary"
              prefetch={false}
              className="mt-2 flex items-center justify-center gap-1.5 rounded-lg border border-dashed bg-muted/10 px-2.5 py-3 text-[10px] text-muted-foreground hover:bg-muted/20"
            >
              <FileDigitIcon className="size-3" /> 暂无分析会话 · 上传二进制开始
            </Link>
          )}
          <div className="mt-3 flex flex-wrap items-center gap-2.5 border-t pt-2.5">
            {!mediumReady && <span className="text-[10px] text-muted-foreground">逆向 Agent 加载中…</span>}
            {mediumReady && revAgents.length === 0 && (
              <span className="text-[10px] text-muted-foreground">逆向 Agent 尚未加载</span>
            )}
            {mediumReady && revAgents.length > 0 && revAgents.map((a) => <AgentHealth key={a.key} agent={a} />)}
            <span className="ml-auto text-[10px] text-muted-foreground tabular-nums">
              就绪 {revReady}/{revAgents.length}
            </span>
          </div>
        </Card>
      </div>
    </div>
  );
}
