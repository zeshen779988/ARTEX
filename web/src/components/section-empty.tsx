import type { ReactNode } from "react";

import type { LucideIcon } from "lucide-react";

import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { cn } from "@/lib/utils";

/**
 * 标准空态。包装 ui/empty 原语，固化统一外观；
 * 加载态请配合 `animate-pulse rounded-md bg-muted` 骨架（行数=预期行数），禁 spinner 居中白屏。
 */
export function SectionEmpty({
  icon: Icon,
  title,
  description,
  action,
  className,
}: {
  icon?: LucideIcon;
  title: string;
  description?: string;
  action?: ReactNode;
  className?: string;
}) {
  return (
    <Empty className={cn("py-16 text-center", className)}>
      <EmptyHeader>
        {Icon && (
          <EmptyMedia className="mx-auto size-10 rounded-lg bg-muted text-muted-foreground">
            <Icon className="size-5" />
          </EmptyMedia>
        )}
        <EmptyTitle>{title}</EmptyTitle>
        {description && <EmptyDescription className="mx-auto max-w-sm text-xs">{description}</EmptyDescription>}
      </EmptyHeader>
      {action && <div className="flex items-center justify-center gap-2">{action}</div>}
    </Empty>
  );
}
