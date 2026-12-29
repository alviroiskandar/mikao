import { count } from "../notes/Poll";
import type { HeldBack } from "../pagedata.gen";

/** Says what the server keeps out of the list, or nothing if that is nothing. */
export function saysHeldBack({
  users,
  notifications,
  others,
}: HeldBack): string {
  const all: string[] = [];
  if (users === null || notifications === null) {
    all.push("The server did not say whether it holds notifications back.");
  } else if (users > 0) {
    all.push(
      `The server holds back ${count(notifications, "notification")} from ${count(users, "user")}, as the settings of the account say. They are not in this list.`,
    );
  }
  if (others) {
    all.push(
      "By the settings of the account, it also holds back other kinds, such as follows and favourites. It does not say how many.",
    );
  }
  return all.join(" ");
}
