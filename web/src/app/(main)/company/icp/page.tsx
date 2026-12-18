"use client";

import * as React from "react";

import Link from "next/link";

import {
  AlertTriangleIcon,
  Building2Icon,
  CheckCircle2Icon,
  DatabaseIcon,
  DownloadIcon,
  ExternalLinkIcon,
  FileSearchIcon,
  GlobeIcon,
  Loader2Icon,
  NetworkIcon,
  SearchIcon,
  Settings2Icon,
  ShieldAlertIcon,
} from "lucide-react";
import { toast } from "sonner";

import { PageHeader } from "@/components/page-header";
import { SectionEmpty } from "@/components/section-empty";
import { StatCard } from "@/components/stat-card";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { api } from "@/lib/api";
import type { ICPDomain, ICPQueryResult, ICPSettings, ICPSyncResult } from "@/lib/types";
import { cn } from "@/lib/utils";

const EXAMPLES = ["tencent.com", "腾讯科技（深圳）有限公司", "粤ICP备05085222号"];

const MODE_LABEL: Record<string, string> = {
  company: "公司名称查询",
  domain: "域名查询",
  icp: "备案号查询",
  ip: "IP 查询",
};

// 数据来源分类色：权威备案=品牌青，外部检索=info 蓝，本地命中=success 绿，DNS/输入=中性。
const SOURCE_TONE: Record<string, string> = {
  "ICP 备案": "border-primary/40 bg-primary/10 text-primary",
  搜索引擎: "border-info/25 bg-info/10 text-info dark:border-info/30 dark:bg-info/5",
  "被动 DNS": "border-info/25 bg-info/10 text-info dark:border-info/30 dark:bg-info/5",
  本地资产: "border-success/25 bg-success/10 text-success dark:border-success/30 dark:bg-success/5",
  "DNS 解析": "border-border bg-muted text-muted-foreground",
  "DNS 探测": "border-border bg-muted text-muted-foreground",
  输入域名: "border-border bg-muted text-muted-foreground",
};

const SKELETON_KEYS = ["域名", "IP", "来源", "状态"];

export default function ICPLookupPage() {
  const [query, setQuery] = React.useState("");
  const [result, setResult] = React.useState<ICPQueryResult | null>(null);
  const [loading, setLoading] = React.useState(false);
  const [elapsed, setElapsed] = React.useState(0);
  const [selected, setSelected] = React.useState<Set<string>>(new Set());
  const [filter, setFilter] = React.useState("");
  const [companyName, setCompanyName] = React.useState("");
  const [syncing, setSyncing] = React.useState(false);
  const [syncResult, setSyncResult] = React.useState<ICPSyncResult | null>(null);
  const [settingsOpen, setSettingsOpen] = React.useState(false);

  React.useEffect(() => {
    if (!loading) return;
    const started = Date.now();
    setElapsed(0);
    const timer = setInterval(() => {
      setElapsed(Math.floor((Date.now() - started) / 1000));
    }, 500);
    return () => clearInterval(timer);
  }, [loading]);

  const runQuery = React.useCallback(async (value: string) => {
    const q = value.trim();
    if (!q) {
      toast.error("请输入公司名称、域名或 ICP 备案号");
      return;
    }
    setQuery(q);
    setLoading(true);
    setResult(null);
    setSyncResult(null);
    setSelected(new Set());
    setFilter("");
    setCompanyName("");
    try {
      const data = await api.icpQuery(q);
      setResult(data);
      setCompanyName(data.company || q);
      setSelected(new Set(data.domains.map((item) => item.domain)));
      if (data.sync) {
        const totalDomains = data.sync.assets.root_domain + data.sync.assets.subdomain;
        const failed = data.sync.failed_domains?.length ?? 0;
        if (failed > 0) {
          toast.warning(`已自动入库 ${totalDomains} 个域名 / ${data.sync.assets.ip} 个 IP，${failed} 个域名失败`);
        } else if (data.sync.errors.length > 0 || data.sync.warnings.length > 0) {
          toast.warning(`已自动入库 ${totalDomains} 个域名 / ${data.sync.assets.ip} 个 IP，但存在写入警告`);
        } else {
          toast.success(`已自动入库：域名 ${totalDomains} 个 / IP ${data.sync.assets.ip} 个`);
        }
      }
      if (data.domains.length === 0) {
        toast.info("查询完成，但没有发现已解析域名");
      }
    } catch (error) {
      toast.error(`查询失败：${(error as Error).message}`);
    } finally {
      setLoading(false);
    }
  }, []);

  const filteredDomains = React.useMemo(() => {
    if (!result) return [];
    const keyword = filter.trim().toLowerCase();
    if (!keyword) return result.domains;
    return result.domains.filter(
      (item) => item.domain.toLowerCase().includes(keyword) || item.ips.some((ip) => ip.includes(keyword)),
    );
  }, [result, filter]);

  const selectedDomains = React.useMemo(() => {
    if (!result) return [];
    return result.domains.filter((item) => selected.has(item.domain));
  }, [result, selected]);

  const toggleDomain = (domain: string) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(domain)) next.delete(domain);
      else next.add(domain);
      return next;
    });
  };

  const allFilteredSelected = filteredDomains.length > 0 && filteredDomains.every((item) => selected.has(item.domain));

  const toggleAllFiltered = () => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (allFilteredSelected) {
        for (const item of filteredDomains) next.delete(item.domain);
      } else {
        for (const item of filteredDomains) next.add(item.domain);
      }
      return next;
    });
  };

  const runSync = async () => {
    if (!result) return;
    if (!companyName.trim()) {
      toast.error("请填写要同步的企业名称");
      return;
    }
    if (selectedDomains.length === 0) {
      toast.error("请至少选择一个域名");
      return;
    }
    const record = result.records[0];
    setSyncing(true);
    setSyncResult(null);
    try {
      const data = await api.icpSync({
        company_name: companyName.trim(),
        icp: record?.icp ?? "",
        domains: selectedDomains.map((item) => ({ domain: item.domain, ips: item.ips })),
      });
      setSyncResult(data);
      const failed = new Set(data.failed_domains ?? []);
      setResult((prev) => {
        if (!prev) return prev;
        return {
          ...prev,
          domains: prev.domains.map((item) =>
            selected.has(item.domain) && !failed.has(item.domain) ? { ...item, existing: true } : item,
          ),
        };
      });
      const okDomains = data.assets.root_domain + data.assets.subdomain;
      const failedCount = data.failed_domains?.length ?? 0;
      if (failedCount > 0) {
        toast.warning(`同步完成：成功 ${okDomains} 个域名 / ${data.assets.ip} 个 IP，失败 ${failedCount} 个`);
      } else {
        toast.success(`同步完成：域名 ${okDomains} 个，IP ${data.assets.ip} 个`);
      }
    } catch (error) {
      toast.error(`同步失败：${(error as Error).message}`);
    } finally {
      setSyncing(false);
    }
  };

  const resolvedCount = result ? result.domains.filter((item) => item.ips.length > 0).length : 0;
  const existingCount = result ? result.domains.filter((item) => item.existing).length : 0;

  return (
    <div className="space-y-4 p-4 md:p-6">
      <PageHeader
        title="ICP 查询"
        description="公司名称 / 域名 / 备案号 → 备案主体与已解析域名，查询结果自动入库到企业资产"
        actions={
          <>
            <Button variant="outline" size="sm" asChild>
              <Link href="/function/assets" prefetch={false}>
                <DatabaseIcon className="size-4" /> 资产库
              </Link>
            </Button>
            <Button variant="outline" size="sm" onClick={() => setSettingsOpen(true)}>
              <Settings2Icon className="size-4" /> 数据源
            </Button>
          </>
        }
      />

      <Card>
        <CardContent className="space-y-3 pt-4">
          <form
            className="flex flex-col gap-2 md:flex-row"
            onSubmit={(event) => {
              event.preventDefault();
              void runQuery(query);
            }}
          >
            <div className="relative flex-1">
              <SearchIcon className="absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
              <Input
                className="h-10 pl-9 text-base"
                placeholder="输入公司名称、域名或 ICP 备案号，例如：腾讯科技（深圳）有限公司 / tencent.com / 粤ICP备05085222号"
                value={query}
                onChange={(event) => setQuery(event.target.value)}
                disabled={loading}
              />
            </div>
            <Button type="submit" className="h-10 px-6" disabled={loading}>
              {loading ? <Loader2Icon className="size-4 animate-spin" /> : <SearchIcon className="size-4" />}
              {loading ? "查询中…" : "开始查询"}
            </Button>
          </form>
          <div className="flex flex-wrap items-center gap-1.5 text-muted-foreground text-xs">
            <span>示例：</span>
            {EXAMPLES.map((example) => (
              <button
                key={example}
                type="button"
                className="rounded-full border px-2 py-0.5 transition-colors hover:bg-muted hover:text-foreground"
                onClick={() => void runQuery(example)}
                disabled={loading}
              >
                {example}
              </button>
            ))}
            <span className="ml-auto hidden lg:inline">
              数据源：apihz.cn 离线备案库 · DuckDuckGo / Bing · 被动 DNS · 系统 DNS
            </span>
          </div>
        </CardContent>
      </Card>

      {loading && (
        <Card>
          <CardContent className="space-y-4 py-8">
            <div className="flex items-center gap-3">
              <Loader2Icon className="size-5 animate-spin text-primary" />
              <div>
                <p className="font-medium text-sm">正在汇总「{query}」…</p>
                <p className="text-muted-foreground text-xs">
                  {elapsed}s · 备案查询 → 官网定位 → 被动 DNS → DNS 解析 → 自动入库
                </p>
              </div>
            </div>
            <div className="grid gap-2 md:grid-cols-4">
              {SKELETON_KEYS.map((key) => (
                <div key={key} className="h-16 animate-pulse rounded-md bg-muted" />
              ))}
            </div>
          </CardContent>
        </Card>
      )}

      {result && (
        <>
          <div className="flex flex-wrap items-center gap-2 text-muted-foreground text-xs">
            <Badge variant="secondary">{MODE_LABEL[result.mode] ?? result.mode}</Badge>
            {result.sync && (result.sync.failed_domains?.length ?? 0) === 0 && result.sync.errors.length === 0 && (
              <Badge
                variant="outline"
                className="border-success/25 bg-success/10 text-success tabular-nums dark:border-success/30 dark:bg-success/5"
              >
                <CheckCircle2Icon className="mr-1 size-3" />
                已自动入库 · 域名 {result.sync.assets.root_domain + result.sync.assets.subdomain} / IP{" "}
                {result.sync.assets.ip}
              </Badge>
            )}
            {result.sync && ((result.sync.failed_domains?.length ?? 0) > 0 || result.sync.errors.length > 0) && (
              <Badge
                variant="outline"
                className="border-warning/25 bg-warning/10 text-warning tabular-nums dark:border-warning/30 dark:bg-warning/5"
              >
                自动入库部分失败 · 成功 {result.sync.assets.root_domain + result.sync.assets.subdomain}，失败{" "}
                {result.sync.failed_domains?.length ?? 0}
              </Badge>
            )}
            <span>
              耗时 <span className="tabular-nums">{result.elapsed_ms}</span> ms
            </span>
            {result.searched_company && result.searched_company !== result.company && (
              <span>检索词：{result.searched_company}</span>
            )}
          </div>

          {result.sync &&
            ((result.sync.failed_domains?.length ?? 0) > 0 ||
              result.sync.errors.length > 0 ||
              result.sync.warnings.length > 0) && (
              <div className="rounded-md border border-warning/25 bg-warning/10 p-3 text-xs dark:border-warning/30 dark:bg-warning/5">
                {(result.sync.failed_domains?.length ?? 0) > 0 && (
                  <p className="font-medium text-warning">
                    自动入库失败 {result.sync.failed_domains?.length ?? 0} 个域名
                    {result.sync.failed_domains?.length ? `：${result.sync.failed_domains.slice(0, 5).join("、")}` : ""}
                  </p>
                )}
                {result.sync.errors.length > 0 && (
                  <p className="mt-1 text-muted-foreground">失败原因：{result.sync.errors[0]}</p>
                )}
                {result.sync.warnings.length > 0 && (
                  <p className="mt-1 text-warning">警告：{result.sync.warnings[0]}</p>
                )}
              </div>
            )}

          <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
            <StatCard
              icon={Building2Icon}
              label="备案主体"
              value={
                <span className="block truncate font-semibold text-base" title={result.company || undefined}>
                  {result.company || "—"}
                </span>
              }
            />
            <StatCard
              icon={GlobeIcon}
              label="已解析域名"
              value={resolvedCount}
              sub={`共发现 ${result.domains.length} 个域名`}
            />
            <StatCard icon={NetworkIcon} label="独立 IP" value={result.ip_count} sub="A / AAAA 记录" />
            <StatCard
              icon={DatabaseIcon}
              label="已入库"
              value={existingCount}
              sub={`待新增 ${Math.max(0, result.domains.length - existingCount)}`}
            />
          </div>

          <Card>
            <CardHeader>
              <CardTitle className="flex items-center gap-2">
                <Building2Icon className="size-4 text-muted-foreground" />
                备案主体
              </CardTitle>
            </CardHeader>
            <CardContent className="space-y-3">
              <div className="max-w-md space-y-1.5">
                <Label htmlFor="icp-company-name">同步企业名称</Label>
                <Input
                  id="icp-company-name"
                  value={companyName}
                  onChange={(event) => setCompanyName(event.target.value)}
                  placeholder="将创建/更新这个企业，并把域名写入其资产范围"
                />
              </div>
              {result.records.length > 0 ? (
                <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
                  {result.records.map((record) => (
                    <div key={`${record.unit}-${record.icp}-${record.domain}`} className="rounded-md border p-3">
                      <p className="font-medium text-sm">{record.unit || "—"}</p>
                      <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
                        {record.icp && (
                          <Badge variant="secondary" className="font-mono text-[11px]">
                            {record.icp}
                          </Badge>
                        )}
                        {record.nature && <Badge variant="outline">{record.nature}</Badge>}
                        {record.audit_time && (
                          <span className="text-muted-foreground text-xs">审核 {record.audit_time}</span>
                        )}
                      </div>
                      {record.site_name && (
                        <p className="mt-1 text-muted-foreground text-xs">网站：{record.site_name}</p>
                      )}
                      {record.domain && (
                        <p className="mt-1 truncate text-muted-foreground text-xs">备案域名：{record.domain}</p>
                      )}
                      <p className="mt-1 text-[11px] text-muted-foreground">来源：{record.source}</p>
                    </div>
                  ))}
                </div>
              ) : (
                <p className="text-muted-foreground text-sm">
                  未获取到备案主体信息（数据源限频、无记录或按备案号反查未命中本地资产）。
                </p>
              )}
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="gap-2">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <CardTitle className="flex items-center gap-2">
                  <GlobeIcon className="size-4 text-muted-foreground" />
                  已解析域名
                  <Badge variant="secondary" className="tabular-nums">
                    {result.domains.length}
                  </Badge>
                </CardTitle>
                <div className="flex flex-wrap items-center gap-2">
                  <Input
                    className="h-8 w-44"
                    placeholder="过滤域名 / IP"
                    value={filter}
                    onChange={(event) => setFilter(event.target.value)}
                  />
                  <span className="text-muted-foreground text-xs tabular-nums">
                    已选 {selected.size}/{result.domains.length}
                  </span>
                  <Button size="sm" onClick={() => void runSync()} disabled={syncing || selected.size === 0}>
                    {syncing ? <Loader2Icon className="size-4 animate-spin" /> : <DownloadIcon className="size-4" />}
                    重新同步选中
                  </Button>
                </div>
              </div>
              {result.warnings.length > 0 && (
                <div className="rounded-md border border-warning/25 bg-warning/10 p-2.5 text-warning text-xs dark:border-warning/30 dark:bg-warning/5">
                  <div className="flex items-start gap-2">
                    <AlertTriangleIcon className="mt-0.5 size-3.5 shrink-0" />
                    <ul className="list-inside list-disc space-y-0.5">
                      {result.warnings.map((warning) => (
                        <li key={warning}>{warning}</li>
                      ))}
                    </ul>
                  </div>
                </div>
              )}
            </CardHeader>
            <CardContent>
              <div className="max-h-[520px] overflow-auto rounded-md border">
                <Table>
                  <TableHeader className="sticky top-0 z-10 bg-card">
                    <TableRow>
                      <TableHead className="w-10">
                        <Checkbox checked={allFilteredSelected} onCheckedChange={toggleAllFiltered} />
                      </TableHead>
                      <TableHead>域名</TableHead>
                      <TableHead>解析 IP</TableHead>
                      <TableHead>来源</TableHead>
                      <TableHead className="text-right">状态</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {filteredDomains.length === 0 ? (
                      <TableRow>
                        <TableCell colSpan={5} className="py-10 text-center text-muted-foreground text-sm">
                          {result.domains.length === 0
                            ? "没有发现已解析域名，试试直接输入公司官网域名。"
                            : "没有匹配过滤条件的域名。"}
                        </TableCell>
                      </TableRow>
                    ) : (
                      filteredDomains.map((item) => (
                        <DomainRow
                          key={item.domain}
                          item={item}
                          checked={selected.has(item.domain)}
                          onToggle={() => toggleDomain(item.domain)}
                        />
                      ))
                    )}
                  </TableBody>
                </Table>
              </div>
            </CardContent>
          </Card>

          {syncResult && <SyncResultCard result={syncResult} />}
        </>
      )}

      {!loading && !result && (
        <SectionEmpty
          icon={FileSearchIcon}
          title="输入公司名称、官网域名或备案号开始查询"
          description="平台会汇总备案主体、搜索引擎定位到的官网、被动 DNS 子域名与系统 DNS 解析结果；查询完成后自动把企业、根域名、子域名与 IP 写入资产库并建立企业资产范围，无需手动同步。"
        />
      )}

      <SettingsDialog open={settingsOpen} onOpenChange={setSettingsOpen} />
    </div>
  );
}

function DomainRow({ item, checked, onToggle }: { item: ICPDomain; checked: boolean; onToggle: () => void }) {
  return (
    <TableRow className="cursor-pointer" onClick={onToggle}>
      <TableCell onClick={(event) => event.stopPropagation()}>
        <Checkbox checked={checked} onCheckedChange={onToggle} />
      </TableCell>
      <TableCell>
        <div className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
          <span className="font-medium font-mono text-xs">{item.domain}</span>
          {item.root !== item.domain && <span className="text-[11px] text-muted-foreground">根域 {item.root}</span>}
        </div>
      </TableCell>
      <TableCell>
        <IPBadges ips={item.ips} />
      </TableCell>
      <TableCell>
        <div className="flex flex-wrap gap-1">
          {item.sources.map((source) => (
            <SourceBadge key={source} source={source} />
          ))}
        </div>
      </TableCell>
      <TableCell className="text-right">
        {item.existing ? (
          <Badge
            variant="outline"
            className="border-success/25 bg-success/10 text-success dark:border-success/30 dark:bg-success/5"
          >
            已入库
          </Badge>
        ) : (
          <Badge variant="outline">新增</Badge>
        )}
      </TableCell>
    </TableRow>
  );
}

function IPBadges({ ips }: { ips: string[] }) {
  if (ips.length === 0) {
    return <span className="text-muted-foreground text-xs">未解析</span>;
  }
  const shown = ips.slice(0, 2);
  return (
    <div className="flex flex-wrap gap-1">
      {shown.map((ip) => (
        <Badge key={ip} variant="secondary" className="font-mono text-[11px]">
          {ip}
        </Badge>
      ))}
      {ips.length > 2 && (
        <Badge variant="outline" className="text-[11px] tabular-nums" title={ips.slice(2).join("\n")}>
          +{ips.length - 2}
        </Badge>
      )}
    </div>
  );
}

function SourceBadge({ source }: { source: string }) {
  return (
    <Badge variant="outline" className={cn("text-[11px]", SOURCE_TONE[source])}>
      {source}
    </Badge>
  );
}

function SyncResultCard({ result }: { result: ICPSyncResult }) {
  return (
    <Card className="border-success/40">
      <CardContent className="space-y-2 py-4">
        <p className="flex items-center gap-2 font-medium text-success text-sm">
          <CheckCircle2Icon className="size-4" />
          同步完成：{result.company}
        </p>
        <div className="flex flex-wrap gap-1.5">
          <Badge variant="secondary">企业{result.company_created ? "新建" : "已存在"}</Badge>
          <Badge variant="secondary" className="tabular-nums">
            根域名 {result.assets.root_domain}
          </Badge>
          <Badge variant="secondary" className="tabular-nums">
            子域名 {result.assets.subdomain}
          </Badge>
          <Badge variant="secondary" className="tabular-nums">
            IP {result.assets.ip}
          </Badge>
          <Badge variant="secondary" className="tabular-nums">
            范围规则 +{result.scope.added}
          </Badge>
        </div>
        {result.errors.length > 0 && (
          <ul className="list-inside list-disc text-destructive text-xs">
            {result.errors.slice(0, 10).map((message) => (
              <li key={message}>{message}</li>
            ))}
            {result.errors.length > 10 && <li>…共 {result.errors.length} 条错误</li>}
          </ul>
        )}
        {result.warnings.length > 0 && (
          <ul className="list-inside list-disc text-warning text-xs">
            {result.warnings.map((message) => (
              <li key={message}>{message}</li>
            ))}
          </ul>
        )}
        <Button variant="link" className="h-auto p-0 text-xs" asChild>
          <Link href="/function/assets" prefetch={false}>
            在资产库中查看 <ExternalLinkIcon className="size-3" />
          </Link>
        </Button>
      </CardContent>
    </Card>
  );
}

function SettingsDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const [settings, setSettings] = React.useState<ICPSettings | null>(null);
  const [apiID, setAPIID] = React.useState("");
  const [apiKey, setAPIKey] = React.useState("");
  const [busy, setBusy] = React.useState(false);

  const load = React.useCallback(() => {
    api
      .icpSettings()
      .then((data) => {
        setSettings(data);
        setAPIID(data.apihz_id);
      })
      .catch((error) => toast.error(`读取数据源设置失败：${(error as Error).message}`));
  }, []);

  React.useEffect(() => {
    if (open) load();
  }, [open, load]);

  const save = async () => {
    setBusy(true);
    try {
      const id = apiID.trim();
      const body: { apihz_id?: string; apihz_key?: string } = { apihz_id: id };
      if (id) {
        if (apiKey.trim()) body.apihz_key = apiKey.trim();
      } else {
        // 清空 ID = 整体回退到共享额度，必须同时清空 key，
        // 否则会形成“默认 ID + 旧 key”的必定鉴权失败的错配。
        body.apihz_key = "";
      }
      const data = await api.saveICPSettings(body);
      setSettings(data);
      setAPIKey("");
      toast.success("ICP 数据源已保存");
    } catch (error) {
      toast.error(`保存失败：${(error as Error).message}`);
    } finally {
      setBusy(false);
    }
  };

  const reset = async () => {
    setBusy(true);
    try {
      const data = await api.saveICPSettings({ apihz_id: "88888888", apihz_key: "" });
      setSettings(data);
      setAPIID(data.apihz_id);
      setAPIKey("");
      toast.success("已恢复默认共享额度");
    } catch (error) {
      toast.error(`恢复失败：${(error as Error).message}`);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>ICP 数据源设置</DialogTitle>
          <DialogDescription>
            使用 apihz.cn 离线备案库按域名查询备案主体。默认公共 ID/Key 为共享额度，容易限频； 免费注册后填入自有 ID/Key
            可独享 10 次/分钟。
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <div className="space-y-1.5">
            <Label htmlFor="icp-api-id">API ID</Label>
            <Input
              id="icp-api-id"
              value={apiID}
              onChange={(event) => setAPIID(event.target.value)}
              placeholder="88888888"
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="icp-api-key">
              API Key{settings?.apihz_key_set && !settings.using_defaults ? "（已配置，留空保留原值）" : ""}
            </Label>
            <Input
              id="icp-api-key"
              type="password"
              value={apiKey}
              onChange={(event) => setAPIKey(event.target.value)}
              placeholder="填写 apihz.cn 通讯密钥"
            />
          </div>
          <div className="flex items-start gap-2 rounded-md border bg-muted/40 p-2.5 text-muted-foreground text-xs">
            <ShieldAlertIcon className="mt-0.5 size-3.5 shrink-0" />
            <p>
              当前：{settings?.using_defaults ? "公共共享额度（易限频）" : "自有 ID / Key"} ·{" "}
              {settings?.provider ?? "apihz.cn"}。备案库为离线快照，审核时间可能滞后于官方最新数据。
            </p>
          </div>
        </div>
        <DialogFooter className="gap-2 sm:justify-between">
          <Button variant="ghost" size="sm" onClick={reset} disabled={busy}>
            恢复默认额度
          </Button>
          <div className="flex gap-2">
            <Button variant="outline" onClick={() => onOpenChange(false)} disabled={busy}>
              取消
            </Button>
            <Button onClick={save} disabled={busy}>
              {busy ? <Loader2Icon className="size-4 animate-spin" /> : null}
              保存
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
