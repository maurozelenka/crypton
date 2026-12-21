import { useEffect, useRef } from "react";
import { CaretDownIcon, DownloadSimpleIcon, FileTextIcon } from "@phosphor-icons/react";

export function ChatExportMenu({ onMarkdown, onPDF }: { onMarkdown: () => void; onPDF: () => void }) {
  const menu = useRef<HTMLDetailsElement>(null);
  const trigger = useRef<HTMLElement>(null);

  useEffect(() => {
    const dismissOutside = (event: PointerEvent) => {
      const element = menu.current;
      if (element?.open && event.target instanceof Node && !element.contains(event.target)) {
        element.open = false;
      }
    };
    document.addEventListener("pointerdown", dismissOutside);
    return () => document.removeEventListener("pointerdown", dismissOutside);
  }, []);

  function close() {
    if (menu.current) menu.current.open = false;
    trigger.current?.focus();
  }

  return (
    <details ref={menu} className="chat-export relative" onKeyDown={(event) => {
      if (event.key === "Escape" && menu.current?.open) {
        event.stopPropagation();
        close();
      }
    }}>
      <summary ref={trigger} className="flex h-8 cursor-pointer list-none items-center gap-1.5 rounded-full border border-white/10 bg-white/[0.04] px-3 text-xs font-medium text-zinc-200 hover:bg-white/10">
        <DownloadSimpleIcon className="size-4" />
        Export
        <CaretDownIcon className="size-3 text-zinc-400" />
      </summary>
      <div className="absolute right-0 top-full mt-2 grid w-44 gap-1 rounded-xl border border-white/10 bg-[#18181c] p-1.5 shadow-xl" role="group" aria-label="Export formats">
        <button type="button" className="flex items-center gap-2 rounded-lg px-2.5 py-2 text-left text-xs hover:bg-white/10" onClick={() => { close(); onMarkdown(); }}>
          <DownloadSimpleIcon className="size-4" /> Markdown (.md)
        </button>
        <button type="button" className="flex items-center gap-2 rounded-lg px-2.5 py-2 text-left text-xs hover:bg-white/10" onClick={() => { close(); onPDF(); }}>
          <FileTextIcon className="size-4" /> Print or save PDF
        </button>
      </div>
    </details>
  );
}
