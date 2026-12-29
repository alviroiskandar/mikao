import { type LucideIcon, Monitor, Moon, Sun } from "lucide-react";
import { useState } from "react";

import type { Theme } from "../pagedata.gen";

const themes: [Theme, string, LucideIcon][] = [
  ["system", "System", Monitor],
  ["light", "Light", Sun],
  ["dark", "Dark", Moon],
];

// A cookie, since Go writes the theme into the document: a page would
// otherwise appear in the wrong colours until its script has run.
function save(theme: Theme) {
  document.documentElement.dataset.theme = theme;
  const secure = location.protocol === "https:" ? "; Secure" : "";
  // biome-ignore lint/suspicious/noDocumentCookie: the Cookie Store API needs HTTPS
  document.cookie = `theme=${theme}; Path=/; Max-Age=31536000; SameSite=Lax${secure}`;
}

export function ThemePicker({ initial }: { initial: Theme }) {
  const [theme, setTheme] = useState(initial);
  return (
    <fieldset className="theme">
      <legend>Theme</legend>
      <div className="segments">
        {themes.map(([value, label, Icon]) => (
          <label key={value}>
            <input
              type="radio"
              name="theme"
              value={value}
              autoComplete="off"
              checked={theme === value}
              onChange={() => {
                setTheme(value);
                save(value);
              }}
            />
            <Icon />
            {label}
          </label>
        ))}
      </div>
    </fieldset>
  );
}
