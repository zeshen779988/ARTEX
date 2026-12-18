import { useEffect, useState } from "react";

// 图表主题统一入口：网格/坐标轴/tooltip 外观与运行时取色。
// ChartConfig 的 color 一律写 "var(--chart-N)"（ChartStyle 机制运行时解析），禁止 hsl() 硬编码。

export const chartGridProps = {
  stroke: "var(--border)",
  strokeDasharray: "3 3",
  vertical: false,
} as const;

export const chartAxisProps = {
  tick: { fill: "var(--muted-foreground)", fontSize: 11 },
  tickLine: false,
  axisLine: false,
} as const;

// tooltip 容器类；label 用 text-muted-foreground、数值用 font-mono tabular-nums font-medium。
export const chartTooltipClass = "rounded-lg border bg-popover px-3 py-2 text-xs shadow-md";

const CHART_VARS = ["--chart-1", "--chart-2", "--chart-3", "--chart-4", "--chart-5"] as const;

function readChartColors(): string[] {
  if (typeof window === "undefined") return [];
  const styles = getComputedStyle(document.documentElement);
  return CHART_VARS.map((name) => styles.getPropertyValue(name).trim());
}

/**
 * 运行时读取 --chart-1..5 的解析色值，供 Pie Cell / 散点等需要原始色值的场景。
 * MutationObserver 监听 html 的 class（深浅切换）与 data-theme-preset（预设切换）变化后重读。
 */
export function useChartColors(): string[] {
  const [colors, setColors] = useState<string[]>([]);

  useEffect(() => {
    const update = () => setColors(readChartColors());
    update();
    const observer = new MutationObserver(() => update());
    observer.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ["class", "data-theme-preset"],
    });
    return () => observer.disconnect();
  }, []);

  return colors;
}
