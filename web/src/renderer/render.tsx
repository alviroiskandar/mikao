import { renderToString } from "react-dom/server";

import { App } from "../App";
import type { View } from "../pagedata.gen";
import { type Head, headOf } from "../pages";

/** The renderer's answer; internal/web/renderer.go reads it. */
export interface Rendered {
  html: string;
  /** Plain text, which Go escapes. */
  head: Head;
}

export function render(view: View): Rendered {
  return {
    html: renderToString(<App view={view} />),
    head: headOf(view.page),
  };
}
