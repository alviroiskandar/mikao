import { Plus } from "lucide-react";
import { useRef, useState } from "react";

import { hueOf, useAccounts } from "../accounts";
import { Problem, useReady } from "../Form";
import { Popover } from "../frame/Popover";
import { Link } from "../Link";
import type { ColumnKind, ColumnLayout } from "../pagedata.gen";
import { titleOfColumn } from "./ColumnFrame";
import {
  add,
  type Change,
  columnsOf,
  kindsFor,
  limits,
  newId,
  userNamed,
} from "./layout";

interface Props {
  layout: ColumnLayout;
  /** The column to add it beside, or none for the end. */
  after: string | undefined;
  add: (change: Change, id: string) => void;
  /** Is told when the form is gone. */
  closed: () => void;
}

/** Asks for the account and the kind of a new column. */
export function AddColumn({ layout, after, add: added, closed }: Props) {
  const { all } = useAccounts();
  const ready = useReady();
  const form = useRef<HTMLFormElement>(null);
  const [chosen, setChosen] = useState<string | null>(null);
  const [kind, setKind] = useState<ColumnKind>("home");
  const [problem, setProblem] = useState("");
  const account = all.find(({ id }) => id === chosen) ?? all[0];

  function submit() {
    if (account === undefined) return;
    const kinds = kindsFor(account);
    let user = "";
    if (kind === "user") {
      const text = new FormData(form.current ?? undefined).get("user");
      const host = account.address.slice(account.address.lastIndexOf("@") + 1);
      const name = userNamed(String(text), host);
      if (name === null) {
        setProblem("Write a user as name, or as name@host.");
        return;
      }
      user = name;
    }
    setProblem("");
    form.current?.closest<HTMLElement>("[popover]")?.hidePopover?.();
    const id = newId(layout);
    added(
      add(
        {
          id,
          connection: account.id,
          kind: kinds.includes(kind) ? kind : "home",
          user,
        },
        after,
      ),
      id,
    );
  }
  return (
    <Popover
      id="add-column"
      className={`sheet ${account ? hueOf(account, all) : ""}`}
      aria-label="Add a column"
      onToggle={({ newState }) => {
        if (newState === "closed") closed();
      }}
    >
      <strong className="sheet-title">Add a column</strong>
      {columnsOf(layout).length >= limits.columns ? (
        <p>There is no room for more columns.</p>
      ) : account === undefined ? (
        <p>
          You have no accounts here yet.{" "}
          <Link href="/settings/connections">Connect your first account</Link>
        </p>
      ) : (
        <form
          ref={form}
          method="post"
          onSubmit={(event) => {
            event.preventDefault();
            submit();
          }}
        >
          <label className="field">
            <span>Account</span>
            <select
              value={account.id}
              autoComplete="off"
              onChange={(event) => setChosen(event.target.value)}
            >
              {all.map(({ id, address }) => (
                <option key={id} value={id}>
                  {address}
                </option>
              ))}
            </select>
          </label>
          <label className="field">
            <span>Shows</span>
            <select
              value={kindsFor(account).includes(kind) ? kind : "home"}
              autoComplete="off"
              onChange={(event) => setKind(event.target.value as ColumnKind)}
            >
              {kindsFor(account).map((kind) => (
                <option key={kind} value={kind}>
                  {kind === "user"
                    ? "A user"
                    : titleOfColumn({ kind, user: "" }, account)}
                </option>
              ))}
            </select>
          </label>
          {kind === "user" && (
            <label className="field">
              <span>User</span>
              <input
                name="user"
                required
                autoComplete="off"
                autoCapitalize="none"
                spellCheck={false}
                placeholder="name@host"
              />
            </label>
          )}
          {problem && <Problem text={problem} />}
          <button type="submit" className="main-button" disabled={!ready}>
            <Plus />
            Add
          </button>
        </form>
      )}
    </Popover>
  );
}
