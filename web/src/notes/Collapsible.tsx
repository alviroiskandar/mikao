import { type ReactNode, useMemo, useState } from "react";

import { Mfm } from "./Mfm";

interface Props {
  text: string;
  emojis: Record<string, string>;
  host: string;
  /** How much of the text shows before one asks for more. */
  length: number;
  /** Shows all of it from the start. */
  open: boolean;
}

/**
 * A text whose start shows if it is long. Only what shows is parsed and
 * rendered, which also limits what a page full of long notes costs.
 */
export function Collapsible({ text, length, open, ...rest }: Props) {
  const start = useMemo(() => cut(text, length), [text, length]);
  const long = start.length < text.length || height(start) > maxHeight;
  if (!long) return <Mfm text={text} {...rest} />;
  return (
    <Foldable open={open}>
      {(expanded) => <Mfm text={expanded ? text : start} {...rest} />}
    </Foldable>
  );
}

interface FoldableProps {
  open: boolean;
  /** Renders all of something, or only its start. */
  children: (expanded: boolean) => ReactNode;
}

/** Shows the start of something, and all of it on request. */
export function Foldable({ open, children }: FoldableProps) {
  const [expanded, setExpanded] = useState(open);
  return (
    <>
      <div className={expanded ? undefined : "collapsed"}>
        {children(expanded)}
      </div>
      <button
        type="button"
        aria-expanded={expanded}
        onClick={() => setExpanded(!expanded)}
      >
        {expanded ? "Show less" : "Show more"}
      </button>
    </>
  );
}

/** How much there is of a text without effects. */
export interface Extent {
  lines: number;
  characters: number;
}

/** Guesses whether a text needs more room than it has at first. */
export const isLong = ({ lines, characters }: Extent) =>
  lines + characters / 80 > maxHeight;

const maxLines = 40;
/** In lines; .collapsed in notes.css has room for as many. */
const maxHeight = 16;

/** Cuts a text at a line or a word, and never inside a character. */
function cut(text: string, length: number): string {
  let start = text;
  if (text.length > length) {
    start = text.slice(0, length);
    const space = Math.max(start.lastIndexOf("\n"), start.lastIndexOf(" "));
    // Half a surrogate pair would differ between server and browser.
    start =
      space > length / 2
        ? start.slice(0, space)
        : start.replace(/[\ud800-\udbff]$/, "");
  }
  const lines = start.split("\n", maxLines + 1);
  return lines.length > maxLines ? lines.slice(0, maxLines).join("\n") : start;
}

/** Guesses a text's height; the browser alone could measure it. */
function height(text: string): number {
  const lines = text
    .split("\n")
    .reduce((sum, line) => sum + 1 + Math.floor(line.length / 80), 0);
  const zoom = /\$\[x4/.test(text) ? 6 : /\$\[(x3|scale)/.test(text) ? 4 : 1;
  const nested = /\$\[x[234][^\]]*\$\[x[234]/.test(text) ? 3 : 1;
  return lines * zoom * nested;
}
