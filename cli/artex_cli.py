#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""ARTEX 终端作战台 — 输入需求，直接开打。

依赖：Python 3.8+ 标准库（无第三方包）。
后端：自动探测 http://127.0.0.1:8787，未启动时尝试拉起计划任务 ARTEX-Platform。
"""

import json
import os
import re
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request

BASE = os.environ.get("ARTEX_URL", "http://127.0.0.1:8787").rstrip("/")
TASK_NAME = "ARTEX-Platform"

# ---------------------------------------------------------------- terminal

def enable_ansi():
    if os.name != "nt":
        return True
    try:
        import ctypes
        k = ctypes.windll.kernel32
        k.SetConsoleMode(k.GetStdHandle(-11), 7)  # ENABLE_VIRTUAL_TERMINAL_PROCESSING
        return True
    except Exception:
        return False


ANSI = enable_ansi()

C = {
    "reset": "\033[0m" if ANSI else "",
    "dim": "\033[2m" if ANSI else "",
    "bold": "\033[1m" if ANSI else "",
    "red": "\033[31m" if ANSI else "",
    "green": "\033[32m" if ANSI else "",
    "yellow": "\033[33m" if ANSI else "",
    "blue": "\033[34m" if ANSI else "",
    "magenta": "\033[35m" if ANSI else "",
    "cyan": "\033[36m" if ANSI else "",
    "gray": "\033[90m" if ANSI else "",
}

WORKER_COLOR = {
    "planner": C["blue"],
    "mainagent": C["magenta"],
}


def wcolor(worker):
    if worker in WORKER_COLOR:
        return WORKER_COLOR[worker]
    if worker and worker.startswith("work"):
        return C["cyan"]
    return C["gray"]


class Console:
    """Serialises prints so SSE output never corrupts an active input line."""

    def __init__(self):
        self.lock = threading.Lock()
        self.input_active = False
        self.pending = []
        self.show_thinking = False
        self.show_usage = False

    def raw(self, text):
        sys.stdout.write(text + "\n")
        sys.stdout.flush()

    def log(self, text):
        with self.lock:
            if self.input_active:
                self.pending.append(text)
                return
            self.raw(text)

    def begin_input(self):
        with self.lock:
            self.input_active = True

    def end_input(self):
        with self.lock:
            self.input_active = False
            for line in self.pending:
                self.raw(line)
            self.pending.clear()

    def flush(self):
        with self.lock:
            for line in self.pending:
                self.raw(line)
            self.pending.clear()


CON = Console()


# ---------------------------------------------------------------- observe mode

def wait_key(timeout=None):
    """Block until a key is pressed (or timeout). Returns True if a key arrived.

    Uses msvcrt on Windows so Chinese IME input is never touched here — the caller
    only wants to know *that* the user wants the prompt back.
    """
    if os.name == "nt":
        import msvcrt
        deadline = None if timeout is None else time.time() + timeout
        while True:
            if msvcrt.kbhit():
                msvcrt.getch()
                return True
            if deadline and time.time() >= deadline:
                return False
            time.sleep(0.08)
    else:
        import select
        r, _, _ = select.select([sys.stdin], [], [], timeout)
        if r:
            sys.stdin.readline()
            return True
        return False


def observe(tid=None):
    """Live-tail mode: SSE prints in real time until the user hits a key.

    When tid is given, also polls the task and returns automatically once the
    task reaches a terminal state, so a one-shot run does not hang forever.
    """
    if not sys.stdin.isatty():
        return  # piped input — nothing to observe against
    CON.log(f"{C['gray']}  ── 实时输出中，按 Enter 回到输入 ──{C['reset']}")
    last_check = 0.0
    while True:
        if wait_key(0.4):
            CON.log("")
            return
        if tid is not None and time.time() - last_check > 3:
            last_check = time.time()
            try:
                st = (api("GET", f"/api/tasks/{tid}", timeout=5).get("status") or "").lower()
            except Exception:
                continue
            if st in ("completed", "done", "failed", "archived", "stopped"):
                CON.log("")
                CON.log(f"{C['green']}▸ 任务 #{tid} 已结束（{st}）。/status 看汇总，/findings 看漏洞{C['reset']}")
                return


# ---------------------------------------------------------------- http

def api(method, path, body=None, timeout=30):
    url = BASE + path
    data = None
    headers = {"Accept": "application/json"}
    if body is not None:
        data = json.dumps(body, ensure_ascii=False).encode("utf-8")
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(url, data=data, method=method, headers=headers)
    # never route localhost through a system proxy
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    try:
        with opener.open(req, timeout=timeout) as r:
            raw = r.read().decode("utf-8", "replace")
            return json.loads(raw) if raw.strip() else {}
    except urllib.error.HTTPError as e:
        detail = e.read().decode("utf-8", "replace")[:300]
        raise RuntimeError(f"HTTP {e.code}: {detail}") from None


def health():
    try:
        return bool(api("GET", "/api/health", timeout=4).get("ok"))
    except Exception:
        return False


def ensure_backend():
    if health():
        return True
    CON.log(f"{C['yellow']}▸ 后端未响应，尝试拉起数据库与 {TASK_NAME} …{C['reset']}")
    try:
        # The PG service may also be down after a reboot — start it first, the
        # backend exits immediately if it cannot reach the database.
        subprocess.run(
            ["powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command",
             "Start-Service artex-pg -ErrorAction SilentlyContinue; "
             f"Start-ScheduledTask -TaskName '{TASK_NAME}'"],
            capture_output=True, timeout=30,
        )
    except Exception as e:
        CON.log(f"{C['red']}  启动失败：{e}{C['reset']}")
    for _ in range(25):
        time.sleep(1)
        if health():
            CON.log(f"{C['green']}  后端已就绪{C['reset']}")
            return True
    CON.log(f"{C['red']}  后端 25 秒内未就绪。手动检查：Get-Service artex-pg / Get-ScheduledTask {TASK_NAME}{C['reset']}")
    return False


# ---------------------------------------------------------------- sse

def sse_worker(task_id, stop_evt, on_event):
    since = 0
    while not stop_evt.is_set():
        try:
            url = f"{BASE}/api/exploration/activity/stream?task={task_id}&since={since}"
            req = urllib.request.Request(url, headers={"Accept": "text/event-stream"})
            opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
            with opener.open(req, timeout=180) as resp:
                for raw in resp:
                    if stop_evt.is_set():
                        return
                    line = raw.decode("utf-8", "replace").rstrip("\r\n")
                    if line.startswith("id: "):
                        try:
                            since = int(line[4:].strip())
                        except ValueError:
                            pass
                    elif line.startswith("data: "):
                        try:
                            ev = json.loads(line[6:])
                        except ValueError:
                            continue
                        on_event(ev)
        except Exception as e:
            if stop_evt.is_set():
                return
            CON.log(f"{C['gray']}  （活动流断开，2 秒后重连：{e}）{C['reset']}")
            time.sleep(2)


# ---------------------------------------------------------------- render

def clip(s, n):
    s = (s or "").replace("\r", "")
    s = re.sub(r"\n+", " ⏎ ", s).strip()
    return s if len(s) <= n else s[:n] + "…"


def render(ev):
    kind = ev.get("kind") or ""
    worker = ev.get("worker") or "?"
    ts = (ev.get("ts") or "")[11:19]
    col = wcolor(worker)
    tag = f"{C['gray']}{ts}{C['reset']} {col}[{worker}]{C['reset']}"

    if kind == "thinking":
        if not CON.show_thinking:
            return
        CON.log(f"{tag} {C['gray']}💭 {clip(ev.get('summary'), 160)}{C['reset']}")
        return

    if kind == "usage":
        if not CON.show_usage:
            return
        i, o = ev.get("input_tokens") or 0, ev.get("output_tokens") or 0
        CON.log(f"{tag} {C['gray']}📊 in={i} out={o}{C['reset']}")
        return

    if kind == "round":
        CON.log("")
        CON.log(f"{C['bold']}{C['gray']}── {clip(ev.get('summary'), 80)} ──{C['reset']}")
        return

    if kind == "tool_use":
        tool = ev.get("tool") or "?"
        summary = ev.get("summary") or ""
        # ARTEX sometimes prefixes the summary with the tool name — avoid "Skill Skill {…}"
        if summary.startswith(tool):
            summary = summary[len(tool):].strip()
        CON.log(f"{tag} {C['yellow']}🔧 {tool}{C['reset']} {C['gray']}{clip(summary, 130)}{C['reset']}")
        return

    if kind == "tool_result":
        mark = "✗" if ev.get("is_error") else "↳"
        color = C["red"] if ev.get("is_error") else C["gray"]
        CON.log(f"{tag}   {color}{mark} {clip(ev.get('summary'), 140)}{C['reset']}")
        return

    if kind in ("text", "result"):
        body = ev.get("detail") or ev.get("summary") or ""
        body = body.strip()
        if not body:
            return
        head = "📋" if kind == "result" else "💬"
        lines = body.splitlines()
        CON.log(f"{tag} {head} {lines[0]}")
        for ln in lines[1:]:
            CON.log(f"{C['gray']}{'':9}   {ln}{C['reset']}")
        return

    if kind == "user":
        CON.log(f"{tag} {C['green']}🗣 {clip(ev.get('summary'), 200)}{C['reset']}")
        return

    # unknown kinds: show a compact line instead of dropping the event
    summary = ev.get("summary")
    if summary:
        CON.log(f"{tag} {C['gray']}{kind}: {clip(summary, 120)}{C['reset']}")


# ---------------------------------------------------------------- task ops

def create_task(goal, fast=True):
    body = {
        "name": clip(goal, 40),
        "description": goal,
        "goal": goal,
        "coverage_enabled": True,
    }
    if fast:
        body["seed_first_intent"] = True
    return api("POST", "/api/tasks", body)


def task_status(tid):
    t = api("GET", f"/api/tasks/{tid}")
    return t


def print_status(tid):
    try:
        t = task_status(tid)
    except Exception as e:
        CON.log(f"{C['red']}读取任务失败：{e}{C['reset']}")
        return
    st = t.get("status")
    goals = f"{t.get('goals_met', 0)}/{t.get('goals_total', 0)}"
    tok = t.get("tokens") or {}
    CON.log(
        f"{C['bold']}任务 {tid}{C['reset']} 状态={C['green'] if st == 'running' else C['yellow']}{st}{C['reset']} "
        f"目标={goals} 暂停={'是' if t.get('paused') else '否'} "
        f"token in={tok.get('input', 0)} out={tok.get('output', 0)}"
    )


def print_findings(tid):
    try:
        d = api("GET", f"/api/exploration/findings?task={tid}")
    except Exception as e:
        CON.log(f"{C['red']}读取漏洞失败：{e}{C['reset']}")
        return
    items = d if isinstance(d, list) else (d.get("findings") or d.get("items") or [])
    if not items:
        CON.log(f"{C['gray']}暂无已确认漏洞{C['reset']}")
        return
    for f in items[:30]:
        sev = (f.get("severity") or "").upper()
        color = C["red"] if sev in ("CRITICAL", "HIGH") else C["yellow"]
        CON.log(
            f"{color}[{sev or '?'}]{C['reset']} {clip(f.get('title') or f.get('name'), 70)} "
            f"{C['gray']}{clip(f.get('asset') or f.get('target'), 40)}{C['reset']}"
        )


def print_tasks():
    try:
        d = api("GET", "/api/tasks")
    except Exception as e:
        CON.log(f"{C['red']}读取任务失败：{e}{C['reset']}")
        return
    items = d if isinstance(d, list) else (d.get("tasks") or [])
    if not items:
        CON.log(f"{C['gray']}还没有任务{C['reset']}")
        return
    for t in items[:20]:
        CON.log(
            f"{C['cyan']}#{t.get('id')}{C['reset']} {clip(t.get('name'), 36)} "
            f"{C['gray']}{t.get('status')}{C['reset']}"
        )


HELP = f"""
{C['bold']}ARTEX 终端作战台{C['reset']}

  直接输入一句话就开始打，例如：
    {C['gray']}对 http://target.com 做 web 渗透，重点 SQL 注入和文件上传{C['reset']}
    {C['gray']}192.168.1.0/24 内网横向，先找 SMB 弱口令{C['reset']}

{C['bold']}命令{C['reset']}
  /status          看当前任务进展
  /findings        列出已确认漏洞
  /tasks           列出全部任务
  /stop            暂停当前任务
  /resume          恢复当前任务
  /new             结束当前上下文，下次输入建新任务
  /plan            切换「先规划再执行」模式（默认直接开跑）
  /think           显示/隐藏模型思考过程
  /usage           显示/隐藏 token 统计
  /open            打印 Web 控制台地址
  /quit            退出（任务在后台继续跑）

{C['bold']}命令行参数{C['reset']}
  ARTEX --list             列出全部任务
  ARTEX --task 3           跟踪已有任务（实时输出）
  ARTEX -g "需求"          直接创建任务并跑到结束（适合脚本）

{C['bold']}说明{C['reset']}
  · 有当前任务时，新输入会作为追加指令发给主 Agent（它负责改方向/加意图）
  · 没有当前任务时，输入直接创建任务并立刻下发种子意图
  · 任务状态、漏洞、图谱都可在 Web 控制台看：{BASE}/function/tasks
"""


def wait_task(tid, timeout=0):
    """Poll a task until it reaches a terminal state (used by one-shot mode)."""
    start = time.time()
    while True:
        try:
            st = (api("GET", f"/api/tasks/{tid}", timeout=8).get("status") or "").lower()
        except Exception:
            st = ""
        if st in ("completed", "done", "failed", "archived", "stopped"):
            return st
        if timeout and time.time() - start > timeout:
            return "timeout"
        time.sleep(3)


# ---------------------------------------------------------------- main

def main():
    sys.stdout.reconfigure(encoding="utf-8", errors="replace")

    CON.log(f"{C['cyan']}{C['bold']}")
    CON.log("    ╔═══════════════════════════════════════╗")
    CON.log("    ║   A R T E X   ·   终端作战台          ║")
    CON.log("    ╚═══════════════════════════════════════╝")
    CON.log(C["reset"], )

    if not ensure_backend():
        CON.log(f"{C['red']}后端不可用，退出。{C['reset']}")
        return 1

    # backend summary
    try:
        profs = api("GET", "/api/llm/profiles").get("profiles") or []
        active = next((p for p in profs if p.get("is_default")), None)
        if active:
            CON.log(
                f"{C['gray']}后端 {BASE} ✓   模型 {active.get('model')} "
                f"(ctx {active.get('context_window_k')}K) ✓{C['reset']}"
            )
        else:
            CON.log(f"{C['yellow']}后端 {BASE} ✓   但未设置默认模型，去 /system/llm 配一个{C['reset']}")
        tasks = api("GET", "/api/tasks")
        cnt = len(tasks if isinstance(tasks, list) else (tasks.get("tasks") or []))
        CON.log(f"{C['gray']}现有任务 {cnt} 个{C['reset']}")
    except Exception:
        CON.log(f"{C['gray']}后端 {BASE} ✓{C['reset']}")

    CON.log(f"{C['gray']}输入需求回车开打；/help 看命令；/quit 退出{C['reset']}")
    CON.log("")

    current = None
    stop_evt = threading.Event()
    sse_thread = None
    fast_mode = True

    def attach(tid):
        nonlocal current, sse_thread
        current = tid
        stop_evt.clear()
        sse_thread = threading.Thread(
            target=sse_worker, args=(tid, stop_evt, render), daemon=True
        )
        sse_thread.start()

    # ---- non-interactive entry points
    argv = sys.argv[1:]
    if any(a in ("--list", "-l") for a in argv):
        print_tasks()
        return 0

    opt_task = None
    opt_goal = None
    i = 0
    while i < len(argv):
        a = argv[i]
        if a in ("--task", "-t") and i + 1 < len(argv):
            opt_task = argv[i + 1]
            i += 2
            continue
        if a in ("--goal", "-g") and i + 1 < len(argv):
            opt_goal = argv[i + 1]
            i += 2
            continue
        i += 1

    if opt_task:
        attach(opt_task)
        CON.log(f"{C['green']}▸ 正在跟踪任务 #{opt_task}{C['reset']}")
        print_status(opt_task)
        CON.log("")
        observe(opt_task)
        return 0

    if opt_goal:
        t = create_task(opt_goal, fast=fast_mode)
        tid = t.get("id")
        CON.log(f"{C['green']}▸ 任务 #{tid} 已创建，开跑{C['reset']}")
        CON.log("")
        attach(tid)
        st = wait_task(tid)
        print_status(tid)
        print_findings(tid)
        CON.log(f"{C['gray']}任务结束：{st}{C['reset']}")
        return 0

    while True:
        CON.begin_input()
        try:
            prompt = f"{C['green']}art{C['reset']}{C['gray']}>{C['reset']} "
            line = input(prompt).strip()
        except (EOFError, KeyboardInterrupt):
            CON.end_input()
            CON.log("")
            CON.log(f"{C['gray']}退出。任务在后台继续跑，Web 控制台 {BASE}/function/tasks{C['reset']}")
            return 0
        CON.end_input()

        if not line:
            continue

        # ---- commands
        if line.startswith("/"):
            cmd, _, arg = line[1:].partition(" ")
            cmd = cmd.lower()

            if cmd in ("q", "quit", "exit"):
                CON.log(f"{C['gray']}退出。任务在后台继续跑，Web 控制台 {BASE}/function/tasks{C['reset']}")
                return 0
            if cmd in ("h", "help", "?"):
                CON.log(HELP)
                continue
            if cmd == "status":
                if current:
                    print_status(current)
                else:
                    CON.log(f"{C['gray']}当前没有任务{C['reset']}")
                continue
            if cmd == "findings":
                if current:
                    print_findings(current)
                else:
                    CON.log(f"{C['gray']}当前没有任务{C['reset']}")
                continue
            if cmd == "tasks":
                print_tasks()
                continue
            if cmd in ("stop", "pause"):
                if not current:
                    CON.log(f"{C['gray']}当前没有任务{C['reset']}")
                    continue
                try:
                    api("POST", f"/api/tasks/{current}/control", {"action": "pause"})
                    CON.log(f"{C['yellow']}已暂停任务 {current}{C['reset']}")
                except Exception as e:
                    CON.log(f"{C['red']}暂停失败：{e}{C['reset']}")
                continue
            if cmd == "resume":
                if not current:
                    CON.log(f"{C['gray']}当前没有任务{C['reset']}")
                    continue
                try:
                    api("POST", f"/api/tasks/{current}/control", {"action": "resume"})
                    CON.log(f"{C['green']}已恢复任务 {current}{C['reset']}")
                except Exception as e:
                    CON.log(f"{C['red']}恢复失败：{e}{C['reset']}")
                continue
            if cmd == "new":
                stop_evt.set()
                current = None
                CON.log(f"{C['gray']}已结束当前上下文，下次输入将创建新任务{C['reset']}")
                continue
            if cmd == "plan":
                fast_mode = not fast_mode
                CON.log(
                    f"{C['gray']}模式：{'直接开跑（种子意图）' if fast_mode else '先规划再执行（planner 拆解）'}{C['reset']}"
                )
                continue
            if cmd == "think":
                CON.show_thinking = not CON.show_thinking
                CON.log(f"{C['gray']}思考过程：{'显示' if CON.show_thinking else '隐藏'}{C['reset']}")
                continue
            if cmd == "usage":
                CON.show_usage = not CON.show_usage
                CON.log(f"{C['gray']}token 统计：{'显示' if CON.show_usage else '隐藏'}{C['reset']}")
                continue
            if cmd == "open":
                CON.log(f"{BASE}/function/tasks")
                continue
            CON.log(f"{C['red']}未知命令 /{cmd}，/help 看列表{C['reset']}")
            continue

        # ---- natural language
        try:
            if current is None:
                t = create_task(line, fast=fast_mode)
                tid = t.get("id")
                CON.log(f"{C['green']}▸ 任务 #{tid} 已创建{C['reset']}")
                CON.log(f"{C['gray']}  {'种子意图已下发，worker 开跑' if fast_mode else 'planner 正在拆解目标'}{C['reset']}")
                CON.log("")
                attach(tid)
                observe(tid)
            else:
                api("POST", f"/api/chat?task={current}", {"message": line}, timeout=20)
                CON.log(f"{C['gray']}▸ 已发给主 Agent（任务 #{current}）{C['reset']}")
                observe(current)
        except Exception as e:
            CON.log(f"{C['red']}✗ {e}{C['reset']}")


if __name__ == "__main__":
    try:
        sys.exit(main())
    except KeyboardInterrupt:
        sys.exit(0)
