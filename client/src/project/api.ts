export type SymbolEntry = { name: string; path: string; kind: string; line: number };
export type ProjectIndex = { files: string[]; symbols: SymbolEntry[]; partial: boolean };
export type Tool = { name: string; description: string; inputSchema: Record<string, unknown> };
export type Options = { root: string; endpoint: string; tools: Tool[]; specialists: string[] };
export type Model = { provider: string; selectedModel: string; numCtx: number; baseUrl?: string; apiKey?: string };
export const emptyOptions = (root: string): Options => ({ root, endpoint: "", tools: [], specialists: [] });
export const memoryKey = (root: string) => "crypton.project.notes.v1:" + root;
export function getMemory(root: string) {
  try { return localStorage.getItem(memoryKey(root)) || ""; } catch { return ""; }
}

export async function request(root: string, operation: string, data = {}, signal?: AbortSignal) {
  const response = await fetch("/api/project/" + operation, {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-Crypton-Project": "1" },
    body: JSON.stringify({ root, ...data }),
    signal,
  });
  if (!response.ok) {
    const error = await response.json().catch(() => null);
    throw new Error(error?.error || response.statusText);
  }
  return response;
}
export async function project<T>(root: string, operation: string, data = {}, signal?: AbortSignal): Promise<T> {
  return (await request(root, operation, data, signal)).json();
}
