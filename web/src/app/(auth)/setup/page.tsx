"use client";

import { useEffect, useState } from "react";

import { useRouter } from "next/navigation";

import { AlertTriangle } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { api } from "@/lib/api";
import { auth } from "@/lib/auth";

export default function SetupPage() {
  const router = useRouter();
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [checking, setChecking] = useState(true);

  useEffect(() => {
    api
      .authStatus()
      .then(({ initialized }) => {
        if (initialized) router.replace("/login");
      })
      .catch(() => setError("无法连接到后端服务"))
      .finally(() => setChecking(false));
  }, [router]);

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    if (password !== confirm) {
      setError("两次输入的密码不一致");
      return;
    }
    if (password.length < 8) {
      setError("密码长度至少 8 位");
      return;
    }
    setLoading(true);
    setError("");
    try {
      const { token } = await api.initPassword(password);
      auth.setToken(token);
      router.replace("/function/tasks");
    } catch (err) {
      setError(err instanceof Error ? err.message : "初始化失败");
    } finally {
      setLoading(false);
    }
  }

  if (checking) return null;

  return (
    <div className="flex h-dvh">
      {/* Left panel —— 固定深色品牌门面，不随主题/预设变化（规范文档化例外） */}
      <div className="hidden flex-col items-center justify-center bg-[oklch(0.19_0.015_258)] p-12 text-center lg:flex lg:w-1/3">
        <div className="relative flex items-center justify-center">
          <div className="absolute size-80 bg-[radial-gradient(circle_at_center,oklch(0.8_0.12_198/0.12),transparent_70%)]" />
          <div className="absolute size-80 rounded-full border border-[oklch(0.8_0.12_198/0.12)]" />
          <div className="absolute size-60 rounded-full border border-[oklch(0.8_0.12_198/0.18)]" />
          <div className="absolute size-40 rounded-full border border-[oklch(0.8_0.12_198/0.25)]" />
          {/* eslint-disable-next-line @next/next/no-img-element */}
          <img src="/logo.png" alt="ARTEX" width={160} height={160} className="relative brightness-0 invert" />
        </div>
        <p className="mt-10 font-mono text-[oklch(0.8_0.12_198/0.6)] text-xs uppercase tracking-[0.3em]">
          {"ARTEX // MISSION CONTROL"}
        </p>
      </div>

      {/* Right panel */}
      <div className="flex w-full items-center justify-center bg-background p-8 lg:w-2/3">
        <div className="w-full max-w-sm space-y-10 py-24 lg:py-32">
          <div className="space-y-4 text-center">
            <h2 className="font-semibold text-2xl tracking-tight">初始化密码</h2>
            <p className="mx-auto max-w-xl text-muted-foreground">
              首次使用 ARTEX，请为账户设置一个登录密码（至少 8 位）
            </p>
          </div>
          <form onSubmit={handleSubmit} className="flex flex-col gap-4">
            <div className="space-y-1.5">
              <Label htmlFor="password">新密码</Label>
              <Input
                id="password"
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder="至少 8 位"
                autoFocus
                autoComplete="new-password"
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="confirm">确认密码</Label>
              <Input
                id="confirm"
                type="password"
                value={confirm}
                onChange={(e) => setConfirm(e.target.value)}
                placeholder="再次输入密码"
                autoComplete="new-password"
              />
            </div>
            {error && (
              <p className="flex items-center gap-1.5 text-destructive text-sm">
                <AlertTriangle className="size-4 shrink-0" />
                {error}
              </p>
            )}
            <Button type="submit" className="h-10 w-full" disabled={loading || !password || !confirm}>
              {loading ? "保存中..." : "设置密码并登录"}
            </Button>
          </form>
        </div>
      </div>
    </div>
  );
}
