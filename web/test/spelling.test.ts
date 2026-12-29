import { readdirSync, readFileSync } from "node:fs";
import { parseSync } from "vite";
import { expect, test } from "vitest";

// The interface uses American spelling. Only what can be a text is looked at:
// strings, templates and JSX text, not names in the code or comments. Names of
// other APIs are not ours to spell; keep them out of texts.
const british = new RegExp(
  [
    "(behavi|col|fav|flav|harb|hon|hum|lab|neighb|rum)our",
    "(cancell|labell|levell|modell|signall|travell)(ed|ing)",
    "(apologi|authori|categori|customi|finali|initiali|maximi|minimi|normali)s(e|ing|ation)",
    "(organi|prioriti|recogni|seriali|summari|synchroni)s(e|ing|ation)",
    "(analy|paraly)s(e|ing)",
    "\\b(centre|fibre|litre|metre|theatre|grey)",
    "\\b(defence|licence|offence|artefact|catalogue|judgement|programme)",
    "\\b(learnt|spelt|whilst|amongst)\\b",
    "\\b(after|back|down|to|up)wards\\b",
  ].join("|"),
  "i",
);

/** The texts below a node of a syntax tree. */
function texts(node: unknown): string[] {
  if (Array.isArray(node)) return node.flatMap(texts);
  if (typeof node !== "object" || node === null) return [];
  const { type, value } = node as { type?: unknown; value?: unknown };
  if (type === "Literal" || type === "JSXText") {
    return typeof value === "string" ? [value] : [];
  }
  if (type === "TemplateElement") return [(value as { raw: string }).raw];
  return Object.values(node).flatMap(texts);
}

test("the interface has no British spellings", () => {
  const found: string[] = [];
  let read = 0;
  for (const name of readdirSync("src", { recursive: true })) {
    const file = String(name);
    // Generated from Go, where the values are those of the database.
    if (!/\.tsx?$/.test(file) || file.endsWith(".gen.ts")) continue;
    const source = readFileSync(`src/${file}`, "utf8");
    const { program, errors } = parseSync(file, source);
    expect(errors, file).toEqual([]);
    for (const text of texts(program)) {
      read++;
      if (british.test(text)) found.push(`${file}: ${text.trim()}`);
    }
  }
  expect(read).toBeGreaterThan(100);
  expect(found).toEqual([]);
});
