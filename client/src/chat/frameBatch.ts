// Callers accumulate tokens synchronously. Parsing and React updates run once per frame.
export function createFrameBatch(render: () => void) {
  let frame: number | undefined;
  let timeout: ReturnType<typeof setTimeout> | undefined;
  function flush() {
    if (frame === undefined) return;
    cancelAnimationFrame(frame);
    clearTimeout(timeout);
    frame = undefined;
    render();
  }
  function schedule() {
    if (frame !== undefined) return;
    frame = requestAnimationFrame(flush);
    // Browsers suspend animation frames in background tabs.
    timeout = setTimeout(flush, 250);
  }
  return { schedule, flush };
}
