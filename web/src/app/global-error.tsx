"use client";

// Last-resort boundary for errors thrown above the (main) layout (root layout /
// provider failures). Must render its own <html>/<body>.
export default function GlobalError({ error, reset }: { error: Error & { digest?: string }; reset: () => void }) {
  return (
    <html lang="zh-CN">
      <body
        style={{
          margin: 0,
          minHeight: "100vh",
          display: "flex",
          alignItems: "center",
          justifyContent: "center",
          background: "#0a0a0a",
          color: "#e4e4e7",
          font: "14px/1.6 system-ui, -apple-system, 'Segoe UI', sans-serif",
        }}
      >
        <div style={{ textAlign: "center", padding: 24 }}>
          <h1 style={{ fontSize: 18, margin: "0 0 8px" }}>页面加载出错</h1>
          <p style={{ maxWidth: 480, wordBreak: "break-all", color: "#a1a1aa", margin: "0 0 16px" }}>
            {error.message || "发生未知错误"}
          </p>
          <button
            onClick={() => reset()}
            style={{
              cursor: "pointer",
              borderRadius: 6,
              border: "1px solid #3f3f46",
              background: "transparent",
              color: "inherit",
              padding: "6px 16px",
            }}
          >
            重试
          </button>
        </div>
      </body>
    </html>
  );
}