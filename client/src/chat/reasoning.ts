export function splitReasoning(raw: string): { reasoning: string; content: string } {
  const openTag = "<think>";
  const closeTag = "</think>";
  const start = raw.indexOf(openTag);
  if (start === -1) return { reasoning: "", content: raw };
  const end = raw.indexOf(closeTag, start + openTag.length);
  if (end === -1) {
    return {
      reasoning: raw.slice(start + openTag.length).trim(),
      content: raw.slice(0, start).trim(),
    };
  }
  const reasoning = raw.slice(start + openTag.length, end).trim();
  const content = (raw.slice(0, start) + raw.slice(end + closeTag.length)).trim();
  return { reasoning, content };
}
