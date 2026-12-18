import {
  Activity,
  Binary,
  Bot,
  Brain,
  Bug,
  ClipboardList,
  FileSearch,
  FolderOpen,
  FolderSync,
  Globe,
  LayoutDashboard,
  type LucideIcon,
  MessageSquare,
  Network,
  Plug,
  PlugZap,
  Radar,
  Radio,
  ScanSearch,
  ScrollText,
  Settings2,
  ShieldAlert,
  Siren,
  Sparkles,
  Target,
  Terminal,
  Wrench,
} from "lucide-react";

export type NavBadge = "new" | "soon";

export interface NavSubItem {
  id: string;
  title: string;
  url: string;
  icon?: LucideIcon;
  badge?: NavBadge;
  disabled?: boolean;
  newTab?: boolean;
}

interface NavItemBase {
  id: string;
  title: string;
  icon?: LucideIcon;
  badge?: NavBadge;
  disabled?: boolean;
  newTab?: boolean;
}

export interface NavMainLinkItem extends NavItemBase {
  url: string;
  subItems?: never;
}

export interface NavMainParentItem extends NavItemBase {
  subItems: NavSubItem[];
}

export type NavMainItem = NavMainLinkItem | NavMainParentItem;

// accent 只影响该组在侧边栏里的配色，不改动任何行为。
export type NavGroupAccent = "red" | "green" | "purple" | "blue" | "yellow";

export interface NavGroup {
  id: number;
  label?: string;
  accent?: NavGroupAccent;
  items: NavMainItem[];
}

export const sidebarItems: NavGroup[] = [
  {
    id: 1,
    label: "功能",
    accent: "red",
    items: [
      { id: "dashboard", title: "仪表盘", url: "/dashboard", icon: LayoutDashboard },
      { id: "chat", title: "对话", url: "/chat", icon: MessageSquare },
      { id: "tasks", title: "任务", url: "/function/tasks", icon: Target },
      { id: "findings", title: "发现", url: "/function/findings", icon: Bug },
      { id: "traffic", title: "流量", url: "/function/traffic", icon: Activity },
      { id: "emergency", title: "应急响应", url: "/function/emergency", icon: Siren },
      { id: "commands", title: "工具执行", url: "/function/commands", icon: Terminal },
      { id: "webshell", title: "WebShell", url: "/function/webshell", icon: PlugZap },
      { id: "llm-records", title: "LLM 录制", url: "/function/llm-records", icon: Radio },
      { id: "intranet", title: "内网", url: "/intranet", icon: Radar },
    ],
  },
  {
    id: 5,
    label: "公司资产",
    accent: "yellow",
    items: [
      { id: "assets", title: "资产", url: "/function/assets", icon: Network },
      { id: "icp", title: "ICP 查询", url: "/company/icp", icon: FileSearch },
      { id: "sync", title: "资产同步", url: "/function/sync", icon: FolderSync },
      { id: "workspace", title: "工作空间", url: "/function/workspace", icon: FolderOpen },
    ],
  },
  {
    id: 2,
    label: "系统",
    accent: "green",
    items: [
      { id: "intercept", title: "拦截规则", url: "/system/intercept", icon: ShieldAlert },
      { id: "approvals", title: "审批记录", url: "/system/intercept/approvals", icon: ClipboardList },
      { id: "logs", title: "日志", url: "/system/logs", icon: ScrollText },
      { id: "vpn", title: "VPN 管理", url: "/system/vpn", icon: Globe },
      { id: "settings", title: "系统配置", url: "/system/settings", icon: Settings2 },
    ],
  },
  {
    id: 3,
    label: "Agent 配置",
    accent: "purple",
    items: [
      { id: "agents", title: "Agent", url: "/agent-config/agents", icon: Bot },
      { id: "llm", title: "LLM", url: "/agent-config/llm", icon: Brain },
      { id: "mcp", title: "MCP", url: "/agent-config/mcp", icon: Plug },
      { id: "skills", title: "Skill", url: "/agent-config/skills", icon: Sparkles },
      { id: "tools", title: "工具", url: "/agent-config/tools", icon: Wrench },
      { id: "cve", title: "CVE 漏洞库", url: "/agent-config/cve", icon: ScanSearch },
    ],
  },
  {
    id: 4,
    label: "逆向管理",
    accent: "blue",
    items: [
      { id: "reveng-agents", title: "逆向 Agent", url: "/reverse", icon: Bot },
      { id: "reveng-binary", title: "二进制分析", url: "/reverse/binary", icon: Binary },
    ],
  },
];
