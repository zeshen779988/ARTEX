"use client";

import * as React from "react";

import {
  ArrowUpRightIcon,
  BinaryIcon,
  BotIcon,
  ChevronLeftIcon,
  ChevronRightIcon,
  CopyIcon,
  FileDigitIcon,
  Loader2Icon,
  SendIcon,
  SparklesIcon,
  SquareIcon,
  Trash2Icon,
  UploadIcon,
} from "lucide-react";
import { toast } from "sonner";

import { PageHeader } from "@/components/page-header";
import { SectionEmpty } from "@/components/section-empty";
import { Transcript } from "@/components/transcript";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ScrollArea } from "@/components/ui/scroll-area";
import { Textarea } from "@/components/ui/textarea";
import { mergeActivities } from "@/lib/activity-merge";
import { api } from "@/lib/api";
import type { Activity, Conversation, ReverseSession } from "@/lib/types";
import { cn } from "@/lib/utils";

const HEX_PAGE = 8192; // 每页 8KB(前端按需向后端取切片)

function fmtBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  const units = ["KB", "MB", "GB", "TB"];
  let v = n / 1024;
  let u = 0;
  while (v >= 1024 && u < units.length - 1) {
    v /= 1024;
    u += 1;
  }
  return `${v.toFixed(1)} ${units[u]}`;
}

function fmtTime(s?: string | null) {
  if (!s) return "—";
  const d = new Date(s);
  if (Number.isNaN(d.getTime())) return "—";
  return d.toLocaleString("zh-CN", { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" });
}

function b64ToBytes(b64: string): Uint8Array {
  const bin = atob(b64);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) {
    out[i] = bin.charCodeAt(i);
  }
  return out;
}

// buildHexDump 与后端 hexDumpText 同格式:offset | 16 字节 | ascii。
function buildHexDump(bytes: Uint8Array, base: number): string {
  const lines: string[] = [];
  for (let i = 0; i < bytes.length; i += 16) {
    const end = Math.min(i + 16, bytes.length);
    let hex = "";
    for (let j = i; j < i + 16; j++) {
      hex += j < end ? `${bytes[j].toString(16).padStart(2, "0").toUpperCase()} ` : "   ";
      if (j === i + 7) hex += " ";
    }
    let ascii = "";
    for (let j = i; j < end; j++) {
      const c = bytes[j];
      ascii += c >= 0x20 && c <= 0x7e ? String.fromCharCode(c) : ".";
    }
    lines.push(`${(base + i).toString(16).padStart(8, "0")}  ${hex} |${ascii}|`);
  }
  return lines.join("\n");
}

// hexTextToBytes 把用户粘贴的十六进制文本(允许空格/换行/逗号/0x 前缀)转成字节。
function hexTextToBytes(text: string): Uint8Array<ArrayBuffer> {
  const clean = text
    .replace(/0x/gi, "")
    .replace(/[\s,;:-]+/g, "")
    .trim();
  if (clean.length === 0) throw new Error("十六进制内容为空");
  if (!/^[0-9a-fA-F]+$/.test(clean)) throw new Error("包含非十六进制字符");
  if (clean.length % 2 !== 0) throw new Error("十六进制长度为奇数,每字节需要两位");
  const out = new Uint8Array(clean.length / 2);
  for (let i = 0; i < out.length; i++) {
    out[i] = Number.parseInt(clean.slice(i * 2, i * 2 + 2), 16);
  }
  return out;
}

// ---- 十六进制查看器 ----

function HexView({ session }: { session: ReverseSession }) {
  const [offset, setOffset] = React.useState(0);
  const [bytes, setBytes] = React.useState<Uint8Array | null>(null);
  const [loading, setLoading] = React.useState(false);
  const [error, setError] = React.useState("");
  const [jump, setJump] = React.useState("");

  // 切换文件时回到文件头:十六进制必须先浮现。
  // biome-ignore lint/correctness/useExhaustiveDependencies: session.id 变化才重置偏移,offset 本身不参与。
  React.useEffect(() => {
    setOffset(0);
  }, [session.id]);

  React.useEffect(() => {
    let live = true;
    setLoading(true);
    setError("");
    api
      .reverseHex(session.id, offset, HEX_PAGE)
      .then((r) => {
        if (live) setBytes(b64ToBytes(r.data));
      })
      .catch((e: Error) => {
        if (!live) return;
        setBytes(null);
        setError(e.message);
      })
      .finally(() => {
        if (live) setLoading(false);
      });
    return () => {
      live = false;
    };
  }, [session.id, offset]);

  const dump = React.useMemo(() => (bytes ? buildHexDump(bytes, offset) : ""), [bytes, offset]);
  const lastByte = offset + (bytes?.length ?? 0);
  const hasPrev = offset > 0;
  const hasNext = lastByte < session.file_size;
  const pct = session.file_size > 0 ? Math.min(100, (lastByte / session.file_size) * 100) : 0;

  function doJump() {
    const raw = jump.trim();
    if (!raw) return;
    const n = raw.toLowerCase().startsWith("0x") ? Number.parseInt(raw.slice(2), 16) : Number.parseInt(raw, 10);
    if (!Number.isFinite(n) || n < 0) {
      toast.error("偏移格式不对:支持十进制或 0x 十六进制");
      return;
    }
    const maxStart = Math.max(0, session.file_size - 1);
    setOffset(Math.min(Math.max(0, Math.floor(n / 16) * 16), maxStart));
  }

  let body: React.ReactNode;
  if (loading && bytes === null) {
    body = (
      <p className="flex items-center gap-2 text-muted-foreground text-sm">
        <Loader2Icon className="size-4 animate-spin" /> 读取十六进制…
      </p>
    );
  } else if (error) {
    body = <p className="text-destructive text-sm">读取失败:{error}</p>;
  } else if (session.file_size === 0) {
    body = <p className="text-muted-foreground text-sm">空文件(0 字节),没有十六进制可显示。</p>;
  } else {
    body = <pre className="select-text overflow-x-auto font-mono text-[11.5px] leading-5 tracking-tight">{dump}</pre>;
  }

  return (
    <Card className="flex min-h-0 flex-1 flex-col gap-0 py-0">
      <div className="flex flex-wrap items-center gap-2 border-b px-4 py-2.5">
        <BinaryIcon className="size-4 text-primary" />
        <CardTitle className="font-medium text-sm">十六进制视图</CardTitle>
        <Badge variant="outline" className="font-mono text-[11px]">
          0x{offset.toString(16).padStart(8, "0")} – 0x
          {Math.max(offset, lastByte - 1)
            .toString(16)
            .padStart(8, "0")}
        </Badge>
        <span className="text-muted-foreground text-xs">共 {fmtBytes(session.file_size)}</span>
        <div className="ml-auto flex items-center gap-1.5">
          <Input
            className="h-7 w-36 font-mono text-xs"
            placeholder="跳转偏移 0x1C40"
            value={jump}
            onChange={(e) => setJump(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") doJump();
            }}
          />
          <Button type="button" size="sm" variant="outline" className="h-7 px-2" onClick={doJump}>
            跳转
          </Button>
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="h-7 px-2"
            disabled={!hasPrev || loading}
            onClick={() => setOffset(Math.max(0, offset - HEX_PAGE))}
          >
            <ChevronLeftIcon /> 上一页
          </Button>
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="h-7 px-2"
            disabled={!hasNext || loading}
            onClick={() => setOffset(offset + HEX_PAGE)}
          >
            下一页 <ChevronRightIcon />
          </Button>
        </div>
      </div>
      <div className="h-1 bg-muted/30">
        <div className="h-full bg-primary transition-all" style={{ width: `${pct}%` }} />
      </div>
      <ScrollArea className="min-h-[260px] flex-1">
        <div className="px-4 py-3">{body}</div>
      </ScrollArea>
      <div className="flex items-center justify-between border-t px-4 py-1.5 text-[11px] text-muted-foreground">
        <span>
          显示 {bytes?.length ?? 0} 字节 / 每页 {fmtBytes(HEX_PAGE)}
        </span>
        <span>
          offset {offset} · 0x{offset.toString(16)}
        </span>
      </div>
    </Card>
  );
}

// ---- 逆向 AI 对话框 ----

function ReverseChatDialog({ session, onClose }: { session: ReverseSession | null; onClose: () => void }) {
  const sessionID = session?.id ?? null;
  const [conv, setConv] = React.useState<Conversation | null>(null);
  const [messages, setMessages] = React.useState<Activity[]>([]);
  const [running, setRunning] = React.useState(false);
  const [ensuring, setEnsuring] = React.useState(false);
  const [ensureError, setEnsureError] = React.useState("");
  const [input, setInput] = React.useState("");
  const [sending, setSending] = React.useState(false);
  const [stopping, setStopping] = React.useState(false);
  const cursorRef = React.useRef(0);
  const scrollRef = React.useRef<HTMLDivElement | null>(null);

  // 打开对话框:确保该文件有一个 reverse_analyst 会话(首次会自动开始初步分析)。
  React.useEffect(() => {
    if (sessionID === null) return;
    let live = true;
    setConv(null);
    setMessages([]);
    setRunning(false);
    setEnsureError("");
    setEnsuring(true);
    setInput("");
    cursorRef.current = 0;
    api
      .reverseChat(sessionID)
      .then((r) => {
        if (live) setConv(r.conversation);
      })
      .catch((e: Error) => {
        if (live) setEnsureError(e.message);
      })
      .finally(() => {
        if (live) setEnsuring(false);
      });
    return () => {
      live = false;
    };
  }, [sessionID]);

  // 会话就绪 → 拉历史并拿到 running 状态(首次创建时初步分析正在跑)。
  React.useEffect(() => {
    if (!conv) return;
    let live = true;
    cursorRef.current = 0;
    setMessages([]);
    setRunning(false);
    api
      .conversationHistory(conv.id, 0, 200)
      .then((r) => {
        if (!live) return;
        setMessages(r.items);
        for (const a of r.items) {
          cursorRef.current = Math.max(cursorRef.current, a.seq);
        }
        cursorRef.current = Math.max(cursorRef.current, r.cursor);
        setRunning(r.running);
      })
      .catch(() => {
        // 历史加载失败不阻塞:发送后轮询会补。
      });
    return () => {
      live = false;
    };
  }, [conv]);

  // running 期间 1.2s 轮询增量步骤(与聊天页同一套机制)。
  React.useEffect(() => {
    if (!conv || !running) return;
    let live = true;
    let timer: ReturnType<typeof setTimeout>;
    const tick = async () => {
      let keep = true;
      try {
        const r = await api.conversationMessages(conv.id, cursorRef.current);
        if (!live) return;
        if (r.items.length) {
          setMessages((prev) => mergeActivities(prev, r.items));
        }
        cursorRef.current = Math.max(cursorRef.current, r.cursor);
        keep = r.running;
        setRunning(r.running);
      } catch {
        // 瞬时失败继续轮询
      } finally {
        if (live && keep) timer = setTimeout(() => void tick(), 1200);
      }
    };
    void tick();
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [conv, running]);

  // biome-ignore lint/correctness/useExhaustiveDependencies: messages/running 变化时钉到底部。
  React.useEffect(() => {
    const vp = scrollRef.current?.closest('[data-slot="scroll-area-viewport"]') as HTMLElement | null;
    if (vp) vp.scrollTop = vp.scrollHeight;
  }, [messages, running]);

  async function send() {
    const msg = input.trim();
    if (!conv || !msg || sending || running) return;
    setSending(true);
    setInput("");
    try {
      await api.sendConversationMessage(conv.id, msg);
      setRunning(true);
    } catch (e) {
      toast.error(`发送失败:${(e as Error).message}`);
      setInput(msg);
    } finally {
      setSending(false);
    }
  }

  async function stop() {
    if (!conv) return;
    setStopping(true);
    try {
      await api.stopConversation(conv.id);
    } catch (e) {
      toast.error(`停止失败:${(e as Error).message}`);
    } finally {
      setStopping(false);
    }
  }

  let chatBody: React.ReactNode;
  if (ensureError) {
    chatBody = <p className="text-destructive text-sm">无法开始分析:{ensureError}</p>;
  } else if (ensuring) {
    chatBody = (
      <p className="flex items-center gap-2 text-muted-foreground text-sm">
        <Loader2Icon className="size-4 animate-spin" /> 正在创建分析会话…
      </p>
    );
  } else {
    chatBody = (
      <Transcript
        activity={messages}
        live={running}
        chat
        fetchDetail={(seq) => (conv ? api.conversationMsgDetail(conv.id, seq) : Promise.resolve(""))}
      />
    );
  }

  return (
    <Dialog
      open={session !== null}
      onOpenChange={(v) => {
        if (!v) onClose();
      }}
    >
      <DialogContent className="flex h-[84vh] max-w-4xl flex-col gap-0 overflow-hidden p-0 sm:max-w-4xl">
        <DialogHeader className="border-b px-4 py-3">
          <DialogTitle className="flex flex-wrap items-center gap-2 text-sm">
            <BotIcon className="size-4 text-primary" />
            逆向分析对话
            {session && (
              <code className="font-mono font-normal text-muted-foreground text-xs">{session.file_name}</code>
            )}
            {session?.file_type && (
              <Badge variant="outline" className="text-[11px]">
                {session.file_type}
              </Badge>
            )}
          </DialogTitle>
          <DialogDescription className="text-xs">
            专属逆向 Agent · 十六进制 / 字符串 / 结构解析 / 字节搜索全是只读工具,直接提问即可
          </DialogDescription>
        </DialogHeader>

        <div ref={scrollRef} className="min-h-0 flex-1">
          <ScrollArea className="h-full">
            <div className="px-4 py-3">{chatBody}</div>
          </ScrollArea>
        </div>

        <div className="border-t p-3">
          <div className="flex items-end gap-2">
            <Textarea
              rows={2}
              className="min-h-[56px] flex-1 resize-none"
              placeholder="追问细节,如:入口点附近那段数据是什么?导入表里有没有网络相关 API?Enter 发送,Shift+Enter 换行"
              value={input}
              disabled={!conv}
              onChange={(e) => setInput(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
                  e.preventDefault();
                  void send();
                }
              }}
            />
            {running ? (
              <Button type="button" variant="outline" onClick={stop} disabled={stopping}>
                {stopping ? <Loader2Icon className="animate-spin" /> : <SquareIcon />} 停止
              </Button>
            ) : (
              <Button type="button" onClick={() => void send()} disabled={sending || !input.trim() || !conv}>
                <SendIcon /> 发送
              </Button>
            )}
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}

// SessionHistoryList 是右栏「最近分析」列表(空态/加载态与列表分开渲染)。
function SessionHistoryList({
  sessions,
  selectedID,
  loading,
  onSelect,
}: {
  sessions: ReverseSession[];
  selectedID: number | null;
  loading: boolean;
  onSelect: (id: number) => void;
}) {
  if (loading && sessions.length === 0) {
    return <p className="text-muted-foreground text-sm">加载中…</p>;
  }
  if (sessions.length === 0) {
    return <p className="text-muted-foreground text-sm">暂无上传记录。</p>;
  }
  return (
    <div className="flex max-h-[380px] flex-col gap-1 overflow-y-auto">
      {sessions.map((s) => (
        <button
          key={s.id}
          type="button"
          onClick={() => onSelect(s.id)}
          className={cn(
            "flex flex-col gap-0.5 rounded-md border px-2.5 py-2 text-left transition",
            s.id === selectedID ? "border-primary/50 bg-primary/10" : "hover:bg-accent/60",
          )}
        >
          <div className="flex items-center gap-2">
            <span className="min-w-0 truncate font-medium font-mono text-xs">{s.file_name}</span>
            {s.conversation_id && (
              <Badge variant="outline" className="shrink-0 px-1 text-[11px]">
                已对话
              </Badge>
            )}
            <span className="ml-auto shrink-0 text-[11px] text-muted-foreground tabular-nums">
              {fmtBytes(s.file_size)}
            </span>
          </div>
          <div className="flex items-center gap-2">
            <span className="truncate text-[11px] text-muted-foreground">{s.file_type || "未知类型"}</span>
            <span className="ml-auto shrink-0 font-mono text-[11px] text-muted-foreground tabular-nums">
              {fmtTime(s.created_at)}
            </span>
          </div>
        </button>
      ))}
    </div>
  );
}

// ---- 页面 ----

export default function ReversePage() {
  const [sessions, setSessions] = React.useState<ReverseSession[]>([]);
  const [selectedID, setSelectedID] = React.useState<number | null>(null);
  const [loading, setLoading] = React.useState(false);
  const [uploading, setUploading] = React.useState(false);
  const [dragOver, setDragOver] = React.useState(false);
  const [chatTarget, setChatTarget] = React.useState<ReverseSession | null>(null);

  // 粘贴十六进制导入
  const [pasteOpen, setPasteOpen] = React.useState(false);
  const [pasteText, setPasteText] = React.useState("");
  const [pasteName, setPasteName] = React.useState("");

  const fileInputRef = React.useRef<HTMLInputElement | null>(null);

  const load = React.useCallback(async () => {
    setLoading(true);
    try {
      const list = await api.reverseSessions();
      setSessions(list);
      setSelectedID((cur) => (cur !== null && list.some((s) => s.id === cur) ? cur : (list[0]?.id ?? null)));
    } catch (e) {
      toast.error(`加载逆向记录失败:${(e as Error).message}`);
    } finally {
      setLoading(false);
    }
  }, []);

  React.useEffect(() => {
    void load();
  }, [load]);

  const selected = React.useMemo(() => sessions.find((s) => s.id === selectedID) ?? null, [sessions, selectedID]);

  // uploadFile 上传并选中;autoChat=true 时按「先看十六进制 → 再交给逆向 AI」的流程,
  // 稍后自动打开专属对话框(首次打开会创建会话并开始初步分析)。
  const uploadFile = React.useCallback(async (file: File, autoChat: boolean): Promise<boolean> => {
    setUploading(true);
    try {
      const rec = await api.reverseUpload(file);
      setSessions((prev) => [rec, ...prev.filter((s) => s.id !== rec.id)]);
      setSelectedID(rec.id);
      toast.success(`已上传 ${rec.file_name}(${fmtBytes(rec.file_size)}),十六进制已就绪`);
      if (autoChat) {
        window.setTimeout(() => setChatTarget(rec), 600);
      }
      return true;
    } catch (e) {
      toast.error(`上传失败:${(e as Error).message}`);
      return false;
    } finally {
      setUploading(false);
    }
  }, []);

  const importPaste = React.useCallback(async () => {
    let bytes: Uint8Array<ArrayBuffer>;
    try {
      bytes = hexTextToBytes(pasteText);
    } catch (e) {
      toast.error((e as Error).message);
      return;
    }
    const raw = pasteName.trim() || "pasted.bin";
    const name = /\.[A-Za-z0-9]{1,8}$/.test(raw) ? raw : `${raw}.bin`;
    const file = new File([bytes], name, { type: "application/octet-stream" });
    const ok = await uploadFile(file, true);
    if (ok) {
      setPasteOpen(false);
      setPasteText("");
      setPasteName("");
    }
  }, [pasteText, pasteName, uploadFile]);

  async function removeSession(s: ReverseSession) {
    if (!window.confirm(`删除 ${s.file_name} 及其磁盘文件?此操作不可恢复。`)) return;
    try {
      await api.reverseDelete(s.id);
      setSessions((prev) => prev.filter((x) => x.id !== s.id));
      setSelectedID((cur) => (cur === s.id ? null : cur));
      toast.success("已删除");
    } catch (e) {
      toast.error(`删除失败:${(e as Error).message}`);
    }
  }

  async function copySHA(s: ReverseSession) {
    try {
      await navigator.clipboard.writeText(s.sha256);
      toast.success("SHA-256 已复制");
    } catch {
      toast.error("复制失败");
    }
  }

  return (
    <div className="flex flex-1 flex-col gap-4 md:gap-5">
      <PageHeader
        title="逆向管理"
        description="丢入二进制(exe / dll / sys / elf / so / apk / dex…)或粘贴十六进制,先看十六进制,再交给专属逆向 AI 深挖"
        badges={
          <>
            <Badge variant="outline" className="text-xs">
              文件 {sessions.length}
            </Badge>
            <Badge variant="outline" className="border-primary/40 text-primary text-xs">
              专属 Agent: reverse_analyst
            </Badge>
          </>
        }
      />

      {/* ---- 上传区 ---- */}
      {/* biome-ignore lint/a11y/useSemanticElements: 拖拽区内部还要放「粘贴十六进制」按钮,不能嵌套 <button> */}
      <div
        role="button"
        tabIndex={0}
        onClick={() => fileInputRef.current?.click()}
        onKeyDown={(e) => {
          if (e.key === "Enter" || e.key === " ") fileInputRef.current?.click();
        }}
        onDragOver={(e) => {
          e.preventDefault();
          setDragOver(true);
        }}
        onDragLeave={() => setDragOver(false)}
        onDrop={(e) => {
          e.preventDefault();
          setDragOver(false);
          const f = e.dataTransfer.files?.[0];
          if (f) void uploadFile(f, true);
        }}
        className={cn(
          "flex cursor-pointer flex-col items-center justify-center gap-2 rounded-xl border-2 border-dashed px-6 py-7 text-center transition",
          dragOver ? "border-primary bg-primary/10" : "border-primary/30 hover:border-primary/60 hover:bg-primary/5",
        )}
      >
        <input
          ref={fileInputRef}
          type="file"
          className="hidden"
          onChange={(e) => {
            const f = e.target.files?.[0];
            if (f) void uploadFile(f, true);
            e.target.value = "";
          }}
        />
        {uploading ? (
          <>
            <Loader2Icon className="size-6 animate-spin text-primary" />
            <p className="font-medium text-sm">正在上传并识别文件…</p>
            <p className="text-muted-foreground text-xs">上传完成后自动显示十六进制并打开逆向 AI 对话</p>
          </>
        ) : (
          <>
            <UploadIcon className="size-6 text-primary" />
            <p className="font-medium text-sm">把二进制文件拖到这里,或点击选择文件</p>
            <p className="text-muted-foreground text-xs">
              支持任意二进制(exe / dll / sys / elf / so / apk / dex / 固件切片),单文件最大 512MB
            </p>
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="mt-1"
              onClick={(e) => {
                e.stopPropagation();
                setPasteOpen(true);
              }}
            >
              <FileDigitIcon /> 粘贴十六进制导入
            </Button>
          </>
        )}
      </div>

      {/* ---- 主体:左十六进制 / 右历史 + 能力 ---- */}
      <div className="grid min-h-0 flex-1 gap-4 lg:grid-cols-[minmax(0,1fr)_360px]">
        <div className="flex min-h-[420px] min-w-0 flex-col gap-3">
          {selected ? (
            <>
              <Card className="gap-0 py-0">
                <CardContent className="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3">
                  <div className="flex min-w-0 items-center gap-2">
                    <FileDigitIcon className="size-4 shrink-0 text-primary" />
                    <span className="truncate font-mono font-semibold text-sm" title={selected.file_name}>
                      {selected.file_name}
                    </span>
                    <Badge variant="outline" className="shrink-0 border-primary/40 text-[11px] text-primary">
                      {selected.file_type || "未知类型"}
                    </Badge>
                  </div>
                  <span className="text-muted-foreground text-xs">{fmtBytes(selected.file_size)}</span>
                  <span className="text-muted-foreground text-xs">上传于 {fmtTime(selected.created_at)}</span>
                  <button
                    type="button"
                    className="inline-flex items-center gap-1 font-mono text-[11px] text-muted-foreground hover:text-foreground"
                    title={selected.sha256}
                    onClick={() => void copySHA(selected)}
                  >
                    <CopyIcon className="size-3" />
                    {selected.sha256.slice(0, 16)}…
                  </button>
                  <div className="ml-auto flex items-center gap-2">
                    <Button type="button" size="sm" onClick={() => setChatTarget(selected)}>
                      <BotIcon /> {selected.conversation_id ? "继续逆向对话" : "交给逆向 AI"}
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      className="text-muted-foreground"
                      onClick={() => void removeSession(selected)}
                    >
                      <Trash2Icon />
                    </Button>
                  </div>
                </CardContent>
              </Card>
              <HexView session={selected} />
            </>
          ) : (
            <Card className="flex flex-1 items-center justify-center">
              <CardContent className="w-full">
                <SectionEmpty
                  icon={BinaryIcon}
                  title="还没有二进制文件"
                  description="拖入一个文件,十六进制会立刻显示在这里。"
                  className="py-10"
                />
              </CardContent>
            </Card>
          )}
        </div>

        <div className="flex min-h-0 flex-col gap-3">
          <Card className="flex min-h-0 flex-col">
            <CardHeader className="pb-2">
              <CardTitle className="flex items-center gap-2 text-sm">
                <ArrowUpRightIcon className="size-4 text-primary" />
                最近分析
              </CardTitle>
              <CardDescription className="text-xs">点一条记录继续查看十六进制或接着对话</CardDescription>
            </CardHeader>
            <CardContent className="min-h-0">
              <SessionHistoryList
                sessions={sessions}
                selectedID={selectedID}
                loading={loading}
                onSelect={setSelectedID}
              />
            </CardContent>
          </Card>

          <Card className="gap-2">
            <CardHeader className="pb-0">
              <CardTitle className="flex items-center gap-2 text-sm">
                <SparklesIcon className="size-4 text-primary" />
                逆向 AI 能力
              </CardTitle>
            </CardHeader>
            <CardContent className="grid gap-1.5 text-muted-foreground text-xs leading-relaxed">
              <p>· 十六进制任意偏移切片,看完开头看深处</p>
              <p>· ASCII / UTF-16LE 字符串提取(URL、路径、注册表、报错)</p>
              <p>· PE / ELF / Mach-O 结构解析(节区、入口点、导入表)</p>
              <p>· 按字节特征全文件搜索(magic、壳签名、加密常量)</p>
              <p>· 加壳识别与脱壳思路;所有工具只读,不动文件</p>
              <p className="pt-1 text-muted-foreground">首次打开对话会自动开始一轮初步分析,之后可继续追问。</p>
            </CardContent>
          </Card>
        </div>
      </div>

      {/* ---- 粘贴十六进制导入 ---- */}
      <Dialog open={pasteOpen} onOpenChange={setPasteOpen}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>粘贴十六进制导入为二进制</DialogTitle>
            <DialogDescription>
              支持空格 / 换行 / 逗号 / 0x 前缀分隔的十六进制文本,导入后同样先显示十六进制,再交给逆向 AI。
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-3">
            <div className="grid gap-1.5">
              <Label htmlFor="paste-name" className="text-muted-foreground text-xs">
                文件名(可选)
              </Label>
              <Input
                id="paste-name"
                placeholder="如 sample.bin;不填则用 pasted.bin"
                value={pasteName}
                onChange={(e) => setPasteName(e.target.value)}
              />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="paste-hex" className="text-muted-foreground text-xs">
                十六进制内容
              </Label>
              <Textarea
                id="paste-hex"
                rows={8}
                className="font-mono text-xs"
                placeholder="4D 5A 90 00 03 00 00 00 04 00 00 00 FF FF 00 00 ..."
                value={pasteText}
                onChange={(e) => setPasteText(e.target.value)}
              />
            </div>
            <div className="flex items-center gap-2">
              <Button type="button" onClick={() => void importPaste()} disabled={uploading}>
                {uploading ? <Loader2Icon className="animate-spin" /> : <UploadIcon />}
                导入并分析
              </Button>
              <Button type="button" variant="ghost" onClick={() => setPasteOpen(false)}>
                取消
              </Button>
              <span className="ml-auto text-[11px] text-muted-foreground">当前 {pasteText.length} 字符</span>
            </div>
          </div>
        </DialogContent>
      </Dialog>

      <ReverseChatDialog session={chatTarget} onClose={() => setChatTarget(null)} />
    </div>
  );
}
