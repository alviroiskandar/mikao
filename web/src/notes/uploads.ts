import { useEffect, useRef, useState } from "react";

import { ApiError, sendFile } from "../api";
import type { Account, NoteFile } from "../pagedata.gen";

/** What the author has said about a file. */
export interface Said {
  description?: string;
  sensitive?: boolean;
}

/** A file to send. */
export interface Sending {
  /** Names the attachment that it becomes. */
  key: string;
  file: File;
  /** Whether it takes the place of the file that the attachment has. */
  replaces: boolean;
}

/** A file on its way, or one that did not arrive. */
export interface Upload {
  key: string;
  name: string;
  type: string;
  replaces: boolean;
  /** From 0 to 1, or null while it waits for those before it. */
  part: number | null;
  error: string;
  /**
   * What was said since. The rest is as the server has it: it can know the file
   * already, with a description.
   */
  said: Said;
}

const mebibyte = 1 << 20;

/**
 * Uploads files one after another and passes them to done, in that order.
 * Those that are still on their way when the component goes are canceled.
 */
export function useUploads(
  account: Account | null,
  limitOf: (file: File) => number,
  done: (stored: NoteFile, sent: Sending, said: Said) => void,
) {
  const [uploads, setUploads] = useState<Upload[]>([]);
  const running = useRef(new Map<string, AbortController>());
  const last = useRef(Promise.resolve());
  const said = useRef(new Map<string, Said>());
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

  const change = (key: string, changes: Partial<Upload>) =>
    setUploads((all) =>
      all.map((upload) =>
        upload.key === key ? { ...upload, ...changes } : upload,
      ),
    );
  const remove = (key: string) => {
    running.current.get(key)?.abort();
    running.current.delete(key);
    said.current.delete(key);
    setUploads((all) => all.filter((upload) => upload.key !== key));
  };

  async function send(sending: Sending, signal: AbortSignal) {
    if (account === null || signal.aborted) return;
    const { key, file } = sending;
    const update = (changes: Partial<Upload>) => {
      if (!signal.aborted) change(key, changes);
    };
    try {
      update({ part: 0 });
      const stored = await sendFile<NoteFile>(account, "/files", file, {
        signal,
        progress: (part) => update({ part }),
      });
      if (signal.aborted) return;
      arrived.current(stored, sending, said.current.get(key) ?? {});
      remove(key);
    } catch (caught) {
      const error =
        caught instanceof ApiError ? caught.message : "That did not work.";
      update({ error });
    }
  }

  function add(files: Sending[]) {
    for (const sending of files) {
      const { key, file, replaces } = sending;
      remove(key);
      const limit = limitOf(file);
      // mikao refuses these too, but only after they were sent.
      const error =
        file.size === 0
          ? "The file is empty."
          : file.size > limit
            ? `The file is larger than the ${Math.floor(limit / mebibyte)} MiB that are allowed.`
            : "";
      const { name, type } = file;
      setUploads((all) => [
        ...all,
        { key, name, type, replaces, part: null, error, said: {} },
      ]);
      if (error) continue;
      const controller = new AbortController();
      running.current.set(key, controller);
      last.current = last.current.then(() => send(sending, controller.signal));
    }
  }

  return {
    uploads,
    add,
    /** Notes what the author says about a file before it has arrived. */
    say(key: string, more: Said) {
      const all = { ...said.current.get(key), ...more };
      said.current.set(key, all);
      change(key, { said: all });
    },
    /** Cancels an upload, or removes one that failed. */
    remove,
    busy: uploads.some(({ error }) => error === ""),
  };
}
