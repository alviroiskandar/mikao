import { useEffect, useRef, useState } from "react";

import { useAccounts } from "../accounts";
import { ApiError, send, sendAs, sendFile } from "../api";
import { type Draft, postOf } from "../notes/draft";
import type {
  Account,
  Composer,
  CrossPostResults,
  NoteFile,
} from "../pagedata.gen";
import { chosen } from "../scheduled/time";
import {
  alone,
  type CrossDraft,
  canBeSent,
  choose,
  commonOf,
  crossStorage,
  hasBegun,
  isDone,
  isOnItsWay,
  isSensitive,
  isUnknown,
  type Stored,
  type Target,
  targetOf,
  whyNot,
  withResults,
} from "./state";

/** How many accounts can post something together; the service has it too. */
export const mostTargets = 10;

/** How long to wait after the last change before asking what fits. */
const pause = 800;
/** How long to wait between looking for outcomes, and how often. */
const lookEvery = 5_000;
const looks = 30;

/** What the server of an account says of a draft that is not sent yet. */
export interface Opinion {
  problem: string;
  hints: string[];
  /** The hints in two or three words each. */
  signs: string[];
}

/** When a draft is to be posted, or null for now or if that is not clear yet. */
function chosenTime({ schedule }: Draft): string | null {
  const at = schedule && chosen(schedule).at;
  return at ? at.toISOString() : null;
}

export type CrossPosting = ReturnType<typeof useCrossPost>;

/**
 * Has further accounts post the draft of a composer. The draft belongs to the
 * account of the page, which always posts too.
 */
export function useCrossPost(
  account: Account,
  draft: Draft,
  /** False for what only one account can post, such as a reply. */
  possible: boolean,
  /** Runs once all accounts have posted the draft. */
  done: () => void,
) {
  const { all } = useAccounts();
  const storage = crossStorage(account);
  const [cross, setCross] = useState<CrossDraft>(() =>
    alone(account, draft.key),
  );
  const [opinions, setOpinions] = useState<Record<string, Opinion>>({});
  /** What is wrong for all accounts, such as a direct note. */
  const [objection, setObjection] = useState("");
  const [limits, setLimits] = useState<Record<string, Composer>>({});
  /** What is uploaded at the moment, as a sentence. */
  const [uploading, setUploading] = useState("");
  /** The accounts of the last draft that is done. */
  const [finished, setFinished] = useState<Target[]>([]);
  const sources = useRef(new Map<string, File>());
  const leaving = useRef(new AbortController());
  const latest = useRef(cross);
  const kept = useRef(true);
  latest.current = cross;

  function change(next: CrossDraft) {
    latest.current = next;
    setCross(next);
    if (next.targets.length > 1 || hasBegun(next)) {
      kept.current = storage.save(next);
    } else {
      kept.current = true;
      storage.remove(next.key);
    }
  }

  // The draft of a composer is replaced: by the one that was stored, by an
  // empty one, or by one with a new key.
  // biome-ignore lint/correctness/useExhaustiveDependencies: only another draft counts
  useEffect(() => {
    if (!possible || draft.key === cross.key) return;
    setOpinions({});
    const stored = storage.load(draft.key);
    const next = stored ?? alone(account, draft.key);
    latest.current = next;
    setCross(next);
    if (stored?.targets.some(isOnItsWay)) void lookUp();
  }, [draft.key]);
  useEffect(() => {
    const controller = new AbortController();
    leaving.current = controller;
    return () => controller.abort();
  }, []);

  const active = possible && (cross.targets.length > 1 || hasBegun(cross));
  const accountOf = (target: Target) =>
    all.find(({ id }) => id === target.id) ?? null;
  const toSend = cross.targets.filter(canBeSent);
  const onItsWay = cross.targets.some(isOnItsWay);

  // What the servers allow, for counting characters and files.
  const ids = cross.targets.map(({ id }) => id).join();
  // biome-ignore lint/correctness/useExhaustiveDependencies: only the accounts count
  useEffect(() => {
    for (const target of cross.targets.slice(1)) {
      const of = accountOf(target);
      if (of === null || whyNot(of) || limits[of.id]) continue;
      sendAs<Composer>(of, "GET", "/composer").then(
        (found) => setLimits((last) => ({ ...last, [of.id]: found })),
        () => {}, // The check says what is wrong.
      );
    }
  }, [ids]);

  // What stands in the way, before anything is sent.
  const usable = toSend.filter((target) => {
    const of = accountOf(target);
    return of !== null && whyNot(of) === "";
  });
  const content = active
    ? JSON.stringify({
        post: commonOf(postOf(draft, null, account.can)),
        targets: usable.map((target) =>
          targetOf(target, draft, account, limits[target.id]),
        ),
        at: chosenTime(draft),
      })
    : "";
  // biome-ignore lint/correctness/useExhaustiveDependencies: content has all that counts
  useEffect(() => {
    if (content === "" || usable.length === 0 || onItsWay) return;
    let gone = false;
    const timer = setTimeout(async () => {
      try {
        const { results } = await send<CrossPostResults>(
          "POST",
          "/me/crossposts/check",
          JSON.parse(content),
        );
        if (gone) return;
        setObjection("");
        setOpinions(
          Object.fromEntries(
            results.map(({ connection, problem, hints, signs }) => [
              connection,
              { problem: problem?.message ?? "", hints, signs },
            ]),
          ),
        );
      } catch (error) {
        if (!(error instanceof ApiError)) throw error;
        // Whatever else is wrong shows when it is sent.
        if (!gone && error.code === "invalid") setObjection(error.message);
      }
    }, pause);
    return () => {
      gone = true;
      clearTimeout(timer);
    };
  }, [content, onItsWay]);

  /** Asks what became of accounts whose outcome is open. Nothing is sent. */
  async function lookUp(again = false) {
    const { targets, key } = latest.current;
    const open = targets.filter(isOnItsWay);
    if (open.length === 0) return;
    const { results } = await send<CrossPostResults>(
      "POST",
      "/me/crossposts/outcomes",
      {
        targets: open.map((target) => ({
          connection: target.id,
          key: target.key ?? key,
        })),
      },
    );
    if (latest.current.key !== key) return;
    change(
      withResults(
        latest.current,
        // A server that others wait for can still be asked by mikao.
        again
          ? results.filter(({ outcome }) => outcome !== "not_sent")
          : results,
      ),
    );
  }
  // biome-ignore lint/correctness/useExhaustiveDependencies: as long as something is open
  useEffect(() => {
    if (!cross.targets.some(({ outcome }) => outcome === "sending")) return;
    let count = 0;
    const timer = setInterval(() => {
      if (document.hidden) return;
      count++;
      lookUp(count < looks).catch(() => {});
      if (count === looks) clearInterval(timer);
    }, lookEvery);
    return () => clearInterval(timer);
  }, [cross.targets.some(({ outcome }) => outcome === "sending")]);

  /** Files that were chosen before a reload, and which an account lacks. */
  const missing = active
    ? draft.files.filter(
        ({ file }) =>
          !sources.current.has(file.id) &&
          toSend.some(({ id, files }) => id !== account.id && !files[file.id]),
      )
    : [];

  /** Remembers a file that the account of the page has got. */
  function keep(file: Pick<NoteFile, "id">, source: File) {
    if (!possible) return;
    sources.current.set(file.id, source);
    const next = latest.current;
    change({
      ...next,
      sizes: { ...next.sizes, [file.id]: source.size },
    });
  }

  /** Gives each account that has none yet a copy of the files. */
  async function upload(sending: Draft, at: Date | null) {
    // A scheduled post can be sent up to an hour late.
    const goesOut = at ? at.getTime() + 60 * 60_000 : Date.now();
    for (const { id } of latest.current.targets.slice(1)) {
      for (const { file, description, sensitive: own } of sending.files) {
        const target = latest.current.targets.find((one) => one.id === id);
        const of = target && accountOf(target);
        if (!target || !of || !canBeSent(target)) continue;
        // Where whole notes are marked, a file cannot be.
        const sensitive =
          !of.can.sensitiveNotes && isSensitive(sending, own, account);
        let stored: Stored | undefined = target.files[file.id];
        // Its server deletes it before the note goes out, or has done so.
        if (stored?.keptUntil && Date.parse(stored.keptUntil) < goesOut) {
          stored = undefined;
        }
        const update = (now: NoteFile) => {
          stored = {
            id: now.id,
            name: now.name,
            description: now.description,
            sensitive: now.sensitive,
            keptUntil: now.keptUntil ?? null,
          };
          const kept = stored;
          change({
            ...latest.current,
            targets: latest.current.targets.map((one) =>
              one.id === id
                ? { ...one, files: { ...one.files, [file.id]: kept } }
                : one,
            ),
          });
        };
        try {
          if (!stored) {
            const source = sources.current.get(file.id);
            if (!source) throw new ApiError("no_file", "Choose it again.");
            const say = (part: number) =>
              setUploading(
                `Uploading ${file.name} for ${of.address}: ${Math.floor(part * 100)} %`,
              );
            say(0);
            update(
              await sendFile<NoteFile>(of, "/files", source, {
                signal: leaving.current.signal,
                progress: say,
              }),
            );
          }
          if (
            stored?.description !== description ||
            stored.sensitive !== sensitive
          ) {
            update(
              await sendAs<NoteFile>(
                of,
                "PUT",
                `/files/${encodeURIComponent(stored?.id ?? "")}`,
                { description, sensitive },
              ),
            );
          }
        } catch (error) {
          if (!(error instanceof ApiError)) throw error;
          throw new ApiError(
            error.code,
            `Nothing was posted: ${of.address} did not get the file ${file.name}. ${error.message}`,
          );
        }
      }
    }
  }

  /** Posts or schedules the draft with all accounts that have not done so yet. */
  async function submit(sending: Draft, at: Date | null) {
    try {
      await upload(sending, at);
    } finally {
      setUploading("");
    }
    const now = latest.current.targets.filter(canBeSent);
    const body = {
      // By this, mikao knows later that the notes of all belong together, also
      // if some are posted in another try.
      ...(!at && { draft: latest.current.key }),
      ...(at && { at: at.toISOString() }),
      post: commonOf(postOf(sending, null, account.can)),
      targets: now.map((target) =>
        targetOf(target, sending, account, limits[target.id]),
      ),
    };
    const before = latest.current;
    // Written down first: if the page goes now, nothing may look as if it had
    // never been sent.
    change({
      ...before,
      targets: before.targets.map((target) =>
        now.includes(target)
          ? { ...target, outcome: "asked", message: "" }
          : target,
      ),
    });
    let results: CrossPostResults["results"];
    try {
      ({ results } = await send<CrossPostResults>(
        "POST",
        at ? "/me/crossposts/scheduled" : "/me/crossposts",
        body,
      ));
    } catch (error) {
      const code = error instanceof ApiError ? error.code : "unknown";
      // Any other answer says that nothing was done.
      if (code !== "unreachable" && code !== "unknown") change(before);
      throw error;
    }
    change(withResults(latest.current, results));
  }

  /** Forgets the choice, once the draft is done or discarded. */
  function forget() {
    setFinished(latest.current.targets.filter(isDone));
    storage.remove(latest.current.key);
    sources.current.clear();
  }
  const isFinished =
    active && cross.key === draft.key && cross.targets.every(isDone);
  // biome-ignore lint/correctness/useExhaustiveDependencies: once for each draft
  useEffect(() => {
    if (!isFinished) return;
    forget();
    done();
  }, [isFinished]);

  return {
    account,
    all,
    /** Whether several accounts post the draft, or have been asked to. */
    active,
    possible: possible && all.length > 1,
    cross,
    opinions,
    objection,
    limits,
    uploading,
    finished,
    toSend,
    onItsWay,
    /** Whether the browser has the choice and what became of it, as it is now. */
    kept: kept.current,
    missing,
    /** Whether something keeps the draft from being sent to all. */
    blocked:
      toSend.length === 0 ||
      onItsWay ||
      missing.length > 0 ||
      usable.length < toSend.length ||
      cross.targets.some(isUnknown),
    keep,
    submit,
    forget,
    lookUp,
    chooseAgain: (id: string, source: File) => {
      // What the author has is the whole photo, and not what is to be posted.
      if (draft.files.some(({ file, cropped }) => file.id === id && cropped)) {
        return;
      }
      sources.current.set(id, source);
      setCross({ ...latest.current });
    },
    choose: (ids: string[]) => change(choose(latest.current, ids)),
    write: (id: string, text: string | null) =>
      change({
        ...latest.current,
        targets: latest.current.targets.map((target) =>
          target.id === id ? { ...target, text } : target,
        ),
      }),
    /** Takes the word of the author for what became of an unknown one. */
    resolve: (id: string, posted: boolean) =>
      change({
        ...latest.current,
        targets: latest.current.targets.map((target) =>
          target.id !== id
            ? target
            : posted
              ? { ...target, outcome: "posted", message: "" }
              : {
                  ...target,
                  outcome: null,
                  message: "",
                  key: crypto.randomUUID(),
                },
        ),
      }),
  };
}
