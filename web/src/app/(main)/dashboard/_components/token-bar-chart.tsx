"use client";

import { Bar, BarChart, CartesianGrid, XAxis, YAxis } from "recharts";

import { type ChartConfig, ChartContainer, ChartTooltip, ChartTooltipContent } from "@/components/ui/chart";
import { chartAxisProps, chartGridProps, chartTooltipClass } from "@/lib/chart-theme";

export type TokenBarPoint = { date: string; input: number; output: number; cacheRead: number };

// Loaded via next/dynamic from dashboard/page.tsx so recharts (~400KB) stays out
// of the dashboard's eager chunk set; the chart only mounts once usage data is
// actually ready. 网格/轴/tooltip 外观统一走 chart-theme(见 ui-refresh-plan §8)。
export function TokenBarChart({
  data,
  config,
  formatValue,
}: {
  data: TokenBarPoint[];
  config: ChartConfig;
  formatValue: (n: number) => string;
}) {
  return (
    <ChartContainer config={config} className="h-[200px] w-full">
      <BarChart data={data} margin={{ top: 4, right: 4, bottom: 0, left: 0 }} maxBarSize={40}>
        <CartesianGrid {...chartGridProps} />
        <XAxis dataKey="date" {...chartAxisProps} tickMargin={6} interval="preserveStartEnd" />
        <YAxis {...chartAxisProps} tickFormatter={(v) => formatValue(Number(v))} width={44} />
        <ChartTooltip
          cursor={false}
          content={
            <ChartTooltipContent
              className={chartTooltipClass}
              indicator="line"
              labelClassName="text-muted-foreground"
              formatter={(value, name) => (
                <div className="flex w-full items-center justify-between gap-4">
                  <span className="text-muted-foreground">
                    {(config as Record<string, { label: string }>)[String(name)]?.label ?? String(name)}
                  </span>
                  <span className="font-medium font-mono tabular-nums">{formatValue(Number(value))}</span>
                </div>
              )}
            />
          }
        />
        <Bar dataKey="input" stackId="1" fill="var(--color-input)" radius={[0, 0, 0, 0]} />
        <Bar dataKey="output" stackId="1" fill="var(--color-output)" radius={[0, 0, 0, 0]} />
        <Bar dataKey="cacheRead" stackId="1" fill="var(--color-cacheRead)" radius={[4, 4, 0, 0]} />
      </BarChart>
    </ChartContainer>
  );
}
