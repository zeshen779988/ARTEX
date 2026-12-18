"use client";

import { useEffect } from "react";

import Link from "next/link";

import { Button } from "@/components/ui/button";

// Route-level error boundary: without this, a render-time exception in any
// (main) page unmounted the whole tree into a blank screen with no way back.
export default function MainError({ error, reset }: { error: Error & { digest?: string }; reset: () => void }) {
  useEffect(() => {
    console.error("页面渲染出错:", error);
  }, [error]);

  return (
    <div className="flex flex-1 flex-col items-center justify-center gap-4 p-10 text-center">
      <h1 className="text-lg font-semibold">页面加载出错</h1>
      <p className="max-w-md break-all text-sm text-muted-foreground">{error.message || "发生未知错误"}</p>
      <div className="flex gap-3">
        <Button variant="outline" onClick={() => reset()}>
          重试
        </Button>
        <Button asChild variant="outline">
          <Link href="/dashboard">回仪表盘</Link>
        </Button>
      </div>
    </div>
  );
}