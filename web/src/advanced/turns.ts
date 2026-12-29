/** How many columns load at once. A browser may have six requests open. */
const atOnce = 4;
/**
 * And how many of one account. A server that does not answer holds each of them
 * for half a minute, and must not hold up the columns of others.
 */
const ofOne = 2;

const running = new Map<string, number>();
let waiting: { of: string; begin: () => void }[] = [];

function mayBegin(of: string): boolean {
  const all = [...running.values()].reduce((sum, count) => sum + count, 0);
  return all < atOnce && (running.get(of) ?? 0) < ofOne;
}

/** Lets whoever has waited longest begin, of those for whom there is room. */
function next() {
  const found = waiting.find(({ of }) => mayBegin(of));
  if (found === undefined) return;
  waiting = waiting.filter((one) => one !== found);
  running.set(found.of, (running.get(found.of) ?? 0) + 1);
  found.begin();
  next();
}

/** Runs something for an account once there is room for it. */
export async function inTurn<T>(
  of: string,
  signal: AbortSignal,
  run: () => Promise<T>,
): Promise<T> {
  await new Promise<void>((begin) => {
    waiting.push({ of, begin });
    next();
  });
  try {
    signal.throwIfAborted();
    return await run();
  } finally {
    const left = (running.get(of) ?? 1) - 1;
    if (left > 0) running.set(of, left);
    else running.delete(of);
    next();
  }
}
