import { memo, type ReactNode } from "react";
import { Braces, Bug, ListChecks, ScanSearch } from "lucide-react";

export const accents: Record<string, string> = {
  Ember: "#ff5b50",
  Iris: "#ac90ff",
  Ocean: "#61b8ff",
  Jade: "#4ad8ad",
  Rose: "#ff83b7",
};

const ideas = [
  [Braces, "Write code", "Help me implement "],
  [Bug, "Debug", "Help me trace and fix this error. Here is the log:\n"],
  [
    ScanSearch,
    "Review",
    "Review the following code for bugs and suggest tests:\n",
  ],
  [ListChecks, "Plan", "Create a step-by-step implementation plan for "],
] as const;

// Reuse one static line field. Mirroring it leaves the center clear at any width.
const Contours = memo(function Contours() {
  return (
    <svg
      className="contours"
      aria-hidden="true"
      viewBox="0 0 1200 400"
      preserveAspectRatio="none"
    >
      <defs>
        <linearGradient id="ridge">
          <stop stopColor="currentColor" stopOpacity=".16" />
          <stop offset=".26" stopColor="currentColor" stopOpacity=".8" />
          <stop offset=".75" stopColor="currentColor" stopOpacity=".24" />
          <stop offset="1" stopColor="currentColor" stopOpacity="0" />
        </linearGradient>
        <g id="field" stroke="url(#ridge)" fill="none" strokeWidth=".85">
          {Array.from({ length: 42 }, (_, i) => (
            <path
              key={i}
              d={`M-12 ${110 + i * 4} C 156 ${55 + i * 7}, 225 ${355 - i * 6}, 330 ${192 + i * 1.6} S 468 ${130 + i * 1.6}, 570 204`}
            />
          ))}
        </g>
      </defs>
      <g className="contours-wave-a">
        <use href="#field" />
      </g>
      <g className="contours-wave-b">
        <use href="#field" transform="translate(1200 400) rotate(180)" />
      </g>
    </svg>
  );
});

export function Welcome({
  prompt,
  onPrompt,
}: {
  prompt: ReactNode;
  onPrompt: (value: string) => void;
}) {
  return (
    <div className="welcome">
      <div className="studio-emblem">
        <Contours />
        <img src="/logo.png" alt="Crypton" />
      </div>
      <h1>
        What are we building<span>?</span>
      </h1>
      {prompt}
      <div className="suggestions">
        {ideas.map(([Icon, title, text]) => (
          <button key={title} onClick={() => onPrompt(text)}>
            <Icon size={15} />
            {title}
          </button>
        ))}
      </div>
    </div>
  );
}
