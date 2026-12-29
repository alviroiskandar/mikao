import * as columns from "../src/advanced/Columns";
import { provideColumns } from "../src/advanced/ColumnsPage";
import { provideLatex } from "../src/notes/Formula";
import * as latex from "../src/notes/latex";

provideLatex(latex);
provideColumns(columns);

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

// Nor does it open dialogs.
if (typeof HTMLDialogElement !== "undefined") {
  HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) {
    this.open = true;
  };
  HTMLDialogElement.prototype.close ??= function (this: HTMLDialogElement) {
    this.open = false;
    this.dispatchEvent(new Event("close"));
  };
}
