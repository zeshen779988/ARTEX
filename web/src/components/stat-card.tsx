import type { KeyboardEvent, ReactNode } from "react";

import type { LucideIcon } from "lucide-react";

import { Card, CardContent } from "@/components/ui/card";
import { cn } from "@/lib/utils";

// tone 类映射必须是完整字面量（Tailwind 按源码文本扫描生成）。
// 默认 primary——KPI 图标一律品牌青，颜色留给状态。
const TONE_ICON_CLASS: Record<NonNullable<StatCardProps["tone"]>, string> = {
  primary: "bg-primary/10 text-primary",
  success: "bg-success/10 text-success",
  warning: "bg-warning/10 text-warning",
  destructive: "bg-destructive/10 text-destructive",
  info: "bg-info/10 text-info",
};

interface StatCardProps {
  label: string;
  value: ReactNode;
  icon?: LucideIcon;
  tone?: "primary" | "success" | "warning" | "destructive" | "info";
  sub?: ReactNode;
  onClick?: () => void;
  className?: string;
}

export function StatCard({ label, value, icon: Icon, tone = "primary", sub, onClick, className }: StatCardProps) {
  return (
    <Card
      size="sm"
      className={cn(onClick && "cursor-pointer transition-colors hover:border-foreground/20", className)}
      onClick={onClick}
      {...(onClick
        ? {
            role: "button",
            tabIndex: 0,
            onKeyDown: (e: KeyboardEvent) => {
              if (e.key === "Enter" || e.key === " ") {
                e.preventDefault();
                onClick();
              }
            },
          }
        : {})}
    >
      <CardContent className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="font-medium text-muted-foreground text-xs">{label}</div>
          <div className="mt-1 font-semibold text-2xl tabular-nums tracking-tight">{value}</div>
          {sub && <div className="mt-1 text-muted-foreground text-xs">{sub}</div>}
        </div>
        {Icon && (
          <div className={cn("flex size-9 shrink-0 items-center justify-center rounded-lg", TONE_ICON_CLASS[tone])}>
            <Icon className="size-4.5" />
          </div>
        )}
      </CardContent>
    </Card>
  );
}
