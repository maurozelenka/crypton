import { emptyAudit, type Audit } from "./findings.ts";

export function accessAudit(root: string, next?: Audit): Promise<Audit> {
  return new Promise((resolve, reject) => {
    const request = indexedDB.open("crypton-security", 1);
    request.onupgradeneeded = () =>
      request.result.createObjectStore("projects");
    request.onerror = () => reject(new Error("Cannot open local storage."));
    request.onsuccess = () => {
      const db = request.result;
      const transaction = db.transaction(
        "projects",
        next ? "readwrite" : "readonly",
      );
      const projects = transaction.objectStore("projects");
      const read = projects.get(root);
      let result: Audit;
      let conflict = false;
      read.onsuccess = () => {
        result = read.result ?? emptyAudit;
        if (!next) return;
        if (next.revision !== result.revision) {
          conflict = true;
          transaction.abort();
          return;
        }
        result = { ...next, revision: next.revision + 1 };
        projects.put(result, root);
      };
      transaction.oncomplete = () => resolve(result);
      transaction.onabort = () =>
        reject(
          new Error(
            conflict
              ? "Changed in another window. Reopen Security before editing."
              : "Storage failed. Check free disk space.",
          ),
        );
      db.close();
    };
  });
}
