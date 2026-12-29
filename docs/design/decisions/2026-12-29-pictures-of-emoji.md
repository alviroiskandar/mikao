# 2026-12-29: emoji are pictures of mikao's own

Every system draws emoji in its own way, and some signs not at all as such:
Misskey stores a like as U+2764 without the selector that makes it colourful,
so browsers showed a small black heart. Misskey's own client shows the pictures
of Twemoji everywhere, and so does mikao.

They come as a font, in the package `@sableclient/twemoji-font`. The font is the
first one of all pages, for the characters that are emoji. So emoji look the
same in texts, names, polls, notifications and fields for writing, and no
component has to look for them. Pages do not get larger, and the server and the
browser render the same. The content security policy allows fonts from mikao
itself already.

- Its format is COLR version 0, which Chromium, Firefox and WebKit all draw. Tests
  use Chromium. The two others were tried by hand, Safari itself was not.
- Digits, `#`, `*` and the signs for copyright and trademarks are left out, or
  every page would load the font and show them as pictures. For what is known to
  be a single emoji, such as a reaction, the class `emoji-sign` has them too.
- Until the font has loaded, and for emoji that it does not have yet, the
  emoji of the system show.
- Signs that are both text and emoji, such as an arrow, become pictures as in
  Misskey.

Rejected:

- One picture for each emoji. A page can have hundreds, each an element with a
  URL, and a library has to find them in every text. Fields for writing cannot
  show them. All 3700 files take 8 MB in the binary.
- Pictures from another server. It would learn who reads what and when.
- The emoji of the system with the selector added. This is free, but they look
  different on each system, some lack flags, and some have no colours.
- Fonts in version 1 of the format, for not every browser draws it.
- A font in several parts, of which a page loads those it needs. The one there
  is, is not released yet.

Cost: 635 kB in the binary, loaded once by whoever sees an emoji, and kept by the
browser. The pictures are licensed under CC BY 4.0, so the README and the style
sheet name their authors.
