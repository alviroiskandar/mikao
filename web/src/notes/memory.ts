import { createContext } from "react";

import { type Happened, listenToAll } from "../happened";
import type { Note } from "../pagedata.gen";

/** When mikao was asked for a note, for those that came with an answer. */
const askedAt = new WeakMap<object, number>();

/** Notes when all notes of an answer were asked for. */
export function noteAnswer(answer: unknown, at: number) {
  if (typeof answer !== "object" || answer === null) return;
  if ("repliesCount" in answer) askedAt.set(answer, at);
  for (const part of Object.values(answer)) noteAnswer(part, at);
}

/** How a note is now. */
export interface Change {
  /** null if it was deleted. */
  note: Note | null;
  /** It is newer than what was asked for before this time. */
  until: number;
}

export type Changes = ReadonlyMap<string, Change>;

/** Whether the change is newer than a note that some page has. */
export const isNewer = (change: Change, note: Note) =>
  // What is deleted does not come back.
  change.note === null || change.until >= (askedAt.get(note) ?? 0);

/**
 * How long after the reader has changed a note other news of it are ignored:
 * they may have been read before. The server tells of their own change as
 * well, and mikao reads the note again no sooner than 2.5 seconds after that.
 */
const ownChange = 2_000;
/** How many changes are kept. */
const maxChanges = 500;

/**
 * The changes of notes that an account has seen since the document was
 * loaded. They apply to every page that has the note, also one that is only
 * kept, but not to what was asked for later.
 */
export class ChangedNotes {
  private changes: Changes = new Map();
  private listeners = new Set<() => void>();
  /** When the reader has changed a note. */
  private own = new Map<string, number>();

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };
  all = () => this.changes;

  /** Tells what the reader has done. */
  report(id: string, note: Note | null) {
    const now = performance.now();
    this.own.set(id, now);
    this.set(id, note, now + ownChange);
  }

  /** Whether what the stream says of a note may be newer than what is known. */
  isNews(id: string, note: Note | null): boolean {
    const own = this.own.get(id);
    return (
      note === null || own === undefined || performance.now() - own >= ownChange
    );
  }

  /** Tells what the stream says, if it isNews. */
  hear(id: string, note: Note | null) {
    this.set(id, note, performance.now());
  }

  /** The server has an own change now, or never will. */
  settle(id: string) {
    const change = this.changes.get(id);
    if (change === undefined || !this.own.has(id)) return;
    const now = performance.now();
    if (now > change.until) this.set(id, change.note, now);
  }

  private set(id: string, note: Note | null, until: number) {
    const changes = new Map(this.changes);
    changes.delete(id);
    changes.set(id, { note, until });
    for (const old of changes.keys()) {
      if (changes.size <= maxChanges) break;
      changes.delete(old);
      this.own.delete(old);
    }
    this.changes = changes;
    for (const listener of [...this.listeners]) listener();
  }

  clear() {
    this.changes = new Map();
    this.own.clear();
    for (const listener of [...this.listeners]) listener();
  }
}

/** The changes of notes for each account of the reader. */
export class NoteMemory {
  private accounts = new Map<string, ChangedNotes>();
  /**
   * The notes that the reader has deleted, by nameOf in original.ts. Pages of
   * all accounts can have copies of them, under other ids.
   */
  private names: ReadonlySet<string> = new Set();
  private listeners = new Set<() => void>();

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };
  removed = () => this.names;

  /** Has notes disappear from the pages of all accounts. */
  remove(names: string[]) {
    if (names.length === 0) return;
    this.names = new Set([...this.names, ...names].slice(-maxChanges));
    for (const listener of [...this.listeners]) listener();
  }

  of(accountId: string): ChangedNotes {
    const known = this.accounts.get(accountId);
    if (known) return known;
    const made = new ChangedNotes();
    this.accounts.set(accountId, made);
    return made;
  }

  /** Begins to hear what happens. Returns the end of that. */
  listen = () => listenToAll((happened) => this.hear(happened));

  private hear(happened: Happened) {
    if (happened.what === "forgotten") {
      for (const notes of this.accounts.values()) notes.clear();
      this.names = new Set();
      for (const listener of [...this.listeners]) listener();
    } else if (happened.what === "changed" && happened.accountId !== null) {
      const id = /^\/notes\/([^/?]+)/.exec(happened.path)?.[1];
      if (id) this.of(happened.accountId).settle(decodeURIComponent(id));
    }
  }
}

export const NoteMemoryContext = createContext(new NoteMemory());
