import type { ComponentProps, MouseEvent } from "react";

interface Props extends ComponentProps<"nav"> {
  /** What the button that opens it has as its popoverTarget. */
  id: string;
}

/**
 * Lies over the page after a click on its button, also without the script.
 * Following a link in it closes it, as the document may stay the same.
 */
export function Popover({ onClick, ...props }: Props) {
  function click(event: MouseEvent<HTMLElement>) {
    onClick?.(event);
    const { target, currentTarget } = event;
    // Not every environment knows popovers; it is always open there.
    if (target instanceof Element && target.closest("a")) {
      currentTarget.hidePopover?.();
    }
  }
  // biome-ignore lint/a11y/useKeyWithClickEvents: links are clicked by keys, too
  return <nav {...props} popover="auto" onClick={click} />;
}
