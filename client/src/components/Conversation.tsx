import { lazy, Suspense, useEffect, useRef, useState, type ReactNode } from "react";
import type { Message } from "@/chat/types";
import { Loading, Skeleton } from "@/components/ui/Skeleton";

const VirtualList = lazy(() => import("./VirtualMessages"));

type Props = {
  messages: Message[];
  children: (message: Message, index: number) => ReactNode;
};

export function Conversation({ messages, children }: Props) {
  const scrollRef = useRef<HTMLElement>(null);
  const end = useRef<HTMLDivElement>(null);
  const [showScrollDown, setShowScrollDown] = useState(false);
  const wide = messages.some(message => message.compare);
  const width = wide ? "max-w-[960px]" : "max-w-[680px]";

  useEffect(() => {
    end.current?.scrollIntoView({ block: "end" });
  }, [messages.length]);

  const handleScroll = () => {
    const el = scrollRef.current;
    if (!el) return;
    const distanceFromBottom = el.scrollHeight - el.scrollTop - el.clientHeight;
    setShowScrollDown(distanceFromBottom > 180);
  };

  if (messages.length >= 50) {
    return (
      <Suspense
        fallback={
          <Loading label="Loading conversation" className="mx-auto flex w-full max-w-[680px] flex-1 flex-col gap-4 px-5 pt-16">
            <Skeleton height={44} width="65%" radius={16} className="ml-auto" />
            <Skeleton height={96} width="90%" radius={16} />
            <Skeleton height={44} width="55%" radius={16} className="ml-auto" />
          </Loading>
        }
      >
        <VirtualList messages={messages} width={width}>{children}</VirtualList>
      </Suspense>
    );
  }
  return (
    <div className="relative z-10 flex min-h-0 flex-1 flex-col">
      <section
        ref={scrollRef}
        onScroll={handleScroll}
        className="min-h-0 flex-1 overflow-y-auto px-5 pb-6 pt-16"
      >
        <div className={`mx-auto flex w-full flex-col gap-5 pb-4 ${width}`}>
          {messages.map(children)}
          <div ref={end} />
        </div>
      </section>
      {showScrollDown && (
        <button
          type="button"
          onClick={() => end.current?.scrollIntoView({ behavior: "smooth", block: "end" })}
          title="Scroll to latest message"
          aria-label="Scroll to latest message"
          className="interactive absolute bottom-4 left-1/2 z-20 flex size-8 -translate-x-1/2 items-center justify-center rounded-full border border-white/[0.14] bg-[#141418]/90 text-sm text-zinc-200 shadow-lg shadow-black/80 backdrop-blur-md hover:border-red-500/45 hover:text-white cursor-pointer"
        >
          ↓
        </button>
      )}
    </div>
  );
}

export type VirtualProps = Props & { width: string };
