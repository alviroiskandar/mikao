import {
  Copy,
  Ellipsis,
  Heart,
  Quote,
  Repeat2,
  Reply,
  SmilePlus,
  Trash2,
  Undo2,
} from "lucide-react";
import { type ReactNode, useEffect, useRef, useState } from "react";

import {
  ActionButton,
  ConfirmButton,
  Problem,
  useAction,
  useReady,
} from "../Form";
import { Link } from "../Link";
import type { Emoji, Note } from "../pagedata.gen";
import { useWords } from "../words";
import { useAccountPages } from "./account";
import { ComposeHere } from "./ComposeHere";
import { Counts, Original, RenotesCount, RepliesCount } from "./Counts";
import { EmojiPicker } from "./EmojiPicker";
import { ReactionEmoji } from "./Reactions";
import { isOwn, mineOf, type NoteWrites, useNoteWrites } from "./writes";

interface Props {
  note: Note;
  /** The renote that the page shows the note in, if it has no text. */
  renote?: Note | undefined;
}

/** The buttons for a note, on every page. */
export function NoteActions({ note, renote }: Props) {
  const writes = useNoteWrites(note);
  const words = useWords();
  if (writes !== null && note === renote) {
    return isOwn(note, writes.account) ? (
      <div className="note-actions">
        <ActionButton action={() => writes.takeBack(note.id)}>
          <Undo2 />
          <span>Take back the {words.renote}</span>
        </ActionButton>
      </div>
    ) : null;
  }
  // The author does not let the account see it.
  if (writes === null || note.hidden) return <Counts note={note} />;
  return <Buttons note={note} renote={renote} writes={writes} />;
}

interface Said {
  text: string;
  href?: string;
  /** What the server did otherwise than asked. */
  warning?: string;
}

type Open = "reply" | "quote" | "react" | null;

/** What Misskey stores for a like. */
const heart = "\u2764";

function Buttons({ note, renote, writes }: Props & { writes: NoteWrites }) {
  const { account } = writes;
  const words = useWords();
  const pages = useAccountPages();
  const ready = useReady();
  const [open, setOpen] = useState<Open>(null);
  const [said, setSaid] = useState<Said | null>(null);
  const [renoted, setRenoted] = useState("");
  const renoteKey = useRef("");
  const newRenote = useRef({ id: "", warning: "" });
  const own = isOwn(note, account);
  const mine = mineOf(note);
  // Of those for some only, the author may still pass on their own.
  const passable =
    note.visibility === "public" ||
    note.visibility === "home" ||
    (note.visibility === "followers" && own);
  const renoteId =
    renoted || (renote && isOwn(renote, account) ? renote.id : "");

  const toggle = (what: Open) => {
    setSaid(null);
    setOpen(open === what ? null : what);
  };
  /** What to do about the reaction when "reacting" runs. */
  const wanted = useRef<[string, string] | null>(null);
  // Not in the buttons, which come and go with the reaction itself.
  const reacting = useAction(async () => {
    if (wanted.current === null) {
      await writes.unreact();
      return;
    }
    const [text, url] = wanted.current;
    const now = mineOf(await writes.react(text, url));
    // Misskey leaves out what makes a sign colourful.
    if (text.replace("\ufe0f", "") !== heart && now?.reaction === heart) {
      setSaid({ text: "The server took a heart instead." });
    }
  });
  const react = (to: [string, string] | null) => {
    wanted.current = to;
    setSaid(null);
    setOpen(null);
    void reacting.run();
  };
  const accepts = ({ sensitive, localOnly }: Emoji) =>
    !(sensitive && note.accepts === "nonSensitive") &&
    !(localOnly && note.author.host !== "");

  return (
    <>
      <div className="note-actions">
        <span className="act">
          <Link
            href={pages.compose("reply", note.id)}
            follow={() => toggle("reply")}
            aria-expanded={open === "reply"}
            role="button"
          >
            <Reply />
            <span className="word">Reply</span>
          </Link>
          <RepliesCount note={note} />
        </span>
        <span className="act">
          {passable && !renoteId && !note.renoted && (
            <ConfirmButton
              label={words.Renote}
              icon={<Repeat2 />}
              question={`${words.Renote} as ${account.address}?`}
              action={async () => {
                renoteKey.current ||= crypto.randomUUID();
                const posted = await writes.renote(renoteKey.current);
                renoteKey.current = "";
                newRenote.current = posted;
              }}
              done={() => {
                const { id, warning } = newRenote.current;
                setRenoted(id);
                setSaid({
                  text: `${words.Renoted} as ${account.address}.`,
                  warning,
                });
              }}
            >
              <p>
                {note.visibility === "followers"
                  ? `Your followers will see this ${words.note} again.`
                  : `Your followers will see this ${words.note}, and so can everybody else.`}
              </p>
            </ConfirmButton>
          )}
          {(renoteId || note.renoted) && (
            <ActionButton
              className="done"
              action={async () => {
                if (renoteId) await writes.takeBack(renoteId);
                else await writes.takeBackMine();
                setRenoted("");
                setSaid({ text: `The ${words.renote} is taken back.` });
              }}
            >
              <Repeat2 />
              <span className="word">Take back the {words.renote}</span>
            </ActionButton>
          )}
          {!passable && note.renotesCount > 0 && <Repeat2 />}
          <RenotesCount note={note} />
        </span>
        {passable && note.quotable !== "no" && (
          <Link
            href={pages.compose("quote", note.id)}
            follow={() => toggle("quote")}
            aria-expanded={open === "quote"}
            role="button"
          >
            <Quote />
            <span className="word">Quote</span>
          </Link>
        )}
        {note.accepts === "likes" ? (
          !mine && (
            <button
              type="button"
              disabled={!ready}
              aria-busy={reacting.busy}
              onClick={() => react([heart, ""])}
            >
              <Heart />
              <span className="word">{words.Like}</span>
            </button>
          )
        ) : (
          <button
            type="button"
            disabled={!ready}
            aria-expanded={open === "react"}
            aria-busy={reacting.busy}
            onClick={() => toggle("react")}
          >
            <SmilePlus />
            <span className="word">React</span>
          </button>
        )}
        {mine && (
          <button
            type="button"
            disabled={!ready}
            aria-label={`Take back your ${words.reaction}`}
            onClick={() => react(null)}
          >
            <Undo2 />
            <span className="word">Take back </span>
            <ReactionEmoji {...mine} />
          </button>
        )}
        {(own || note.url) && (
          <More>
            <Original note={note} />
            {note.url && (
              <ActionButton
                action={async () => {
                  await navigator.clipboard.writeText(note.url);
                  setSaid({ text: "The address is copied." });
                }}
              >
                <Copy />
                Copy the address
              </ActionButton>
            )}
            {own && (
              <ConfirmButton
                label="Delete"
                icon={<Trash2 />}
                destroys
                question={`Delete this ${words.note} of ${account.address}?`}
                action={writes.remove}
                done={writes.reportRemoved}
              >
                <p>
                  It is deleted for good, with its reactions. Depending on the
                  server, replies to it and quotes of it by others may be
                  deleted with it. Copies on other servers may stay.
                </p>
              </ConfirmButton>
            )}
          </More>
        )}
      </div>
      <div className="note-result">
        {reacting.error && <Problem text={reacting.error} />}
        {said && (
          <span role="status">
            {said.text}
            {said.href && (
              <>
                {" "}
                <Link href={said.href}>Show it</Link>
              </>
            )}
            {said.warning && (
              <>
                {" "}
                <strong className="problem">{said.warning}</strong>
              </>
            )}
          </span>
        )}
        {open === "react" && (
          <EmojiPicker
            account={account}
            accepts={accepts}
            pick={(text, url) => react([text, url])}
          />
        )}
        {(open === "reply" || open === "quote") && (
          <ComposeHere
            key={open}
            noteId={note.id}
            quote={open === "quote"}
            close={() => setOpen(null)}
            posted={({ account, id, warning }) => {
              if (open === "reply") writes.reportReply();
              setOpen(null);
              setSaid({
                text: `Posted as ${account}.`,
                href: pages.note(id),
                warning,
              });
            }}
            scheduled={({ account }) => {
              setOpen(null);
              setSaid({
                text: `Scheduled as ${account}.`,
                href: pages.scheduled,
              });
            }}
          />
        )}
      </div>
    </>
  );
}

/** What is seldom needed. It opens without the script, too. */
function More({ children }: { children: ReactNode }) {
  const menu = useRef<HTMLDetailsElement>(null);
  const [open, setOpen] = useState(false);
  useEffect(() => {
    if (!open) return;
    const close = (event: Event) => {
      const { current } = menu;
      if (current === null) return;
      const isEscape = event instanceof KeyboardEvent && event.key === "Escape";
      const isOutside =
        event.type === "click" && !current.contains(event.target as Node);
      // The question of a button in it has the first claim to the key.
      if (isOutside || (isEscape && !current.querySelector("dialog"))) {
        current.open = false;
      }
    };
    document.addEventListener("click", close);
    document.addEventListener("keydown", close);
    return () => {
      document.removeEventListener("click", close);
      document.removeEventListener("keydown", close);
    };
  }, [open]);
  return (
    <details
      ref={menu}
      className="more-menu"
      onToggle={(event) => setOpen(event.currentTarget.open)}
    >
      <summary>
        <Ellipsis />
        <span className="visually-hidden">More</span>
      </summary>
      <div className="more-items">{children}</div>
    </details>
  );
}
