"use client";

import * as React from "react";

import { api } from "@/lib/api";

// 全局背景壁纸:系统配置 → 全局背景上传后,全站共用同一张图。
// 组件不渲染任何可见 DOM,只把状态写到 <html>/<body>:
//   html[data-app-background="on"] + --app-background-image 变量,
// 由 globals.css 把图片铺到 body 背景,并把侧边栏外壳/内容面板改成透明以露出壁纸。
// 上传/移除后设置页 dispatch "artex:background-changed",这里即时重新拉取。
const BG_EVENT = "artex:background-changed";

function applyBackground(url: string) {
  const root = document.documentElement;
  if (url) {
    root.dataset.appBackground = "on";
    root.style.setProperty("--app-background-image", `url("${url}")`);
  } else {
    delete root.dataset.appBackground;
    root.style.removeProperty("--app-background-image");
  }
}

export function GlobalBackground() {
  React.useEffect(() => {
    let alive = true;
    const load = () => {
      api
        .settings()
        .then((s) => {
          if (alive) applyBackground(s.background_url ?? "");
        })
        .catch(() => {
          // 拉取失败保留当前壁纸(或默认背景),下个事件再试
        });
    };
    load();
    const onUpdate = () => load();
    window.addEventListener(BG_EVENT, onUpdate);
    return () => {
      alive = false;
      window.removeEventListener(BG_EVENT, onUpdate);
      applyBackground("");
    };
  }, []);

  return null;
}
