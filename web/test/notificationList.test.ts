import { expect, test } from "vitest";

import {
  listOf,
  type NotificationList,
  withArrived,
  withNewer,
} from "../src/notifications/list";
import type { Notification, Notifications } from "../src/pagedata.gen";

const item = (id: string): Notification => ({
  id,
  createdAt: "2026-12-28T08:00:00Z",
  type: "test",
  misskeyType: "test",
  by: [],
  note: null,
  subject: "",
  text: "",
});
const pageOf = (ids: string[]) => ({
  items: ids.map(item),
  next: null,
  newest: ids[0] ?? null,
});
const dataOf = (ids: string[]): Notifications => ({
  first: true,
  notifications: { ...pageOf(ids), unread: 1, followRequests: false },
});
const ids = ({ items }: NotificationList) => items.map(({ id }) => id);

test.each([
  ["letters", ["a8", "a9", "aa", "ab"]],
  ["numbers that get longer", ["8", "9", "10", "11"]],
])("new notifications come first whose ids are %s", (_, [a, b, c, d]) => {
  const [first, second, third, fourth] = [a, b, c, d] as [
    string,
    string,
    string,
    string,
  ];
  const list = listOf(dataOf([second, first]));
  const newer = withNewer(list, pageOf([third]), second);
  expect(ids(newer)).toEqual([third, second, first]);
  expect(newer.newest).toBe(third);

  // One has arrived while the others were asked for.
  const arrived = withArrived(list, [item(third), item(fourth)]);
  expect(ids(arrived)).toEqual([fourth, third, second, first]);
  const both = withNewer(arrived, pageOf([third]), second);
  expect(ids(both)).toEqual([fourth, third, second, first]);
  expect(both.newest).toBe(fourth);
  // What is there already does not come twice.
  expect(ids(withArrived(both, [item(second)]))).toEqual(ids(both));
});
