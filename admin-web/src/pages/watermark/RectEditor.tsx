import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";

// 自绘拖框组件（AntD 无现成件，规划 4.2）：宿主 <img>/<video> + 绝对定位 canvas 覆盖层。
// 坐标系全程归一化（0~1 相对宿主自然尺寸）——窗口 resize、图片重载后按归一化值重算不漂移；
// canvas 物理尺寸 × devicePixelRatio 保证高分屏清晰；提交时由调用方 × 自然尺寸转像素。
// 交互：空白处拖动画框（<8px 视为误触丢弃）→ 点击框选中 → 四角手柄缩放 / 拖拽移动 /
// Delete 删除选中 / Escape 取消绘制中；maxRects=1 为单框模式（画新框即替换）。

export type NormRect = { x: number; y: number; w: number; h: number };

const TEAL = "#0D9488";
const HANDLE = 8; // 四角手柄边长（CSS px）
const SNAP = 10; // 手柄命中半径（CSS px）

type Mode =
  | { kind: "idle" }
  | { kind: "draw"; sx: number; sy: number; cx: number; cy: number }
  | { kind: "move"; idx: number; grabX: number; grabY: number; orig: NormRect }
  | { kind: "resize"; idx: number; corner: 0 | 1 | 2 | 3; orig: NormRect };

const clamp01 = (v: number) => Math.min(1, Math.max(0, v));

export default function RectEditor(props: {
  host: React.ReactNode;
  rects: NormRect[];
  onChange: (rects: NormRect[]) => void;
  maxRects?: number;
  disabled?: boolean;
  label: string;
}) {
  const { host, rects, onChange, maxRects = 0, disabled = false, label } = props;
  const wrapRef = useRef<HTMLDivElement | null>(null);
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const [size, setSize] = useState({ w: 0, h: 0 });
  const [mode, setMode] = useState<Mode>({ kind: "idle" });
  const [selected, setSelected] = useState(-1);

  // 宿主显示尺寸（ResizeObserver 跟随容器，图片/视频按宽自适应时高度同步）
  useLayoutEffect(() => {
    const el = wrapRef.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setSize({ w: el.clientWidth, h: el.clientHeight }));
    ro.observe(el);
    setSize({ w: el.clientWidth, h: el.clientHeight });
    return () => ro.disconnect();
  }, []);

  const evNorm = useCallback((e: { clientX: number; clientY: number }): { x: number; y: number } => {
    const r = wrapRef.current!.getBoundingClientRect();
    return {
      x: clamp01((e.clientX - r.left) / r.width),
      y: clamp01((e.clientY - r.top) / r.height)
    };
  }, []);

  // 绘制（含选中态、四角手柄、绘制中虚线预览）
  const draw = useCallback(() => {
    const canvas = canvasRef.current;
    if (!canvas || size.w === 0) return;
    const dpr = window.devicePixelRatio || 1;
    canvas.width = Math.max(1, Math.round(size.w * dpr));
    canvas.height = Math.max(1, Math.round(size.h * dpr));
    const ctx = canvas.getContext("2d")!;
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, size.w, size.h);

    const paint = (r: NormRect, sel: boolean, preview = false) => {
      const x = r.x * size.w, y = r.y * size.h, w = r.w * size.w, h = r.h * size.h;
      ctx.fillStyle = "rgba(13, 148, 136, 0.15)";
      ctx.fillRect(x, y, w, h);
      ctx.strokeStyle = TEAL;
      ctx.lineWidth = sel || preview ? 2 : 1.5;
      if (preview) ctx.setLineDash([6, 4]);
      ctx.strokeRect(x, y, w, h);
      ctx.setLineDash([]);
      if (sel && !preview) {
        for (const [cx, cy] of [
          [x, y], [x + w, y], [x, y + h], [x + w, y + h]
        ]) {
          ctx.fillStyle = "#fff";
          ctx.fillRect(cx - HANDLE / 2, cy - HANDLE / 2, HANDLE, HANDLE);
          ctx.strokeRect(cx - HANDLE / 2, cy - HANDLE / 2, HANDLE, HANDLE);
        }
      }
    };
    rects.forEach((r, i) => paint(r, i === selected));
    if (mode.kind === "draw") {
      const r: NormRect = {
        x: Math.min(mode.sx, mode.cx), y: Math.min(mode.sy, mode.cy),
        w: Math.abs(mode.cx - mode.sx), h: Math.abs(mode.cy - mode.sy)
      };
      paint(r, true, true);
    }
  }, [rects, size, mode, selected]);

  useLayoutEffect(() => { draw(); }, [draw]);

  // 命中检测：四角手柄（选中框，屏幕 SNAP px 内）
  const cornerAt = (p: { x: number; y: number }, r: NormRect): 0 | 1 | 2 | 3 | -1 => {
    const corners: Array<[number, number]> = [
      [r.x, r.y], [r.x + r.w, r.y], [r.x, r.y + r.h], [r.x + r.w, r.y + r.h]
    ];
    for (let i = 0; i < 4; i++) {
      if (Math.abs((p.x - corners[i][0]) * size.w) <= SNAP && Math.abs((p.y - corners[i][1]) * size.h) <= SNAP) {
        return i as 0 | 1 | 2 | 3;
      }
    }
    return -1;
  };
  // 命中检测：点在框内（后画的优先）
  const hitRect = (p: { x: number; y: number }): number => {
    for (let i = rects.length - 1; i >= 0; i--) {
      const r = rects[i];
      if (p.x >= r.x && p.x <= r.x + r.w && p.y >= r.y && p.y <= r.y + r.h) return i;
    }
    return -1;
  };

  const onMouseDown = (e: React.MouseEvent) => {
    if (disabled) return;
    const p = evNorm(e);
    if (selected >= 0 && rects[selected]) {
      const c = cornerAt(p, rects[selected]);
      if (c !== -1) {
        setMode({ kind: "resize", idx: selected, corner: c, orig: rects[selected] });
        return;
      }
    }
    const idx = hitRect(p);
    if (idx >= 0) {
      setSelected(idx);
      setMode({ kind: "move", idx, grabX: p.x, grabY: p.y, orig: rects[idx] });
      return;
    }
    if (maxRects === 1) {
      onChange([]);
      setSelected(-1);
    } else if (maxRects > 0 && rects.length >= maxRects) {
      return;
    }
    setMode({ kind: "draw", sx: p.x, sy: p.y, cx: p.x, cy: p.y });
    setSelected(-1);
  };

  const onMouseMove = (e: React.MouseEvent) => {
    if (mode.kind === "idle" || disabled) return;
    const p = evNorm(e);
    if (mode.kind === "draw") {
      setMode({ ...mode, cx: p.x, cy: p.y });
      return;
    }
    if (mode.kind === "move") {
      const dx = p.x - mode.grabX, dy = p.y - mode.grabY;
      const next: NormRect = {
        x: clamp01(mode.orig.x + dx),
        y: clamp01(mode.orig.y + dy),
        w: mode.orig.w, h: mode.orig.h
      };
      next.x = Math.min(next.x, 1 - next.w);
      next.y = Math.min(next.y, 1 - next.h);
      const nexts = rects.slice();
      nexts[mode.idx] = next;
      onChange(nexts);
      return;
    }
    // resize：固定对角，按当前点重算
    const orig = mode.orig;
    const fixedBr = { x: orig.x + orig.w, y: orig.y + orig.h }; // 固定右下
    const fixedTl = { x: orig.x, y: orig.y }; // 固定左上
    const anchors: Array<[number, number]> = [
      [fixedBr.x, fixedBr.y], [fixedTl.x, fixedBr.y], [fixedBr.x, fixedTl.y], [fixedTl.x, fixedTl.y]
    ];
    const [ax, ay] = anchors[mode.corner];
    const next: NormRect = {
      x: Math.min(ax, p.x), y: Math.min(ay, p.y),
      w: Math.abs(p.x - ax), h: Math.abs(p.y - ay)
    };
    const nexts = rects.slice();
    nexts[mode.idx] = next;
    onChange(nexts);
  };

  const onMouseUp = () => {
    if (mode.kind === "draw") {
      const r: NormRect = {
        x: Math.min(mode.sx, mode.cx), y: Math.min(mode.sy, mode.cy),
        w: Math.abs(mode.cx - mode.sx), h: Math.abs(mode.cy - mode.sy)
      };
      // <8 屏幕像素视为误触
      if (r.w * size.w >= 8 && r.h * size.h >= 8 && r.w > 0.001 && r.h > 0.001) {
        const nexts = rects.slice();
        nexts.push(r);
        onChange(nexts);
        setSelected(nexts.length - 1);
      }
    } else if (mode.kind === "move" || mode.kind === "resize") {
      // 拖缩后过小的框直接丢弃
      const nexts = rects.filter((r) => r.w > 0.005 && r.h > 0.005);
      if (nexts.length !== rects.length) {
        onChange(nexts);
        setSelected(-1);
      }
    }
    setMode({ kind: "idle" });
  };

  // Delete 删除选中 / Escape 取消绘制
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (disabled) return;
      const tag = (e.target as HTMLElement)?.tagName;
      if (tag === "INPUT" || tag === "TEXTAREA") return;
      if (e.key === "Escape" && mode.kind === "draw") setMode({ kind: "idle" });
      if ((e.key === "Delete" || e.key === "Backspace") && selected >= 0) {
        const nexts = rects.filter((_, i) => i !== selected);
        onChange(nexts);
        setSelected(-1);
        e.preventDefault();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [mode.kind, selected, rects, disabled, onChange]);

  return (
    <div style={{ display: "flex", gap: 12, alignItems: "flex-start" }}>
      <div
        ref={wrapRef}
        style={{ position: "relative", flex: 1, minWidth: 0, cursor: disabled ? "default" : "crosshair" }}
        role="img"
        aria-label={`${label}：当前 ${rects.length} 个框`}
      >
        <div style={{ pointerEvents: "none" }}>{host}</div>
        <canvas
          ref={canvasRef}
          onMouseDown={onMouseDown}
          onMouseMove={onMouseMove}
          onMouseUp={onMouseUp}
          onMouseLeave={onMouseUp}
          style={{
            position: "absolute", inset: 0, width: "100%", height: "100%",
            pointerEvents: disabled ? "none" : "auto"
          }}
        />
      </div>
      <div style={{ width: 150, flexShrink: 0 }}>
        <div style={{ fontSize: 12, color: "#64748b", marginBottom: 8 }}>
          {maxRects === 1 ? "框住字幕区域（单框）" : `已画 ${rects.length} 个框，贴着水印画`}
        </div>
        {rects.map((r, i) => (
          <div
            key={i}
            onClick={() => setSelected(i)}
            style={{
              display: "flex", justifyContent: "space-between", alignItems: "center",
              padding: "4px 8px", marginBottom: 4, fontSize: 13, borderRadius: 6, cursor: "pointer",
              background: i === selected ? "rgba(13,148,136,0.12)" : "#f8fafc",
              border: `1px solid ${i === selected ? TEAL : "#e2e8f0"}`
            }}
          >
            <span>框 {i + 1}（{(r.w * 100).toFixed(0)}%×{(r.h * 100).toFixed(0)}%）</span>
            {!disabled && (
              <a
                style={{ color: "#ef4444", fontSize: 12 }}
                onClick={() => {
                  onChange(rects.filter((_, k) => k !== i));
                  setSelected(-1);
                }}
              >
                删除
              </a>
            )}
          </div>
        ))}
      </div>
    </div>
  );
}
