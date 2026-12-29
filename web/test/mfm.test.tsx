import { renderToStaticMarkup } from "react-dom/server";
import { expect, test } from "vitest";

import { AccountPath } from "../src/notes/account";
import { effects } from "../src/notes/effects";
import { Mfm, PlainMfm } from "../src/notes/Mfm";
import { describeUrl, webUrl } from "../src/notes/url";

const emojis = { cat: "https://media.example/cat.png" };

/** The HTML of a text, without the element around it. */
function html(text: string, host = "") {
  return renderToStaticMarkup(
    <AccountPath value="/a/me@misskey.example">
      <Mfm text={text} emojis={emojis} host={host} />
    </AccountPath>,
  ).replace(/^<div class="mfm" dir="auto" lang="">(.*)<\/div>$/s, "$1");
}

const text = (source: string, host = "") =>
  html(source, host)
    .replace(/<[^>]*>/g, "")
    .replaceAll("&lt;", "<")
    .replaceAll("&gt;", ">");

test.each([
  ["**a**", "<b>a</b>"],
  ["<i>a</i>", "<i>a</i>"],
  ["~~a~~", "<s>a</s>"],
  ["<small>a</small>", "<small>a</small>"],
  ["`<b>`", '<code dir="ltr">&lt;b&gt;</code>'],
  ["\\(\\oops\\)", '<code dir="ltr">\\oops</code>'],
  ["```\na\n```", '<pre dir="ltr"><code>a</code></pre>'],
  ["\\[\\oops\\]", '<pre dir="ltr"><code dir="ltr">\\oops</code></pre>'],
  ["\\(x\\)", '<span class="formula" dir="ltr"><math><mi>x</mi></math></span>'],
  ["> a\n> > b", "<blockquote>a<blockquote>b</blockquote></blockquote>"],
  ["<center>a</center>", '<div class="mfm-center">a</div>'],
  ["<plain>**a**</plain>", "**a**"],
  ["a\r\nb", "a\nb"],
  ["👍", "👍"],
  ["$[x3 a]", '<span class="mfm-x3">a</span>'],
  ["$[blur a]", '<span class="mfm-fn mfm-blur" tabindex="0">a</span>'],
  ["$[flip.h,v a]", '<span class="mfm-fn mfm-flip-both">a</span>'],
  ["$[spin.y,left a]", '<span class="mfm-fn mfm-spin-y mfm-reverse">a</span>'],
  ["$[clickable.ev=a b]", "b"],
  ["$[nothing **a**]", "$[nothing <b>a</b>]"],
  ["$[constructor a]", "$[constructor a]"],
  ["$[ruby a b]", "<ruby>a<rp>(</rp><rt>b</rt><rp>)</rp></ruby>"],
  ["$[ruby **a** b]", "<ruby><b>a</b><rp>(</rp><rt>b</rt><rp>)</rp></ruby>"],
])("%j", (source, expected) => {
  expect(html(source)).toBe(expected);
});

test("formulas become MathML", () => {
  expect(html(String.raw`\(\frac{a}{2}\)`)).toContain(
    "<mfrac><mi>a</mi><mn>2</mn></mfrac>",
  );
  expect(html(String.raw`\[\sum_{i=1}^n i\]`)).toMatch(
    /^<span class="formula formula-block" dir="ltr"><math display="block".*<munderover>/,
  );
});

test("formulas bring neither HTML nor links nor styles", () => {
  for (const source of [
    String.raw`\href{https://evil.example}{x}`,
    String.raw`\href{javascript:alert(1)}{x}`,
    String.raw`\url{https://evil.example}`,
    String.raw`\includegraphics{https://evil.example/x.png}`,
    String.raw`\class{note}{x}`,
    String.raw`\id{root}{x}`,
    String.raw`\style{position:fixed}{x}`,
    String.raw`\text{<img src=x onerror=alert(1)>}`,
    String.raw`\color{red}{x}\label{root}`,
    String.raw`\begin{array}{|c|}\hline a\\\hline\end{array}`,
  ]) {
    // The policy blocks style attributes in documents.
    expect(html(`\\(${source}\\)`)).not.toMatch(/<(a|img)|\b(id|style|href)=/);
  }
});

test("a formula in the label of a link shows its source", () => {
  expect(html("[\\(x\\)](https://a.example)")).not.toContain("<math");
});

test("formulas that take too much show their source", () => {
  for (const source of [
    "x".repeat(2001),
    String.raw`\raisebox{-99em}{x}`,
    `${"{".repeat(41)}x${"}".repeat(41)}`,
    `${"\\left(".repeat(41)}x${"\\right)".repeat(41)}`,
    String.raw`\def\a{\a}\a`,
    String.raw`\def\a{xxxxxxxxxx}\def\b{\a\a\a\a\a\a\a\a\a\a}${"\\b".repeat(40)}`,
  ]) {
    expect(html(`\\(${source}\\)`)).toMatch(/^<code dir="ltr">/);
  }
  expect(html("\\(x\\) ".repeat(101)).match(/<math/g)).toHaveLength(100);
  // One does not define anything for another.
  expect(html(String.raw`\(\gdef\a{b}\a\) \(\a\)`)).toMatch(
    /<code dir="ltr">\\a<\/code>$/,
  );
});

test("any formula renders, and soon", () => {
  const parts =
    "\\frac|{|}|^|_|&|\\\\|\\left(|\\right)|\\sqrt|x|1|\\begin{matrix}|\\end{matrix}|\\bf|\\color{red}|\\displaystyle|\\text{a}|\\hat|\\over|\\sum|\\ce{|\\cancel|$|'|\\tag{1}|\\hline|\ud800".split(
      "|",
    );
  let seed = 1;
  const pick = (from: string[]) => {
    seed = (seed * 48271) % 2147483647;
    return from[seed % from.length] ?? "";
  };
  const sources = parts.map((part) => part.repeat(2000 / part.length));
  for (let run = 0; run < 200; run++) {
    const some = [pick(parts), pick(parts), pick(parts)];
    let source = "";
    while (source.length < 1900) source += pick(run % 2 ? some : parts);
    sources.push(source);
  }
  let slowest = 0;
  for (const source of sources) {
    const start = process.cpuUsage();
    html(`\\(${source}\\)`);
    slowest = Math.max(slowest, process.cpuUsage(start).user / 1000);
  }
  // Usually below 30 ms of computing.
  expect(slowest).toBeLessThan(400);
});

test("HTML is text", () => {
  const source = "<script>alert(1)</script><img src=x onerror=alert(1)>";
  expect(html(source)).not.toMatch(/<(script|img)/);
  expect(text(source)).toBe(source);
});

test("mentions lead to mikao's pages, hashtags to the account's server", () => {
  const link = (source: string, host?: string) =>
    /href="([^"]*)"[^>]*>(.*)<\/a>/
      .exec(html(source, host))
      ?.slice(1)
      .map((part) => part.replace(/<[^>]*>/g, ""));
  const base = "/a/me@misskey.example";
  expect(link("@bob")).toEqual([`${base}/users/bob`, "@bob"]);
  // Without a host, it is a user of the author's server.
  const remote = [`${base}/users/bob@a.example`, "@bob@a.example"];
  expect(link("@bob", "a.example")).toEqual(remote);
  expect(link("@bob@a.example")).toEqual(remote);
  expect(link("#a?b/../c")).toEqual(["https://misskey.example/tags/a", "#a"]);
  expect(link("#猫%2f")?.[0]).toBe(
    "https://misskey.example/tags/%E7%8C%AB%252f",
  );
  expect(html("#\ud800")).toContain("/tags/%EF%BF%BD");
});

test("only http and https become links", () => {
  for (const source of [
    "[a](javascript:alert(1))",
    "<javascript:alert(1)>",
    "[a](data:text/html,x)",
    "https://",
    "<https://[>",
    "[a](https://a:b:c)",
  ]) {
    expect(html(source)).not.toContain("<a");
  }
  expect(webUrl("//a.example")).toBeNull();
  expect(webUrl("java\nscript:alert(1)")).toBeNull();
});

test("a link with a text always shows its host", () => {
  expect(text("[https://bank.example](https://evil.example/a)")).toBe(
    "https://bank.example (evil.example)",
  );
  expect(text("?[a](https://bank.example@evil.example:81/)")).toBe(
    "a (evil.example:81)",
  );
  expect(text("[bank](https://b\u0430nk.example)")).toBe(
    "[bank](https://b\u0430nk.example)",
  );
  expect(text("[bank](<https://b\u0430nk.example>)")).toMatch(
    /^bank \(xn--.*\.example\)$/,
  );
});

test("effects cannot part a link from its host", () => {
  const moved =
    "$[position.x=50 [$[position.x=-50 bank]](https://evil.example)]";
  expect(html(moved)).not.toContain("<a");
  expect(text(moved)).toBe("bank (https://evil.example)");
  expect(html("$[scale.x=0.1 https://a.example]")).not.toContain("<a");
  const inside = html("[$[spin $[fg.color=0f0 a]]](https://a.example)");
  expect(inside).toContain("<a");
  expect(inside).toContain("mfm-fg");
  expect(inside).not.toContain("mfm-spin");
});

test("an address shows as the browser understands it", () => {
  const describe = (url: string) => describeUrl(webUrl(url) as URL);
  expect(describe("https://A.example:443/")).toBe("https://a.example");
  expect(describe("https://bank.example@a.example/%E7%8C%AB?q#f")).toBe(
    "https://a.example/猫?q#f",
  );
  expect(describe("http://a.example/\u202egpj")).toBe(
    "http://a.example/%E2%80%AEgpj",
  );
  expect(describe("https://a.example/%")).toBe("https://a.example/%");
  expect(describe(`https://a.example/${"b".repeat(99)}`)).toBe(
    `https://a.example/${"b".repeat(59)}...`,
  );
});

test("custom emoji need a known name and a safe URL", () => {
  expect(html(":cat:")).toContain('src="https://media.example/cat.png"');
  expect(html(":dog: :constructor: :__proto__:")).toBe(
    ":dog: :constructor: :__proto__:",
  );
  const plain = renderToStaticMarkup(
    <PlainMfm
      text=":a: **b**  <plain>:cat:</plain>"
      emojis={{ a: "javascript:alert(1)" }}
    />,
  );
  expect(plain).toBe('<bdi class="mfm-plain" lang="">:a: **b** :cat:</bdi>');
});

test("arguments of effects are checked and limited", () => {
  const style = (name: string, args: Record<string, string | true>) =>
    effects.get(name)?.(args).style as Record<string, unknown> | undefined;
  expect(style("fg", { color: "0f0" })).toEqual({ "--mfm-color": "#0f0" });
  expect(style("fg", { color: "red;x" })).toEqual({ "--mfm-color": "#f00" });
  expect(style("scale", { x: "1e99", y: "-9" })).toEqual({
    "--mfm-x": 5,
    "--mfm-y": -5,
  });
  expect(style("position", { x: "Infinity", y: "a" })).toEqual({
    "--mfm-x": "100em",
    "--mfm-y": "0em",
  });
  // Faster would flash.
  expect(style("spin", { speed: "0.001s" })).toEqual({ "--mfm-speed": "0.5s" });
  expect(style("spin", { speed: "1" })).toBeUndefined();
  expect(style("border", { style: "url", width: "9999" })).toMatchObject({
    "--mfm-line": "solid",
    "--mfm-width": "50px",
  });
});

test("sizes do not multiply without end", () => {
  expect(html("$[x2 $[x4 $[x4 $[x3 a]]]]")).toBe(
    '<span class="mfm-x2"><span class="mfm-x4-half">a</span></span>',
  );
  const scales = html("$[scale.x=5 $[scale.y=5 $[scale.x=5 a]]]");
  expect(scales.match(/mfm-scale/g)).toHaveLength(2);
});

test("times that do not exist are harmless", () => {
  expect(text("$[unixtime 0]")).toBe("1970-01-01 00:00 UTC");
  expect(text("$[unixtime 99999999999999999999]")).toBe("unknown time");
  expect(text("$[unixtime **a**]")).toBe("unknown time");
});

test("quotes nest five levels deep", () => {
  expect(html(`${"> ".repeat(5)}a`).match(/<blockquote>/g)).toHaveLength(5);
  for (const mark of [">", "> ", ">\t", ">\u3000"]) {
    const deeper = html(`${mark.repeat(30)}a`);
    expect(deeper.match(/<blockquote>/g)?.length).toBeLessThanOrEqual(5);
  }
});

test("limits leave the rest as text", () => {
  expect(html(":cat: ".repeat(81)).match(/<img/g)).toHaveLength(80);
  expect(html("**a**".repeat(1001))).toMatch(/<b>a<\/b>\*\*a\*\*$/);
  expect(html("$[flip a]".repeat(201)).match(/mfm-flip/g)).toHaveLength(200);
  const long = "**a**".repeat(2000);
  expect(html(long)).toBe(long);
});

test("any mixture of markup renders, and soon", () => {
  const tokens =
    "$[x2 |$[ruby |$[fg.color=0f0 |]|**|<b>|</b>|<i>|</i>|~~|<small>|<center>|</center>|\n> |>|\n|[|](https://a.example)|?[|(|)|`|```|\\(|\\)|\\[|\\]|*|_|a| |@a|#a|#(|:cat:|https://|👍|***|<plain>|</plain>| search|\ud800|\u0000|$[unixtime 1".split(
      "|",
    );
  // A fixed sequence, so that a failure can be repeated.
  let seed = 1;
  const pick = (from: string[]) => {
    seed = (seed * 48271) % 2147483647;
    return from[seed % from.length] ?? "";
  };
  let slowest = 0;
  for (let run = 0; run < 60; run++) {
    const some = [pick(tokens), pick(tokens), pick(tokens)];
    let source = "";
    while (source.length < 8000) {
      source += pick(run % 2 ? some : tokens);
    }
    const start = process.cpuUsage();
    html(source);
    slowest = Math.max(slowest, process.cpuUsage(start).user / 1000);
  }
  // Usually below 50 ms of computing.
  expect(slowest).toBeLessThan(400);
});

test("links to users have the one spelling that Go uses", () => {
  const at = (mention: string) => /href="([^"]*)"/.exec(html(mention))?.[1];
  expect(at("@bob@MISSKEY.example")).toBe("/a/me@misskey.example/users/bob");
  expect(at("@bob@Remote.example")).toBe(
    "/a/me@misskey.example/users/bob@remote.example",
  );
});
