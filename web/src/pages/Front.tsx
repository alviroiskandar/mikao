import { AppWindow, LogIn, SquarePen, Terminal } from "lucide-react";

import { Link } from "../Link";
import "./front.css";

const examples = [
  ["hue-0", "alice@misskey.example"],
  ["hue-1", "alice_photos@pictures.example"],
  ["hue-2", "news@sharkey.example"],
  ["hue-3", "alice@mastodon.example"],
];

export function Front() {
  return (
    <div className="front">
      <div>
        <h1>Your Misskey and Mastodon accounts, side by side</h1>
        <p className="front-lead">
          mikao is a self-hosted web client for Misskey and Mastodon. Connect
          several accounts, on one server or many, and use them next to each
          other.
        </p>
        <p>
          <Link className="button main-button" href="/login">
            <LogIn />
            Log in
          </Link>
        </p>
        <ul className="front-points">
          <li className="with-sign">
            <AppWindow />
            <span>
              Every account has its own address, so each browser tab stays with
              the account it was opened for.
            </span>
          </li>
          <li className="with-sign">
            <SquarePen />
            <span>
              The composer always shows which account a note will be posted
              from.
            </span>
          </li>
          <li className="with-sign">
            <Terminal />
            <span>
              A command line tool does everything the web interface does.
            </span>
          </li>
        </ul>
      </div>
      {/* What it looks like: an account, a colour. */}
      <ul className="front-accounts" aria-hidden="true">
        {examples.map(([hue, address]) => (
          <li key={hue} className={hue}>
            <span className="front-letter">{address?.[0]?.toUpperCase()}</span>
            {address}
          </li>
        ))}
      </ul>
    </div>
  );
}
