import { useEffect, useRef, useState } from 'react';
import { Maximize2, Minimize2, Minus, Plus, RotateCw } from 'lucide-react';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';

function readTerminalTheme() {
  if (typeof document === 'undefined') {
    return {
      background: '#090b10',
      foreground: '#e4e7ef',
      cursor: '#38bdf8',
      selectionBackground: 'rgba(56,189,248,0.28)',
    };
  }
  const styles = getComputedStyle(document.documentElement);
  const bg = styles.getPropertyValue('--terminal-bg').trim() || '#090b10';
  const accent = styles.getPropertyValue('--brand-accent').trim() || styles.getPropertyValue('--accent-primary').trim() || '#38bdf8';
  return {
    background: bg,
    foreground: '#e6eaf0',
    cursor: accent,
    selectionBackground: 'rgba(148, 163, 184, 0.28)',
  };
}

export type WebTerminalStatus = 'connecting' | 'connected' | 'closed';

export function WebTerminal({
  hostId,
  label,
  visible = true,
  onStatusChange,
}: {
  hostId: string;
  label: string;
  visible?: boolean;
  onStatusChange?: (status: WebTerminalStatus) => void;
}) {
  const containerRef = useRef<HTMLDivElement>(null);
  const termRef = useRef<Terminal | null>(null);
  const fitRef = useRef<FitAddon | null>(null);
  const wsRef = useRef<WebSocket | null>(null);
  const onStatusChangeRef = useRef(onStatusChange);
  onStatusChangeRef.current = onStatusChange;

  const [status, setStatus] = useState<WebTerminalStatus>('connecting');
  const [fullscreen, setFullscreen] = useState(false);
  const [fontSize, setFontSize] = useState(14);
  const [sessionSeq, setSessionSeq] = useState(0);

  const updateStatus = (next: WebTerminalStatus) => {
    setStatus(next);
    onStatusChangeRef.current?.(next);
  };

  const syncSize = () => {
    const el = containerRef.current;
    const fit = fitRef.current;
    const term = termRef.current;
    const ws = wsRef.current;
    if (!el || !fit || !term) return;
    if (el.offsetWidth === 0 || el.offsetHeight === 0) return;
    try {
      fit.fit();
      if (ws && ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }));
      }
    } catch {
      // ignore layout transient
    }
  };

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;

    const term = new Terminal({
      cursorBlink: true,
      fontSize,
      lineHeight: 1.42,
      fontFamily: 'ui-monospace, "JetBrains Mono", "Fira Code", Menlo, monospace',
      theme: readTerminalTheme(),
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.open(el);
    termRef.current = term;
    fitRef.current = fit;

    requestAnimationFrame(() => {
      try {
        fit.fit();
      } catch {
        // ignore
      }
    });

    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const ws = new WebSocket(`${proto}//${window.location.host}/api/servers/${hostId}/pty`);
    wsRef.current = ws;
    updateStatus('connecting');

    ws.onopen = () => {
      updateStatus('connected');
      syncSize();
      term.focus();
    };
    ws.onmessage = (ev) => {
      if (typeof ev.data === 'string') {
        term.write(ev.data);
      }
    };
    ws.onclose = () => {
      updateStatus('closed');
      term.write('\r\n\x1b[90m[Session closed — 点击右上角「重连」重新建立连接]\x1b[0m\r\n');
    };
    ws.onerror = () => {
      updateStatus('closed');
    };

    const disp = term.onData((data) => {
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'input', data }));
      }
    });

    const ro = new ResizeObserver(() => {
      requestAnimationFrame(syncSize);
    });
    ro.observe(el);
    window.addEventListener('resize', syncSize);

    return () => {
      ro.disconnect();
      window.removeEventListener('resize', syncSize);
      disp.dispose();
      ws.close();
      term.dispose();
      termRef.current = null;
      fitRef.current = null;
      wsRef.current = null;
    };
  }, [hostId, sessionSeq]);

  // Dynamically update font size without dropping SSH session
  useEffect(() => {
    if (termRef.current) {
      termRef.current.options.fontSize = fontSize;
      requestAnimationFrame(syncSize);
    }
  }, [fontSize]);

  // Re-fit after fullscreen toggle
  useEffect(() => {
    const t = setTimeout(syncSize, 40);
    return () => clearTimeout(t);
  }, [fullscreen]);

  // Re-fit & restore focus whenever a backgrounded terminal tab becomes visible again
  useEffect(() => {
    if (!visible) return;
    const raf = requestAnimationFrame(() => {
      syncSize();
      termRef.current?.focus();
    });
    const t = setTimeout(syncSize, 80);
    return () => {
      cancelAnimationFrame(raf);
      clearTimeout(t);
    };
  }, [visible]);

  // Live-sync xterm palette whenever global theme or data-palette changes without dropping SSH session
  useEffect(() => {
    if (typeof document === 'undefined') return;
    const mo = new MutationObserver(() => {
      if (termRef.current) {
        termRef.current.options.theme = readTerminalTheme();
      }
    });
    mo.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ['class', 'data-palette'],
    });
    return () => mo.disconnect();
  }, []);

  return (
    <div
      className={
        fullscreen
          ? 'fixed inset-0 z-50 bg-[var(--terminal-bg)] flex flex-col'
          : 'glass-card rounded-2xl overflow-hidden flex flex-col flex-1 min-h-0 h-full border border-[var(--border-subtle)]'
      }
    >
      <div className="px-4 py-2.5 border-b border-[var(--border-subtle)] bg-[var(--bg-elevated)]/90 flex items-center justify-between gap-3 text-[13px] font-mono-num shrink-0">
        <div className="flex items-center gap-2.5 min-w-0">
          <span
            className={`w-2.5 h-2.5 rounded-full shrink-0 ${
              status === 'connected' ? 'bg-emerald-400' : status === 'connecting' ? 'bg-amber-400 animate-pulse' : 'bg-rose-400'
            }`}
          />
          <span className="truncate font-medium text-[var(--text-main)]">{label}</span>
          <span className="hidden sm:inline text-[12px] text-[var(--text-muted)]">
            · {status === 'connected' ? 'Web PTY 已连接' : status === 'connecting' ? '正在经 Vault 拨号...' : '已断开'}
          </span>
        </div>

        <div className="flex items-center gap-1.5 shrink-0">
          <button
            type="button"
            onClick={() => setFontSize((s) => Math.max(11, s - 1))}
            title="缩小字体"
            className="p-1.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] hover:text-[var(--text-main)] cursor-pointer transition"
          >
            <Minus className="w-3.5 h-3.5" />
          </button>
          <span className="px-1.5 text-[11.5px] text-[var(--text-muted)] select-none">{fontSize}px</span>
          <button
            type="button"
            onClick={() => setFontSize((s) => Math.min(20, s + 1))}
            title="放大字体"
            className="p-1.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] hover:text-[var(--text-main)] cursor-pointer transition"
          >
            <Plus className="w-3.5 h-3.5" />
          </button>

          <button
            type="button"
            onClick={() => setSessionSeq((n) => n + 1)}
            title="重新连接"
            className="ml-1 px-2.5 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] flex items-center gap-1 cursor-pointer transition"
          >
            <RotateCw className="w-3.5 h-3.5" /> 重连
          </button>

          <button
            type="button"
            onClick={() => setFullscreen((f) => !f)}
            title={fullscreen ? '退出全屏' : '全屏终端'}
            className="px-2.5 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--accent-cyan)] flex items-center gap-1 cursor-pointer transition"
          >
            {fullscreen ? <Minimize2 className="w-3.5 h-3.5" /> : <Maximize2 className="w-3.5 h-3.5" />}
            {fullscreen ? '退出全屏' : '全屏'}
          </button>
        </div>
      </div>

      <div
        ref={containerRef}
        className="w-full p-3.5 flex-1 min-h-0"
        style={{
          background: 'var(--terminal-bg)',
          height: fullscreen ? 'calc(100vh - 46px)' : undefined,
          minHeight: fullscreen ? undefined : '420px',
        }}
      />
    </div>
  );
}
