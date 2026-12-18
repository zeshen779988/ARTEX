import { statusMeta } from "@/lib/status";
import { cn } from "@/lib/utils";

// 五档严重度类必须写死成完整字面量（Tailwind 按源码文本扫描生成）。
// critical 实心玫红=全站最高视觉权重；其余四档描边 chip。
// 与 StatusBadge（软徽章+圆点）的形态差异是制度性冗余编码，禁止混用。
const SEVERITY_CLASS: Record<string, string> = {
  critical: "bg-severity-critical text-severity-critical-foreground border-transparent",
  high: "bg-severity-high/10 text-severity-high border-severity-high/40 dark:bg-severity-high/5 dark:border-severity-high/30",
  medium:
    "bg-severity-medium/10 text-severity-medium border-severity-medium/40 dark:bg-severity-medium/5 dark:border-severity-medium/30",
  low: "bg-severity-low/10 text-severity-low border-severity-low/40 dark:bg-severity-low/5 dark:border-severity-low/30",
  info: "bg-severity-info/10 text-severity-info border-severity-info/40 dark:bg-severity-info/5 dark:border-severity-info/30",
};

const FALLBACK_CLASS = "bg-muted text-muted-foreground border-transparent";

export function SeverityBadge({ value, className }: { value: string; className?: string }) {
  const meta = statusMeta("severity", value);
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1.5 whitespace-nowrap rounded-md border px-2 py-0.5 font-medium text-xs",
        SEVERITY_CLASS[value] ?? FALLBACK_CLASS,
        className,
      )}
    >
      {meta.label}
    </span>
  );
}
