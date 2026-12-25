import { useState } from "react";

const cases = [
  {
    title: "Log review",
    sample:
      "10:04  export completed\n10:05  session_token=DEMO_ONLY\n10:06  export closed",
    question: "Which field should be removed before sharing?",
    flag: "session_token",
    hint: "Look for a value that represents a session.",
    explanation:
      "Redact session identifiers at the source and verify the exported log.",
  },
  {
    title: "Scope check",
    sample: "Approved: demo, staging\nEvidence: demo, production, staging",
    question: "Which environment is outside scope?",
    flag: "production",
    hint: "Compare both lists.",
    explanation:
      "Separate the evidence and request a scope review before proceeding.",
  },
  {
    title: "Verification",
    sample:
      "A · patch proposed\nB · patch installed\nC · installed and regression test passed",
    question: "Which item has verification evidence? Enter its letter.",
    flag: "c",
    hint: "A change alone does not demonstrate the outcome.",
    explanation:
      "Record the regression result and the tested version when closing the finding.",
  },
];
export default function ReviewLabs() {
  const [index, setIndex] = useState(0);
  const [answer, setAnswer] = useState("");
  const [checked, setChecked] = useState(false);
  const item = cases[index];
  const solved = checked && answer.trim().toLowerCase() === item.flag;
  return (
    <details>
      <summary>
        Offline challenges · {index + 1}/{cases.length}
      </summary>
      <small>Fictional data · Nothing saved to this review</small>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          setChecked(true);
        }}
      >
        <strong>{item.title}</strong>
        <pre>{item.sample}</pre>
        <label>
          {item.question}
          <input
            required
            value={answer}
            onChange={(e) => {
              setChecked(false);
              setAnswer(e.target.value);
            }}
          />
        </label>
        <p role="status">
          {checked && (solved ? "Correct. " + item.explanation : item.hint)}
        </p>
        {solved ? (
          <button
            type="button"
            onClick={() => {
              setIndex((index + 1) % cases.length);
              setAnswer("");
              setChecked(false);
            }}
          >
            {index === cases.length - 1 ? "Restart" : "Next challenge"}
          </button>
        ) : (
          <button>Check answer</button>
        )}
      </form>
    </details>
  );
}
