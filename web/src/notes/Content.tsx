import { memo, type ReactNode, useMemo } from "react";

import { Link } from "../Link";
import type { ContentNode } from "../pagedata.gen";
import { type AccountPages, acct, useAccountPages } from "./account";
import { Collapsible, type Extent, Foldable, isLong } from "./Collapsible";
import { External } from "./External";
import { Formula } from "./Formula";
import { Mention, maxPills } from "./Mention";
import { emoji, join, maxFormulas } from "./Mfm";
import { describeUrl, webUrl } from "./url";
import "./content.css";

/** Further custom emoji of a text show their name. */
const maxImages = 80;

interface Props {
  nodes: ContentNode[];
  /** The URLs of custom emoji by name. */
  emojis: Record<string, string>;
}

/**
 * A text that was HTML. Go has read it into nodes of known kinds, whose size
 * and nesting it limits; internal/richtext. The elements are all made here.
 */
export const Content = memo(function Content({ nodes, emojis }: Props) {
  const pages = useAccountPages();
  return (
    <div className="mfm content" dir="auto" lang="">
      {new Renderer(emojis, pages).render(nodes)}
    </div>
  );
});

// A custom emoji does not touch letters, digits or other colons.
const emojiCode = /(?<![\p{L}\p{N}:]):([A-Za-z0-9_]{2,}):(?![\p{L}\p{N}:])/gu;

const closing: Record<string, string> = { "\\(": "\\)", "\\[": "\\]" };

/**
 * Splits a text at its formulas, which are between \( and \) or \[ and \] and
 * can have line breaks. Every other part is one, with its marks. An expression
 * would search a text to its end for each mark that nothing closes.
 */
export function splitAtFormulas(text: string): string[] {
  const parts: string[] = [];
  const unclosed = new Set<string>();
  const marks = /\\[([]/g;
  let start = 0;
  for (let mark = marks.exec(text); mark !== null; mark = marks.exec(text)) {
    const end = closing[mark[0]] as string;
    if (unclosed.has(end)) continue;
    // There is something between them.
    const at = text.indexOf(end, mark.index + 3);
    if (at < 0) {
      unclosed.add(end);
      continue;
    }
    parts.push(text.slice(start, mark.index), text.slice(mark.index, at + 2));
    start = at + 2;
    marks.lastIndex = start;
  }
  return [...parts, text.slice(start)];
}

class Renderer {
  private images = maxImages;
  private pills = maxPills;
  private formulas = maxFormulas;

  constructor(
    private emojis: Record<string, string>,
    private pages: AccountPages,
  ) {}

  render(nodes: ContentNode[]): ReactNode {
    return join(withWholeTexts(nodes).map((node) => this.node(node)));
  }

  private node(node: ContentNode): ReactNode {
    const { text = "" } = node;
    const children = () => this.render(node.in ?? []);
    switch (node.kind) {
      case "text":
        return this.formulasIn(text);
      case "break":
        return "\n";
      case "paragraph":
        return <p dir="auto">{children()}</p>;
      case "quote":
        return <blockquote>{children()}</blockquote>;
      case "list":
        return <ul>{children()}</ul>;
      case "orderedList":
        return <ol>{children()}</ol>;
      case "item":
        return <li>{children()}</li>;
      case "pre":
        return (
          <pre dir="ltr">
            <code>{text}</code>
          </pre>
        );
      case "code":
        return <code dir="ltr">{text}</code>;
      case "bold":
        return <b>{children()}</b>;
      case "italic":
        return <i>{children()}</i>;
      case "underline":
        return <u>{children()}</u>;
      case "strike":
        return <s>{children()}</s>;
      case "ruby":
        return (
          <ruby>
            {children()}
            <rp>(</rp>
            <rt>{text}</rt>
            <rp>)</rp>
          </ruby>
        );
      case "mention": {
        const { id, username = "", host = "" } = node;
        if (--this.pills >= 0) {
          return <Mention id={id} username={username} host={host} />;
        }
        return (
          <Link href={this.pages.user(username, host)}>
            @{acct(username, host)}
          </Link>
        );
      }
      case "tag":
        return this.tag(text);
      case "link":
        return this.link(node.url ?? "", text);
      case "cut":
        return (
          <p className="muted">
            The text goes on, but is too long to be shown here.
          </p>
        );
      default:
        return null;
    }
  }

  private formulasIn(text: string): ReactNode {
    if (!text.includes("\\")) return this.text(text);
    // Every other part is a formula.
    const parts = splitAtFormulas(text).map((part, index) => {
      if (index % 2 === 0) return this.text(part);
      if (--this.formulas < 0) return part;
      return this.formula(part);
    });
    return join(parts);
  }

  private formula(part: string) {
    return (
      <Formula source={part.slice(2, -2)} block={part[1] === "["}>
        {part}
      </Formula>
    );
  }

  private text(text: string): ReactNode {
    if (!text.includes(":")) return text;
    // Every other part is a name.
    const parts = text.split(emojiCode).map((part, index) => {
      if (index % 2 === 0) return part;
      const known = Object.hasOwn(this.emojis, part);
      return known && --this.images >= 0
        ? emoji(part, this.emojis)
        : `:${part}:`;
    });
    return join(parts);
  }

  private tag(tag: string): ReactNode {
    const url = this.pages.tag(tag);
    if (url === null) return `#${tag}`;
    return (
      <External url={url} title={url.href}>
        #{tag}
      </External>
    );
  }

  /** Always shows where it leads, whatever the label says. */
  private link(address: string, label: string): ReactNode {
    const url = webUrl(address);
    if (url === null) return label || address;
    return (
      <External url={url} title={url.href}>
        {label === "" ? (
          <bdi>{describeUrl(url)}</bdi>
        ) : (
          <>
            <bdi>{this.text(label)}</bdi>{" "}
            <bdi className="mfm-host">({url.host})</bdi>
          </>
        )}
      </External>
    );
  }
}

/** Joins texts with the line breaks between them. */
function withWholeTexts(nodes: ContentNode[]): ContentNode[] {
  const whole: ContentNode[] = [];
  for (const node of nodes) {
    const text = node.kind === "break" ? "\n" : node.text;
    const last = whole.at(-1);
    if (last?.kind === "text" && ["text", "break"].includes(node.kind)) {
      whole[whole.length - 1] = { ...last, text: `${last.text}${text}` };
    } else {
      whole.push(node);
    }
  }
  return whole;
}

interface TextProps {
  text: string;
  /** The text as a tree. Without one, it is in Misskey's markup. */
  content?: ContentNode[] | null | undefined;
  emojis: Record<string, string>;
  /** Of the author, for mentions in Misskey's markup. */
  host: string;
  /** How much of the text shows before one asks for more. */
  length: number;
  /** Shows all of it from the start. */
  open: boolean;
}

/** A text of a note or a profile, whose start shows if it is long. */
export function Text({ content, ...props }: TextProps) {
  if (!content) return <Collapsible {...props} />;
  return <CollapsibleContent nodes={content} {...props} />;
}

/** Makes the nodes of a text without any markup. */
export const plainContent = (text: string): ContentNode[] => [
  { kind: "paragraph", in: [{ kind: "text", text }] },
];

function CollapsibleContent({
  nodes,
  emojis,
  length,
  open,
}: Props & Pick<TextProps, "length" | "open">) {
  const { start, extent, isCut } = useMemo(
    () => cut(nodes, length),
    [nodes, length],
  );
  if (!isCut && !isLong(extent))
    return <Content nodes={nodes} emojis={emojis} />;
  return (
    <Foldable open={open}>
      {(expanded) => (
        <Content nodes={expanded ? nodes : start} emojis={emojis} />
      )}
    </Foldable>
  );
}

/** How many nodes and lines show at most before one asks for more. */
const maxNodes = 300;
const maxLines = 40;

/** Returns the start of a text, and how much of it there is. */
function cut(nodes: ContentNode[], length: number) {
  const extent: Extent = { lines: 0, characters: 0 };
  let count = 0;
  let isCut = false;
  const isFull = () =>
    extent.characters >= length ||
    extent.lines >= maxLines ||
    count >= maxNodes;

  const startOf = (list: ContentNode[]): ContentNode[] => {
    const start: ContentNode[] = [];
    for (const node of list) {
      if (isFull()) {
        isCut = true;
        break;
      }
      count++;
      if (["paragraph", "break", "pre", "item"].includes(node.kind)) {
        extent.lines++;
      }
      const { text } = node;
      let shown = text;
      if (text !== undefined && ["text", "pre"].includes(node.kind)) {
        const room = Math.min(length - extent.characters, text.length);
        if (room < text.length) {
          isCut = true;
          // Half a surrogate pair would differ between server and browser.
          shown = text.slice(0, room).replace(/[\ud800-\udbff]$/, "");
        }
      }
      extent.characters += (shown ?? node.username ?? node.url ?? "").length;
      if (node.kind === "pre") {
        const lines = (shown ?? "").split("\n");
        const room = maxLines - extent.lines;
        if (lines.length > room + 1) {
          isCut = true;
          shown = lines.slice(0, room + 1).join("\n");
        }
        extent.lines += Math.min(lines.length - 1, room);
      }
      start.push({
        ...node,
        ...(shown !== undefined && { text: shown }),
        ...(node.in && { in: startOf(node.in) }),
      });
    }
    return start;
  };
  const start = startOf(nodes);
  return { start, extent, isCut };
}
