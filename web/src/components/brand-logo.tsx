import { BotIcon } from "lucide-react";

import { cn } from "@/lib/utils";

// 品牌 logo:Claude / OpenAI(Codex) / Cursor / WorkBuddy 原版图标。
// 前三个是单色矢量,深色模式下反色;WorkBuddy 用其安装包自带的彩色图标。
export const BRAND_LOGO: Record<string, string> = {
  "claude-code": "/brands/claude.svg",
  codex: "/brands/openai.svg",
  cursor: "/brands/cursor.svg",
  workbuddy: "/brands/workbuddy.png",
};

export function AgentLogo({ agentKey, className }: { agentKey: string; className?: string }) {
  const src = BRAND_LOGO[agentKey];
  if (!src) {
    return <BotIcon className={className} />;
  }
  // 品牌图标是本地静态 SVG/PNG(构建时随 public 一起发布),直接用 img 渲染。
  return (
    // biome-ignore lint/performance/noImgElement: 品牌图标为静态资源,无需 next/image 优化
    <img
      src={src}
      alt=""
      className={cn("object-contain", agentKey !== "workbuddy" && "dark:invert", className)}
      loading="lazy"
    />
  );
}
