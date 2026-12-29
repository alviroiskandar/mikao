import { CircleAlert, Trash2, X } from "lucide-react";
import { useContext, useEffect, useId, useRef, useState } from "react";

import { Acting } from "../Acting";
import { useAccounts } from "../accounts";
import { ApiError, send } from "../api";
import { ActionButton, Problem, useReady } from "../Form";
import { Address } from "../frame/AccountSwitcher";
import type {
  Account,
  Deletion,
  Deletions,
  Note,
  NoteCopies,
  NoteCopy,
} from "../pagedata.gen";
import { wordsOf } from "../words";
import { NoteMemoryContext } from "./memory";
import { nameIn } from "./original";

interface Props {
  /** As the page of the current account has it. */
  note: Note;
  /** The account of the reader that has most likely written it. */
  writer: Account;
}

/**
 * Deletes a note of the reader, also where the page of another account has a
 * copy of it. The original is asked for first: what a page has comes from a
 * server that need not tell the truth about notes of others.
 */
export function DeleteNote(props: Props) {
  const ready = useReady();
  const [open, setOpen] = useState(false);
  return (
    <>
      <button
        type="button"
        disabled={!ready}
        className="bad-button"
        aria-haspopup="dialog"
        onClick={() => setOpen(true)}
      >
        <Trash2 />
        <span className="word">Delete</span>
      </button>
      {open && <Question {...props} closed={() => setOpen(false)} />}
    </>
  );
}

/** The start of a note, to recognize it by. */
function startOf(note: Note | null): string {
  const text = [...(note?.cw || note?.text || "").trim()];
  if (text.length > 0) {
    return text.length > 200
      ? `${text.slice(0, 200).join("")}...`
      : text.join("");
  }
  const files = note?.files.length ?? 0;
  return files > 0 ? `(${files === 1 ? "a file" : `${files} files`})` : "";
}

const isGone = (result: Deletion | undefined) =>
  result?.outcome === "deleted" || result?.outcome === "gone";

/** What became of a note, or nothing if it was deleted. */
function whyNotDeleted({ outcome, problem }: Deletion): string {
  if (outcome === "unknown") {
    return "It may be deleted or not. You can safely try again.";
  }
  return outcome === "stays" ? `It was not deleted. ${problem?.message}` : "";
}

function Question({ note, writer, closed }: Props & { closed: () => void }) {
  const { current, all } = useAccounts();
  const memory = useContext(NoteMemoryContext);
  const dialog = useRef<HTMLDialogElement>(null);
  const id = useId();
  const [copies, setCopies] = useState<NoteCopy[] | null>(null);
  const [error, setError] = useState("");
  const [results, setResults] = useState<Deletion[]>([]);
  /** The accounts whose copies stay because the reader wants that. */
  const [spared, setSpared] = useState<string[]>([]);
  /** What is gone, and shows as such once the dialog is. */
  const removed = useRef<string[]>([]);
  const { note: word } = wordsOf(writer);

  async function look() {
    setError("");
    const query = new URLSearchParams({
      connection: current?.id ?? "",
      note: note.id,
    });
    try {
      const { items } = await send<NoteCopies>(
        "GET",
        `/me/crossposts/copies?${query}`,
      );
      setCopies(items);
    } catch (caught) {
      if (!(caught instanceof ApiError)) throw caught;
      setError(caught.message);
    }
  }
  // biome-ignore lint/correctness/useExhaustiveDependencies: once
  useEffect(() => {
    dialog.current?.showModal();
    void look();
    // The page can go while the dialog is open.
    return () => memory.remove(removed.current);
  }, []);

  const resultOf = (copy: NoteCopy) =>
    results.find(
      (one) => one.connection === copy.connection && one.id === copy.id,
    );

  async function remove(chosen: NoteCopy[]) {
    const { results: now } = await send<Deletions>(
      "POST",
      "/me/crossposts/deletions",
      {
        notes: chosen.map(({ connection, id }) => ({ connection, id })),
      },
    );
    setResults((last) => [
      ...now,
      ...last.filter(
        (old) =>
          !now.some(
            ({ connection, id }) =>
              connection === old.connection && id === old.id,
          ),
      ),
    ]);
    for (const result of now.filter(isGone)) {
      const account = all.find((one) => one.id === result.connection);
      if (account) removed.current.push(nameIn(account, result.id));
    }
    if (now.every(isGone)) dialog.current?.close();
  }

  const [original, ...others] = copies ?? [];
  const chosen = (copies ?? []).filter(
    (copy) =>
      !isGone(resultOf(copy)) &&
      !copy.problem &&
      !spared.includes(copy.connection),
  );
  const result = original && resultOf(original);
  const some = results.some(isGone);
  return (
    <dialog
      ref={dialog}
      role="alertdialog"
      aria-labelledby={`${id}question`}
      aria-describedby={`${id}text`}
      onClose={closed}
    >
      <Acting account={writer}>Delete as</Acting>
      <h2 id={`${id}question`}>
        Delete this {word} of {writer.address}?
      </h2>
      <div id={`${id}text`}>
        {original && (
          <blockquote className="deleted-note">
            <bdi>{startOf(original.note) || `The ${word} has no text.`}</bdi>
          </blockquote>
        )}
        {copies === null && !error && <p role="status">Loading...</p>}
        <p>
          {others.length > 0 ? "What you choose is" : "It is"} deleted for good,
          with its reactions. Depending on the server, replies to it and quotes
          of it by others may be deleted with it. Copies on other servers may
          stay.
        </p>
      </div>
      {error && <Problem text={error} />}
      {others.length === 0 && result && !isGone(result) && (
        <p className="with-sign problem" role="alert">
          <CircleAlert />
          <span>{whyNotDeleted(result)}</span>
        </p>
      )}
      {original && others.length > 0 && (
        <fieldset className="deleted-copies">
          <legend>Posted together, by</legend>
          {[original, ...others].map((copy) => (
            <Copy
              key={copy.connection + copy.id}
              copy={copy}
              result={resultOf(copy)}
              // Each account can have a text of its own.
              text={
                startOf(copy.note) === startOf(original.note)
                  ? ""
                  : startOf(copy.note)
              }
              on={chosen.includes(copy)}
              fixed={copy === original}
              choose={(on) =>
                setSpared((last) =>
                  on
                    ? last.filter((one) => one !== copy.connection)
                    : [...last, copy.connection],
                )
              }
            />
          ))}
        </fieldset>
      )}
      <div className="actions">
        <button type="button" onClick={() => dialog.current?.close()}>
          <X />
          {some ? "Close" : "Cancel"}
        </button>
        {error ? (
          <ActionButton action={look}>Try again</ActionButton>
        ) : (
          chosen.length > 0 && (
            <ActionButton className="bad-button" action={() => remove(chosen)}>
              <Trash2 />
              {chosen.length > 1
                ? `Delete ${chosen.length} ${word}s`
                : "Delete"}
            </ActionButton>
          )
        )}
      </div>
    </dialog>
  );
}

interface CopyProps {
  copy: NoteCopy;
  result: Deletion | undefined;
  /** Its beginning, if it is another one than that of the first. */
  text: string;
  on: boolean;
  /** Whether it is the note that the reader wants to delete in any case. */
  fixed: boolean;
  choose: (on: boolean) => void;
}

/** One of the notes that were posted together, and what became of it. */
function Copy({ copy, result, text, on, fixed, choose }: CopyProps) {
  const gone = isGone(result);
  const problem = copy.problem
    ? `It stays, as it cannot be shown. ${copy.problem.message}`
    : result && whyNotDeleted(result);
  return (
    <div>
      <label className="switch">
        <input
          type="checkbox"
          checked={on || gone}
          disabled={fixed || gone || copy.problem !== null}
          onChange={(event) => choose(event.target.checked)}
        />
        <Address address={copy.account} />
      </label>
      {text && (
        <blockquote className="deleted-note">
          <bdi>{text}</bdi>
        </blockquote>
      )}
      {gone && <p role="status">Deleted.</p>}
      {problem && (
        <p
          className="with-sign problem"
          role={copy.problem ? undefined : "alert"}
        >
          <CircleAlert />
          <span>{problem}</span>
        </p>
      )}
    </div>
  );
}
