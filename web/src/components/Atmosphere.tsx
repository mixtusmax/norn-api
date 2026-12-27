import { useEffect, useRef } from 'react';

export function NornMark() {
  return (
    <span className="brand-mark" aria-hidden="true">
      <svg width="16" height="16" viewBox="0 0 24 24" fill="none">
        <path d="M5 19V5M19 19V5" stroke="#F8FAFC" strokeWidth="2.4" strokeLinecap="round" />
        <path d="M5 6L19 18" stroke="#14B8A6" strokeWidth="2.4" strokeLinecap="round" />
        <circle cx="12" cy="12" r="2.2" fill="#0B0F14" stroke="#5EEAD4" strokeWidth="1.6" />
      </svg>
    </span>
  );
}

export function Atmosphere({ mode }: { mode: 'dark' | 'light' }) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    let seed = 20261227;
    const rnd = () => {
      seed |= 0;
      seed = (seed + 0x6d2b79f5) | 0;
      let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
      t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
      return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
    };
    const hues = ['#ffffff', '#fafafa', '#e4e4e7', '#d4d4d8', '#f4f4f5'];
    const stars = Array.from({ length: 210 }, (_, i) => ({
      x: rnd(),
      y: rnd(),
      r: i < 8 ? 1.45 + rnd() * 0.55 : 0.45 + rnd() * 0.95,
      a: i < 8 ? 0.72 + rnd() * 0.25 : 0.18 + rnd() * 0.55,
      ph: rnd() * Math.PI * 2,
      sp: 0.4 + rnd() * 1.1,
      col: hues[Math.floor(rnd() * hues.length)],
      glint: i < 6,
    }));

    const draw = (t: number) => {
      const dpr = Math.min(window.devicePixelRatio || 1, 2);
      const w = window.innerWidth;
      const h = window.innerHeight;
      if (canvas.width !== Math.round(w * dpr) || canvas.height !== Math.round(h * dpr)) {
        canvas.width = Math.round(w * dpr);
        canvas.height = Math.round(h * dpr);
      }
      const ctx = canvas.getContext('2d');
      if (!ctx) return;
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      ctx.clearRect(0, 0, w, h);
      for (const st of stars) {
        const px = st.x * w;
        const py = st.y * h;
        const tw = 0.72 + 0.28 * Math.sin(t * 0.0014 * st.sp + st.ph);
        ctx.globalAlpha = st.a * tw;
        ctx.fillStyle = st.col;
        ctx.beginPath();
        ctx.arc(px, py, st.r, 0, Math.PI * 2);
        ctx.fill();
        if (st.glint) {
          ctx.globalAlpha = st.a * tw * 0.42;
          ctx.fillRect(px - st.r * 3.6, py - 0.35, st.r * 7.2, 0.7);
          ctx.fillRect(px - 0.35, py - st.r * 3.6, 0.7, st.r * 7.2);
        }
      }
      ctx.globalAlpha = 1;
    };

    draw(0);
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches || mode !== 'dark') return;
    let raf = 0;
    let last = 0;
    const loop = (now: number) => {
      if (now - last > 65) {
        draw(now);
        last = now;
      }
      raf = requestAnimationFrame(loop);
    };
    raf = requestAnimationFrame(loop);
    return () => cancelAnimationFrame(raf);
  }, [mode]);

  return (
    <>
      <div className="daylight-layer" aria-hidden="true">
        <div className="solar-halo" />
        <div className="sun-shaft sun-shaft-1" />
        <div className="louver-shadow louver-1" />
        <div className="sun-shaft sun-shaft-2" />
        <div className="louver-shadow louver-2" />
        <div className="sun-shaft sun-shaft-3" />
        <div className="louver-shadow louver-3" />
      </div>
      <div className="cosmic-layer" aria-hidden="true">
        <div className="cosmic-nebula" />
        <canvas ref={canvasRef} className="cosmic-canvas" />
      </div>
    </>
  );
}
