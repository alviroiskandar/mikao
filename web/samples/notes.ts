import type {
  ContentNode,
  MisskeyUser,
  Note,
  NoteFile,
  NoteRef,
  Reaction,
} from "../src/pagedata.gen";
import { content } from "./content.gen";

export interface Sample {
  title: string;
  note: Note;
}

const alice: MisskeyUser = {
  id: "u1",
  username: "alice",
  host: "",
  name: "Alice :cat:",
  avatarUrl: "",
  isBot: false,
  emojis: {},
};

const bob: MisskeyUser = {
  ...alice,
  id: "u2",
  username: "bob",
  host: "remote.example",
  name: "ボブ",
};

/** Makes a note from what differs from an ordinary one. */
export function noteWith(changes: Partial<Note>): Note {
  return {
    id: "n1",
    createdAt: "2026-12-01T09:30:00.000Z",
    author: alice,
    hidden: false,
    visibility: "public",
    localOnly: false,
    channel: "",
    url: "",
    cw: null,
    text: "",
    emojis: {},
    files: [],
    hasPoll: false,
    poll: null,
    reply: null,
    renote: null,
    repliesCount: 0,
    renotesCount: 0,
    reactions: [],
    accepts: "all",
    ...changes,
  };
}

export const refTo = (note: Note): NoteRef => ({
  id: note.id,
  deleted: false,
  note,
});

/** Examples of all that notes can hold, with their media under a URL. */
export function samples(media: string): Sample[] {
  const emojis = {
    cat: `${media}/cat.svg`,
    wide: `${media}/wide.svg`,
    broken: `${media}/missing.svg`,
  };
  const alice2: MisskeyUser = {
    ...alice,
    avatarUrl: `${media}/avatar.svg`,
    emojis,
  };
  const file = (changes: Partial<NoteFile>): NoteFile => ({
    id: `f-${changes.name}`,
    name: "photo.png",
    type: "image/png",
    size: 123_456,
    url: `${media}/photo.svg`,
    thumbnailUrl: "",
    description: "",
    sensitive: false,
    width: 1200,
    height: 800,
    ...changes,
  });
  const reaction = (
    name: string,
    count: number,
    changes: Partial<Reaction> = {},
  ): Reaction => ({
    reaction: name,
    url: "",
    count,
    mine: false,
    usable: true,
    ...changes,
  });

  const sample = (title: string, changes: Partial<Note>): Sample => ({
    title,
    note: noteWith({ author: alice2, emojis, ...changes }),
  });
  const quoted = noteWith({
    id: "n2",
    author: bob,
    text: "The **original** note, with a [link](https://example.com/page).",
  });
  const hostile = noteWith({
    id: "n3",
    author: bob,
    text: `$[position.x=-3,y=-4 $[scale.x=5,y=5 ${"█".repeat(40)}]]`,
  });

  /** A post of a Mastodon server. */
  const post = (
    title: string,
    nodes: ContentNode[],
    more: Partial<Note> = {},
  ) =>
    sample(title, {
      text: "As a program without the tree would show it",
      content: nodes,
      accepts: "likes",
      ...more,
    });
  const quotedPost = noteWith({ id: "n5", text: "x", content: content.rich });

  return [
    sample("Plain text", {
      text: "Hello! This is a note.\n\nIt has two paragraphs, @bob, @carol@other.example and #misskey.",
      repliesCount: 1,
      renotesCount: 12,
      url: "https://misskey.example/notes/n1",
    }),
    sample("Inline markup", {
      text: "**bold** <i>italic</i> ~~struck~~ <small>small</small> `code` \\(x^2\\) <plain>**plain**</plain> :cat: :wide: :broken: :unknown: 👍 👨‍👩‍👧‍👦",
    }),
    sample("Blocks", {
      text:
        "> quoted\n> > twice\n\n```js\nconst answer = 42;\n// " +
        "a long line ".repeat(12) +
        "\n```\n<center>centered\ntext</center>\n\\[a^2 + b^2\\]\nmisskey client [search]",
    }),
    sample("Formulas", {
      text: String.raw`Inline, \(e^{i\pi} + 1 = 0\) and \(\frac{a}{b}\), on the line of the text.
\[\int_{-\infty}^{\infty} e^{-x^2}\,dx = \sqrt{\pi}\]
\[\begin{pmatrix} a & b \\ c & d \end{pmatrix} \quad f(x) = \begin{cases} x^2 & x \ge 0 \\ 0 & \text{otherwise} \end{cases}\]
\[\begin{aligned} \nabla \cdot \mathbf{E} &= \frac{\rho}{\varepsilon_0} \\ \nabla \cdot \mathbf{B} &= 0 \end{aligned}\]
\[\begin{array}{|c|c|} \hline p & \lnot p \\ \hline 1 & 0 \\ \hline \end{array} \quad \cancel{x} \quad \boxed{42} \quad \color{red}{red}\]
A long one: \(${"a_1 + ".repeat(40)}b\) that scrolls.`,
    }),
    sample("Formulas that are none, or try to leave the note", {
      text: String.raw`\(\frac{a\) \(\href{https://evil.example}{x}\) \(\rule{999em}{999em}\) \(\raisebox{-99em}{down}\) \(\hspace{-50em}left\) [https://bank.example \(x\)](https://evil.example)`,
    }),
    sample("Links", {
      text:
        "https://example.com/a?b=c#d and [a label](https://example.com/) and ?[https://bank.example](https://evil.example/login) and <https://日本語.example/パス> and https://example.com/" +
        "long/".repeat(40),
    }),
    sample("Hostile links", {
      text: "[x](javascript:alert(1)) <javascript:alert(1)> [**bank.example**](https://bank.example@evil.example/) [\u202emoc.knab](https://evil.example) <https://evil.example/\u202egpj.exe> $[fg.color=0000 [hidden](https://evil.example)] [https://bank.example](https://xn--bnk-6ma.example)\n$[position.x=50 [$[position.x=-50 https://bank.example]](https://evil.example)] $[scale.x=0.2,y=0.2 [$[scale.x=5,y=5 bank]](https://evil.example)] [$[position.y=-1 up]](https://evil.example)$[position.x=-6 $[bg.color=fff covered?]]",
    }),
    sample("Still effects", {
      text: "$[x2 twice] $[x3 more] $[x4 most]\n$[flip flip] $[flip.v flip] $[flip.h,v flip] $[rotate.deg=30 rotate] $[scale.x=2 scale] $[position.x=1,y=0.5 position]\n$[fg.color=080 green] $[bg.color=ff0 $[fg.color=000 yellow]] $[border.color=00f,width=2,radius=6,style=dashed border] $[blur hidden until touched] $[font.serif serif] $[font.monospace monospace]\n$[ruby 漢字 かんじ] $[ruby **bold** text] $[unixtime 1700000000] $[clickable.ev=x clickable] $[unknown.a=1 **unknown**]",
    }),
    sample("Nested sizes", {
      text: "$[x2 a $[x2 b $[x2 c $[x4 d]]]]\n$[x4 a $[x4 b $[x4 c]]]",
    }),
    sample("Moving effects", {
      text: "$[tada tada] $[jelly jelly] $[twitch twitch] $[shake shake] $[jump jump] $[bounce bounce] $[rainbow rainbow of colours] $[sparkle sparkle]\n$[spin spin] $[spin.left left] $[spin.alternate alternate] $[spin.x x] $[spin.y y] $[spin.speed=0.001s too fast] $[jump.speed=3s,delay=1s slow]",
    }),
    sample("Effects that try to leave the note", {
      text: `$[position.y=-9 ABOVE]$[position.y=9 BELOW]$[position.x=-50 $[scale.x=5,y=5 ${"█".repeat(40)}]]\n$[scale.x=5,y=5 $[scale.x=5,y=5 $[scale.x=5,y=5 🍮]]] $[border.width=9999,radius=9999 border]`,
      renote: refTo(hostile),
    }),
    sample("Stacked and reversed characters", {
      author: {
        ...alice2,
        name: `\u202eecilA${"\u0301".repeat(80)}`,
      },
      text: `Z${"\u0301\u0323".repeat(80)}algo \u202ereversed\nnext line`,
    }),
    sample("Right to left", {
      author: { ...alice2, name: "أليس", username: "alice_ar" },
      text: "مرحبا بالعالم! **نص عريض** @bob #وسم https://example.com/\nEnglish line\nשלום",
    }),
    sample("Japanese", {
      author: bob,
      text: "こんにちは、世界。$[ruby 吾輩 わがはい]は猫である。名前はまだ無い。#猫",
      url: "https://remote.example/notes/n1",
    }),
    sample("Deep nesting", {
      text: `${"$[spin $[border <b>".repeat(30)}deep${"</b>]]".repeat(30)}\n${">".repeat(60)} deep`,
    }),
    sample("Long text", {
      text: Array.from(
        { length: 60 },
        (_, i) => `Line ${i + 1} with **some** text and a #tag.`,
      ).join("\n"),
    }),
    sample("Content warning", {
      cw: "Food :cat:",
      text: "Cake!",
      files: [file({ name: "cake.png" })],
      renote: refTo(quoted),
    }),
    sample("Empty content warning", { cw: "", text: "Hidden." }),
    sample("One image", {
      text: "With a description",
      files: [file({ description: "A sun over two hills" })],
    }),
    sample("An image whose preview is broken", {
      files: [
        file({
          name: "moving.avif",
          type: "image/avif",
          thumbnailUrl: `${media}/missing.svg`,
          description: "Hills again",
        }),
      ],
    }),
    sample("Several images, one sensitive", {
      files: [
        file({ name: "1.png" }),
        file({ name: "2.png", width: 300, height: 1600 }),
        file({ name: "3.png", sensitive: true }),
        file({ name: "4.png", width: 0, height: 0, description: "Unknown" }),
      ],
    }),
    sample("Images of odd sizes", {
      text: "Tiny, thin, and unknown but broken",
      files: [file({ name: "thin.png", width: 1, height: 100_000 })],
      renote: refTo(
        noteWith({
          id: "n4",
          author: bob,
          files: [
            file({
              name: "gone.png",
              url: `${media}/missing.svg`,
              width: 0,
              height: 0,
              description: "An image that is gone",
            }),
          ],
        }),
      ),
    }),
    sample("Video, audio and other files", {
      files: [
        file({
          name: "film.mp4",
          type: "video/mp4",
          url: "https://media.example/film.mp4",
          thumbnailUrl: `${media}/photo.svg`,
        }),
        file({
          name: "song.ogg",
          type: "audio/ogg",
          url: "https://media.example/song.ogg",
        }),
        file({
          name: "holiday\u202egpj.exe",
          type: "application/octet-stream",
          url: `${media}/holiday`,
          description: "Its name pretends to be an image",
        }),
        file({ name: "secret.mp4", type: "video/mp4", sensitive: true }),
        file({ name: "bad.zip", type: "x", url: "javascript:alert(1)" }),
      ],
    }),
    sample("Poll", {
      text: "Which one?",
      hasPoll: true,
      poll: {
        multiple: true,
        expiresAt: "2026-12-02T09:30:00.000Z",
        choices: [
          { text: "Cats :cat:", votes: 7, mine: true },
          { text: "Dogs **not bold**", votes: 3, mine: false },
          { text: "Neither", votes: 0, mine: false },
        ],
      },
    }),
    sample("Poll without votes or end", {
      hasPoll: true,
      poll: {
        multiple: false,
        expiresAt: null,
        choices: [
          { text: "Yes", votes: 0, mine: false },
          { text: "No", votes: 0, mine: false },
        ],
      },
    }),
    sample("Emoji", {
      text: "I \u2764 it 😀 👩🏽‍💻 🏳️‍🌈 🇯🇵, 1 of 2 (c) ©",
    }),
    sample("Reactions", {
      text: "Popular",
      reactions: [
        reaction("👍", 12, { mine: true }),
        // As Misskey names it, without what makes a sign colourful.
        reaction("\u2764", 9),
        reaction("1️⃣", 7),
        reaction(":cat@.:", 5, { url: emojis.cat }),
        reaction(":wide@remote.example:", 2, {
          url: emojis.wide,
          ownUrl: emojis.cat,
        }),
        reaction(":gone@remote.example:", 1, { usable: false }),
        ...Array.from({ length: 40 }, (_, i) => reaction(`:e${i}@.:`, 1)),
      ],
    }),
    sample("Reply", {
      text: "I agree",
      visibility: "home",
      reply: refTo({
        ...quoted,
        hasPoll: true,
        reply: { id: "n9", deleted: false, note: null },
      }),
    }),
    sample("Reply to a deleted note", {
      text: "Where did it go?",
      visibility: "followers",
      reply: { id: "n9", deleted: true, note: null },
    }),
    sample("Quote", {
      text: "Look at this",
      localOnly: true,
      channel: "Cooking",
      renote: refTo(quoted),
    }),
    sample("Renote", { renote: refTo(quoted) }),
    sample("Renote of a quote", {
      renote: refTo({ ...quoted, renote: refTo(noteWith({ text: "Deep" })) }),
    }),
    sample("Renote of a deleted note", {
      renote: { id: "n9", deleted: true, note: null },
    }),
    sample("Renote of a note that was not loaded", {
      renote: { id: "n9", deleted: false, note: null },
    }),
    sample("Hidden note", {
      hidden: true,
      visibility: "followers",
      repliesCount: 3,
    }),
    sample("Reply to a hidden note", {
      text: "Yes",
      visibility: "specified",
      reply: refTo({ ...quoted, hidden: true, text: "" }),
    }),
    sample("Bot", {
      author: { ...bob, isBot: true, name: "" },
      text: "It is 12:00.",
    }),
    post("Post", content.ordinary, { editedAt: "2026-12-01T09:40:00.000Z" }),
    post("Post with everything", content.rich, {
      renotesCount: 2,
      renoted: true,
    }),
    post("Post with formulas", [
      {
        kind: "paragraph",
        in: [
          {
            kind: "text",
            text: String.raw`Let \(x_1 < y\), then \[\sum_{i=1}^n`,
          },
          { kind: "break" },
          {
            kind: "text",
            text: String.raw`i = \frac{n(n+1)}{2}\] and \(\oops\) or \(^o^)/ :cat:`,
          },
        ],
      },
    ]),
    post("Post with hostile links", content.links),
    post("Post with code", content.code),
    post("Post with bad nesting", content.nesting),
    post("Post with deep nesting", content.deep),
    post("Long post", content.long),
    post("Post without an end", [
      ...Array.from(
        { length: 700 },
        (): ContentNode => ({ kind: "pre", text: "x" }),
      ),
      { kind: "cut" },
    ]),
    post("Post with stacked characters", content.stacked),
    post("Post with Misskey's markup", content.markup, {
      cw: "**not bold** $[x2 not large] :cat:",
    }),
    post("Filtered post", content.ordinary, {
      filtered: { by: ["Spoilers"], hidden: false },
      files: [file({})],
    }),
    post("Reply to a post that a filter hides", content.ordinary, {
      reply: refTo(
        noteWith({
          id: "n6",
          content: [],
          filtered: { by: ["No"], hidden: true },
        }),
      ),
    }),
    post("Quote of a post", [], { text: "", renote: refTo(quotedPost) }),
    post("Quote that waits", content.ordinary, { quoteState: "pending" }),
    post("Poll whose votes are hidden", [], {
      text: "",
      hasPoll: true,
      poll: {
        multiple: true,
        expiresAt: "2026-12-02T09:30:00.000Z",
        choices: [{ text: "**Yes**", votes: 0, mine: false }],
        votesHidden: true,
        voters: 3,
      },
    }),
  ];
}
