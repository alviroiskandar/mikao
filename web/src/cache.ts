import { createContext } from "react";

import { isReader, watchReader } from "./accounts";
import { type Happened, listenToAll } from "./happened";
import type { Kept } from "./kept";
import type { Account, Page } from "./pagedata.gen";
import type { Position } from "./position";

type PageName = Page["name"];

/**
 * The pages that are kept, all of them of an account. The others ask no
 * server, and mostly have what the reader is about to change.
 */
const kept: ReadonlySet<PageName> = new Set<PageName>([
  "timeline",
  "hashtag",
  "note",
  "user-profile",
  "user-list",
  "note-reactions",
  "follow-requests",
  "notifications",
  "scheduled",
]);
export const isKept = ({ name }: Page) => kept.has(name);

export const limits = {
  /** How many pages are kept. */
  pages: 20,
  /** How long they are, in milliseconds. */
  age: 3 * 60 * 60_000,
  /**
   * How old the proof of the session may be for a page to show before mikao
   * has been asked. A page that shows asks for something every minute, or
   * has a stream that tells something every 25 seconds.
   */
  proof: 75_000,
};

/** A page as the reader has left it. */
export interface Left {
  page: Page;
  kept: Kept;
  position: Position;
  /** The moment at which it was asked for; PageCache.moment. */
  moment: number;
  /** When it was left. */
  at: number;
}

/**
 * Which kept pages of the account a change makes wrong. They go at once, as
 * the reader would see something that they have just changed. Others may lack
 * something new, which comes when they show again. Whatever is not named here
 * makes all pages wrong.
 */
const wrongAfter: [path: RegExp, pages: PageName[]][] = [
  [/^\/notes\/[^/]+\/reaction$/, ["note-reactions"]],
  // Reactions, votes and deletions are in notes/memory.ts.
  [/^\/notes(\/|$)/, []],
  [/^\/renotes\//, []],
  [/^\/files(\/|$)/, []],
  [/^\/recent-emojis$/, []],
  [/^\/notifications\/read$/, []],
  [/^\/scheduled(\/|\?|$)/, ["scheduled"]],
  [
    /^\/users\/[^/]+\/follow(-request)?$|^\/follow-requests\//,
    ["timeline", "hashtag", "user-profile", "user-list", "follow-requests"],
  ],
];
/**
 * The same for what belongs to no account in particular, and for all of them:
 * one request can be about several.
 */
const wrongForAllAfter: typeof wrongAfter = [
  [/^\/me\/columns$/, []],
  [/^\/me\/account-sets(\/|$)/, []],
  [/^\/me\/crossposts\/scheduled(\/|$)/, ["scheduled"]],
  [/^\/me\/crossposts(\/|$)/, []],
];

/**
 * Keeps pages in the memory of the document, so that they show at once when
 * the reader comes back; docs/design/06-web.md. It never writes anything down.
 */
export class PageCache {
  /** By the id of the connection and the path, the oldest first. */
  private pages = new Map<string, Left>();
  /** Pages that are being loaded before the reader goes there. */
  private coming = new Map<string, Promise<void>>();
  /** When something was changed last, by what it has made wrong. */
  private changes = new Map<string, number>();
  private proof: { ticks: number; date: number } | null = null;
  /** Counts the changes. A page asked for before one may lack it. */
  moment = 0;

  /** Begins to hear what happens. Returns the end of that. */
  listen = () => {
    const ends = [
      listenToAll((happened) => this.hear(happened)),
      watchReader(),
    ];
    return () => {
      for (const end of ends) end();
    };
  };

  /** Whether the session was good a short while ago, as far as one can know. */
  isProved(): boolean {
    if (this.proof === null || !isReader()) return false;
    // The first clock may stand still while a computer sleeps, and somebody
    // can set the second one.
    const date = Date.now() - this.proof.date;
    return (
      performance.now() - this.proof.ticks < limits.proof &&
      date >= 0 &&
      date < limits.proof
    );
  }

  /** Returns a page to show again, if it is there. */
  take(account: Account, path: string): Left | undefined {
    const found = this.pages.get(keyOf(account, path));
    if (found === undefined || Date.now() - found.at > limits.age) {
      return undefined;
    }
    // Two columns can show the same page, and go on in their own ways.
    return { ...found, kept: new Map(found.kept) };
  }

  /** Keeps a page that the reader leaves, unless it is wrong by now. */
  put(account: Account, path: string, left: Left) {
    const key = keyOf(account, path);
    this.pages.delete(key);
    if (!isKept(left.page) || !this.isRight(account, left.page, left.moment)) {
      return;
    }
    this.pages.set(key, left);
    for (const [old, { at }] of this.pages) {
      if (this.pages.size > limits.pages || Date.now() - at > limits.age) {
        this.pages.delete(old);
      }
    }
  }

  has(account: Account, path: string): boolean {
    return this.take(account, path) !== undefined;
  }

  /**
   * Keeps a page that the reader has not been to. It takes the place of none
   * where they have been.
   */
  add(
    account: Account,
    path: string,
    page: Pick<Left, "page" | "moment" | "at">,
  ) {
    if (this.has(account, path) || this.pages.size >= limits.pages) return;
    const position = { anchor: undefined, top: 0, scrolled: 0 };
    this.put(account, path, { ...page, kept: new Map(), position });
  }

  /** Is told that a page is being loaded. Returns when that has ended. */
  async expect(account: Account, path: string, loading: Promise<void>) {
    const key = keyOf(account, path);
    const ended = loading.catch(() => {});
    this.coming.set(key, ended);
    await ended;
    if (this.coming.get(key) === ended) this.coming.delete(key);
  }

  /** Waits for a page that is being loaded, or returns undefined if none is. */
  arrival(account: Account, path: string): Promise<void> | undefined {
    return this.coming.get(keyOf(account, path));
  }

  remove(account: Account, path: string) {
    this.pages.delete(keyOf(account, path));
  }

  /** Whether nothing has made a page wrong since it was asked for. */
  isRight({ id }: Account, { name }: Page, moment: number): boolean {
    return ["", id, `* ${name}`, `${id} ${name}`].every(
      (what) => (this.changes.get(what) ?? 0) <= moment,
    );
  }

  /** Forgets all pages of an account. */
  forget({ id }: Pick<Account, "id">) {
    this.makeWrong(id);
    for (const key of this.pages.keys()) {
      if (key.startsWith(`${id} `)) this.pages.delete(key);
    }
  }

  private hear(happened: Happened) {
    if (happened.what === "forgotten") {
      this.proof = null;
      this.clear();
    } else if (happened.what === "doubted") {
      this.proof = null;
    } else if (happened.what === "proved") {
      const age = performance.now() - happened.at;
      this.proof = { ticks: happened.at, date: Date.now() - age };
    } else this.change(happened.accountId, happened.path);
  }

  /** Is told when a change begins, and again when it has ended. */
  private change(id: string | null, path: string) {
    const rules = id === null ? wrongForAllAfter : wrongAfter;
    const names = rules.find(([is]) => is.test(path))?.[1];
    if (names === undefined) {
      if (id === null) this.clear();
      else this.forget({ id });
      return;
    }
    for (const name of names) this.makeWrong(`${id ?? "*"} ${name}`);
    for (const [key, { page }] of this.pages) {
      const isOne = id === null || key.startsWith(`${id} `);
      if (isOne && names.includes(page.name)) {
        this.pages.delete(key);
      }
    }
  }

  private clear() {
    this.pages.clear();
    this.makeWrong("");
  }

  private makeWrong(what: string) {
    this.changes.set(what, ++this.moment);
  }
}

const keyOf = ({ id }: Account, path: string) => `${id} ${path}`;

/** Columns share the pages of the document. */
export const CacheContext = createContext(new PageCache());
