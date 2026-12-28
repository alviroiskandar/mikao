import type { MfmFn } from "mfm-js";
import type { CSSProperties } from "react";

type Args = MfmFn["props"]["args"];

/** How to show a function of MFM: a class of mfm.css and its variables. */
export interface Effect {
  className: string;
  style?: CSSProperties;
  /** It changes neither where its content is nor whether one sees it. */
  inPlace?: true;
  /** How much larger it draws its content. */
  scale?: number;
}

/**
 * The functions that only change how their content looks. Names and
 * arguments are Misskey's; anything can be in both.
 */
export const effects = new Map<string, (args: Args) => Effect>([
  ["tada", animation("tada")],
  ["jelly", animation("jelly")],
  ["twitch", animation("twitch")],
  ["shake", animation("shake")],
  ["jump", animation("jump")],
  ["bounce", animation("bounce")],
  ["rainbow", animation("rainbow")],
  ["spin", spin],
  ["sparkle", () => ({ className: "mfm-sparkle" })],
  ["blur", () => ({ className: "mfm-blur" })],
  ["flip", flip],
  ["font", font],
  [
    "rotate",
    ({ deg }) => ({
      className: "mfm-rotate",
      style: variables({ angle: `${number(deg, 90, -3600, 3600)}deg` }),
    }),
  ],
  [
    "position",
    ({ x, y }) => ({
      className: "mfm-position",
      style: variables({
        x: `${number(x, 0, -100, 100)}em`,
        y: `${number(y, 0, -100, 100)}em`,
      }),
    }),
  ],
  ["scale", scale],
  [
    "fg",
    (args) => ({ className: "mfm-fg", style: color(args), inPlace: true }),
  ],
  [
    "bg",
    (args) => ({ className: "mfm-bg", style: color(args), inPlace: true }),
  ],
  ["border", border],
]);

function animation(name: string) {
  return (args: Args): Effect => {
    const style = timing(args);
    return { className: `mfm-${name}`, ...(style && { style }) };
  };
}

function timing({ speed, delay }: Args): CSSProperties | undefined {
  const values: Record<string, string> = {};
  // Faster ones would flash, which can cause seizures.
  if (isTime(speed)) values.speed = `${number(speed, 1, 0.5, 600)}s`;
  if (isTime(delay)) values.delay = `${number(delay, 0, -600, 600)}s`;
  return Object.keys(values).length > 0 ? variables(values) : undefined;
}

const isTime = (value: Args[string] | undefined) =>
  typeof value === "string" && /^-?[0-9.]+s$/.test(value);

function spin(args: Args): Effect {
  const axis = args.x ? "-x" : args.y ? "-y" : "";
  const direction = args.left
    ? " mfm-reverse"
    : args.alternate
      ? " mfm-alternate"
      : "";
  return animation(`spin${axis}${direction}`)(args);
}

function flip({ h, v }: Args): Effect {
  return { className: `mfm-flip-${v ? (h ? "both" : "v") : "h"}` };
}

const fonts = ["serif", "monospace", "cursive", "fantasy", "emoji", "math"];

function font(args: Args): Effect {
  const family = fonts.find((name) => Object.hasOwn(args, name));
  return { className: family ? `mfm-font-${family}` : "", inPlace: true };
}

function scale(args: Args): Effect {
  const x = number(args.x, 1, -5, 5);
  const y = number(args.y, 1, -5, 5);
  return {
    className: "mfm-scale",
    style: variables({ x, y }),
    scale: Math.max(Math.abs(x), Math.abs(y)),
  };
}

const color = (args: Args) => variables({ color: hex(args.color) ?? "#f00" });

const lineStyles =
  /^(hidden|dotted|dashed|solid|double|groove|ridge|inset|outset)$/;

function border(args: Args): Effect {
  const line = typeof args.style === "string" ? args.style : "";
  return {
    inPlace: true,
    className: args.noclip ? "mfm-border" : "mfm-border mfm-clip",
    style: variables({
      width: `${number(args.width, 1, 0, 50)}px`,
      line: lineStyles.test(line) ? line : "solid",
      color: hex(args.color) ?? "var(--accent)",
      radius: `${number(args.radius, 0, 0, 1000)}px`,
    }),
  };
}

function hex(value: Args[string] | undefined): string | null {
  return typeof value === "string" &&
    /^([0-9a-f]{3}|[0-9a-f]{4}|[0-9a-f]{6})$/i.test(value)
    ? `#${value}`
    : null;
}

function number(
  value: Args[string] | undefined,
  missing: number,
  min: number,
  max: number,
): number {
  const parsed = typeof value === "string" ? Number.parseFloat(value) : NaN;
  if (Number.isNaN(parsed)) return missing;
  return Math.min(Math.max(parsed, min), max);
}

const variables = (values: Record<string, string | number>) =>
  Object.fromEntries(
    Object.entries(values).map(([name, value]) => [`--mfm-${name}`, value]),
  ) as CSSProperties;
