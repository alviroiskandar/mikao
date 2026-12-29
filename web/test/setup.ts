import { provideLatex } from "../src/notes/Formula";
import * as latex from "../src/notes/latex";

provideLatex(latex);

// jsdom does not know MathML, whose elements have a style in browsers.
if (typeof Element !== "undefined") {
  const styles = new WeakMap<Element, CSSStyleDeclaration>();
  Object.defineProperty(Element.prototype, "style", {
    configurable: true,
    get(this: Element) {
      const style = styles.get(this) ?? document.createElement("i").style;
      styles.set(this, style);
      return style;
    },
  });
}
