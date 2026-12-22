import { memo, useEffect, useRef } from "react";
import { Download, ExternalLink } from "lucide-react";

const VERT = `#version 300 es
const vec2 pos[3] = vec2[3](vec2(-1.0, -1.0), vec2(3.0, -1.0), vec2(-1.0, 3.0));
void main() {
  gl_Position = vec4(pos[gl_VertexID], 0.0, 1.0);
}`;

const FRAG = `#version 300 es
precision highp float;
out vec4 outColor;
uniform vec2 uRes;
uniform float uTime;

float hash(vec2 p) {
  p = fract(p * vec2(127.1, 311.7));
  p += dot(p, p + 34.5);
  return fract(p.x * p.y);
}

float noise(vec2 p) {
  vec2 i = floor(p);
  vec2 f = fract(p);
  f = f * f * (3.0 - 2.0 * f);
  return mix(
    mix(hash(i), hash(i + vec2(1.0, 0.0)), f.x),
    mix(hash(i + vec2(0.0, 1.0)), hash(i + vec2(1.0, 1.0)), f.x),
    f.y
  );
}

float fbm(vec2 p) {
  float v = 0.0;
  float a = 0.5;
  mat2 rot = mat2(0.8, -0.6, 0.6, 0.8);
  for (int i = 0; i < 4; i++) {
    v += a * noise(p);
    p = rot * p * 2.02 + vec2(1.7, 3.2);
    a *= 0.5;
  }
  return v;
}

// Smooth organic ring around a breathing dark center, fading cleanly to dark at the borders
float fieldEnergy(vec2 uv, float t) {
  vec2 p = uv * 2.0 - 1.0;
  float w1 = fbm(p * 1.35 + vec2(t * 0.2, -t * 0.14));
  float w2 = fbm(p * 1.9 - vec2(t * 0.16, t * 0.22) + w1 * 0.8);
  vec2 warped = p + (vec2(w1, w2) - 0.5) * 0.36;

  float d = length((warped - vec2(0.02, -0.08)) * vec2(1.0, 0.96));
  float inner = smoothstep(0.46, 0.84, d);
  // Soft rounded outer vignette so the corners stay velvety dark, never clipped white
  float outer = 1.0 - smoothstep(0.82, 1.12, length(p * 0.88));
  float wave = 0.72 + 0.28 * sin(t * 0.85 + p.x * 1.8 - p.y * 1.5);
  return clamp(inner * outer * wave * 1.1, 0.0, 1.0);
}

// Crisp hexagonal halftone dot grid
float hexDot(vec2 frag, float scale, float radius) {
  vec2 p = frag / scale;
  vec2 r = vec2(1.0, 1.7320508);
  vec2 h = r * 0.5;
  vec2 a = mod(p, r) - h;
  vec2 b = mod(p - h, r) - h;
  vec2 gv = dot(a, a) < dot(b, b) ? a : b;
  float d = length(gv);
  return smoothstep(radius + 0.14, radius - 0.14, d);
}

void main() {
  vec2 uv = gl_FragCoord.xy / uRes;
  float t = uTime;

  vec2 dir = normalize(uv - 0.5 + 1e-4);
  float disp = 0.018;
  float eR = fieldEnergy(uv + dir * disp, t);
  float eG = fieldEnergy(uv, t);
  float eB = fieldEnergy(uv - dir * disp * 1.2, t);

  float hueShift = fbm(uv * 2.1 + vec2(t * 0.12, -t * 0.1));
  vec3 warm = vec3(0.95, 0.62, 0.28);
  vec3 cool = vec3(0.32, 0.58, 0.98);
  vec3 tint = mix(warm, cool, smoothstep(0.35, 0.72, hueShift + (uv.x - uv.y) * 0.25));

  float scale = max(4.5, min(uRes.x, uRes.y) / 64.0);
  float dR = hexDot(gl_FragCoord.xy + vec2(0.7, 0.0), scale, clamp(eR * 0.44, 0.0, 0.44));
  float dG = hexDot(gl_FragCoord.xy, scale, clamp(eG * 0.44, 0.0, 0.44));
  float dB = hexDot(gl_FragCoord.xy - vec2(0.7, 0.4), scale, clamp(eB * 0.44, 0.0, 0.44));

  vec3 dots = vec3(dR * eR, dG * eG, dB * eB);
  vec3 softGlow = vec3(eR, eG, eB) * tint * 0.42;
  vec3 col = softGlow + dots * mix(tint, vec3(0.95), 0.4) * 0.95;

  // Soft Reinhard tonemap so highlights stay silky, never harsh blown-out white
  col = col / (0.85 + col);
  col *= smoothstep(0.04, 0.24, max(eR, max(eG, eB)));
  outColor = vec4(col, 1.0);
}`;

export const ImageGenLoader = memo(function ImageGenLoader({
  prompt,
  imageUrl,
  localPath,
  loading,
  error,
}: {
  prompt: string;
  imageUrl?: string;
  localPath?: string;
  loading?: boolean;
  error?: string;
}) {
  const canvasRef = useRef<HTMLCanvasElement>(null);

  useEffect(() => {
    if (!loading || imageUrl) return;
    const canvas = canvasRef.current;
    if (!canvas) return;

    const gl = canvas.getContext("webgl2", { antialias: true, alpha: false });
    if (!gl) return;

    const compile = (type: number, src: string) => {
      const sh = gl.createShader(type)!;
      gl.shaderSource(sh, src);
      gl.compileShader(sh);
      return sh;
    };
    const prog = gl.createProgram()!;
    gl.attachShader(prog, compile(gl.VERTEX_SHADER, VERT));
    gl.attachShader(prog, compile(gl.FRAGMENT_SHADER, FRAG));
    gl.linkProgram(prog);
    if (!gl.getProgramParameter(prog, gl.LINK_STATUS)) return;

    const vao = gl.createVertexArray();
    gl.bindVertexArray(vao);
    gl.useProgram(prog);

    const uRes = gl.getUniformLocation(prog, "uRes");
    const uTime = gl.getUniformLocation(prog, "uTime");
    const start = performance.now();
    let raf = 0;

    const render = (now: number) => {
      const dpr = Math.min(2, window.devicePixelRatio || 1);
      const w = Math.max(1, Math.round(canvas.clientWidth * dpr));
      const h = Math.max(1, Math.round(canvas.clientHeight * dpr));
      if (canvas.width !== w || canvas.height !== h) {
        canvas.width = w;
        canvas.height = h;
      }
      gl.viewport(0, 0, canvas.width, canvas.height);
      gl.uniform2f(uRes, canvas.width, canvas.height);
      gl.uniform1f(uTime, (now - start) / 1000);
      gl.drawArrays(gl.TRIANGLES, 0, 3);
      raf = requestAnimationFrame(render);
    };

    raf = requestAnimationFrame(render);
    return () => {
      cancelAnimationFrame(raf);
      gl.deleteVertexArray(vao);
      gl.deleteProgram(prog);
    };
  }, [loading, imageUrl]);

  const handleOpenExternal = () => {
    if (localPath) {
      void fetch("/api/open-path", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ path: localPath, reveal: false }),
      });
    } else if (imageUrl) {
      window.open(imageUrl, "_blank", "noopener,noreferrer");
    }
  };

  const handleDownload = () => {
    if (!imageUrl) return;
    const a = document.createElement("a");
    a.href = imageUrl;
    a.download = `crypton-${Date.now()}.png`;
    a.click();
  };

  return (
    <div className="my-2 w-full max-w-[360px]">
      {/* Minimal header: 3-dot orbit glyph + shimmering prompt */}
      <div className="mb-2.5 flex items-center gap-2.5 px-0.5">
        <span
          className={`relative inline-flex size-3.5 shrink-0 items-center justify-center ${
            loading && !imageUrl ? "animate-spin [animation-duration:2.2s]" : ""
          }`}
          aria-hidden="true"
        >
          <span className="absolute top-0 left-1/2 size-[3px] -translate-x-1/2 rounded-full bg-zinc-200" />
          <span className="absolute bottom-[1px] left-[1px] size-[2.5px] rounded-full bg-zinc-400" />
          <span className="absolute bottom-[1px] right-[1px] size-[2.5px] rounded-full bg-zinc-500" />
        </span>
        <span className="truncate bg-gradient-to-r from-zinc-100 via-zinc-200 to-zinc-500 bg-clip-text text-[13.5px] font-medium text-transparent">
          {prompt}
        </span>
      </div>

      {/* Rounded iridescent dot-field canvas or generated image */}
      <div className="group relative aspect-square w-full overflow-hidden rounded-[26px] bg-[#060608] shadow-[0_24px_60px_-20px_rgba(0,0,0,0.95)] ring-1 ring-white/[0.08]">
        {imageUrl ? (
          <>
            <button
              type="button"
              onClick={handleOpenExternal}
              className="block h-full w-full cursor-pointer p-0"
              title="Click to open in Windows viewer"
            >
              <img
                src={imageUrl}
                alt={prompt}
                className="block h-full w-full object-cover transition-transform duration-300 group-hover:scale-[1.02]"
              />
            </button>
            <div className="absolute right-3 top-3 flex items-center gap-1.5 opacity-0 transition-opacity group-hover:opacity-100">
              <button
                type="button"
                onClick={(e) => {
                  e.stopPropagation();
                  handleOpenExternal();
                }}
                title="Open in independent window"
                className="inline-flex items-center gap-1 rounded-lg border border-white/[0.15] bg-black/75 px-2.5 py-1 text-[11.5px] font-medium text-zinc-100 backdrop-blur-sm hover:bg-black/90 cursor-pointer"
              >
                <ExternalLink size={12} />
                Open
              </button>
              <button
                type="button"
                onClick={(e) => {
                  e.stopPropagation();
                  handleDownload();
                }}
                title="Download image"
                className="inline-flex items-center gap-1 rounded-lg border border-white/[0.15] bg-black/75 px-2.5 py-1 text-[11.5px] font-medium text-zinc-100 backdrop-blur-sm hover:bg-black/90 cursor-pointer"
              >
                <Download size={12} />
                Save
              </button>
            </div>
          </>
        ) : (
          <>
            <canvas ref={canvasRef} className="block h-full w-full" />
            {error && (
              <div className="absolute inset-0 flex items-center justify-center bg-black/75 p-5 text-center text-[12.5px] text-red-300 backdrop-blur-sm">
                {error}
              </div>
            )}
          </>
        )}
      </div>
    </div>
  );
});
