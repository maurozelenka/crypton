import type { Thread } from "./types";

function openDatabase(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const request = indexedDB.open("crypton-history", 1);
    let blocked = false;
    request.onblocked = () => {
      blocked = true;
      reject(new Error("History database upgrade blocked by another tab"));
    };
    request.onupgradeneeded = () => {
      request.result.createObjectStore("threads", { keyPath: "id" });
    };
    request.onerror = () => reject(request.error);
    request.onsuccess = () => {
      const db = request.result;
      if (blocked) return db.close();
      db.onversionchange = () => db.close();
      resolve(db);
    };
  });
}

export function mergeThreads(...groups: Thread[][]): Thread[] {
  const merged = new Map<string, Thread>();
  for (const group of groups) {
    for (const thread of group) {
      if (!thread?.id || !Array.isArray(thread.messages)) continue;
      const previous = merged.get(thread.id);
      if (!previous || thread.updatedAt > previous.updatedAt ||
          (thread.updatedAt === previous.updatedAt && thread.messages.length > previous.messages.length)) {
        merged.set(thread.id, thread);
      }
    }
  }
  return [...merged.values()].sort((a, b) => b.updatedAt - a.updatedAt);
}

export async function openHistory() {
  const db = await openDatabase();
  const threads = await new Promise<Thread[]>((resolve, reject) => {
    const tx = db.transaction("threads");
    const request = tx.objectStore("threads").getAll();
    tx.oncomplete = () => resolve(request.result);
    tx.onabort = () => reject(tx.error);
  }).catch((error) => {
    db.close();
    throw error;
  });
  let previous = new Map(threads.map(thread => [thread.id, thread]));
  let queue = Promise.resolve();

  function save(snapshot: Thread[]) {
    // Only advance the diff baseline after a successful atomic commit.
    const commit = queue.then(() => new Promise<void>((resolve, reject) => {
      const next = new Map(snapshot.map(thread => [thread.id, thread]));
      const tx = db.transaction("threads", "readwrite");
      const store = tx.objectStore("threads");
      tx.onabort = () => reject(tx.error);
      tx.oncomplete = () => {
        previous = next;
        resolve();
      };
      try {
        for (const [id, thread] of next) {
          if (previous.get(id) !== thread) store.put(thread);
        }
        for (const id of previous.keys()) {
          if (!next.has(id)) store.delete(id);
        }
      } catch (error) {
        tx.abort();
        reject(error);
      }
    }));
    queue = commit.catch(() => {});
    return commit;
  }

  return { threads, save, close: () => queue.then(() => db.close()) };
}
