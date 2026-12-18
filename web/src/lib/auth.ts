const TOKEN_KEY = "artex_token";
// SESSION_COOKIE 只是一个“已登录”标记(无凭据内容),供 Next proxy(middleware)
// 在开发模式下做服务端跳转;真正的 access token 只走 localStorage + Authorization
// 头,refresh token 是 HttpOnly cookie,JS 均不可读(F6:不再有 JS 可写的 token
// 镜像 cookie)。
const SESSION_COOKIE = "artex_session";

export interface CurrentUser {
  id: string;
  name: string;
  username: string;
  email: string;
  avatar: string;
  role: string;
}

export const auth = {
  getToken(): string | null {
    if (typeof window === "undefined") return null;
    // 免登录模式（构建期 NEXT_PUBLIC_NO_AUTH=1）：没有真实 token 时返回占位值，
    // 让客户端路由守卫放行。后端对应开关是 ARTEX_NO_AUTH，两者需同时开启。
    if (process.env.NEXT_PUBLIC_NO_AUTH === "1") {
      return localStorage.getItem(TOKEN_KEY) ?? "no-auth";
    }
    // Mock demo：无真实登录，返回一个假 token 让路由守卫放行、直接进主界面。
    return localStorage.getItem(TOKEN_KEY) ?? (process.env.NEXT_PUBLIC_MOCK === "1" ? "mock-demo" : null);
  },

  setToken(token: string): void {
    localStorage.setItem(TOKEN_KEY, token);
    // 只写登录标记 cookie(非敏感),供 Next.js middleware 服务端读取
    document.cookie = `${SESSION_COOKIE}=1; path=/; SameSite=Lax`;
  },

  clearToken(): void {
    localStorage.removeItem(TOKEN_KEY);
    document.cookie = `${SESSION_COOKIE}=; path=/; max-age=0`;
  },

  // 从 JWT payload 的 sub 字段解析当前用户，仅用于展示，不做签名验证。
  getCurrentUser(): CurrentUser | null {
    const token = this.getToken();
    if (!token) return null;
    // 免登录模式：占位 token 不是 JWT，直接给一个本地操作员身份用于界面展示。
    if (process.env.NEXT_PUBLIC_NO_AUTH === "1") {
      return { id: "1", name: "local", username: "local", email: "", avatar: "", role: "operator" };
    }
    try {
      const parts = token.split(".");
      if (parts.length !== 3) return null;
      // base64url → base64
      const payload = JSON.parse(atob(parts[1].replace(/-/g, "+").replace(/_/g, "/")));
      const username: string = payload.sub ?? "ARTEX";
      return { id: "1", name: username, username, email: "", avatar: "", role: "operator" };
    } catch {
      return null;
    }
  },
};
