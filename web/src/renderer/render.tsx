import { renderToString } from "react-dom/server";

import { App } from "../App";
import * as columns from "../advanced/Columns";
import { provideColumns } from "../advanced/ColumnsPage";
import { provideLatex } from "../notes/Formula";
import * as latex from "../notes/latex";
import type { View } from "../pagedata.gen";
import { type Head, headOf } from "../pages";

provideLatex(latex);
provideColumns(columns);

/** The renderer's answer; internal/web/renderer.go reads it. */
export interface Rendered {
  html: string;
  /** Plain text, which Go escapes. */
  head: Head;
}

export function render(view: View): Rendered {
  return {
    html: renderToString(<App view={view} />),
    head: headOf(view),
  };
}
