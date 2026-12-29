import { accountApi, forgetAccounts } from "../accounts";
import { tell } from "../happened";
import type {
  Account,
  StreamMessage,
  StreamRequest,
  TimelineName,
} from "../pagedata.gen";

/** Why mikao closes a stream; internal/web/stream.go. */
export const closed = {
  loggedOut: 4401,
  unusable: 4403,
  tooMany: 4429,
};

export const times = {
  /** The first pause before connecting again. It doubles up to the last. */
  retry: 3_000,
  retryMax: 120_000,
  /** The pause when there is no room for another stream. */
  tooMany: 300_000,
  /** After being open for so long, the pauses begin anew. */
  stable: 60_000,
  /** How long a tab in the background keeps its stream. */
  hidden: 60_000,
  /** mikao sends something every 25 seconds. */
  silence: 65_000,
  /** What changes on the page is told together. */
  request: 100,
};

/** Between half of a time and all of it, so that not all come at once. */
const spread = (time: number) => time * (0.5 + Math.random() / 2);

type Listener = (message: StreamMessage) => void;

const down: StreamMessage = {
  type: "down",
  timeline: null,
  noteId: null,
  note: null,
  notification: null,
  unread: null,
  followRequests: null,
};

/**
 * Tells the page what happens in its account. The document has one, which
 * holds one WebSocket at most, for the account whose page is shown. It
 * connects again by itself, and not at all while the tab is in the
 * background for longer. Without it, pages work as before.
 */
export class Stream {
  private account: Account | null = null;
  private socket: WebSocket | null = null;
  private listeners = new Set<Listener>();
  /** How many lists on the page show each timeline. */
  private timelines = new Map<TimelineName, number>();
  /** How many places on the page show each note. */
  private notes = new Map<string, number>();
  /** What the socket was asked for; null while it is not open. */
  private asked: { timelines: Set<TimelineName>; notes: Set<string> } | null =
    null;
  /** The timelines of which all is sent; null stands for notifications. */
  private live = new Set<TimelineName | null>();
  private pause = times.retry;
  private openedAt = 0;
  /** Whether mikao has said that there is no use in trying again. */
  private refused = false;
  /** Whether it has said so only of the session, and only once. */
  private doubted = false;
  private timers: Partial<
    Record<"retry" | "hidden" | "silence" | "request", Timer>
  > = {};
  private events: AbortController | null = null;

  /** Connects for an account, until disconnect is called. */
  connect(account: Account) {
    this.disconnect();
    this.account = account;
    this.refused = false;
    this.doubted = false;
    this.pause = times.retry;
    this.events = new AbortController();
    const { signal } = this.events;
    document.addEventListener("visibilitychange", () => this.look(), {
      signal,
    });
    addEventListener("online", () => this.soon(), { signal });
    this.look();
  }

  disconnect() {
    this.events?.abort();
    this.events = null;
    this.account = null;
    this.close();
    for (const timer of Object.values(this.timers)) clearTimeout(timer);
    this.timers = {};
  }

  /** Calls listener with everything that is told. Returns its end. */
  listen(listener: Listener): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  /** Whether all of a timeline is told now, or all notifications. */
  isLive = (timeline: TimelineName | null) => this.live.has(timeline);

  /** Asks for the new notes of a timeline. Returns the end of that. */
  follow(timeline: TimelineName): () => void {
    change(this.timelines, timeline, 1);
    this.ask();
    return () => {
      change(this.timelines, timeline, -1);
      this.ask();
    };
  }

  /** Asks for changes of notes. Returns the end of that. */
  watch(ids: string[]): () => void {
    for (const id of ids) change(this.notes, id, 1);
    this.ask();
    return () => {
      for (const id of ids) change(this.notes, id, -1);
      this.ask();
    };
  }

  private set(name: keyof Stream["timers"], time: number, then: () => void) {
    clearTimeout(this.timers[name]);
    this.timers[name] = setTimeout(() => {
      delete this.timers[name];
      then();
    }, time);
  }

  private clear(name: keyof Stream["timers"]) {
    clearTimeout(this.timers[name]);
    delete this.timers[name];
  }

  /** Does what fits whether the tab shows. */
  private look() {
    if (!document.hidden) {
      this.clear("hidden");
      this.soon();
    } else if (this.timers.hidden === undefined) {
      this.set("hidden", times.hidden, () => {
        this.clear("retry");
        this.close();
      });
    }
  }

  /** Connects now, unless that is done or has no use. */
  private soon() {
    if (this.socket !== null || this.refused || document.hidden) return;
    this.clear("retry");
    this.open();
  }

  private open() {
    const { account } = this;
    if (account === null) return;
    const url = new URL(
      `/api/v1${accountApi(account)}/stream`,
      location.origin.replace(/^http/, "ws"),
    );
    url.searchParams.set("connection", account.id);
    const socket = new WebSocket(url);
    this.socket = socket;
    this.openedAt = Number.POSITIVE_INFINITY;
    this.hear();
    socket.onopen = () => {
      this.openedAt = performance.now();
      this.asked = { timelines: new Set(), notes: new Set() };
      this.send();
    };
    socket.onmessage = ({ data }) => {
      this.hear();
      this.doubted = false;
      tell({ what: "proved", at: performance.now() });
      this.tell(JSON.parse(data));
    };
    socket.onclose = ({ code }) => {
      this.close();
      this.after(code);
    };
  }

  /** Notes that mikao is there, and waits for the next sign of that. */
  private hear() {
    this.set("silence", times.silence, () => {
      // The browser would wait longer for the end of a dead connection.
      this.close();
      this.after(0);
    });
  }

  private after(code: number) {
    if (code === closed.loggedOut) tell({ what: "doubted" });
    if (code === closed.loggedOut && !this.doubted) {
      // After a change of the password in another tab, the browser gets a
      // new session a moment later. The drafts must survive that.
      this.doubted = true;
      this.set("retry", times.retry, () => this.soon());
      return;
    }
    if (code === closed.loggedOut) forgetAccounts();
    if (code === closed.loggedOut || code === closed.unusable) {
      // The next page tells what is wrong.
      this.refused = true;
      return;
    }
    if (performance.now() - this.openedAt > times.stable) {
      this.pause = times.retry;
    }
    const pause = code === closed.tooMany ? times.tooMany : this.pause;
    this.pause = Math.min(this.pause * 2, times.retryMax);
    // Once the tab shows again, look connects.
    this.set("retry", spread(pause), () => this.soon());
  }

  private close() {
    const { socket } = this;
    this.clear("silence");
    this.clear("request");
    this.socket = null;
    this.asked = null;
    if (socket === null) return;
    socket.onopen = socket.onmessage = socket.onclose = null;
    socket.close();
    this.tell(down);
  }

  private tell(message: StreamMessage) {
    if (message.type === "down") this.live.clear();
    if (message.type === "live") this.live.add(message.timeline);
    for (const listener of [...this.listeners]) listener(message);
  }

  /** Tells mikao soon what the page wants now. */
  private ask() {
    if (this.asked !== null && this.timers.request === undefined) {
      this.set("request", times.request, () => this.send());
    }
  }

  private send() {
    const { asked, socket, notes } = this;
    if (asked === null || socket === null) return;
    // mikao may have begun to close it, of which onclose tells later.
    if (socket.readyState !== WebSocket.OPEN) return;
    const watch = [...notes.keys()].filter((id) => !asked.notes.has(id));
    const unwatch = [...asked.notes].filter((id) => !notes.has(id));
    const timelines = new Set(this.timelines.keys());
    const left = [...asked.timelines].filter((name) => !timelines.has(name));
    const isSame = left.length === 0 && timelines.size === asked.timelines.size;
    if (isSame && watch.length + unwatch.length === 0) return;
    for (const name of left) this.live.delete(name);
    this.asked = { timelines, notes: new Set(notes.keys()) };
    const request: StreamRequest = {
      timelines: [...timelines],
      watch,
      unwatch,
    };
    socket.send(JSON.stringify(request));
  }
}

/** Counts one more or one less. */
function change<T>(counts: Map<T, number>, key: T, by: 1 | -1) {
  const now = (counts.get(key) ?? 0) + by;
  if (now > 0) counts.set(key, now);
  else counts.delete(key);
}

type Timer = ReturnType<typeof setTimeout>;
