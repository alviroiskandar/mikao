/** What decides where a field breaks its lines. */
const copied = [
  "boxSizing",
  "width",
  "paddingTop",
  "paddingRight",
  "paddingBottom",
  "paddingLeft",
  "borderTopWidth",
  "borderRightWidth",
  "borderBottomWidth",
  "borderLeftWidth",
  "fontFamily",
  "fontSize",
  "fontStyle",
  "fontWeight",
  "letterSpacing",
  "lineHeight",
  "tabSize",
  "textIndent",
  "direction",
] as const;

/**
 * Returns where on the screen a place in the text of a field is: the left end
 * and the line. Browsers do not tell, so it measures a copy of the field.
 */
export function caretOf(field: HTMLTextAreaElement, at: number) {
  const copy = document.createElement("div");
  const style = getComputedStyle(field);
  for (const name of copied) copy.style[name] = style[name];
  Object.assign(copy.style, {
    position: "fixed",
    top: "0",
    left: "0",
    visibility: "hidden",
    borderStyle: "solid",
    whiteSpace: "pre-wrap",
    overflowWrap: "break-word",
  });
  copy.textContent = field.value.slice(0, at);
  const mark = document.createElement("span");
  mark.textContent = "@";
  copy.append(mark, field.value.slice(at + 1));
  field.after(copy);
  const inside = mark.getBoundingClientRect();
  const around = copy.getBoundingClientRect();
  copy.remove();
  const box = field.getBoundingClientRect();
  const top = box.top + inside.top - around.top - field.scrollTop;
  // A line that is scrolled away counts as the first or last that shows.
  const within = (y: number) => Math.max(box.top, Math.min(y, box.bottom));
  return {
    left: box.left + inside.left - around.left,
    top: within(top),
    bottom: within(top + inside.height),
  };
}
