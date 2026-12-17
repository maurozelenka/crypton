"use client";

import { useEffect, useRef, type RefObject } from "react";

import { cn } from "@/lib/utils";

/*
 * The aura: the light the send screen is made of, for anything else that
 * wants it.
 *
 * Two ways of wearing it. `halo` is the light that runs round the edge of the
 * send screen, turned inside out — it hugs the outside of a box (a prompt
 * bar, a chat bubble) and falls away from it. `fill` is the same light poured
 * into a shape: a button, the disc behind an icon.
 *
 * The shader is the send screen's own nebula and its own colour wheel, with
 * the same numbers, so the two cannot drift apart in look. Its colours are
 * the palette's real hues, read from the root.
 *
 * A page may carry a dozen of these and a browser will only keep a handful of
 * WebGL contexts alive, so there is one context for all of them. Each aura is
 * an ordinary 2D canvas; the one hidden WebGL canvas draws each in turn and
 * the picture is copied across. Only the ones on screen are drawn, at about
 * thirty frames a second, which is plenty for light that drifts this slowly.
 */

const VERT = `#version 300 es
void main() {
  vec2 p = vec2(float((gl_VertexID << 1) & 2), float(gl_VertexID & 2));
  gl_Position = vec4(p * 2.0 - 1.0, 0.0, 1.0);
}`;

const FRAG = `#version 300 es
precision highp float;
precision highp int;
out vec4 frag;

uniform vec2 uRes;      /* device pixels */
uniform float uPx;      /* device pixels per CSS pixel */
uniform float uTime;
uniform float uMode;    /* 0 halo, 1 fill, 2 blast */
uniform vec2 uBox;      /* the box's half size, CSS pixels */
uniform float uRadius;
uniform float uSpread;
uniform float uZoom;
uniform float uGain;
uniform float uThick;
/* blast: where it started (CSS px from the centre), the wave's radius and
   width, how much of it is still a wave, the wash behind it, the rim. */
uniform vec2 uOrigin;
uniform float uWave;
uniform float uWaveW;
uniform float uWaveK;
uniform float uFill;
uniform float uEdge;
uniform vec2 uSeed;
uniform vec3 uIndigo, uViolet, uPeach, uPink, uGreen, uHueB;

float hash(vec2 p) {
  uvec2 q = uvec2(ivec2(floor(p)));
  uint h = q.x * 1597334677u ^ q.y * 3812015801u;
  h ^= h >> 16;
  h *= 2246822519u;
  h ^= h >> 13;
  return float(h >> 8) / 16777216.0;
}
float noise(vec2 p) {
  vec2 i = floor(p), f = fract(p);
  f = f * f * f * (f * (f * 6.0 - 15.0) + 10.0);
  return mix(mix(hash(i), hash(i + vec2(1.0, 0.0)), f.x),
             mix(hash(i + vec2(0.0, 1.0)), hash(i + vec2(1.0, 1.0)), f.x), f.y);
}
float fbm(vec2 p) {
  float a = 0.5, s = 0.0;
  for (int i = 0; i < 3; i++) { s += a * noise(p); p = mat2(0.8, -0.6, 0.6, 0.8) * p * 2.03 + 7.1; a *= 0.5; }
  return clamp((s - 0.4375) * 1.45 + 0.4375, 0.0, 1.0);
}
float fbm2(vec2 p) {
  float s = 0.5 * noise(p);
  s += 0.25 * noise(mat2(0.8, -0.6, 0.6, 0.8) * p * 2.03 + 7.1);
  return clamp((s * 1.1667 - 0.4375) * 1.45 + 0.4375, 0.0, 1.0);
}
vec3 deep(vec3 c) { return c * c * 1.12; }
vec3 iri(float t) {
  t = fract(t) * 5.0;
  float k = smoothstep(0.0, 1.0, fract(t));
  return t < 1.0 ? mix(uViolet, uPink, k)
       : t < 2.0 ? mix(uPink, uPeach, k)
       : t < 3.0 ? mix(uPeach, uGreen, k)
       : t < 4.0 ? mix(uGreen, uHueB, k)
       : mix(uHueB, uViolet, k);
}
vec3 chrome(float t) {
  float sheen = 0.5 + 0.5 * sin(t * 12.57 + 1.0);
  return mix(iri(t), vec3(1.0), min(0.3 * sheen * sheen, 1.0));
}
/* Deep violet with the chrome turning slowly through it. */
vec3 nebula(vec2 p, float z) {
  vec2 q = p * z * 0.38 + 4000.0;
  float d1 = fbm(q * 0.005 + vec2(uTime * 0.07, 3.0));
  float d2 = fbm(q * 0.009 - vec2(uTime * 0.05, uTime * 0.06) + 7.0);
  vec3 tone = mix(deep(uViolet), deep(uIndigo), smoothstep(0.35, 0.8, d1) * 0.5);
  tone = mix(tone, chrome(d1 * 1.5 + d2 * 0.5 + dot(q, vec2(0.0009, 0.0006)) + uTime * 0.04), 0.62);
  return tone * (0.78 + 0.45 * d2);
}

void main() {
  vec2 size = uRes / uPx;
  vec2 p = vec2(gl_FragCoord.x, uRes.y - gl_FragCoord.y) / uPx - size * 0.5;
  vec2 np = p + uSeed;
  vec3 white = vec3(1.0);

  /* How far this pixel is outside the rounded box; negative inside it. */
  vec2 bq = abs(p) - uBox + uRadius;
  float d = length(max(bq, 0.0)) + min(max(bq.x, bq.y), 0.0) - uRadius;

  if (uMode < 0.5) {
    float ed = abs(d);
    vec2 ev = p / uBox;
    /* Colour goes once round the wheel as it goes once round the box. */
    float around = atan(ev.y, ev.x) / 6.2832;
    float sway = fbm2(ev * 0.9 + vec2(uTime * 0.05, -uTime * 0.04) + uSeed * 0.01);
    float t = around + uTime * 0.03 + 0.12 * sway + uSeed.x * 0.001;
    float thick = (13.0 + 4.0 * sin(around * 12.57 + uTime * 0.4)) * uThick;
    float band = exp(-pow(ed / thick, 1.4));
    float wash = 0.3 * exp(-ed / (42.0 * uThick));
    vec3 tone = mix(nebula(np, 1.0) * 1.45 + iri(t) * 0.22, white, 0.3 * exp(-ed / 5.0));
    /* It gathers and thins as it goes round, so it is light and not a ring. */
    float breathe = 0.5 + 0.8 * fbm2(ev * 1.3 + vec2(-uTime * 0.06, uTime * 0.05) + 3.0 + uSeed * 0.02);
    /* And is gone before the canvas ends. */
    float fade = smoothstep(uSpread, uSpread * 0.4, d);
    vec3 col = tone * (band * 0.95 + wash) * breathe * fade * uGain;
    float la = clamp(max(col.r, max(col.g, col.b)), 0.0, 1.0);
    frag = vec4(min(col, vec3(la)), la);
  } else if (uMode > 1.5) {
    /* Inside the box only. */
    if (d > 0.0) { frag = vec4(0.0); return; }
    float dist = length(p - uOrigin);
    /* A cloud, not a ring: a wide soft front with the light still standing
       behind it, broken up by the same slow noise the halo breathes with. */
    float ahead = dist - uWave;
    /* Soft ahead of the front, and gone again behind it: the light travels
       out as a band and leaves the middle of the box dark. */
    float wave = (ahead > 0.0
      ? exp(-pow(ahead / uWaveW, 1.6))
      : exp(-pow(-ahead / (uWaveW * 0.7), 1.3))) * uWaveK;
    float fill = (1.0 - smoothstep(uWave * 0.1, uWave + uWaveW * 0.6, dist)) * uFill;
    float cloud = 0.45 + 0.9 * fbm2(p * 0.018 + uSeed * 0.01 + vec2(uTime * 0.05, -uTime * 0.04));
    wave *= cloud;
    fill *= cloud;
    /* The rim lights as the cloud reaches it: lit inside the front, dark
       beyond it, so the edge glow travels out with the blast. */
    float reached = 1.0 - smoothstep(uWave - 24.0, uWave + 24.0, dist);
    float rim = (exp(d / 4.0) + 0.25 * exp(d / 12.0)) * uEdge * reached;
    vec3 tone = nebula(np, 1.0) * 1.5
              + iri(atan(p.y - uOrigin.y, p.x - uOrigin.x) / 6.2832 + uTime * 0.03) * 0.25;
    vec3 col = tone * (wave + fill + rim) * uGain;
    float la = clamp(max(col.r, max(col.g, col.b)), 0.0, 1.0);
    frag = vec4(min(col, vec3(la)), la);
  } else {
    vec2 z = np * uZoom;
    /* Held deeper than the halo's: this light has an icon or a word to
       carry, and has to stay dark enough for white to read on it. */
    vec3 col = nebula(z, 1.0) * 0.98
             + iri(dot(z, vec2(0.0011, 0.0007)) + uTime * 0.03) * 0.1;
    col *= col * 0.3 + 0.8;
    /* A hair of white heat on the rim, as the send screen's edge has. */
    col = mix(col, white, 0.22 * exp(d / 2.5));
    frag = vec4(clamp(col * uGain, 0.0, 1.0), 1.0);
  }
}`;

type Mode = "halo" | "fill" | "blast";

type Aura = {
  canvas: HTMLCanvasElement;
  ctx: CanvasRenderingContext2D;
  mode: Mode;
  radius: number;
  spread: number;
  zoom: number;
  gain: number;
  thick: number;
  seed: number;
  /** blast: when the last one went off (ms, 0 when none is running), and
   *  where, in CSS px from the box's centre. */
  burstAt: number;
  /** blast: no light standing at the start, only the wave and the rim */
  bare: boolean;
  /** false holds it still: nothing is drawn until it is on again. */
  on: boolean;
  ox: number;
  oy: number;
  seen: boolean;
  /** Its size in CSS pixels. */
  w: number;
  h: number;
};

type Engine = {
  gl: WebGL2RenderingContext;
  canvas: HTMLCanvasElement;
  U: Record<string, WebGLUniformLocation | null>;
};

const auras = new Set<Aura>();
let engine: Engine | null | undefined;
let raf = 0;
let last = 0;
let still = false;
/* The clock the light runs on. A page that plays its own time (slowed, or
   paused for a still) can hand it one with `setAuraClock`. */
let clock: () => number = () => performance.now();
/* On a page's own clock every frame is drawn: its time may be stepped
   frame by frame for a film, and must not fall between draws. */
let ownClock = false;
export function setAuraClock(fn: (() => number) | null) {
  clock = fn ?? (() => performance.now());
  ownClock = !!fn;
  last = 0;
  wake();
}

export function readColor(token: string): [number, number, number] {
  const value = getComputedStyle(document.documentElement)
    .getPropertyValue(token)
    .trim();
  const ctx = document.createElement("canvas").getContext("2d");
  if (!ctx || !value) return [1, 1, 1];
  ctx.fillStyle = value;
  ctx.fillRect(0, 0, 1, 1);
  const [r, g, b] = ctx.getImageData(0, 0, 1, 1).data;
  return [r / 255, g / 255, b / 255];
}

function start(): Engine | null {
  if (engine !== undefined) return engine;
  engine = null;
  const canvas = document.createElement("canvas");
  canvas.width = 64;
  canvas.height = 64;
  const gl = canvas.getContext("webgl2", {
    alpha: true,
    premultipliedAlpha: true,
    antialias: false,
  });
  if (!gl) return null;

  const prog = gl.createProgram();
  for (const [type, src] of [
    [gl.VERTEX_SHADER, VERT],
    [gl.FRAGMENT_SHADER, FRAG],
  ] as const) {
    const sh = gl.createShader(type);
    if (!sh) return null;
    gl.shaderSource(sh, src);
    gl.compileShader(sh);
    gl.attachShader(prog, sh);
  }
  gl.linkProgram(prog);
  if (!gl.getProgramParameter(prog, gl.LINK_STATUS)) return null;
  gl.useProgram(prog);
  gl.bindVertexArray(gl.createVertexArray());

  const names = [
    "uRes",
    "uPx",
    "uTime",
    "uMode",
    "uBox",
    "uRadius",
    "uSpread",
    "uZoom",
    "uGain",
    "uThick",
    "uOrigin",
    "uWave",
    "uWaveW",
    "uWaveK",
    "uFill",
    "uEdge",
    "uSeed",
    "uIndigo",
    "uViolet",
    "uPeach",
    "uPink",
    "uGreen",
    "uHueB",
  ];
  const U = Object.fromEntries(
    names.map((n) => [n, gl.getUniformLocation(prog, n)]),
  );

  /* The send screen's colours, made the way it makes them. */
  const violet = readColor("--color-accent-violet");
  const peach = readColor("--color-accent-peach");
  gl.uniform3fv(U.uIndigo, readColor("--color-accent-indigo"));
  gl.uniform3fv(U.uViolet, violet);
  gl.uniform3fv(U.uPeach, peach);
  gl.uniform3fv(
    U.uPink,
    violet.map((v, i) => {
      const m = (v + peach[i]) / 2;
      return m + (1 - m) * 0.18;
    }),
  );
  gl.uniform3fv(U.uGreen, readColor("--color-positive"));
  gl.uniform3fv(U.uHueB, readColor("--color-accent-blue"));
  gl.enable(gl.SCISSOR_TEST);

  /* If the context is taken away, the next frame starts again from nothing. */
  canvas.addEventListener("webglcontextlost", () => {
    engine = undefined;
  });

  still = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  engine = { gl, canvas, U };
  return engine;
}

/* A blast, in seconds. One unbroken move: the cloud leaves the button gently,
   gathers speed across the box and thins as it goes. The inside edge lights
   wherever the cloud has reached, so the glow follows it out; once it has
   gone the lit edge holds a while and fades.
   `r` is the cloud's radius as a share of the farthest corner. */
function blast(t: number) {
  const clamp = (x: number) => Math.min(Math.max(x, 0), 1);
  const smooth = (x: number) => clamp(x) * clamp(x) * (3 - 2 * clamp(x));
  /* Eased in and out, leaning late so it is still going when it reaches
     the edge. */
  const move = (x: number) => {
    const k = clamp(x);
    return k < 0.5 ? 2 * k * k : 1 - Math.pow(-2 * k + 2, 1.6) / 2;
  };
  const GO = 1.0,
    HOLD = 0.6,
    FADE = 0.75;
  let at = t;
  if (at < GO) {
    const k = at / GO;
    const gone = smooth((k - 0.55) / 0.45);
    return {
      r: 1.15 * move(k),
      w: 16 + 24 * smooth(k / 0.6),
      wave: 0.75 * (1 - gone),
      fill: 0.5 * (1 - smooth(k / 0.35)),
      edge: smooth(at / 0.2),
    };
  }
  at -= GO;
  if (at < HOLD)
    return { r: 1.15, w: 40, wave: 0, fill: 0, edge: 1 - 0.15 * (at / HOLD) };
  at -= HOLD;
  if (at >= FADE) return null;
  return {
    r: 1.15,
    w: 40,
    wave: 0,
    fill: 0,
    edge: 0.85 * (1 - smooth(at / FADE)),
  };
}

function draw(a: Aura, now: number) {
  const e = start();
  if (!e || a.w < 2 || a.h < 2) return;
  const { gl, canvas, U } = e;

  let b: ReturnType<typeof blast> = null;
  if (a.mode === "blast") {
    b = a.burstAt ? blast((now - a.burstAt) / 1000) : null;
    if (!b) {
      a.burstAt = 0;
      a.ctx.clearRect(0, 0, a.canvas.width, a.canvas.height);
      return;
    }
  }

  /* A halo is all soft light, and is drawn at half the pixels. */
  const px =
    Math.min(window.devicePixelRatio || 1, 2) * (a.mode === "halo" ? 0.5 : 1);
  const pw = Math.max(2, Math.round(a.w * px));
  const ph = Math.max(2, Math.round(a.h * px));
  if (a.canvas.width !== pw || a.canvas.height !== ph) {
    a.canvas.width = pw;
    a.canvas.height = ph;
  }
  if (canvas.width < pw || canvas.height < ph) {
    canvas.width = Math.max(canvas.width, pw);
    canvas.height = Math.max(canvas.height, ph);
  }

  const halo = a.mode === "halo";
  const bw = (halo ? a.w - a.spread * 2 : a.w) / 2;
  const bh = (halo ? a.h - a.spread * 2 : a.h) / 2;

  gl.viewport(0, 0, pw, ph);
  gl.scissor(0, 0, pw, ph);
  gl.clearColor(0, 0, 0, 0);
  gl.clear(gl.COLOR_BUFFER_BIT);
  gl.uniform2f(U.uRes, pw, ph);
  gl.uniform1f(U.uPx, px);
  /* Three times the clock: the speed the send screen's light was tuned to. */
  gl.uniform1f(U.uTime, (now / 1000) * 3);
  gl.uniform1f(U.uMode, b ? 2 : halo ? 0 : 1);
  if (b) {
    const far = Math.hypot(a.w / 2 + Math.abs(a.ox), a.h / 2 + Math.abs(a.oy));
    gl.uniform2f(U.uOrigin, a.ox, a.oy);
    gl.uniform1f(U.uWave, b.r * far);
    gl.uniform1f(U.uWaveW, b.w);
    gl.uniform1f(U.uWaveK, b.wave);
    gl.uniform1f(U.uFill, a.bare ? 0 : b.fill);
    gl.uniform1f(U.uEdge, b.edge);
  }
  gl.uniform2f(U.uBox, bw, bh);
  gl.uniform1f(U.uRadius, Math.min(a.radius, bw, bh));
  gl.uniform1f(U.uSpread, a.spread);
  /* Poured into something small, the light is looked at more closely, so a
     20px disc holds as much of its turning as a wide button does. */
  gl.uniform1f(U.uZoom, halo ? 1 : (a.zoom * 420) / Math.max(a.w, a.h));
  /* Turned well down from the send screen's level. There it is the whole
     picture; here it is a glow behind a control, and should be noticed
     second. */
  gl.uniform1f(U.uGain, a.gain * (b ? 0.8 : halo ? 0.3 : 0.95));
  /* And kept close: about half the reach the send screen's edge has, so it
     hugs the box instead of spilling across the card. */
  gl.uniform1f(U.uThick, a.thick * 0.5);
  gl.uniform2f(U.uSeed, a.seed * 311, a.seed * 173);
  gl.drawArrays(gl.TRIANGLES, 0, 3);

  a.ctx.clearRect(0, 0, pw, ph);
  a.ctx.drawImage(canvas, 0, canvas.height - ph, pw, ph, 0, 0, pw, ph);
}

function frame() {
  const now = clock();
  raf = 0;
  let any = false;
  const due = ownClock ? now !== last : now - last > 30;
  for (const a of auras) {
    if (!a.seen) continue;
    if (a.mode === "blast" && !a.burstAt) continue;
    if (!a.on) continue;
    any = true;
    if (due) draw(a, now);
  }
  if (due) last = now;
  if (any && !still) raf = requestAnimationFrame(frame);
}

function wake() {
  if (!raf) raf = requestAnimationFrame(frame);
}

/**
 * The aura. Its parent must be `relative`.
 *
 * `halo` sits behind a box and reaches `spread` pixels out past it on every
 * side: put it before the box in the markup, as a sibling, inside a wrapper
 * the size of the box. `radius` is the box's corner radius.
 *
 * `fill` covers its parent, which should clip it (`overflow-hidden` and its
 * own rounding). Whatever is drawn over it needs `relative` to sit on top.
 *
 * `blast` covers its parent like `fill` and shows only when `burst` changes:
 * a wave leaves the element `from` points at, slows as it spreads, is thrown
 * to the inside edges, glows there and fades. Put it over the content
 * (it is see-through) inside the clipped box.
 */
export function AuraGl({
  mode = "halo",
  radius = 20,
  spread = 40,
  zoom = 1,
  strength = 1,
  thickness = 1,
  seed = 0,
  burst = 0,
  from,
  bare = false,
  on = true,
  className,
}: {
  mode?: Mode;
  /** The corner radius of the box, in pixels. */
  radius?: number;
  /** `halo` only: how far the light reaches past the box. */
  spread?: number;
  /** `fill` only: how closely the light is looked at. */
  zoom?: number;
  strength?: number;
  /** `halo` only: the width of the band of light. */
  thickness?: number;
  /** Any number; two auras with different seeds do not move in step. */
  seed?: number;
  /** `blast` only: change it to set one off. */
  burst?: number;
  /** `blast` only: the element the wave leaves from; the centre if none. */
  from?: RefObject<Element | null>;
  /** `blast` only: leave out the light that stands where it starts. */
  bare?: boolean;
  /** false stops drawing (fade the canvas out with CSS alongside it). */
  on?: boolean;
  className?: string;
}) {
  const ref = useRef<HTMLCanvasElement>(null);
  const live = useRef<Aura | null>(null);

  useEffect(() => {
    const canvas = ref.current;
    const ctx = canvas?.getContext("2d");
    if (!canvas || !ctx) return;

    const aura: Aura = {
      canvas,
      ctx,
      mode,
      radius,
      spread,
      zoom,
      gain: strength,
      thick: thickness,
      seed,
      burstAt: 0,
      bare,
      on: true,
      ox: 0,
      oy: 0,
      seen: false,
      w: canvas.offsetWidth,
      h: canvas.offsetHeight,
    };
    auras.add(aura);
    live.current = aura;

    const sized = new ResizeObserver(() => {
      aura.w = canvas.offsetWidth;
      aura.h = canvas.offsetHeight;
      wake();
    });
    sized.observe(canvas);
    const watched = new IntersectionObserver(
      ([entry]) => {
        aura.seen = entry.isIntersecting;
        if (aura.seen) wake();
      },
      { rootMargin: "80px" },
    );
    watched.observe(canvas);

    return () => {
      auras.delete(aura);
      live.current = null;
      sized.disconnect();
      watched.disconnect();
    };
  }, [mode, radius, spread, zoom, strength, thickness, seed, bare]);

  useEffect(() => {
    const aura = live.current;
    if (!aura) return;
    aura.on = on;
    if (on) wake();
  }, [on, mode, radius, spread, zoom, strength, thickness, seed]);

  useEffect(() => {
    const aura = live.current;
    const canvas = ref.current;
    if (!burst || !aura || !canvas || still) return;
    /* Measured in layout where it can be (the element sits inside the
       canvas's own positioned box): exact, and still right when the box is
       scaled or turned in 3D. Otherwise on screen, put back into the box's
       own pixels. */
    const el = from?.current;
    const host = canvas.offsetParent;
    let lx = 0;
    let ly = 0;
    let n: Element | null = el ?? null;
    while (n instanceof HTMLElement && n !== host) {
      lx += n.offsetLeft;
      ly += n.offsetTop;
      n = n.offsetParent;
    }
    if (el instanceof HTMLElement && n === host && host) {
      aura.ox =
        lx + el.offsetWidth / 2 - (canvas.offsetLeft + canvas.offsetWidth / 2);
      aura.oy =
        ly + el.offsetHeight / 2 - (canvas.offsetTop + canvas.offsetHeight / 2);
    } else {
      const box = canvas.getBoundingClientRect();
      const at = el?.getBoundingClientRect();
      const scale = box.width ? canvas.offsetWidth / box.width : 1;
      aura.ox = at
        ? (at.left + at.width / 2 - (box.left + box.width / 2)) * scale
        : 0;
      aura.oy = at
        ? (at.top + at.height / 2 - (box.top + box.height / 2)) * scale
        : 0;
    }
    aura.burstAt = clock();
    wake();
  }, [burst, from]);

  return (
    <canvas
      ref={ref}
      aria-hidden
      className={cn(
        "pointer-events-none absolute",
        mode !== "halo" && "inset-0 size-full rounded-[inherit]",
        className,
      )}
      style={
        mode === "halo"
          ? {
              inset: -spread,
              width: `calc(100% + ${spread * 2}px)`,
              height: `calc(100% + ${spread * 2}px)`,
            }
          : undefined
      }
    />
  );
}
