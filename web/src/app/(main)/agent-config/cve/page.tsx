"use client";

import * as React from "react";

import Link from "next/link";

import {
  ArrowUpRightIcon,
  CheckCircle2Icon,
  ChevronDownIcon,
  CircleDashedIcon,
  DownloadIcon,
  ExternalLinkIcon,
  HelpCircleIcon,
  KeyRoundIcon,
  Loader2Icon,
  MessageSquareIcon,
  RefreshCwIcon,
  ScanSearchIcon,
  ShieldQuestionIcon,
  SparklesIcon,
  Trash2Icon,
  XCircleIcon,
} from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ScrollArea } from "@/components/ui/scroll-area";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Separator } from "@/components/ui/separator";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { api } from "@/lib/api";
import type { CVEAssessment, CVEEntry, CVESettings } from "@/lib/types";
import { cn } from "@/lib/utils";

const PAGE_SIZE = 50;

const SEVERITY_COLOR: Record<string, string> = {
  CRITICAL: "border-red-600 text-red-600 dark:text-red-500",
  HIGH: "border-orange-600 text-orange-600 dark:text-orange-500",
  MEDIUM: "border-amber-600 text-amber-600 dark:text-amber-500",
  LOW: "border-emerald-600 text-emerald-600 dark:text-emerald-500",
  NONE: "border-muted-foreground text-muted-foreground",
};

// 研判结论 → 文案与配色。空 verdict 表示还没出结论。
const VERDICT_META: Record<string, { label: string; icon: typeof CheckCircle2Icon; cls: string }> = {
  fitting: {
    label: "适配当前场景",
    icon: CheckCircle2Icon,
    cls: "border-emerald-600 text-emerald-600 dark:text-emerald-500",
  },
  not_fitting: {
    label: "不适配",
    icon: XCircleIcon,
    cls: "border-rose-600 text-rose-600 dark:text-rose-500",
  },
  inconclusive: {
    label: "无法判断",
    icon: HelpCircleIcon,
    cls: "border-amber-600 text-amber-600 dark:text-amber-500",
  },
  "": { label: "待研判", icon: CircleDashedIcon, cls: "border-muted-foreground text-muted-foreground" },
};

const STATUS_LABEL: Record<string, string> = {
  pending: "排队中",
  running: "研判中",
  completed: "已结束",
  failed: "失败",
  stopped: "已中断",
};

function fmtDate(s?: string | null) {
  if (!s) return "—";
  const d = new Date(s);
  if (Number.isNaN(d.getTime())) return "—";
  return d.toLocaleDateString("zh-CN", { year: "numeric", month: "2-digit", day: "2-digit" });
}

function fmtTime(s?: string | null) {
  if (!s) return "—";
  const d = new Date(s);
  if (Number.isNaN(d.getTime())) return "—";
  return d.toLocaleString("zh-CN", {
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  });
}

function severityClass(sev?: string) {
  return SEVERITY_COLOR[(sev ?? "").toUpperCase()] ?? "border-muted-foreground text-muted-foreground";
}

function VerdictBadge({ verdict, className }: { verdict: string; className?: string }) {
  const meta = VERDICT_META[verdict] ?? VERDICT_META[""];
  const Icon = meta.icon;
  return (
    <Badge variant="outline" className={cn("gap-1 text-[10px]", meta.cls, className)}>
      <Icon className="size-3" />
      {meta.label}
    </Badge>
  );
}

export default function CVEPage() {
  // ---- 列表 ----
  const [entries, setEntries] = React.useState<CVEEntry[]>([]);
  const [total, setTotal] = React.useState(0);
  const [mirrorTotal, setMirrorTotal] = React.useState(0);
  const [q, setQ] = React.useState("");
  const [product, setProduct] = React.useState("");
  const [severity, setSeverity] = React.useState("all");
  const [sort, setSort] = React.useState("latest"); // 默认按发布时间倒序：打开即看最新漏洞
  const [offset, setOffset] = React.useState(0);
  const [loading, setLoading] = React.useState(false);
  const [syncing, setSyncing] = React.useState(false);
  const [selectedID, setSelectedID] = React.useState<string | null>(null);

  // ---- 研判 ----
  const [assessments, setAssessments] = React.useState<CVEAssessment[]>([]);
  const [historyOpen, setHistoryOpen] = React.useState(true);
  const [target, setTarget] = React.useState("");
  const [demand, setDemand] = React.useState("");
  const [submitting, setSubmitting] = React.useState(false);
  const [activeAssessment, setActiveAssessment] = React.useState<CVEAssessment | null>(null);

  // ---- 导入 ----
  const [importOpen, setImportOpen] = React.useState(false);
  const [importMode, setImportMode] = React.useState<"product" | "keyword" | "cve_ids">("product");
  const [impProduct, setImpProduct] = React.useState("");
  const [impVersion, setImpVersion] = React.useState("");
  const [impKeyword, setImpKeyword] = React.useState("");
  const [impIDs, setImpIDs] = React.useState("");
  const [impSeverity, setImpSeverity] = React.useState("all");
  const [impMax, setImpMax] = React.useState("50");
  const [importing, setImporting] = React.useState(false);

  // ---- 设置 ----
  const [settings, setSettings] = React.useState<CVESettings | null>(null);
  const [apiKey, setApiKey] = React.useState("");
  const [savingKey, setSavingKey] = React.useState(false);

  const load = React.useCallback(
    (opts: { keepSelection?: boolean } = {}) => {
      setLoading(true);
      api
        .cveList({ q, product, severity, sort, offset, size: PAGE_SIZE })
        .then((r) => {
          setEntries(r.entries);
          setTotal(r.total);
          setMirrorTotal(r.mirror_total);
          // 打开页面即展开最新一条：首次加载自动选中列表第一条。
          if (!opts.keepSelection) {
            setSelectedID((cur) => cur ?? r.entries[0]?.cve_id ?? null);
          }
        })
        .catch((e) => toast.error("加载失败：" + (e as Error).message))
        .finally(() => setLoading(false));
    },
    [q, product, severity, sort, offset],
  );

  React.useEffect(() => {
    load();
  }, [load]);

  const loadAssessments = React.useCallback(async () => {
    try {
      setAssessments(await api.cveAssessments("", 30));
    } catch {
      // 轮询失败保持上次结果，不打断页面。
    }
  }, []);

  React.useEffect(() => {
    void loadAssessments();
    api
      .cveSettings()
      .then(setSettings)
      .catch(() => {
        // API Key 设置读不到不影响列表与研判。
      });
  }, [loadAssessments]);

  // 有研判在跑时轮询结论。
  React.useEffect(() => {
    const live = assessments.some((a) => a.status === "pending" || a.status === "running");
    if (!live) return;
    const t = setInterval(() => void loadAssessments(), 3000);
    return () => clearInterval(t);
  }, [assessments, loadAssessments]);

  const selected = React.useMemo(() => entries.find((e) => e.cve_id === selectedID) ?? null, [entries, selectedID]);
  const selectedHistory = React.useMemo(
    () => (selected ? assessments.filter((a) => a.cve_id === selected.cve_id) : []),
    [assessments, selected],
  );

  function applyFilter() {
    setOffset(0);
    setSelectedID(null);
    load();
  }

  async function removeEntry(e: CVEEntry) {
    try {
      await api.cveDelete(e.cve_id);
      toast.success(`已删除 ${e.cve_id}`);
      setSelectedID(null);
      load({ keepSelection: true });
    } catch (err) {
      toast.error("删除失败：" + (err as Error).message);
    }
  }

  async function submitAssessment() {
    if (!selected) return;
    if (!target.trim() && !demand.trim()) {
      toast.error("请至少填写目标网站或诉求");
      return;
    }
    setSubmitting(true);
    try {
      const r = await api.createCVEAssessment({
        cve_id: selected.cve_id,
        target: target.trim(),
        request: demand.trim(),
      });
      setActiveAssessment(r.assessment);
      void loadAssessments();
      toast.success(r.created ? "已派给 CVE 研判 Agent，结论稍后出现在历史记录" : "该目标已有进行中的研判");
    } catch (e) {
      toast.error("发起研判失败：" + (e as Error).message);
    } finally {
      setSubmitting(false);
    }
  }

  // 一键把最近 7 天发布的公开漏洞同步进本地镜像，列表默认按发布时间倒序，
  // 打开页面即看到最新的一批。
  async function syncLatest() {
    setSyncing(true);
    try {
      const r = await api.cveImport({ latest: true, days: 7, max_results: 200 });
      toast.success(`同步 ${r.imported} 条最新漏洞，镜像共 ${r.mirror_total} 条`);
      setOffset(0);
      setSort("latest");
      load({ keepSelection: true });
    } catch (e) {
      toast.error("同步失败：" + (e as Error).message);
    } finally {
      setSyncing(false);
    }
  }

  async function runImport() {
    setImporting(true);
    try {
      const body: Parameters<typeof api.cveImport>[0] = {
        max_results: Math.max(1, Math.min(2000, Number(impMax) || 50)),
      };
      if (impSeverity !== "all") body.severity = impSeverity;
      if (importMode === "product") {
        if (!impProduct.trim()) {
          toast.error("请填写产品名");
          return;
        }
        body.product = impProduct.trim();
        if (impVersion.trim()) body.version = impVersion.trim();
      } else if (importMode === "keyword") {
        if (!impKeyword.trim()) {
          toast.error("请填写关键字");
          return;
        }
        body.keyword = impKeyword.trim();
      } else {
        const ids = impIDs
          .split(/[\s,;]+/)
          .map((s) => s.trim())
          .filter(Boolean);
        if (ids.length === 0) {
          toast.error("请填写至少一个 CVE 编号");
          return;
        }
        body.cve_ids = ids;
      }
      const r = await api.cveImport(body);
      toast.success(`导入 ${r.imported} 条，镜像共 ${r.mirror_total} 条`);
      setImportOpen(false);
      setOffset(0);
      load({ keepSelection: true });
    } catch (e) {
      toast.error("导入失败：" + (e as Error).message);
    } finally {
      setImporting(false);
    }
  }

  async function saveKey() {
    setSavingKey(true);
    try {
      const s = await api.cveSaveSettings(apiKey.trim());
      setSettings(s);
      setApiKey("");
      toast.success("已保存 NVD API Key");
    } catch (e) {
      toast.error("保存失败：" + (e as Error).message);
    } finally {
      setSavingKey(false);
    }
  }

  const pageNo = Math.floor(offset / PAGE_SIZE) + 1;
  const pageCount = Math.max(1, Math.ceil(total / PAGE_SIZE));

  return (
    <div className="flex flex-1 flex-col gap-4 md:gap-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold tracking-tight">CVE 漏洞库</h1>
          <p className="text-muted-foreground text-sm">
            公开漏洞镜像（NVD）· 挑一条漏洞 + 给出目标与诉求，交给 CVE 研判 Agent 判定是否适配
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Badge variant="outline" className="font-mono text-xs">
            镜像 {mirrorTotal} 条
          </Badge>
          <Button size="sm" variant="outline" onClick={() => load({ keepSelection: true })} disabled={loading}>
            <RefreshCwIcon className={cn(loading && "animate-spin")} /> 刷新
          </Button>
          <Button size="sm" variant="outline" onClick={syncLatest} disabled={syncing}>
            {syncing ? <Loader2Icon className="animate-spin" /> : <SparklesIcon />} 同步最新
          </Button>
          <Button size="sm" onClick={() => setImportOpen(true)}>
            <DownloadIcon /> 从 NVD 导入
          </Button>
        </div>
      </div>

      {/* ---- 历史记录（顶部，可折叠） ---- */}
      <Card className="gap-0 py-0">
        <Collapsible open={historyOpen} onOpenChange={setHistoryOpen}>
          <CollapsibleTrigger asChild>
            <button
              type="button"
              className="hover:bg-muted/40 flex w-full items-center gap-2 px-4 py-3 text-left transition"
            >
              <ChevronDownIcon className={cn("size-4 shrink-0 transition-transform", !historyOpen && "-rotate-90")} />
              <CardTitle className="text-sm font-medium">研判历史</CardTitle>
              <span className="text-muted-foreground text-xs">
                {assessments.length > 0 ? `最近 ${assessments.length} 条` : "暂无记录"}
              </span>
              <div className="ml-auto flex items-center gap-1.5">
                {(["fitting", "not_fitting", "inconclusive"] as const).map((v) => {
                  const n = assessments.filter((a) => a.verdict === v).length;
                  if (n === 0) return null;
                  return (
                    <span key={v} className="text-muted-foreground text-[11px]">
                      {VERDICT_META[v].label} {n}
                    </span>
                  );
                })}
              </div>
            </button>
          </CollapsibleTrigger>
          <CollapsibleContent>
            {assessments.length === 0 ? (
              <p className="text-muted-foreground border-t px-4 py-4 text-sm">
                还没有研判记录。在下方挑一条漏洞，填目标与诉求后点「发给 AI 研判」，结论会出现在这里。
              </p>
            ) : (
              <div className="max-h-56 divide-y overflow-y-auto border-t">
                {assessments.map((a) => {
                  const live = a.status === "pending" || a.status === "running";
                  return (
                    <div key={a.id} className="flex flex-wrap items-center gap-2 px-4 py-2 text-sm">
                      <code className="font-mono text-xs font-semibold">{a.cve_id}</code>
                      <VerdictBadge verdict={a.verdict} />
                      {live && (
                        <Badge variant="outline" className="gap-1 text-[10px]">
                          <Loader2Icon className="size-3 animate-spin" />
                          {STATUS_LABEL[a.status]}
                        </Badge>
                      )}
                      {a.status === "failed" || a.status === "stopped" ? (
                        <Badge variant="outline" className="text-[10px] text-muted-foreground">
                          {STATUS_LABEL[a.status]}
                        </Badge>
                      ) : null}
                      <span className="text-muted-foreground min-w-0 truncate text-xs">{a.target || "未填目标"}</span>
                      <span className="text-muted-foreground/70 ml-auto font-mono text-[11px]">
                        {fmtTime(a.created_at)}
                      </span>
                      <Button
                        size="sm"
                        variant="ghost"
                        className="h-6 px-2 text-xs"
                        onClick={() => setActiveAssessment(a)}
                        disabled={!a.summary && !a.evidence && !live}
                      >
                        看结论
                      </Button>
                      {a.conversation_id ? (
                        <Button asChild size="sm" variant="ghost" className="h-6 px-2 text-xs">
                          <Link href={`/chat?c=${a.conversation_id}`} prefetch={false}>
                            <MessageSquareIcon className="size-3" /> 会话
                          </Link>
                        </Button>
                      ) : null}
                    </div>
                  );
                })}
              </div>
            )}
          </CollapsibleContent>
        </Collapsible>
      </Card>

      {/* ---- 主体：左列表 / 右详情+复现 ---- */}
      <div className="grid min-h-0 flex-1 gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(360px,520px)]">
        {/* 左：筛选 + 列表 */}
        <div className="flex min-h-0 flex-col gap-3">
          <div className="flex flex-wrap items-end gap-2 rounded-lg border p-3">
            <div className="grid gap-1">
              <Label htmlFor="cve-q" className="text-[11px] text-muted-foreground">
                关键字
              </Label>
              <Input
                id="cve-q"
                className="h-8 w-44"
                placeholder="deserialization / SQL injection"
                value={q}
                onChange={(e) => setQ(e.target.value)}
                onKeyDown={(e) => e.key === "Enter" && applyFilter()}
              />
            </div>
            <div className="grid gap-1">
              <Label htmlFor="cve-product" className="text-[11px] text-muted-foreground">
                产品
              </Label>
              <Input
                id="cve-product"
                className="h-8 w-32"
                placeholder="log4j / nginx"
                value={product}
                onChange={(e) => setProduct(e.target.value)}
                onKeyDown={(e) => e.key === "Enter" && applyFilter()}
              />
            </div>
            <div className="grid gap-1">
              <Label className="text-[11px] text-muted-foreground">严重度</Label>
              <Select
                value={severity}
                onValueChange={(v) => {
                  setSeverity(v);
                  setOffset(0);
                }}
              >
                <SelectTrigger className="h-8 w-28">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">全部</SelectItem>
                  <SelectItem value="CRITICAL">Critical</SelectItem>
                  <SelectItem value="HIGH">High</SelectItem>
                  <SelectItem value="MEDIUM">Medium</SelectItem>
                  <SelectItem value="LOW">Low</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div className="grid gap-1">
              <Label className="text-[11px] text-muted-foreground">排序</Label>
              <Select
                value={sort}
                onValueChange={(v) => {
                  setSort(v);
                  setOffset(0);
                }}
              >
                <SelectTrigger className="h-8 w-28">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="latest">最新发布</SelectItem>
                  <SelectItem value="cvss">CVSS 最高</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <Button size="sm" className="h-8" onClick={applyFilter}>
              <ScanSearchIcon /> 检索
            </Button>
          </div>

          <ScrollArea className="min-h-[320px] flex-1 rounded-lg border">
            {loading && entries.length === 0 ? (
              <p className="text-muted-foreground p-6 text-sm">加载中…</p>
            ) : entries.length === 0 ? (
              <p className="text-muted-foreground p-6 text-sm">
                本地镜像暂无匹配记录。点「从 NVD 导入」，按产品名或关键字拉取一批公开漏洞。
              </p>
            ) : (
              <div className="divide-y">
                {entries.map((e) => {
                  const active = e.cve_id === selectedID;
                  const hist = assessments.find((a) => a.cve_id === e.cve_id && a.verdict);
                  return (
                    <button
                      key={e.cve_id}
                      type="button"
                      onClick={() => setSelectedID(e.cve_id)}
                      className={cn(
                        "flex w-full flex-col gap-1 p-3 text-left transition",
                        active ? "bg-muted" : "hover:bg-muted/50",
                      )}
                    >
                      <div className="flex flex-wrap items-center gap-2">
                        <code className="font-mono text-sm font-semibold">{e.cve_id}</code>
                        {e.severity && (
                          <Badge variant="outline" className={cn("text-[10px] uppercase", severityClass(e.severity))}>
                            {e.severity}
                          </Badge>
                        )}
                        <span className="text-muted-foreground text-xs">CVSS {e.cvss_score.toFixed(1)}</span>
                        {hist && <VerdictBadge verdict={hist.verdict} />}
                        <span className="text-muted-foreground ml-auto text-xs">{fmtDate(e.published)}</span>
                      </div>
                      <p className="text-muted-foreground line-clamp-2 text-sm leading-relaxed">{e.description}</p>
                    </button>
                  );
                })}
              </div>
            )}
          </ScrollArea>

          <div className="flex items-center justify-between text-xs">
            <span className="text-muted-foreground">
              共 {total} 条匹配 · 第 {pageNo} / {pageCount} 页
            </span>
            <div className="flex gap-2">
              <Button
                size="sm"
                variant="outline"
                disabled={offset <= 0 || loading}
                onClick={() => setOffset(Math.max(0, offset - PAGE_SIZE))}
              >
                上一页
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={offset + PAGE_SIZE >= total || loading}
                onClick={() => setOffset(offset + PAGE_SIZE)}
              >
                下一页
              </Button>
            </div>
          </div>
        </div>

        {/* 右：详情 + 复现（发给 AI） */}
        <ScrollArea className="min-h-[320px] rounded-lg border">
          {!selected ? (
            <p className="text-muted-foreground p-6 text-sm">左侧挑一条漏洞，这里会展开详情与研判入口。</p>
          ) : (
            <div className="flex flex-col gap-4 p-4">
              <div className="flex flex-wrap items-center gap-2">
                <code className="font-mono text-base font-semibold">{selected.cve_id}</code>
                {selected.severity && (
                  <Badge variant="outline" className={cn("text-[10px] uppercase", severityClass(selected.severity))}>
                    {selected.severity}
                  </Badge>
                )}
                <span className="text-muted-foreground text-xs">CVSS {selected.cvss_score.toFixed(1)}</span>
                <span className="text-muted-foreground ml-auto text-[11px]">发布 {fmtDate(selected.published)}</span>
              </div>

              <div className="grid gap-1.5">
                <Label className="text-[11px] text-muted-foreground">漏洞描述</Label>
                <p className="text-sm leading-relaxed whitespace-pre-wrap">{selected.description || "—"}</p>
              </div>

              <div className="grid gap-1.5">
                <Label className="text-[11px] text-muted-foreground">
                  受影响组件 / 版本（CPE {selected.cpe.length}）
                </Label>
                <div className="flex max-h-40 flex-col gap-1 overflow-y-auto">
                  {selected.cpe.length === 0 ? (
                    <span className="text-muted-foreground text-sm">—</span>
                  ) : (
                    selected.cpe.slice(0, 40).map((c) => (
                      <code key={c} className="bg-muted rounded px-2 py-1 font-mono text-[11px] break-all">
                        {c}
                      </code>
                    ))
                  )}
                </div>
              </div>

              {selected.refs.length > 0 && (
                <div className="grid gap-1.5">
                  <Label className="text-[11px] text-muted-foreground">参考链接</Label>
                  <div className="flex flex-col gap-1">
                    {selected.refs.slice(0, 10).map((r) => (
                      <a
                        key={r}
                        href={r}
                        target="_blank"
                        rel="noreferrer"
                        className="text-primary inline-flex items-center gap-1 text-xs break-all hover:underline"
                      >
                        <ExternalLinkIcon className="size-3 shrink-0" />
                        {r}
                      </a>
                    ))}
                  </div>
                </div>
              )}

              <Separator />

              {/* ---- 复现：发给 AI 研判 ---- */}
              <div className="grid gap-3">
                <div className="flex items-center gap-2">
                  <ShieldQuestionIcon className="size-4 text-purple-600 dark:text-purple-400" />
                  <span className="text-sm font-medium">发给 AI 研判（复现）</span>
                </div>
                <p className="text-muted-foreground text-xs leading-relaxed">
                  把目标网站和你的诉求发过去，CVE 研判 Agent 会核实组件/版本是否落在受影响区间、前置条件是否成立，
                  再回来告诉你这条漏洞是否适配当前场景。
                </p>
                <div className="grid gap-1.5">
                  <Label htmlFor="cve-target" className="text-[11px] text-muted-foreground">
                    目标网站
                  </Label>
                  <Input
                    id="cve-target"
                    placeholder="如 https://example.com 或 10.0.0.5:8443"
                    value={target}
                    onChange={(e) => setTarget(e.target.value)}
                  />
                </div>
                <div className="grid gap-1.5">
                  <Label htmlFor="cve-demand" className="text-[11px] text-muted-foreground">
                    诉求
                  </Label>
                  <Textarea
                    id="cve-demand"
                    rows={3}
                    placeholder="如：判断该站点的 Spring 是否落入受影响区间，能否在不破坏数据的前提下验证反序列化入口"
                    value={demand}
                    onChange={(e) => setDemand(e.target.value)}
                  />
                </div>
                <div className="flex items-center gap-2">
                  <Button size="sm" onClick={submitAssessment} disabled={submitting}>
                    {submitting ? <Loader2Icon className="animate-spin" /> : <ArrowUpRightIcon />}
                    发给 AI 研判
                  </Button>
                  {activeAssessment?.conversation_id && (
                    <Button asChild size="sm" variant="outline">
                      <Link href={`/chat?c=${activeAssessment.conversation_id}`} prefetch={false}>
                        <MessageSquareIcon /> 查看研判会话
                      </Link>
                    </Button>
                  )}
                </div>
              </div>

              {selectedHistory.length > 0 && (
                <>
                  <Separator />
                  <div className="grid gap-2">
                    <Label className="text-[11px] text-muted-foreground">
                      这条漏洞的历史研判（{selectedHistory.length}）
                    </Label>
                    {selectedHistory.map((a) => (
                      <button
                        key={a.id}
                        type="button"
                        onClick={() => setActiveAssessment(a)}
                        className="hover:bg-muted/50 flex flex-col gap-1 rounded-md border p-2 text-left transition"
                      >
                        <div className="flex flex-wrap items-center gap-2">
                          <VerdictBadge verdict={a.verdict} />
                          <span className="text-muted-foreground text-[11px]">{fmtTime(a.created_at)}</span>
                          <span className="text-muted-foreground ml-auto truncate text-[11px]">
                            {a.target || "未填目标"}
                          </span>
                        </div>
                        {a.summary && (
                          <p className="text-muted-foreground line-clamp-2 text-xs leading-relaxed">{a.summary}</p>
                        )}
                      </button>
                    ))}
                  </div>
                </>
              )}

              <Separator />
              <Card className="bg-muted/40 py-3">
                <CardContent className="text-muted-foreground text-xs leading-relaxed">
                  镜像只提供公开漏洞信息（假设）。CVE 研判 Agent 只做最小化、非破坏性的版本与前置条件核实，
                  不改任何漏洞记录；结论为「适配」也只代表条件成立，不等于已可利用。
                </CardContent>
              </Card>

              <Button variant="outline" size="sm" onClick={() => removeEntry(selected)}>
                <Trash2Icon className="text-destructive" /> 从镜像删除
              </Button>
            </div>
          )}
        </ScrollArea>
      </div>

      {/* ---- 导入抽屉 ---- */}
      <Sheet open={importOpen} onOpenChange={setImportOpen}>
        <SheetContent side="right" className="w-full data-[side=right]:sm:max-w-lg">
          <SheetHeader>
            <SheetTitle>从 NVD 导入公开漏洞</SheetTitle>
            <SheetDescription>
              按产品 / 关键字 / CVE 编号从 NVD 2.0 拉取并写入本地镜像。无 API Key 时受 NVD 速率限制。
            </SheetDescription>
          </SheetHeader>
          <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-4 pb-6">
            <Tabs value={importMode} onValueChange={(v) => setImportMode(v as typeof importMode)}>
              <TabsList>
                <TabsTrigger value="product">按产品</TabsTrigger>
                <TabsTrigger value="keyword">按关键字</TabsTrigger>
                <TabsTrigger value="cve_ids">按编号</TabsTrigger>
              </TabsList>
              <TabsContent value="product" className="grid gap-3 pt-3">
                <div className="grid gap-1.5">
                  <Label htmlFor="imp-product">产品名（必填）</Label>
                  <Input
                    id="imp-product"
                    placeholder="如 log4j / apache httpd / spring"
                    value={impProduct}
                    onChange={(e) => setImpProduct(e.target.value)}
                  />
                </div>
                <div className="grid gap-1.5">
                  <Label htmlFor="imp-version">版本（可选）</Label>
                  <Input
                    id="imp-version"
                    placeholder="如 2.14.1；留空表示该产品全部版本"
                    value={impVersion}
                    onChange={(e) => setImpVersion(e.target.value)}
                  />
                </div>
              </TabsContent>
              <TabsContent value="keyword" className="grid gap-3 pt-3">
                <div className="grid gap-1.5">
                  <Label htmlFor="imp-keyword">关键字（必填）</Label>
                  <Input
                    id="imp-keyword"
                    placeholder="如 remote code execution / deserialization"
                    value={impKeyword}
                    onChange={(e) => setImpKeyword(e.target.value)}
                  />
                </div>
              </TabsContent>
              <TabsContent value="cve_ids" className="grid gap-3 pt-3">
                <div className="grid gap-1.5">
                  <Label htmlFor="imp-ids">CVE 编号（逗号或换行分隔）</Label>
                  <Input
                    id="imp-ids"
                    placeholder="CVE-2021-44228, CVE-2022-22965"
                    value={impIDs}
                    onChange={(e) => setImpIDs(e.target.value)}
                  />
                </div>
              </TabsContent>
            </Tabs>

            <Separator />

            <div className="grid grid-cols-2 gap-3">
              <div className="grid gap-1.5">
                <Label className="text-xs text-muted-foreground">严重度过滤</Label>
                <Select value={impSeverity} onValueChange={setImpSeverity}>
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="all">全部</SelectItem>
                    <SelectItem value="CRITICAL">Critical</SelectItem>
                    <SelectItem value="HIGH">High</SelectItem>
                    <SelectItem value="MEDIUM">Medium</SelectItem>
                    <SelectItem value="LOW">Low</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="imp-max" className="text-xs text-muted-foreground">
                  最多导入条数
                </Label>
                <Input
                  id="imp-max"
                  type="number"
                  min={1}
                  max={2000}
                  value={impMax}
                  onChange={(e) => setImpMax(e.target.value)}
                />
              </div>
            </div>

            <Button onClick={runImport} disabled={importing}>
              {importing ? <RefreshCwIcon className="animate-spin" /> : <DownloadIcon />}
              {importing ? "拉取中…" : "开始导入"}
            </Button>

            <Separator />

            <div className="grid gap-2">
              <div className="flex items-center gap-2 text-sm font-medium">
                <KeyRoundIcon className="size-4" /> NVD API Key（可选）
              </div>
              <p className="text-muted-foreground text-xs leading-relaxed">
                未填时受 NVD 未认证速率限制（约 5 次 / 30 秒）。填入 key 可显著提速大范围导入。
                {settings?.has_api_key && <span className="ml-1 font-mono">当前：{settings.nvd_api_key_masked}</span>}
              </p>
              <div className="flex items-end gap-2">
                <Input
                  id="nvd-key"
                  type="password"
                  className="flex-1"
                  placeholder={settings?.has_api_key ? "已设置，输入新值可覆盖" : "粘贴 NVD API Key"}
                  value={apiKey}
                  onChange={(e) => setApiKey(e.target.value)}
                />
                <Button size="sm" onClick={saveKey} disabled={savingKey}>
                  保存
                </Button>
              </div>
            </div>
          </div>
        </SheetContent>
      </Sheet>

      {/* ---- 结论抽屉 ---- */}
      <Sheet open={!!activeAssessment} onOpenChange={(v) => !v && setActiveAssessment(null)}>
        <SheetContent side="right" className="w-full data-[side=right]:sm:max-w-2xl">
          <SheetHeader>
            <SheetTitle className="flex items-center gap-2">
              <code className="font-mono">{activeAssessment?.cve_id ?? ""}</code>
              <VerdictBadge verdict={activeAssessment?.verdict ?? ""} />
            </SheetTitle>
            <SheetDescription>
              目标 {activeAssessment?.target || "—"} · {fmtTime(activeAssessment?.created_at)}
              {activeAssessment?.status ? ` · ${STATUS_LABEL[activeAssessment.status]}` : ""}
            </SheetDescription>
          </SheetHeader>
          <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-4 pb-6">
            {activeAssessment?.request && (
              <div className="grid gap-1.5">
                <Label className="text-xs text-muted-foreground">诉求</Label>
                <p className="text-sm whitespace-pre-wrap">{activeAssessment.request}</p>
              </div>
            )}
            <div className="grid gap-1.5">
              <Label className="text-xs text-muted-foreground">结论摘要</Label>
              <p className="text-sm leading-relaxed whitespace-pre-wrap">
                {activeAssessment?.summary || "（尚无结论，研判可能仍在进行）"}
              </p>
            </div>
            {activeAssessment?.evidence && (
              <div className="grid gap-1.5">
                <Label className="text-xs text-muted-foreground">核实依据</Label>
                <pre className="bg-muted rounded p-3 text-xs leading-relaxed whitespace-pre-wrap">
                  {activeAssessment.evidence}
                </pre>
              </div>
            )}
            {activeAssessment?.error && <p className="text-destructive text-xs">错误：{activeAssessment.error}</p>}
            <div className="flex gap-2 pt-2">
              {activeAssessment?.conversation_id && (
                <Button asChild variant="outline">
                  <Link href={`/chat?c=${activeAssessment.conversation_id}`} prefetch={false}>
                    <MessageSquareIcon /> 打开研判会话
                  </Link>
                </Button>
              )}
              <Button variant="ghost" onClick={() => setActiveAssessment(null)}>
                关闭
              </Button>
            </div>
          </div>
        </SheetContent>
      </Sheet>
    </div>
  );
}
