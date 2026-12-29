import {
  type MfmFn,
  type MfmNode,
  type MfmSimpleNode,
  parse,
  parseSimple,
  toString as sourceOf,
} from "mfm-js";
import { createElement, Fragment, memo, type ReactNode, useMemo } from "react";

import { Link } from "../Link";
import { type AccountPages, acct, useAccountPages } from "./account";
import { useBrowserStyle } from "./browser";
import { CustomEmoji } from "./Emoji";
import { External } from "./External";
import { type Effect, effects } from "./effects";
import { Formula } from "./Formula";
import { Mention, maxPills } from "./Mention";
import "./mfm.css";
import { Time } from "../Time";
import { describeUrl, webUrl } from "./url";

// Rendering blocks the renderer for everybody, so a text can only cost so
// much. The limits count instead of measuring time, since the server and
// the browser have to agree.

/** How deep markup can nest, which is also what mfm-js does by itself. */
const maxDepth = 20;
/** Each level of a quote parses its text again, which is slow. */
const maxQuotes = 5;
const deepQuote = new RegExp(`^(?:>[ \\u3000\\t]?){${maxQuotes + 1}}`, "m");

/** Misskey's own limit; a longer text shows without its markup. */
const maxLength = 8192;
/** Of a text without markup other than emoji, such as a name. */
const maxPlainLength = 512;
/** Further elements show as their source. */
const maxElements = 1000;
/** Further effects show only their content. */
const maxEffects = 200;
/** Further custom emoji show their name. Each can have a long URL. */
const maxImages = 80;
const maxPlainImages = 5;
/** Further formulas show as their source. */
export const maxFormulas = 100;
/** What nested scales may multiply to. */
const maxScale = 25;

interface Props {
  text: string;
  /** The URLs of custom emoji by name. */
  emojis: Record<string, string>;
}

interface MfmProps extends Props {
  /** Of the author, whose mentions without a host mean this one. */
  host: string;
}

/** A text in Misskey's markup. */
export const Mfm = memo(function Mfm({ text, emojis, host }: MfmProps) {
  const pages = useAccountPages();
  const nodes = useMemo(() => tryParse(parseMarkup, text, maxLength), [text]);
  // A div, as the markup has blocks such as quotes.
  return (
    <div className="mfm" dir="auto" lang="">
      {new Renderer(emojis, host, pages).render(nodes, outside)}
    </div>
  );
});

/** A name or another short text, in which only emoji are markup. */
export const PlainMfm = memo(function PlainMfm({ text, emojis }: Props) {
  const nodes = useMemo(
    () => tryParse(parseSimple, text, maxPlainLength),
    [text],
  );
  let images = maxPlainImages;
  return (
    <bdi className="mfm-plain" lang="">
      {join(
        nodes.map((node) =>
          node.type === "emojiCode" && --images >= 0
            ? emoji(node.props.name, emojis)
            : sourceOf(node.children ?? [node]).replace(/\s+/g, " "),
        ),
      )}
    </bdi>
  );
});

const parseMarkup = (text: string) =>
  parse(text, { nestLimit: deepQuote.test(text) ? maxQuotes : maxDepth });

function tryParse<N extends MfmNode | MfmSimpleNode>(
  parser: (text: string) => N[],
  text: string,
  limit: number,
): (N | MfmSimpleNode)[] {
  try {
    if (text.length <= limit) return parser(text);
  } catch {
    // It is shown as it is.
  }
  return [{ type: "text", props: { text } }];
}

export const emoji = (name: string, urls: Record<string, string>) => (
  <CustomEmoji
    name={name}
    url={Object.hasOwn(urls, name) ? urls[name] : undefined}
  />
);

/** Makes one node of many without keys, which a fixed text needs not. */
export function join(parts: ReactNode[]): ReactNode {
  const merged: ReactNode[] = [];
  for (const part of parts) {
    const last = merged.at(-1);
    if (typeof part === "string" && typeof last === "string") {
      merged[merged.length - 1] = last + part;
    } else {
      merged.push(part);
    }
  }
  return createElement(Fragment, null, ...merged);
}

/** What surrounds a node. */
interface Surroundings {
  inLink: boolean;
  /** An effect moves it, or hides or covers parts of it. */
  moved: boolean;
  /** How often x2, x3 or x4 enlarges it. */
  zooms: number;
  /** The product of all scales. */
  scale: number;
}

const outside: Surroundings = {
  inLink: false,
  moved: false,
  zooms: 0,
  scale: 1,
};

/** Turns the nodes of one text into elements, within its limits. */
class Renderer {
  private elements = maxElements;
  private effects = maxEffects;
  private images = maxImages;
  private pills = maxPills;
  private formulas = maxFormulas;

  constructor(
    private emojis: Record<string, string>,
    private host: string,
    private pages: AccountPages,
  ) {}

  render(nodes: MfmNode[], around: Surroundings): ReactNode {
    const parts: ReactNode[] = [];
    for (const [index, node] of nodes.entries()) {
      if (node.type !== "text" && --this.elements < 0) {
        parts.push(sourceOf(nodes.slice(index)));
        break;
      }
      parts.push(this.node(node, around));
    }
    return join(parts);
  }

  private node(node: MfmNode, around: Surroundings): ReactNode {
    const children = () => this.render(node.children ?? [], around);
    switch (node.type) {
      case "text":
        return node.props.text.replace(/\r\n?/g, "\n");
      case "plain":
        return children();
      case "unicodeEmoji":
        return node.props.emoji;
      case "emojiCode":
        if (--this.images < 0) return sourceOf(node);
        return emoji(node.props.name, this.emojis);
      case "bold":
        return <b>{children()}</b>;
      case "italic":
        return <i>{children()}</i>;
      case "strike":
        return <s>{children()}</s>;
      case "small":
        return <small>{children()}</small>;
      case "center":
        return <div className="mfm-center">{children()}</div>;
      case "quote":
        return <blockquote>{children()}</blockquote>;
      case "inlineCode":
        return <code dir="ltr">{node.props.code}</code>;
      case "blockCode":
        return (
          <pre dir="ltr">
            <code>{node.props.code}</code>
          </pre>
        );
      case "mathInline":
        return this.formula(node.props.formula, false, around);
      case "mathBlock":
        return this.formula(node.props.formula, true, around);
      case "search":
        return search(node.props.query);
      case "mention":
        return this.mention(node.props.username, node.props.host, around);
      case "hashtag": {
        const { hashtag } = node.props;
        const url = around.inLink ? null : this.pages.tag(hashtag);
        if (url === null) return `#${hashtag}`;
        return (
          <External url={url} title={url.href}>
            #{hashtag}
          </External>
        );
      }
      case "url":
      case "link":
        return this.link(node, around);
      case "fn":
        return this.fn(node, around);
      default:
        return sourceOf(node);
    }
  }

  /** What is no formula shows as its source, as all are in Misskey. */
  private formula(source: string, block: boolean, around: Surroundings) {
    const code = <code dir="ltr">{source}</code>;
    const plain = block ? <pre dir="ltr">{code}</pre> : code;
    // The label of a link shows nothing that could pass for its host.
    if (around.inLink || --this.formulas < 0) return plain;
    return (
      <Formula source={source} block={block}>
        {plain}
      </Formula>
    );
  }

  private mention(name: string, host: string | null, around: Surroundings) {
    const user = [name, host ?? this.host] as const;
    const text = `@${acct(...user)}`;
    if (around.inLink) return text;
    // What moves has no part that moves apart, and a page has its limits.
    if (around.moved || --this.pills < 0) {
      return <Link href={this.pages.user(...user)}>{text}</Link>;
    }
    return <Mention username={user[0]} host={user[1]} />;
  }

  private link(
    node: Extract<MfmNode, { type: "url" | "link" }>,
    around: Surroundings,
  ): ReactNode {
    const url = around.inLink ? null : webUrl(node.props.url);
    if (node.type === "url") {
      if (url === null) return node.props.url;
      if (around.moved) return describeUrl(url);
      return (
        <External url={url} title={url.href}>
          <bdi>{describeUrl(url)}</bdi>
        </External>
      );
    }
    const label = this.render(node.children, { ...around, inLink: true });
    if (url === null) return label;
    // Moved, the host could be out of sight while the label is not.
    if (around.moved) {
      return (
        <>
          {label} ({describeUrl(url)})
        </>
      );
    }
    // The host always shows. Whether a label pretends to be another
    // address is not for a program to decide.
    return (
      <External url={url} title={url.href}>
        <bdi>{label}</bdi> <bdi className="mfm-host">({url.host})</bdi>
      </External>
    );
  }

  private fn(node: MfmFn, around: Surroundings): ReactNode {
    const { name, args } = node.props;
    const children = (inside = around) => this.render(node.children, inside);

    switch (name) {
      case "x2":
      case "x3":
      case "x4": {
        // As in Misskey, the second has half the effect, further none.
        const { zooms } = around;
        const inside = children({ ...around, zooms: zooms + 1 });
        if (zooms > 1) return inside;
        const half = zooms === 1 ? "-half" : "";
        return <span className={`mfm-${name}${half}`}>{inside}</span>;
      }
      case "ruby":
        return this.ruby(node, around);
      case "unixtime": {
        const [child] = node.children;
        const text = child?.type === "text" ? child.props.text : "";
        const seconds = Number.parseInt(text, 10);
        return (
          <span className="mfm-time">
            <Time value={seconds * 1000} exact />
          </span>
        );
      }
      case "clickable":
        // It does something only on pages made in Misskey.
        return children();
    }

    const effect = effects.get(name)?.(args);
    if (effect === undefined) {
      return (
        <>
          $[{name} {children()}]
        </>
      );
    }
    // Nor may a label move away from the host of its link.
    if (around.inLink && !effect.inPlace) return children();
    const scale = around.scale * (effect.scale ?? 1);
    if (scale > maxScale || --this.effects < 0) return children();
    return (
      <Styled effect={effect}>
        {children({
          ...around,
          moved: around.moved || !effect.inPlace,
          scale: Math.max(scale, 1),
        })}
      </Styled>
    );
  }

  /** The last word, or the last of several nodes, goes above the rest. */
  private ruby(node: MfmFn, around: Surroundings): ReactNode {
    const last = node.children.at(-1);
    const text = last?.type === "text" ? last.props.text : "";
    let base: ReactNode;
    let above: string;
    if (node.children.length === 1) {
      const [first = "", second = ""] = text.split(" ");
      base = first || this.render(node.children, around);
      above = second;
    } else {
      base = this.render(node.children.slice(0, -1), around);
      above = text.trim();
    }
    return (
      <ruby>
        {base}
        <rp>(</rp>
        <rt>{above}</rt>
        <rp>)</rp>
      </ruby>
    );
  }
}

function Styled({ effect, children }: { effect: Effect; children: ReactNode }) {
  const style = useBrowserStyle(effect.style);
  return (
    <span
      className={`mfm-fn ${effect.className}`}
      style={style}
      // The keyboard has to reach what the pointer uncovers.
      tabIndex={effect.className === "mfm-blur" ? 0 : undefined}
    >
      {children}
    </span>
  );
}

function search(query: string): ReactNode {
  const url = new URL("https://www.google.com/search");
  url.searchParams.set("q", query);
  return (
    <div className="mfm-search">
      {query} <External url={url}>Search on Google</External>
    </div>
  );
}
