import "../src/frame/frame.css";
import { AccountPath } from "../src/notes/account";
import { Note } from "../src/notes/Note";
import type { Sample } from "./notes";

/** Every sample under its title. */
export function Samples({ samples }: { samples: Sample[] }) {
  return (
    <AccountPath value="/a/me@misskey.example">
      <div className="frame hue-0">
        <main>
          <h1>Notes</h1>
          {samples.map(({ title, note }) => (
            <section key={title} aria-label={title}>
              <h2>{title}</h2>
              <Note
                note={note}
                actions={() => <button type="button">Action</button>}
              />
            </section>
          ))}
        </main>
      </div>
    </AccountPath>
  );
}
