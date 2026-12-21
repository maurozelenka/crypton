// Keep one timer per burst. Rescheduling on every token would starve long responses.
export function createCheckpoint<T>(write: (value: T) => void, delayMs: number) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let latest: T;

  function flush() {
    if (timer === undefined) return;
    clearTimeout(timer);
    timer = undefined;
    write(latest);
  }

  function update(value: T, streaming: boolean) {
    latest = value;
    if (!streaming) {
      clearTimeout(timer);
      timer = undefined;
      write(value);
    } else {
      timer ??= setTimeout(flush, delayMs);
    }
  }

  return { update, flush };
}
