import { Bookmark, Save, Trash2 } from "lucide-react";
import { useEffect, useRef, useState } from "react";

import { ApiError, send } from "../api";
import { ConfirmButton, Problem, useAction } from "../Form";
import type { AccountSet, AccountSets } from "../pagedata.gen";
import { type CrossPosting, mostTargets } from "./useCrossPost";

/** The choices that the reader has saved, which are loaded once. */
export function useSets() {
  const [sets, setSets] = useState<AccountSet[] | null>(null);
  const [error, setError] = useState("");
  /** The set that was applied last, as long as something is to be said of it. */
  const [applied, setApplied] = useState<AccountSet | null>(null);

  async function load() {
    try {
      setSets((await send<AccountSets>("GET", "/me/account-sets")).items);
      setError("");
    } catch (caught) {
      if (!(caught instanceof ApiError)) throw caught;
      setError(caught.message);
    }
  }
  // biome-ignore lint/correctness/useExhaustiveDependencies: once
  useEffect(() => {
    void load();
  }, []);

  return { sets, error, load, applied, setApplied };
}

interface Props {
  cross: CrossPosting;
  saved: ReturnType<typeof useSets>;
}

/** Offers the choices that the reader has saved. */
export function Sets({ cross, saved }: Props) {
  const { sets, error, load, applied, setApplied } = saved;

  function apply(set: AccountSet) {
    cross.choose(
      set.accounts
        .map(({ connection }) => connection)
        .filter((id) => id !== cross.account.id)
        // The account of the page posts in any case.
        .slice(0, mostTargets - 1),
    );
    setApplied(set);
  }
  const includesPage = applied?.accounts.some(
    ({ connection }) => connection === cross.account.id,
  );

  return (
    <div className="crosspost-sets">
      {error && <Problem text={error} />}
      {sets && sets.length > 0 && (
        <ul aria-label="Saved choices">
          {sets.map((set) => (
            <li key={set.id}>
              <button type="button" onClick={() => apply(set)}>
                <Bookmark />
                {set.name} ({set.accounts.length})
              </button>
              <ConfirmButton
                label="Delete"
                title={`Delete the choice ${set.name}`}
                icon={<Trash2 />}
                destroys
                question={`Delete the choice "${set.name}"?`}
                action={async () => {
                  await send("DELETE", `/me/account-sets/${set.id}`);
                  setApplied(null);
                  await load();
                }}
              >
                <p>The accounts stay connected.</p>
              </ConfirmButton>
            </li>
          ))}
        </ul>
      )}
      <div role="status">
        {applied && applied.missing > 0 && (
          <p className="notice warning">
            {applied.missing === 1
              ? "One account was removed"
              : `${applied.missing} accounts were removed`}{" "}
            since you saved "{applied.name}". Only the others post.
          </p>
        )}
        {applied && !includesPage && (
          <p className="notice">
            "{applied.name}" does not have {cross.account.address}. It posts all
            the same, as you write on its page.
          </p>
        )}
      </div>
    </div>
  );
}

/** Saves the accounts that are chosen, once somebody wants that. */
export function SaveChoice({ cross, saved }: Props) {
  const { sets, load, setApplied } = saved;
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const button = useRef<HTMLButtonElement>(null);
  const wasOpen = useRef(false);
  useEffect(() => {
    if (wasOpen.current && !open) button.current?.focus();
    wasOpen.current = open;
  }, [open]);
  const same = sets?.find(
    (set) => set.name.toLowerCase() === name.trim().toLowerCase(),
  );

  const { run, busy, error } = useAction(async () => {
    if (name.trim() === "") return;
    const connections = cross.cross.targets.map(({ id }) => id);
    const body = { name: name.trim(), connections };
    if (same) await send("PUT", `/me/account-sets/${same.id}`, body);
    else await send("POST", "/me/account-sets", body);
    setName("");
    setApplied(null);
    setOpen(false);
    await load();
  });

  if (!open) {
    return (
      <button
        ref={button}
        type="button"
        className="text-button"
        onClick={() => setOpen(true)}
      >
        <Bookmark />
        Save this choice
      </button>
    );
  }
  return (
    <div>
      <div className="actions">
        <label className="field">
          <span>Save this choice as</span>
          <input
            type="text"
            // biome-ignore lint/a11y/noAutofocus: the reader has just asked for it
            autoFocus
            value={name}
            maxLength={50}
            autoComplete="off"
            onChange={(event) => setName(event.target.value)}
            onKeyDown={(event) => {
              if (event.key !== "Enter" || event.nativeEvent.isComposing) {
                return;
              }
              // It would send the draft.
              event.preventDefault();
              void run();
            }}
          />
        </label>
        <button type="button" disabled={busy} onClick={() => void run()}>
          <Save />
          {same ? "Replace" : "Save"}
        </button>
        <button type="button" onClick={() => setOpen(false)}>
          Cancel
        </button>
      </div>
      {error && <Problem text={error} />}
    </div>
  );
}
