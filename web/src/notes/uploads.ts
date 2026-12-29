import { useEffect, useRef, useState } from "react";

import { ApiError, sendFile } from "../api";
import type { Account, NoteFile } from "../pagedata.gen";

/** A file on its way, or one that did not arrive. */
export interface Upload {
  id: number;
  name: string;
  /** From 0 to 1, or null while it waits for those before it. */
  part: number | null;
  error: string;
}

const mebibyte = 1 << 20;

/**
 * Uploads files one after another and passes them to done, in that order.
 * Those that are still on their way when the component goes are cancelled.
 */
export function useUploads(
  account: Account | null,
  limitOf: (file: File) => number,
  done: (file: NoteFile, source: File) => void,
) {
  const [uploads, setUploads] = useState<Upload[]>([]);
  const running = useRef(new Map<number, AbortController>());
  const last = useRef(Promise.resolve());
  const made = useRef(0);
  const arrived = useRef(done);
  useEffect(() => {
    arrived.current = done;
  });
  useEffect(() => {
    const all = running.current;
    return () => {
      for (const upload of all.values()) upload.abort();
    };
  }, []);

  const change = (id: number, changes: Partial<Upload>) =>
    setUploads((all) =>
      all.map((upload) =>
        upload.id === id ? { ...upload, ...changes } : upload,
      ),
    );
  const remove = (id: number) => {
    running.current.get(id)?.abort();
    setUploads((all) => all.filter((upload) => upload.id !== id));
  };

  async function send(id: number, file: File, signal: AbortSignal) {
    if (account === null || signal.aborted) return;
    try {
      change(id, { part: 0 });
      const stored = await sendFile<NoteFile>(account, "/files", file, {
        signal,
        progress: (part) => change(id, { part }),
      });
      if (signal.aborted) return;
      arrived.current(stored, file);
      remove(id);
    } catch (caught) {
      if (signal.aborted) return;
      const error =
        caught instanceof ApiError ? caught.message : "That did not work.";
      change(id, { error });
    } finally {
      running.current.delete(id);
    }
  }

  function add(files: File[]) {
    for (const file of files) {
      const id = ++made.current;
      const limit = limitOf(file);
      // mikao refuses these too, but only after they were sent.
      const error =
        file.size === 0
          ? "The file is empty."
          : file.size > limit
            ? `The file is larger than the ${Math.floor(limit / mebibyte)} MiB that are allowed.`
            : "";
      setUploads((all) => [...all, { id, name: file.name, part: null, error }]);
      if (error) continue;
      const controller = new AbortController();
      running.current.set(id, controller);
      last.current = last.current.then(() => send(id, file, controller.signal));
    }
  }

  return {
    uploads,
    add,
    /** Cancels an upload, or removes one that failed. */
    remove,
    busy: uploads.some(({ error }) => error === ""),
  };
}
