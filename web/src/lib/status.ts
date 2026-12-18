// Centralised status → color/label semantics, reused across the whole app.
// Spec §8.3: 意图 / 覆盖 / 任务 / 严重度 each have a consistent color set.
//
// 语义色契约（UI 刷新终稿 §4）：
// - 状态（running/done/failed/queued…）一律软徽章（/10 浅底或 /5 深底 + 本色文字 + 圆点）。
// - 严重度（critical/high/medium/low/info）走 severity-* token；critical 是全站唯一实心语义徽章。
// - violet 保留 tailwind 字面量，属文档化特许例外，仅限「预算耗尽 / 风险接受 / planner」三处。

export type Tone =
  | "neutral"
  | "blue"
  | "green"
  | "amber"
  | "red"
  | "rose"
  | "orange"
  | "gold"
  | "gray"
  | "violet"
  | "slate";

export const toneClasses: Record<Tone, string> = {
  neutral: "bg-muted text-muted-foreground border-transparent",
  // blue = 进行中（info 蓝，与 primary 青分色相）。
  blue: "bg-info/10 text-info border-info/25 dark:bg-info/5 dark:border-info/30",
  // green = 成功。
  green: "bg-success/10 text-success border-success/25 dark:bg-success/5 dark:border-success/30",
  // amber = 排队/暂停/超时。
  amber: "bg-warning/10 text-warning border-warning/25 dark:bg-warning/5 dark:border-warning/30",
  // red = 失败/拦截。
  red: "bg-destructive/10 text-destructive border-destructive/25 dark:bg-destructive/5 dark:border-destructive/30",
  // rose 用作「严重」——实心高强调,视觉上明显高于「高危」的描边 chip。
  rose: "bg-severity-critical text-severity-critical-foreground border-transparent",
  // orange = 高危。
  orange:
    "bg-severity-high/10 text-severity-high border-severity-high/40 dark:bg-severity-high/5 dark:border-severity-high/30",
  // gold = 中危。
  gold: "bg-severity-medium/10 text-severity-medium border-severity-medium/40 dark:bg-severity-medium/5 dark:border-severity-medium/30",
  // gray = 低危。
  gray: "bg-severity-low/10 text-severity-low border-severity-low/40 dark:bg-severity-low/5 dark:border-severity-low/30",
  // violet 保留 tailwind 字面量（文档化特许例外，见文件头注释）。
  violet: "bg-violet-500/15 text-violet-600 dark:text-violet-400 border-violet-500/20",
  // slate = 历史/停止等中性归档态，配方与 neutral 相同。
  slate: "bg-muted text-muted-foreground border-transparent",
};

export const toneDot: Record<Tone, string> = {
  neutral: "bg-muted-foreground",
  blue: "bg-info",
  green: "bg-success",
  amber: "bg-warning",
  red: "bg-destructive",
  // rose 为实心徽章，圆点用其 foreground（白点）。
  rose: "bg-severity-critical-foreground",
  orange: "bg-severity-high",
  gold: "bg-severity-medium",
  gray: "bg-severity-low",
  violet: "bg-violet-500",
  slate: "bg-muted-foreground",
};

interface StatusMeta {
  label: string;
  tone: Tone;
}

const intent: Record<string, StatusMeta> = {
  open: { label: "待领", tone: "slate" },
  running: { label: "执行中", tone: "blue" },
  paused: { label: "已暂停", tone: "amber" },
  done: { label: "已完成", tone: "green" },
  // blocked = 模型/API/网络故障重试用尽，这条意图基本没真正探成（非目标拦截）。
  blocked: { label: "执行出错", tone: "red" },
  // exhausted = 达到步数/时间预算被中途掐断、只写回部分结果（非方向已探尽）。
  exhausted: { label: "预算耗尽", tone: "violet" },
  // stopped = 历史软删除状态（保留,历史数据）。
  stopped: { label: "已停止", tone: "neutral" },
  // deleted = 用户假删除了该意图（保留节点与血缘，删除原因见 delete_reason 字段）。
  deleted: { label: "已删除", tone: "neutral" },
};

const task: Record<string, StatusMeta> = {
  created: { label: "已创建", tone: "neutral" },
  queued: { label: "排队中", tone: "amber" },
  running: { label: "运行中", tone: "blue" },
  paused: { label: "已暂停", tone: "amber" },
  done: { label: "已完成", tone: "green" },
  failed: { label: "失败", tone: "red" },
  timeout: { label: "已超时", tone: "amber" },
};

const severity: Record<string, StatusMeta> = {
  critical: { label: "严重", tone: "rose" },
  high: { label: "高危", tone: "orange" },
  medium: { label: "中危", tone: "gold" },
  low: { label: "低危", tone: "gray" },
  info: { label: "信息", tone: "blue" },
};

const finding: Record<string, StatusMeta> = {
  pending: { label: "待处理", tone: "amber" },
  in_progress: { label: "处理中", tone: "blue" },
  confirmed: { label: "已确认", tone: "red" },
  resolved: { label: "已处理", tone: "green" },
  fixed: { label: "已修复", tone: "green" },
  false_positive: { label: "误报", tone: "slate" },
  ignored: { label: "忽略", tone: "neutral" },
  duplicate: { label: "重复", tone: "neutral" },
  risk_accepted: { label: "风险接受", tone: "violet" },
};

const engine: Record<string, StatusMeta> = {
  exploring: { label: "探索中", tone: "blue" },
  paused: { label: "已暂停", tone: "amber" },
  stalled: { label: "停滞", tone: "red" },
  idle: { label: "空闲", tone: "neutral" },
};

const goal: Record<string, StatusMeta> = {
  open: { label: "进行中", tone: "blue" },
  met: { label: "已达成", tone: "green" },
  abandoned: { label: "已放弃", tone: "slate" },
};

const audit: Record<string, StatusMeta> = {
  allow: { label: "放行", tone: "green" },
  block: { label: "拦截", tone: "red" },
};

const node: Record<string, StatusMeta> = {
  observed: { label: "观测", tone: "neutral" },
  confirmed: { label: "确认", tone: "green" },
  tombstoned: { label: "废弃", tone: "neutral" },
};

const maps = {
  intent,
  task,
  severity,
  finding,
  engine,
  goal,
  audit,
  node,
} as const;

export type StatusDomain = keyof typeof maps;

export function statusMeta(domain: StatusDomain, key: string): StatusMeta {
  return maps[domain][key] ?? { label: key, tone: "neutral" };
}
