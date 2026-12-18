import type { ReactNode } from "react";

import { cn } from "@/lib/utils";

/**
 * 全站唯一页头。每页有且仅有一个 h1，只活在这里。
 * - breadcrumb：h1 上方的面包屑槽
 * - badges：与 h1 同行的状态徽章槽（StatusBadge / SeverityBadge）
 * - stats：内联统计槽，label 用普通文本、数字包 <strong>（自动 tabular-nums）
 * - actions：右侧操作区（主操作 Button size="sm"，次操作 variant="outline"）
 * 任务详情等 full-bleed 页豁免，不使用本组件。
 */
export function PageHeader({
  title,
  description,
  badges,
  actions,
  breadcrumb,
  stats,
  className,
}: {
  title: ReactNode;
  description?: ReactNode;
  badges?: ReactNode;
  actions?: ReactNode;
  breadcrumb?: ReactNode;
  stats?: ReactNode;
  className?: string;
}) {
  return (
    <div className={cn("flex flex-wrap items-end justify-between gap-3 pb-4", className)}>
      <div className="min-w-0 space-y-1">
        {breadcrumb && <div className="text-muted-foreground text-xs">{breadcrumb}</div>}
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <h1 className="font-semibold text-xl tracking-tight">{title}</h1>
          {badges}
        </div>
        {description && <p className="max-w-2xl text-muted-foreground text-sm">{description}</p>}
        {stats && (
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-muted-foreground text-xs [&_strong]:font-medium [&_strong]:text-foreground [&_strong]:tabular-nums">
            {stats}
          </div>
        )}
      </div>
      {actions && <div className="flex shrink-0 items-center gap-2">{actions}</div>}
    </div>
  );
}
