import { readFileSync } from "node:fs";
import { expect, test } from "vitest";

import { lengthOf, withNames } from "../src/notes/length";

const samples: { text: string; length: number }[] = JSON.parse(
  readFileSync("../internal/mastodon/testdata/lengths.json", "utf8"),
);

test.each(samples)("$text counts $length", ({ text, length }) => {
  expect(lengthOf(text, null, { urlLength: 23 })).toBe(length);
  expect(lengthOf(text, "careful", { urlLength: 23 })).toBe(length + 7);
  expect(lengthOf(text, "careful", { urlLength: 0 })).toBe([...text].length);
});

test("names come in front unless the text has them", () => {
  const bob = { id: "1", username: "bob", host: "" };
  const eve = { id: "2", username: "eve", host: "far.example" };
  expect(withNames("hello", [bob, eve])).toBe("@bob @eve@far.example hello");
  expect(withNames("hello @BOB!", [bob])).toBe("hello @BOB!");
  expect(withNames("a@bob /@bob @bobby", [bob])).toBe(
    "@bob a@bob /@bob @bobby",
  );
  expect(withNames("@eve@far.example", [eve])).toBe("@eve@far.example");
  expect(withNames("", [bob])).toBe("@bob");
  expect(withNames("hello", [])).toBe("hello");
});
