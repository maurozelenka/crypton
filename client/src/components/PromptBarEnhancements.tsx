'use client';

import { useEffect, useRef, useState } from 'react';
import type { CSSProperties, KeyboardEvent, MutableRefObject, PointerEvent } from 'react';
import { animate, useMotionValue, useMotionValueEvent, useReducedMotion } from 'motion/react';
import './PromptBarEnhancements.css';

const ARROW_UP = [12, 4, 19, 11, 12.35, 4.35, 12.35, 20, 11.65, 20, 11.65, 4.35, 5, 11];
const SQUARE = [12, 6, 18, 6, 18, 12, 18, 18, 6, 18, 6, 12, 6, 6];
const EASE_IN_OUT: [number, number, number, number] = [0.77, 0, 0.175, 1];
const LIGHT_DURATION = 340;

const mix = (a: number, b: number, t: number) => a + (b - a) * t;
const pathAt = (a: number[], b: number[], t: number) => {
  let d = '';
  for (let i = 0; i < a.length; i += 2) {
    d += `${i ? 'L' : 'M'}${mix(a[i], b[i], t).toFixed(2)} ${mix(a[i + 1], b[i + 1], t).toFixed(2)}`;
  }
  return `${d}Z`;
};

const VERTEX = `#version 300 es
out vec2 uv;
void main(){
  vec2 p = vec2((gl_VertexID << 1) & 2, gl_VertexID & 2);
  uv = p;
  gl_Position = vec4(p * 2.0 - 1.0, 0.0, 1.0);
}`;

const FRAGMENT = `#version 300 es
precision highp float;
in vec2 uv;
uniform float time;
uniform float power;
uniform vec3 accent;
out vec4 fragColor;

float grain(vec2 p) {
  return fract(52.982 * fract(dot(p, vec2(0.06711,0.00584))));
}

void main(){
  float t = time * 0.75;
  float x = uv.x;
  float y = uv.y;
  float edge = pow(abs(x * 2.0 - 1.0), 3.0);
  float z = y / (0.27 + edge * 0.5 + power * 0.10);
  float flute = fract(uv.x * 64.0 + y * (2.9 * x - 1.45)) - 0.5;
  float lens = flute / sqrt(0.35 - flute * flute);
  float a = x * 7.0 + 1.25 * sin(x * 3.2 + t) + 0.15 * lens;
  float v = z * 2.3 - a - 0.95 * sin(1.7 * a - t - z) + sin(t) * 2.2;
  float f = 0.5 + 0.5 * cos(v * 2.0);
  float shine = pow(f, 7.0) * (0.4 + 0.3 * cos(a + 1.6 * t));
  float light = 0.23 + f * 0.72 + shine + 0.085 * lens;
  light *= exp(-z * 1.72) * (1.4 + power * 0.84);
  float bloom = smoothstep(0.64, 2.1, light);
  vec3 c = mix(accent * vec3(0.58,0.32,0.9), accent, smoothstep(0.0,0.6,light));
  c = mix(c, vec3(0.88,0.82,1.0), bloom);
  float alpha = (1.0 - exp(-light * 1.35)) * (1.0 - smoothstep(0.18, 0.79, y));
  alpha *= 1.0 - 0.56 * smoothstep(0.055, 0.25, y);
  alpha += (grain(gl_FragCoord.xy)-0.5) * 0.12 * smoothstep(0.0,0.18,alpha);
  fragColor = vec4(c, clamp(alpha,0.0,1.0));
}`;

export interface PromptBarSparkProps {
  active: boolean;
  chargeRef: MutableRefObject<number>;
  sparkColor?: string;
  sparkBoost?: number;
}

export function PromptBarSpark({
  active,
  chargeRef,
  sparkColor = '#905bff',
  sparkBoost = 1
}: PromptBarSparkProps) {
  const reduce = useReducedMotion();
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const [illuminated, setIlluminated] = useState(active);

  useEffect(() => {
    if (illuminated === active) return undefined;
    if (active || reduce) {
      setIlluminated(active);
      return undefined;
    }
    const timer = setTimeout(() => setIlluminated(false), LIGHT_DURATION);
    return () => clearTimeout(timer);
  }, [illuminated, active, reduce]);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas || !illuminated) return undefined;
    const gl = canvas.getContext('webgl2', { premultipliedAlpha: false, antialias: false, depth: false });
    if (!gl) return undefined;
    const still = Boolean(reduce) || sparkBoost <= 0;
    let frame = 0;
    let last = 0;
    let t = 0;
    let energy = 0;
    let visible = false;
    let program: WebGLProgram | null = null;
    let timeLoc: WebGLUniformLocation | null = null;
    let powerLoc: WebGLUniformLocation | null = null;
    chargeRef.current = still ? 0 : 1;

    const draw = (now: number) => {
      const dt = last ? Math.min((now - last) / 1000, 0.05) : 0;
      last = now;
      chargeRef.current *= Math.exp(-3.2 * dt);
      energy += (chargeRef.current - energy) * (1 - Math.exp(-12 * dt));
      t += dt * (0.52 + energy * 0.82);
      gl.uniform1f(timeLoc, t);
      gl.uniform1f(powerLoc, energy);
      gl.drawArrays(gl.TRIANGLES, 0, 3);
      if (!still) frame = requestAnimationFrame(draw);
    };

    const sync = () => {
      cancelAnimationFrame(frame);
      last = 0;
      if (visible && program) draw(performance.now());
    };

    const init = () => {
      const next = gl.createProgram();
      if (!next) return;
      const attach = (type: number, source: string) => {
        const shader = gl.createShader(type);
        if (!shader) return;
        gl.shaderSource(shader, source);
        gl.compileShader(shader);
        gl.attachShader(next, shader);
        gl.deleteShader(shader);
      };
      attach(gl.VERTEX_SHADER, VERTEX);
      attach(gl.FRAGMENT_SHADER, FRAGMENT);
      gl.linkProgram(next);
      if (!gl.getProgramParameter(next, gl.LINK_STATUS)) {
        gl.deleteProgram(next);
        return;
      }
      program = next;
      gl.useProgram(program);
      timeLoc = gl.getUniformLocation(program, 'time');
      powerLoc = gl.getUniformLocation(program, 'power');
      const rgb = getComputedStyle(canvas).color.match(/^rgba?\((\d+),\s*(\d+),\s*(\d+)/);
      const [r, g, b] = rgb ? rgb.slice(1).map(Number) : [144, 91, 255];
      gl.uniform3f(gl.getUniformLocation(program, 'accent'), r / 255, g / 255, b / 255);
      sync();
    };

    const lost = (event: Event) => {
      event.preventDefault();
      cancelAnimationFrame(frame);
      program = null;
    };

    const observer = new IntersectionObserver(([entry]) => {
      visible = entry.isIntersecting;
      sync();
    });
    observer.observe(canvas);
    canvas.addEventListener('webglcontextlost', lost);
    canvas.addEventListener('webglcontextrestored', init);
    init();

    return () => {
      observer.disconnect();
      canvas.removeEventListener('webglcontextlost', lost);
      canvas.removeEventListener('webglcontextrestored', init);
      cancelAnimationFrame(frame);
      gl.useProgram(null);
      if (program) gl.deleteProgram(program);
    };
  }, [illuminated, reduce, sparkBoost, sparkColor, chargeRef]);

  return (
    <canvas
      ref={canvasRef}
      width={896}
      height={200}
      className="pb-spark"
      data-on={active ? '' : undefined}
      aria-hidden="true"
      style={{ '--pb-spark': sparkColor } as CSSProperties}
    />
  );
}

export interface SendGlyphProps {
  busy: boolean;
  morphDuration?: number;
  squash?: number;
  tilt?: number;
}

export function SendGlyph({ busy, morphDuration = 240, squash = 0.12, tilt = 8 }: SendGlyphProps) {
  const reduce = useReducedMotion();
  const svgRef = useRef<SVGSVGElement>(null);
  const pathRef = useRef<SVGPathElement>(null);
  const dir = useRef(busy ? 1 : -1);
  const t = useMotionValue(busy ? 1 : 0);

  useEffect(() => {
    const target = busy ? 1 : 0;
    dir.current = busy ? 1 : -1;
    if (t.get() === target) return undefined;
    const controls = animate(
      t,
      target,
      reduce ? { duration: 0 } : { duration: morphDuration / 1000, ease: EASE_IN_OUT }
    );
    return () => controls.stop();
  }, [busy, morphDuration, reduce, t]);

  useMotionValueEvent(t, 'change', v => {
    pathRef.current?.setAttribute('d', pathAt(ARROW_UP, SQUARE, v));
    const goo = reduce ? 0 : Math.sin(v * Math.PI);
    const sx = 1 - squash * goo;
    if (svgRef.current) {
      svgRef.current.style.transform = goo ? `rotate(${dir.current * tilt * goo}deg) scale(${sx}, ${1 / sx})` : '';
    }
  });

  return (
    <svg
      ref={svgRef}
      className="pb-send-glyph"
      viewBox="0 0 24 24"
      aria-hidden="true"
      fill="currentColor"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinejoin="round"
    >
      <path ref={pathRef} d={pathAt(ARROW_UP, SQUARE, t.get())} />
    </svg>
  );
}

export interface PromptBarEffortProps {
  options: { key: string; label: string }[];
  value: string;
  onChange: (key: string) => void;
  sparkColor?: string;
}

export function PromptBarEffort({
  options,
  value,
  onChange,
  sparkColor = '#905bff'
}: PromptBarEffortProps) {
  const [open, setOpen] = useState(false);
  const wrapRef = useRef<HTMLDivElement>(null);
  const effortIndex = Math.max(
    0,
    options.findIndex(o => o.key === value)
  );
  const current = options[effortIndex] ?? options[0];
  const fraction = effortIndex / Math.max(1, options.length - 1);
  const maxed = options.length > 1 && effortIndex === options.length - 1;

  useEffect(() => {
    if (!open) return undefined;
    const onDown = (e: globalThis.PointerEvent) => {
      if (!wrapRef.current?.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener('pointerdown', onDown);
    return () => document.removeEventListener('pointerdown', onDown);
  }, [open]);

  const setEffort = (i: number) => {
    const next = Math.max(0, Math.min(options.length - 1, i));
    if (next === effortIndex) return;
    onChange(options[next].key);
  };

  const fromPointer = (e: PointerEvent<HTMLDivElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    const k = (e.clientX - rect.left - 14) / Math.max(1, rect.width - 28);
    const position = options.length > 1 ? Math.min(1, Math.max(0, k)) : 0;
    e.currentTarget.style.setProperty('--pb-drag', String(position));
    setEffort(Math.round(position * (options.length - 1)));
  };

  const onKey = (e: KeyboardEvent<HTMLDivElement>) => {
    const step =
      e.key === 'ArrowRight' || e.key === 'ArrowUp' ? 1 : e.key === 'ArrowLeft' || e.key === 'ArrowDown' ? -1 : 0;
    if (step) {
      e.preventDefault();
      setEffort(effortIndex + step);
    } else if (e.key === 'Home') {
      e.preventDefault();
      setEffort(0);
    } else if (e.key === 'End') {
      e.preventDefault();
      setEffort(options.length - 1);
    } else if (e.key === 'Escape' || e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      setOpen(false);
    }
  };

  if (!options.length || !current) return null;

  return (
    <div
      ref={wrapRef}
      className="pb-effort-wrap"
      style={
        {
          '--pb-spark': sparkColor,
          '--pb-accent': maxed ? `color-mix(in srgb, ${sparkColor} 62%, #fafafa)` : '#fafafa'
        } as CSSProperties
      }
    >
      <button
        type="button"
        className="pb-effort-btn"
        aria-label="Choose effort"
        aria-haspopup="dialog"
        aria-expanded={open}
        data-max={maxed ? '' : undefined}
        data-on={open ? '' : undefined}
        onClick={() => setOpen(v => !v)}
      >
        <span>{current.label}</span>
      </button>

      {open ? (
        <div className="pb-effort-menu" role="dialog" aria-label="Effort">
          <div className="pb-effort-level">
            <span key={current.key}>{current.label}</span>
          </div>
          <div
            className="pb-effort-track"
            role="slider"
            tabIndex={0}
            aria-label="Reasoning effort"
            aria-valuemin={0}
            aria-valuemax={options.length - 1}
            aria-valuenow={effortIndex}
            aria-valuetext={current.label}
            style={{ '--pb-position': `var(--pb-drag, ${fraction})` } as CSSProperties}
            onPointerDown={e => {
              if (e.button !== 0 || !e.isPrimary) return;
              e.currentTarget.setPointerCapture(e.pointerId);
              e.currentTarget.focus({ preventScroll: true });
              fromPointer(e);
            }}
            onPointerMove={e => {
              if (e.currentTarget.hasPointerCapture(e.pointerId)) fromPointer(e);
            }}
            onLostPointerCapture={e => e.currentTarget.style.removeProperty('--pb-drag')}
            onKeyDown={onKey}
          >
            <span className="pb-effort-rail">
              <span className="pb-effort-fill">
                <span className="pb-effort-tint" data-max={maxed ? '' : undefined} />
              </span>
              {options.map((opt, i) => (
                <span
                  key={opt.key}
                  className="pb-effort-tick"
                  data-on={i <= effortIndex ? '' : undefined}
                  style={{ left: `${(100 * i) / Math.max(1, options.length - 1)}%` }}
                />
              ))}
              <span className="pb-effort-thumb" />
            </span>
          </div>
        </div>
      ) : null}
    </div>
  );
}
