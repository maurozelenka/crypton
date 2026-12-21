import { useEffect, useState } from "react";
import { XIcon } from "@phosphor-icons/react";
import { DotRingLoader } from "@/components/kashy/dot-ring-loader";

export function MermaidPreview({ code, onClose }: { code: string; onClose: () => void }) {
  const [mermaidSvg, setMermaidSvg] = useState("");
  const [mermaidError, setMermaidError] = useState("");

  useEffect(() => {
    let cancelled = false;
    async function renderDiagram() {
      setMermaidSvg("");
      setMermaidError("");
      try {
        const { default: mermaid } = await import("mermaid");
        if (cancelled) return;
        mermaid.initialize({ startOnLoad: false, theme: "dark" });
        const { svg } = await mermaid.render(`mmd_${Date.now()}`, code);
        if (!cancelled) setMermaidSvg(svg);
      } catch (error) {
        if (!cancelled) setMermaidError(error instanceof Error ? error.message : String(error));
      }
    }
    void renderDiagram();
    return () => {
      cancelled = true;
    };
  }, [code]);

  return (
    <div className="fixed inset-0 z-50 grid place-items-center bg-black/80 p-4 backdrop-blur-sm">
      <div className="flex h-[82vh] w-full max-w-4xl flex-col overflow-hidden rounded-2xl border border-white/[0.1] bg-[#121216] shadow-2xl">
        <div className="flex items-center justify-between border-b border-white/[0.07] px-5 py-3">
          <h2 className="text-sm font-semibold text-white">Mermaid Diagram</h2>
          <button
            type="button"
            onClick={onClose}
            className="interactive rounded-lg p-1 text-fg-muted hover:bg-white/[0.06] hover:text-white cursor-pointer"
          >
            <XIcon className="size-4" />
          </button>
        </div>
        <div className="flex flex-1 items-center justify-center overflow-auto bg-[#0b0b0f] p-6">
          {mermaidError ? (
            <pre className="text-xs text-red-400">{mermaidError}</pre>
          ) : mermaidSvg ? (
            <div dangerouslySetInnerHTML={{ __html: mermaidSvg }} />
          ) : (
            <DotRingLoader label="Rendering diagram..." />
          )}
        </div>
      </div>
    </div>
  );
}
