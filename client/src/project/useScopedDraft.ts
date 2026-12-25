import { useState, type SetStateAction } from "react";

// Keep the regular chat draft separate from each project's review conversation.
export function useScopedDraft<T>(key: string, empty: T) {
  const [values, setValues] = useState<Map<string, T>>(() => new Map());
  function update(action: SetStateAction<T>, scope = key) {
    setValues((prev) => {
      const value =
        typeof action === "function"
          ? (action as (v: T) => T)(prev.get(scope) ?? empty)
          : action;
      return new Map(prev).set(scope, value);
    });
  }
  return [values.get(key) ?? empty, update, values] as const;
}
