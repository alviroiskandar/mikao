import { Bookmark, Save, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";

import { ApiError, send } from "../api";
import { ActionButton, ConfirmButton, Problem } from "../Form";
import type { AccountSet, AccountSets } from "../pagedata.gen";
import { type CrossPosting, mostTargets } from "./useCrossPost";

/** The choices that the reader has saved. They are loaded when it shows. */
export function Sets({ cross }: { cross: CrossPosting }) {
  const [sets, setSets] = useState<AccountSet[] | null>(null);
  const [name, setName] = useState("");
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

  const targets = cross.cross.targets.map(({ id }) => id);
  const same = sets?.find(
    (set) => set.name.toLowerCase() === name.trim().toLowerCase(),
  );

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
  async function save() {
    if (name.trim() === "") return;
    const body = { name: name.trim(), connections: targets };
    if (same) await send("PUT", `/me/account-sets/${same.id}`, body);
    else await send("POST", "/me/account-sets", body);
    setName("");
    setApplied(null);
    await load();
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
      {targets.length > 1 && (
        <div className="actions">
          <label className="field">
            <span>Save this choice as</span>
            <input
              type="text"
              value={name}
              maxLength={50}
              autoComplete="off"
              onChange={(event) => setName(event.target.value)}
              onKeyDown={(event) => {
                // It would send the draft.
                if (event.key === "Enter") event.preventDefault();
              }}
            />
          </label>
          <ActionButton action={save}>
            <Save />
            {same ? "Replace" : "Save"}
          </ActionButton>
        </div>
      )}
    </div>
  );
}
