import { CircleAlert, Trash2, X } from "lucide-react";
import { useContext, useEffect, useId, useRef, useState } from "react";

import { Acting } from "../Acting";
import { useAccounts } from "../accounts";
import { ApiError, send } from "../api";
import { ActionButton, Problem, useReady } from "../Form";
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

function Question({ note, writer, closed }: Props & { closed: () => void }) {
  const { current, all } = useAccounts();
  const memory = useContext(NoteMemoryContext);
  const dialog = useRef<HTMLDialogElement>(null);
  const id = useId();
  const [copies, setCopies] = useState<NoteCopy[] | null>(null);
  const [error, setError] = useState("");
  const [results, setResults] = useState<Deletion[]>([]);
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
    setResults(now);
    for (const result of now.filter(isGone)) {
      const account = all.find((one) => one.id === result.connection);
      if (account) removed.current.push(nameIn(account, result.id));
    }
    if (now.every(isGone)) dialog.current?.close();
  }

  const [original] = copies ?? [];
  const result = original && resultOf(original);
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
          It is deleted for good, with its reactions. Depending on the server,
          replies to it and quotes of it by others may be deleted with it.
          Copies on other servers may stay.
        </p>
      </div>
      {error && <Problem text={error} />}
      {result?.problem && (
        <p className="with-sign problem" role="alert">
          <CircleAlert />
          <span>
            {result.outcome === "unknown"
              ? "It may be deleted or not. You can safely try again."
              : `It was not deleted. ${result.problem.message}`}
          </span>
        </p>
      )}
      <div className="actions">
        <button type="button" onClick={() => dialog.current?.close()}>
          <X />
          Cancel
        </button>
        {error ? (
          <ActionButton action={look}>Try again</ActionButton>
        ) : (
          original && (
            <ActionButton
              className="bad-button"
              action={() => remove([original])}
            >
              <Trash2 />
              Delete
            </ActionButton>
          )
        )}
      </div>
    </dialog>
  );
}
