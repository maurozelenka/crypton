import { Virtuoso } from "react-virtuoso";
import type { VirtualProps } from "./Conversation";

const spacers = {
  Header: () => <div className="h-16" />,
  Footer: () => <div className="h-10" />,
};

export default function VirtualMessages({ messages, width, children }: VirtualProps) {
  return (
    <section className="relative z-10 min-h-0 flex-1">
      <Virtuoso
        data={messages}
        components={spacers}
        computeItemKey={(_, message) => message.id}
        initialTopMostItemIndex={{ index: "LAST", align: "end" }}
        increaseViewportBy={400}
        followOutput="auto"
        atBottomThreshold={64}
        itemContent={(index, message) => (
          <div className="px-5 pb-5">
            <div className={`mx-auto flex w-full flex-col ${width}`}>
              {children(message, index)}
            </div>
          </div>
        )}
      />
    </section>
  );
}
