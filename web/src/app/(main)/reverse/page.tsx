"use client";

import * as React from "react";

import Link from "next/link";

import {
  BotIcon,
  CheckCircle2Icon,
  ChevronDownIcon,
  CrownIcon,
  FileDigitIcon,
  Loader2Icon,
  PlayIcon,
  RefreshCwIcon,
  RotateCcwIcon,
  SaveIcon,
  SendIcon,
  ShieldCheckIcon,
  SquareIcon,
  TerminalIcon,
  UsersIcon,
  XCircleIcon,
} from "lucide-react";
import { toast } from "sonner";

import { AgentLogo } from "@/components/brand-logo";
import { PageHeader } from "@/components/page-header";
import { SectionEmpty } from "@/components/section-empty";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { api } from "@/lib/api";
import type { RevEngAgent, ReverseSession, SquadMessage } from "@/lib/types";
import { cn } from "@/lib/utils";

function fmtBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  const units = ["KB", "MB", "GB"];
  let v = n / 1024;
  let u = 0;
  while (v >= 1024 && u < units.length - 1) {
    v /= 1024;
    u += 1;
  }
  return `${v.toFixed(1)} ${units[u]}`;
}

function fmtTime(s?: string | null) {
  if (!s) return "—";
  const d = new Date(s);
  if (Number.isNaN(d.getTime())) return "—";
  return d.toLocaleString("zh-CN", { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" });
}

function fmtLatency(ms?: number) {
  if (ms === undefined) return "";
  if (ms < 1000) return `${ms} ms`;
  return `${(ms / 1000).toFixed(1)} s`;
}

// 状态语义（UI 刷新终稿 §4）：排队=neutral、进行中=info、完成=success、失败=destructive（软徽章配方）。
const STATUS_META: Record<string, { label: string; cls: string; spin?: boolean }> = {
  pending: { label: "排队中", cls: "border-transparent bg-muted text-muted-foreground", spin: true },
  running: {
    label: "执行中",
    cls: "border-info/25 bg-info/10 text-info dark:border-info/30 dark:bg-info/5",
    spin: true,
  },
  done: { label: "完成", cls: "border-success/25 bg-success/10 text-success dark:border-success/30 dark:bg-success/5" },
  error: {
    label: "失败",
    cls: "border-destructive/25 bg-destructive/10 text-destructive dark:border-destructive/30 dark:bg-destructive/5",
  },
};

function StatusBadge({ status }: { status: SquadMessage["status"] }) {
  if (!status) return null;
  const meta = STATUS_META[status];
  if (!meta) return null;
  return (
    <Badge variant="outline" className={cn("gap-1 text-[11px]", meta.cls)}>
      {meta.spin ? <Loader2Icon className="size-3 animate-spin" /> : null}
      {meta.label}
    </Badge>
  );
}

// relay 模式的环节标识:计划(主指挥) / 执行(成员接力) / 最终决策(主指挥)。
// plan 的 violet 是文档化特许例外（planner）；work/decision 归 info/warning。
const PHASE_META: Record<string, { label: string; cls: string }> = {
  plan: { label: "计划", cls: "border-violet-500/60 bg-violet-500/10 text-violet-600 dark:text-violet-400" },
  work: { label: "执行", cls: "border-info/25 bg-info/10 text-info dark:border-info/30 dark:bg-info/5" },
  decision: {
    label: "最终决策",
    cls: "border-warning/25 bg-warning/10 text-warning dark:border-warning/30 dark:bg-warning/5",
  },
};

function PhaseBadge({ phase }: { phase: SquadMessage["phase"] }) {
  if (!phase) return null;
  const meta = PHASE_META[phase];
  if (!meta) return null;
  return (
    <Badge variant="outline" className={cn("text-[11px]", meta.cls)}>
      {meta.label}
    </Badge>
  );
}

function OkMark({ ok }: { ok: boolean }) {
  if (ok) {
    return <CheckCircle2Icon className="size-3.5 text-success" />;
  }
  return <XCircleIcon className="size-3.5 text-destructive" />;
}

// TestMark 渲染「已测且通过/失败」或「未测」三态(连接与匹配共用)。
function TestMark({ at, ok, empty }: { at?: string | null; ok: boolean; empty: string }) {
  if (!at) {
    return <span className="text-muted-foreground">{empty}</span>;
  }
  return <OkMark ok={ok} />;
}

// agentReadiness 把「启用状态 × 命令配置」压成一句话。
function agentReadiness(a: RevEngAgent): string {
  if (!a.enabled) return "已停用";
  if (a.invoke_command.trim() === "") return "未配置命令";
  return "已就绪";
}

function mergeMessages(prev: SquadMessage[], incoming: SquadMessage[]): SquadMessage[] {
  const map = new Map<number, SquadMessage>();
  for (const m of prev) map.set(m.id, m);
  for (const m of incoming) map.set(m.id, m);
  return Array.from(map.values()).sort((a, b) => a.id - b.id);
}

// ---- 管理区:一行一个外部 Agent ----

interface AgentDraft {
  invoke: string;
  check: string;
  probe: string;
  match: string;
  enabled: boolean;
}

function ManagerRow({
  agent,
  onSave,
  onDetect,
  onCheck,
  onVerify,
  onPrimary,
}: {
  agent: RevEngAgent;
  onSave: (key: string, patch: Partial<RevEngAgent>) => Promise<void>;
  onDetect: (key: string) => Promise<void>;
  onCheck: (key: string) => Promise<void>;
  onVerify: (key: string) => Promise<void>;
  onPrimary: (key: string) => Promise<void>;
}) {
  const [draft, setDraft] = React.useState<AgentDraft>({
    invoke: agent.invoke_command,
    check: agent.check_command,
    probe: agent.probe_prompt,
    match: agent.match_pattern,
    enabled: agent.enabled,
  });
  const [busy, setBusy] = React.useState<"" | "save" | "detect" | "check" | "verify" | "primary">("");

  // 服务端字段变了(保存/探测成功)才同步草稿,避免其它行的刷新冲掉正在编辑的内容。
  React.useEffect(() => {
    setDraft({
      invoke: agent.invoke_command,
      check: agent.check_command,
      probe: agent.probe_prompt,
      match: agent.match_pattern,
      enabled: agent.enabled,
    });
  }, [agent.invoke_command, agent.check_command, agent.probe_prompt, agent.match_pattern, agent.enabled]);

  async function run(kind: typeof busy, fn: () => Promise<void>) {
    if (busy) return;
    setBusy(kind);
    try {
      await fn();
    } finally {
      setBusy("");
    }
  }

  function save() {
    void run("save", () =>
      onSave(agent.key, {
        invoke_command: draft.invoke,
        check_command: draft.check,
        probe_prompt: draft.probe,
        match_pattern: draft.match,
        enabled: draft.enabled,
      }),
    );
  }

  return (
    <div className="flex flex-col gap-2.5 rounded-lg border p-3">
      <div className="flex flex-wrap items-center gap-2">
        <AgentLogo agentKey={agent.key} className="size-5 shrink-0" />
        <span className="font-medium text-sm">{agent.name}</span>
        {agent.is_primary ? (
          <Badge
            variant="outline"
            className="gap-1 border-warning/25 bg-warning/10 text-[11px] text-warning dark:border-warning/30 dark:bg-warning/5"
          >
            <CrownIcon className="size-3" /> 主要 Agent
          </Badge>
        ) : (
          <Badge variant="outline" className="text-[11px] text-muted-foreground">
            逆向执行
          </Badge>
        )}
        {!agent.enabled && (
          <Badge variant="outline" className="text-[11px] text-muted-foreground">
            已停用
          </Badge>
        )}
        <span className="hidden min-w-0 truncate text-muted-foreground text-xs md:inline">{agent.description}</span>
        <div className="ml-auto flex items-center gap-1.5 text-[11px]">
          <span className="text-muted-foreground">连接</span>
          <TestMark at={agent.last_check_at} ok={agent.last_check_ok} empty="未测" />
          <span className="ml-2 text-muted-foreground">匹配</span>
          <TestMark at={agent.last_match_at} ok={agent.last_match_ok} empty="未验" />
        </div>
      </div>

      <div className="grid gap-1.5">
        <Label htmlFor={`invoke-${agent.key}`} className="text-[11px] text-muted-foreground">
          调用命令模板(<code className="font-mono">{"{prompt}"}</code> 为消息占位符,按 argv 执行,不经过 shell)
        </Label>
        <Input
          id={`invoke-${agent.key}`}
          className="h-8 font-mono text-xs"
          value={draft.invoke}
          onChange={(e) => setDraft((d) => ({ ...d, invoke: e.target.value }))}
          placeholder={`例如: "${agent.name}" --print {prompt}`}
        />
      </div>

      <details className="rounded-md border px-3 py-2">
        <summary className="flex cursor-pointer select-none items-center gap-1 text-muted-foreground text-xs">
          <ChevronDownIcon className="size-3" /> 高级:检测命令 / 探针提示词 / 匹配正则
        </summary>
        <div className="mt-2 grid gap-2">
          <div className="grid gap-1">
            <Label htmlFor={`check-${agent.key}`} className="text-[11px] text-muted-foreground">
              检测命令(测试连接,如 --version)
            </Label>
            <Input
              id={`check-${agent.key}`}
              className="h-8 font-mono text-xs"
              value={draft.check}
              onChange={(e) => setDraft((d) => ({ ...d, check: e.target.value }))}
            />
          </div>
          <div className="grid gap-1">
            <Label htmlFor={`probe-${agent.key}`} className="text-[11px] text-muted-foreground">
              探针提示词(匹配验证时发给该 CLI)
            </Label>
            <Textarea
              id={`probe-${agent.key}`}
              rows={2}
              className="text-xs"
              value={draft.probe}
              onChange={(e) => setDraft((d) => ({ ...d, probe: e.target.value }))}
            />
          </div>
          <div className="grid gap-1">
            <Label htmlFor={`match-${agent.key}`} className="text-[11px] text-muted-foreground">
              匹配正则(不区分大小写,输出命中才算匹配)
            </Label>
            <Input
              id={`match-${agent.key}`}
              className="h-8 font-mono text-xs"
              value={draft.match}
              onChange={(e) => setDraft((d) => ({ ...d, match: e.target.value }))}
            />
          </div>
        </div>
      </details>

      <div className="flex flex-wrap items-center gap-1.5">
        <Button type="button" size="sm" className="h-7 px-2.5" onClick={save} disabled={busy !== ""}>
          {busy === "save" ? <Loader2Icon className="animate-spin" /> : <SaveIcon />} 保存
        </Button>
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="h-7 px-2.5"
          onClick={() => void run("detect", () => onDetect(agent.key))}
          disabled={busy !== ""}
        >
          {busy === "detect" ? <Loader2Icon className="animate-spin" /> : <RotateCcwIcon />} 探测默认
        </Button>
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="h-7 px-2.5"
          onClick={() => void run("check", () => onCheck(agent.key))}
          disabled={busy !== ""}
        >
          {busy === "check" ? <Loader2Icon className="animate-spin" /> : <PlayIcon />} 测试连接
        </Button>
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="h-7 px-2.5"
          onClick={() => void run("verify", () => onVerify(agent.key))}
          disabled={busy !== ""}
        >
          {busy === "verify" ? <Loader2Icon className="animate-spin" /> : <ShieldCheckIcon />} 匹配验证
        </Button>
        <Button
          type="button"
          size="sm"
          variant={agent.is_primary ? "secondary" : "outline"}
          className="h-7 px-2.5"
          onClick={() => void run("primary", () => onPrimary(agent.key))}
          disabled={busy !== "" || agent.is_primary}
        >
          <CrownIcon /> {agent.is_primary ? "当前主要" : "设为主要"}
        </Button>
        <label className="ml-1 flex items-center gap-1.5 text-muted-foreground text-xs">
          <input
            type="checkbox"
            className="size-3.5 accent-primary"
            checked={draft.enabled}
            onChange={(e) => setDraft((d) => ({ ...d, enabled: e.target.checked }))}
          />
          启用
        </label>
        <span className="ml-auto text-[11px] text-muted-foreground">更新于 {fmtTime(agent.updated_at)}</span>
      </div>

      {(agent.last_check_at ?? agent.last_match_at) && (
        <div className="grid gap-1">
          {agent.last_check_at && (
            <details className="text-xs">
              <summary className="cursor-pointer select-none text-muted-foreground">
                最近连接测试:{agent.last_check_ok ? "通过" : "失败"} · {fmtTime(agent.last_check_at)}
              </summary>
              <pre className="mt-1 max-h-40 overflow-auto whitespace-pre-wrap rounded bg-muted/50 p-2 text-[11px]">
                {agent.last_check_output.trim() !== "" ? agent.last_check_output : "(无输出)"}
              </pre>
            </details>
          )}
          {agent.last_match_at && (
            <details className="text-xs">
              <summary className="cursor-pointer select-none text-muted-foreground">
                最近匹配验证:{agent.last_match_ok ? "通过" : "未通过"} · {fmtTime(agent.last_match_at)}
              </summary>
              <pre className="mt-1 max-h-40 overflow-auto whitespace-pre-wrap rounded bg-muted/50 p-2 text-[11px]">
                {agent.last_match_output.trim() !== "" ? agent.last_match_output : "(无输出)"}
              </pre>
            </details>
          )}
        </div>
      )}
    </div>
  );
}

// ---- 页面 ----

export default function ReverseAgentsPage() {
  const [agents, setAgents] = React.useState<RevEngAgent[]>([]);
  const [sessions, setSessions] = React.useState<ReverseSession[]>([]);
  const [messages, setMessages] = React.useState<SquadMessage[]>([]);
  const [running, setRunning] = React.useState(false);
  const [loading, setLoading] = React.useState(false);

  const [input, setInput] = React.useState("");
  const [sending, setSending] = React.useState(false);
  const [stopping, setStopping] = React.useState(false);
  const [targets, setTargets] = React.useState<string[]>([]);
  const [sessionId, setSessionId] = React.useState(0);
  // relay:接力式(主指挥计划 → 成员依次接力 → 主指挥最终决策);broadcast:并发独立回答。
  const [mode, setMode] = React.useState<"relay" | "broadcast">("relay");

  const sinceRef = React.useRef(0);
  const tsRef = React.useRef(0);
  const feedRef = React.useRef<HTMLDivElement | null>(null);

  const pull = React.useCallback(async () => {
    const r = await api.squadMessages(sinceRef.current, tsRef.current);
    setMessages((prev) => mergeMessages(prev, r.messages));
    for (const m of r.messages) {
      sinceRef.current = Math.max(sinceRef.current, m.id);
    }
    tsRef.current = r.serverTime;
    setRunning(r.running);
    return r.running;
  }, []);

  const initTargets = React.useCallback((list: RevEngAgent[]) => {
    setTargets((prev) => {
      const valid = prev.filter((k) => list.some((a) => a.key === k));
      if (valid.length > 0) return valid;
      return list.filter((a) => a.enabled && a.invoke_command.trim() !== "").map((a) => a.key);
    });
  }, []);

  const loadAgents = React.useCallback(async () => {
    const list = await api.revengAgents();
    setAgents(list);
    initTargets(list);
  }, [initTargets]);

  React.useEffect(() => {
    let live = true;
    setLoading(true);
    Promise.all([api.revengAgents(), api.reverseSessions(), api.squadMessages(0, 0)])
      .then(([list, sess, history]) => {
        if (!live) return;
        setAgents(list);
        initTargets(list);
        setSessions(sess);
        setMessages((prev) => mergeMessages(prev, history.messages));
        for (const m of history.messages) {
          sinceRef.current = Math.max(sinceRef.current, m.id);
        }
        tsRef.current = history.serverTime;
        setRunning(history.running);
      })
      .catch((e: Error) => {
        toast.error(`加载逆向 Agent 失败:${e.message}`);
      })
      .finally(() => {
        if (live) setLoading(false);
      });
    return () => {
      live = false;
    };
  }, [initTargets]);

  // 有任务在跑就轮询增量(新消息 + 原地更新的执行状态/输出)。
  React.useEffect(() => {
    if (!running) return;
    let live = true;
    let timer: ReturnType<typeof setTimeout>;
    const tick = async () => {
      let keep = true;
      try {
        keep = await pull();
      } catch {
        // 瞬时失败继续轮询
      }
      if (live && keep) timer = setTimeout(() => void tick(), 1500);
    };
    timer = setTimeout(() => void tick(), 1200);
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [running, pull]);

  // biome-ignore lint/correctness/useExhaustiveDependencies: 消息/状态变化时钉到聊天底部。
  React.useEffect(() => {
    const el = feedRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [messages, running]);

  const canRun = React.useMemo(() => agents.filter((a) => a.enabled && a.invoke_command.trim() !== ""), [agents]);
  const primary = React.useMemo(() => agents.find((a) => a.is_primary) ?? null, [agents]);

  function toggleTarget(key: string) {
    setTargets((prev) => (prev.includes(key) ? prev.filter((k) => k !== key) : [...prev, key]));
  }

  async function send() {
    const msg = input.trim();
    if (!msg || sending || running) return;
    setSending(true);
    setInput("");
    try {
      const r = await api.sendSquadMessage({
        message: msg,
        agent_keys: targets.length > 0 ? targets : undefined,
        session_id: sessionId > 0 ? sessionId : undefined,
        mode,
      });
      setMessages((prev) => mergeMessages(prev, r.messages));
      for (const m of r.messages) {
        sinceRef.current = Math.max(sinceRef.current, m.id);
      }
      setRunning(true);
      toast.success(
        mode === "relay" ? `已下发给小队(接力模式,${r.accepted} 个 Agent)` : `已分发给 ${r.accepted} 个 Agent`,
      );
    } catch (e) {
      toast.error(`分发失败:${(e as Error).message}`);
      setInput(msg);
    } finally {
      setSending(false);
    }
  }

  async function stopAll() {
    setStopping(true);
    try {
      const r = await api.stopSquad();
      toast.success(`已请求停止 ${r.stopped} 个执行中的 Agent`);
    } catch (e) {
      toast.error(`停止失败:${(e as Error).message}`);
    } finally {
      setStopping(false);
    }
  }

  const saveAgent = React.useCallback(async (key: string, patch: Partial<RevEngAgent>) => {
    try {
      const a = await api.updateRevengAgent(key, patch);
      setAgents((prev) => prev.map((x) => (x.key === a.key ? a : x)));
      toast.success(`${a.name} 配置已保存`);
    } catch (e) {
      toast.error(`保存失败:${(e as Error).message}`);
    }
  }, []);

  const detectAgent = React.useCallback(async (key: string) => {
    try {
      const a = await api.detectRevengAgent(key);
      setAgents((prev) => prev.map((x) => (x.key === a.key ? a : x)));
      toast.success(`已按本机安装位置填入 ${a.name} 的默认命令`);
    } catch (e) {
      toast.error(`探测失败:${(e as Error).message}`);
    }
  }, []);

  const checkAgent = React.useCallback(async (key: string) => {
    try {
      const r = await api.checkRevengAgent(key);
      setAgents((prev) =>
        prev.map((x) =>
          x.key === key
            ? { ...x, last_check_at: new Date().toISOString(), last_check_ok: r.ok, last_check_output: r.output }
            : x,
        ),
      );
      if (r.ok) {
        toast.success(`测试连接通过${r.latency_ms ? `(${fmtLatency(r.latency_ms)})` : ""}`);
      } else {
        toast.error(`测试连接失败:${r.error ?? "未知错误"}`);
      }
    } catch (e) {
      toast.error(`测试连接失败:${(e as Error).message}`);
    }
  }, []);

  const verifyAgent = React.useCallback(async (key: string) => {
    try {
      const r = await api.verifyRevengAgent(key);
      setAgents((prev) =>
        prev.map((x) =>
          x.key === key
            ? { ...x, last_match_at: new Date().toISOString(), last_match_ok: r.ok, last_match_output: r.output }
            : x,
        ),
      );
      if (r.ok) {
        toast.success(`匹配验证通过${r.latency_ms ? `(${fmtLatency(r.latency_ms)})` : ""}`);
      } else {
        toast.error(`匹配验证未通过:${r.error ?? "输出未命中匹配规则"}`);
      }
    } catch (e) {
      toast.error(`匹配验证失败:${(e as Error).message}`);
    }
  }, []);

  const primaryAgent = React.useCallback(async (key: string) => {
    try {
      const a = await api.setRevengPrimary(key);
      setAgents((prev) => prev.map((x) => ({ ...x, is_primary: x.key === a.key })));
      toast.success(`${a.name} 已设为主要 Agent`);
    } catch (e) {
      toast.error(`设置失败:${(e as Error).message}`);
    }
  }, []);

  const sessionName = React.useMemo(() => {
    const map = new Map<number, string>();
    for (const s of sessions) map.set(s.id, s.file_name);
    return map;
  }, [sessions]);

  function refresh() {
    setLoading(true);
    Promise.all([loadAgents(), pull()])
      .catch((e: Error) => toast.error(`刷新失败:${e.message}`))
      .finally(() => setLoading(false));
  }

  return (
    <div className="flex flex-1 flex-col gap-4 md:gap-5">
      <PageHeader
        title="逆向 Agent"
        description="一支 Bot 小队(Claude Code / Codex / Cursor / WorkBuddy)协同辅助逆向:主 Agent 负责计划与最终决策, 成员接力执行、互相可见,每个人的思考与输出都实时发到群里,还能调用本机技能库"
        badges={
          <>
            <Badge variant="outline" className="text-xs">
              小队 {canRun.length} 人
            </Badge>
            {primary && (
              <Badge
                variant="outline"
                className="gap-1 border-warning/25 bg-warning/10 text-warning text-xs dark:border-warning/30 dark:bg-warning/5"
              >
                <CrownIcon className="size-3" /> 主要:{primary.name}
              </Badge>
            )}
          </>
        }
        actions={
          <>
            <Button asChild size="sm" variant="outline">
              <Link href="/reverse/binary" prefetch={false}>
                <FileDigitIcon /> 二进制分析
              </Link>
            </Button>
            <Button size="sm" variant="outline" onClick={refresh} disabled={loading}>
              <RefreshCwIcon className={cn(loading && "animate-spin")} /> 刷新
            </Button>
          </>
        }
      />

      {/* ---- 小队总览 ---- */}
      <div className="grid gap-2.5 sm:grid-cols-2 xl:grid-cols-4">
        {agents.length === 0 ? (
          <p className="col-span-full text-muted-foreground text-sm">
            {loading ? "加载小队成员…" : "暂无 Agent 配置。"}
          </p>
        ) : (
          agents.map((a) => (
            <Card key={a.key} className="gap-0 py-0">
              <CardContent className="flex items-center gap-2.5 px-3 py-2.5">
                <div className="flex size-9 shrink-0 items-center justify-center rounded-md bg-muted/60">
                  <AgentLogo agentKey={a.key} className="size-5" />
                </div>
                <div className="min-w-0">
                  <div className="flex items-center gap-1.5">
                    <span className="truncate font-medium text-sm">{a.name}</span>
                    {a.is_primary && <CrownIcon className="size-3.5 shrink-0 text-warning" />}
                  </div>
                  <div className="flex items-center gap-1 truncate text-[11px] text-muted-foreground">
                    {agentReadiness(a)}
                    {a.last_check_at ? (
                      <>
                        <span className="mx-0.5">·</span>
                        {a.last_check_ok ? "连接正常" : "连接失败"}
                      </>
                    ) : null}
                  </div>
                </div>
                <span
                  className={cn(
                    "ml-auto size-2 shrink-0 rounded-full",
                    !a.enabled && "bg-muted-foreground/40",
                    a.enabled && !a.last_check_at && "bg-muted-foreground/40",
                    a.enabled && a.last_check_at && a.last_check_ok && "bg-success",
                    a.enabled && a.last_check_at && !a.last_check_ok && "bg-destructive",
                  )}
                />
              </CardContent>
            </Card>
          ))
        )}
      </div>

      {/* ---- 群聊分发 ---- */}
      <Card className="flex min-h-[460px] flex-col gap-0 py-0">
        <div className="flex flex-wrap items-center gap-2 border-b px-4 py-2.5">
          <UsersIcon className="size-4 text-primary" />
          <CardTitle className="font-medium text-sm">小队群聊</CardTitle>
          <span className="text-muted-foreground text-xs">
            {mode === "relay"
              ? "接力:主 Agent 先出计划 → 成员依次带上全队进展执行 → 主 Agent 最终决策;每个人的思考与输出都实时发到群里"
              : "并发:一条消息分发给选中的 Agent,各自独立执行"}
          </span>
          {running && (
            <Badge
              variant="outline"
              className="ml-auto gap-1 border-info/25 bg-info/10 text-[11px] text-info dark:border-info/30 dark:bg-info/5"
            >
              <Loader2Icon className="size-3 animate-spin" /> 执行中
            </Badge>
          )}
          {running && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-7 px-2.5"
              onClick={stopAll}
              disabled={stopping}
            >
              {stopping ? <Loader2Icon className="animate-spin" /> : <SquareIcon />} 停止全部
            </Button>
          )}
        </div>

        <div ref={feedRef} className="min-h-0 flex-1 overflow-y-auto px-4 py-3">
          {messages.length === 0 ? (
            <SectionEmpty
              icon={BotIcon}
              title="还没有对话"
              description="写下任务(比如:识别这个样本的加壳方式并给出脱壳思路),发给小队。"
              className="py-14"
            />
          ) : (
            <div className="flex flex-col">
              {messages.map((m) => {
                if (m.role === "user") {
                  const fname = m.session_id > 0 ? sessionName.get(m.session_id) : undefined;
                  return (
                    <div key={m.id} className="flex justify-end py-1">
                      <div className="max-w-[85%] rounded-lg bg-primary px-3 py-2 text-primary-foreground text-sm">
                        <div className="whitespace-pre-wrap break-words">{m.content}</div>
                        {fname && (
                          <div className="mt-1 flex items-center gap-1 text-[11px] opacity-80">
                            <FileDigitIcon className="size-3" />
                            上下文文件:{fname}
                          </div>
                        )}
                      </div>
                    </div>
                  );
                }
                const agent = agents.find((a) => a.key === m.agent_key);
                return (
                  <div key={m.id} className="flex gap-2 py-1.5">
                    <AgentLogo agentKey={m.agent_key} className="mt-0.5 size-5 shrink-0" />
                    <div
                      className={cn(
                        "min-w-0 flex-1",
                        m.phase === "decision" && "rounded-md border border-warning/30 bg-warning/5 p-2",
                      )}
                    >
                      <div className="flex items-center gap-2 text-xs">
                        <span className="font-medium">{agent?.name ?? m.agent_key}</span>
                        <PhaseBadge phase={m.phase} />
                        <StatusBadge status={m.status} />
                        <span className="ml-auto font-mono text-[11px] text-muted-foreground tabular-nums">
                          {fmtTime(m.finished_at ?? m.created_at)}
                        </span>
                      </div>
                      {m.output && (
                        <pre className="mt-1 max-h-80 overflow-auto whitespace-pre-wrap break-words rounded-md bg-muted/50 p-2 text-xs">
                          {m.output}
                        </pre>
                      )}
                      {m.error && <p className="mt-1 text-destructive text-xs">✗ {m.error}</p>}
                      {m.status === "running" && m.output && (
                        <p className="mt-1 flex items-center gap-1.5 text-[11px] text-muted-foreground">
                          <Loader2Icon className="size-3 animate-spin" />
                          仍在执行,输出实时同步中…
                        </p>
                      )}
                      {!m.output && !m.error && (m.status === "pending" || m.status === "running") && (
                        <p className="mt-1 flex items-center gap-1.5 text-muted-foreground text-xs">
                          <Loader2Icon className="size-3 animate-spin" />
                          {m.status === "pending" ? "排队中…" : "执行中…(CLI Agent 可能需要几十秒)"}
                        </p>
                      )}
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>

        <div className="border-t p-3">
          <div className="mb-2 flex flex-wrap items-center gap-2 text-xs">
            <span className="text-muted-foreground">模式:</span>
            <Select value={mode} onValueChange={(v) => setMode(v as "relay" | "broadcast")}>
              <SelectTrigger className="h-7 w-40 text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="relay">接力 · 主脑决策</SelectItem>
                <SelectItem value="broadcast">并发 · 各自回答</SelectItem>
              </SelectContent>
            </Select>
            {mode === "relay" && (
              <span className="text-muted-foreground">
                主指挥:<span className="text-warning">{primary?.name ?? "未设置"}</span>
                (计划与最终决策由它负责)
              </span>
            )}
            <span className="mx-1 h-4 w-px bg-border" />
            <span className="text-muted-foreground">分发目标:</span>
            {canRun.length === 0 ? (
              <span className="text-muted-foreground">先在下方管理区启用并配置 Agent</span>
            ) : (
              canRun.map((a) => (
                <label key={a.key} className="flex cursor-pointer items-center gap-1">
                  <input
                    type="checkbox"
                    className="size-3.5 accent-primary"
                    checked={targets.includes(a.key)}
                    onChange={() => toggleTarget(a.key)}
                  />
                  <AgentLogo agentKey={a.key} className="size-3.5" />
                  {a.name}
                </label>
              ))
            )}
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="h-6 px-1.5 text-[11px]"
              onClick={() => setTargets(canRun.map((a) => a.key))}
            >
              全选
            </Button>
            <div className="ml-auto flex items-center gap-1.5">
              <span className="text-muted-foreground">文件上下文:</span>
              <Select value={String(sessionId)} onValueChange={(v) => setSessionId(Number(v))}>
                <SelectTrigger className="h-7 w-56 text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="0">无(纯对话)</SelectItem>
                  {sessions.map((s) => (
                    <SelectItem key={s.id} value={String(s.id)}>
                      {s.file_name}({fmtBytes(s.file_size)})
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>
          <div className="flex items-end gap-2">
            <Textarea
              rows={2}
              className="min-h-[56px] flex-1 resize-none"
              placeholder={
                running
                  ? "小队正在执行,可稍候再发…"
                  : "给小队下任务,如:这个文件疑似加壳,分析入口点和节区特征,给出脱壳思路与下一步断点建议(接力模式下主 Agent 先出计划、成员依次接力、最后由主 Agent 汇总决策)。Enter 发送,Shift+Enter 换行"
              }
              value={input}
              onChange={(e) => setInput(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
                  e.preventDefault();
                  void send();
                }
              }}
            />
            <Button
              type="button"
              onClick={() => void send()}
              disabled={sending || running || !input.trim() || targets.length === 0}
            >
              {sending ? <Loader2Icon className="animate-spin" /> : <SendIcon />}{" "}
              {mode === "relay" ? "下发任务" : "群发"}
            </Button>
          </div>
        </div>
      </Card>

      {/* ---- 逆向 Agent 管理 ---- */}
      <Card className="gap-3">
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-sm">
            <TerminalIcon className="size-4 text-primary" />
            逆向 Agent 管理
          </CardTitle>
          <CardDescription className="text-xs">
            每个 Agent 都是一条本机 CLI 调用:测试连接验证「装没装/能不能跑」,匹配验证确认「它确实是对应产品」;
            调用命令按 argv 执行,可用 {`{prompt}`} 占位符控制消息传参位置
          </CardDescription>
        </CardHeader>
        <CardContent className="grid gap-3">
          {agents.map((a) => (
            <ManagerRow
              key={a.key}
              agent={a}
              onSave={saveAgent}
              onDetect={detectAgent}
              onCheck={checkAgent}
              onVerify={verifyAgent}
              onPrimary={primaryAgent}
            />
          ))}
        </CardContent>
      </Card>
    </div>
  );
}
