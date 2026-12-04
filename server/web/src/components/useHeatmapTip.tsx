import { useRef, useState, type CSSProperties } from 'react';

export function useHeatmapTip() {
  const rootRef = useRef<HTMLDivElement>(null);
  const [tip, setTip] = useState<{ text: string; x: number; y: number } | null>(null);

  function showTip(target: HTMLElement, text: string) {
    const container = rootRef.current?.getBoundingClientRect();
    if (!container) return;
    const rect = target.getBoundingClientRect();
    const x = Math.max(8, Math.min(container.width - 8, rect.left - container.left + rect.width / 2));
    setTip({ text, x, y: Math.max(0, rect.top - container.top) });
  }

  const tooltip = tip && <div role="tooltip" className="heatmap-floating-tip"
    style={{ '--tip-x': `${tip.x}px`, top: tip.y } as CSSProperties}>{tip.text}</div>;
  return { rootRef, showTip, hideTip: () => setTip(null), tooltip };
}
