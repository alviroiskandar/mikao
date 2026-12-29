import { createElement, type ReactNode } from "react";
import temml from "temml";

import { useBrowserStyle } from "./browser";

// Formulas are written by strangers. temml reads them into a tree, and only
// the elements, attributes and styles named here are made of it, so that
// nothing of the text is ever taken for HTML. As with other markup, the
// limits count, since the server and the browser have to agree.

/** A longer formula shows as its source. */
const maxLength = 2000;
/** How deep braces and the like may nest, for each level takes stack. */
const maxDepth = 40;
/** How deep the elements may nest. */
const maxTreeDepth = 100;
/** How many elements a formula may have. */
const maxElements = 3000;

const options = {
  throwOnError: true,
  // Neither links nor images, classes, ids or styles of the author's choice.
  trust: false,
  maxExpand: 200,
  // In em. What is wider can be scrolled.
  maxSize: [5, 5] as [number, number],
};

const elements = new Set(
  "math menclose mfrac mi mmultiscripts mn mo mover mpadded mphantom mprescripts mroot mrow ms mspace msqrt mstyle msub msubsup msup mtable mtd mtext mtr munder munderover none".split(
    " ",
  ),
);
const attributes = new Set(
  "accent accentunder columnspan depth display displaystyle fence form height largeop linethickness lspace mathbackground mathcolor mathsize mathvariant maxsize minsize movablelimits notation rowspan rspace scriptlevel separator stretchy symmetric voffset width".split(
    " ",
  ),
);
/** All that lines, colours and the gaps of matrices take. */
const styles = new Set(
  "border borderBottom borderLeft borderRight borderTop color padding paddingBottom paddingLeft paddingRight paddingTop textAlign".split(
    " ",
  ),
);

/** A node of temml's tree, which its types leave open. */
interface TreeNode {
  type?: string;
  text?: string;
  attributes?: Record<string, unknown>;
  classes?: string[];
  style?: Record<string, string>;
  children?: TreeNode[];
}

/** What a tree can hold that is not shown, or not as a formula. */
class Unsupported extends Error {}

/** Makes the elements of a formula, or returns null if it cannot be shown. */
export function read(source: string, block: boolean): ReactNode {
  if (source.length > maxLength || depthOf(source) > maxDepth) return null;
  try {
    const tree: TreeNode = temml.__renderToMathMLTree(source, {
      ...options,
      displayMode: block,
    });
    let left = maxElements;
    const elementOf = (node: TreeNode, depth: number): ReactNode => {
      if (--left < 0 || depth > maxTreeDepth) throw new Unsupported();
      if (typeof node.text === "string") return node.text;
      const children = (node.children ?? []).map((child) =>
        elementOf(child, depth + 1),
      );
      // Without a type, it only holds others together.
      if (node.type === undefined)
        return createElement("mrow", null, ...children);
      if (!elements.has(node.type) || isHuge(node)) throw new Unsupported();
      return createElement(Element, { node, type: node.type }, ...children);
    };
    return elementOf(tree, 0);
  } catch {
    // It is no LaTeX, or temml does not know it.
    return null;
  }
}

/** Whether a length is far more than maxSize, which negative ones can be. */
function isHuge({ attributes = {}, style = {} }: TreeNode): boolean {
  return [...Object.values(attributes), ...Object.values(style)].some((value) =>
    [...String(value).matchAll(/([\d.]+)(em|ex|pt|px)/g)].some(
      ([, length, unit]) => Number(length) > (unit?.startsWith("e") ? 20 : 200),
    ),
  );
}

/** How deep a formula nests, more or less. */
function depthOf(source: string): number {
  let depth = 0;
  let deepest = 0;
  for (const [mark] of source.matchAll(
    /\\(?:left|begin|right|end)(?![A-Za-z])|\\[\s\S]|[{}]/g,
  )) {
    if (["{", "\\left", "\\begin"].includes(mark)) depth++;
    else if (["}", "\\right", "\\end"].includes(mark)) depth--;
    deepest = Math.max(deepest, depth);
  }
  return deepest;
}

interface ElementProps {
  type: string;
  node: TreeNode;
  children?: ReactNode;
}

function Element({ type, node, children }: ElementProps) {
  const style = useBrowserStyle(pick(node.style, styles));
  return createElement(
    type,
    {
      ...pick(node.attributes, attributes),
      className: node.classes?.filter(Boolean).join(" ") || undefined,
      style,
    },
    children,
  );
}

function pick(from: Record<string, unknown> = {}, known: Set<string>) {
  const found = Object.entries(from).filter(([name]) => known.has(name));
  return found.length === 0 ? undefined : Object.fromEntries(found);
}
