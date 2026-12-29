import { Columns2, RectangleVertical } from "lucide-react";
import type { ChangeEvent } from "react";

import { useNavigate } from "../Link";
import { forgetUnsent, mayLeave } from "../unsent";

// A cookie like the theme, as Go decides by it what "/" shows. It is for this
// browser, so that a phone can have another mode than a large screen.
function save(advanced: boolean) {
  const secure = location.protocol === "https:" ? "; Secure" : "";
  const value = advanced ? "advanced" : "simple";
  // biome-ignore lint/suspicious/noDocumentCookie: the Cookie Store API needs HTTPS
  document.cookie = `mode=${value}; Path=/; Max-Age=31536000; SameSite=Lax${secure}`;
}

/** Chooses between one account at a time and columns of several. */
export function ModePicker({ advanced }: { advanced: boolean }) {
  const { navigate } = useNavigate();
  const choose = (now: boolean) => (event: ChangeEvent<HTMLInputElement>) => {
    // Otherwise navigate would ask when it is saved already.
    if (!mayLeave()) return;
    forgetUnsent();
    save(now);
    event.target.closest<HTMLElement>("[popover]")?.hidePopover?.();
    navigate(now ? "/columns" : "/");
  };
  return (
    <fieldset className="theme">
      <legend>Mode</legend>
      <div className="segments">
        <label>
          <input
            type="radio"
            name="mode"
            autoComplete="off"
            checked={!advanced}
            onChange={choose(false)}
          />
          <RectangleVertical />
          Simple
        </label>
        <label>
          <input
            type="radio"
            name="mode"
            autoComplete="off"
            checked={advanced}
            onChange={choose(true)}
          />
          <Columns2 />
          Advanced
        </label>
      </div>
    </fieldset>
  );
}
