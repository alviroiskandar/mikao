import { Hash } from "lucide-react";
import { useEffect, useState } from "react";

import { ApiError, sendAs } from "../api";
import { useAccountPages } from "../notes/account";
import { External } from "../notes/External";
import type { Account, Hashtags } from "../pagedata.gen";

/** From where on frame.css has room for it. */
const wide = "(min-width: 1400px)";
/** How old the list may be, as long as mikao keeps it itself. */
const lifetime = 5 * 60_000;
/** How soon to ask again after a failure. */
const pause = 60_000;
/** How often to look whether that is so. */
const step = 30_000;

/** What servers said last, by the id of the account. */
const known = new Map<string, Hashtags["items"]>();
/** From when on to ask for it again. */
const due = new Map<string, number>();

/**
 * The hashtags that are popular on the account's server, beside the page of an
 * account. They are no part of the view, which would have to wait for them, and
 * nobody asks for them where they do not show. Give it the id of the account as
 * its key.
 */
export function PopularTags({ account }: { account: Account }) {
  const pages = useAccountPages();
  const { id, address } = account;
  const [tags, setTags] = useState(() => known.get(id));
  const [problem, setProblem] = useState("");

  useEffect(() => {
    // Not every environment knows the width.
    const width = window.matchMedia?.(wide);
    if (!width) return;
    let ended = false;
    async function look() {
      if (!width.matches || document.hidden) return;
      if (Date.now() < (due.get(id) ?? 0)) return;
      due.set(id, Date.now() + pause);
      try {
        const { items } = await sendAs<Hashtags>(
          { id, address },
          "GET",
          "/hashtags",
        );
        known.set(id, items);
        due.set(id, Date.now() + lifetime);
        if (ended) return;
        setTags(items);
        setProblem("");
      } catch (caught) {
        if (ended) return;
        setProblem(
          caught instanceof ApiError ? caught.message : "That did not work.",
        );
      }
    }
    const start = () => void look();
    start();
    const timer = setInterval(start, step);
    width.addEventListener("change", start);
    document.addEventListener("visibilitychange", start);
    return () => {
      ended = true;
      clearInterval(timer);
      width.removeEventListener("change", start);
      document.removeEventListener("visibilitychange", start);
    };
  }, [id, address]);

  return (
    <aside className="popular-tags" aria-labelledby="popular-tags">
      <h2 id="popular-tags">
        <Hash />
        Popular hashtags
      </h2>
      <p className="muted">on {pages.host}</p>
      {tags === undefined ? (
        <p className="muted">{problem || "Loading..."}</p>
      ) : tags.length === 0 ? (
        <p className="muted">None at the moment.</p>
      ) : (
        <ol>
          {tags.map(({ name, users }) => {
            const url = pages.tag(name);
            return (
              <li key={name}>
                {url === null ? (
                  `#${name}`
                ) : (
                  <External url={url} title={`#${name}`}>
                    #{name}
                  </External>
                )}
                {users > 0 && (
                  <small className="muted">
                    {users} {users === 1 ? "person" : "people"}
                  </small>
                )}
              </li>
            );
          })}
        </ol>
      )}
    </aside>
  );
}
