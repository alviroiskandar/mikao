import type { Permission, Permissions } from "./pagedata.gen";

/** What mikao needs each permission for; docs/design section 4. */
const uses: Record<Permission, string> = {
  "read:account": "see the account and its timelines",
  "read:following": "see follow requests",
  "read:notifications": "see notifications",
  "write:drive": "upload files",
  "write:following": "follow and unfollow",
  "write:notes": "post, renote and delete notes",
  "write:notifications": "mark notifications as read",
  "write:reactions": "react to notes",
  "write:votes": "vote in polls",
};

/** Every permission that an access token for mikao should have. */
export const permissions = Object.keys(uses) as Permission[];

/** Says what an access token does not allow, or nothing if all is well. */
export function PermissionProblems({ missing, unknown }: Permissions) {
  return (
    <>
      {missing.length > 0 && (
        <>
          <p>The access token does not allow mikao to:</p>
          <List of={missing} />
        </>
      )}
      {unknown.length > 0 && (
        <>
          <p>
            The server did not tell whether mikao may do this. Check the account
            again later.
          </p>
          <List of={unknown} />
        </>
      )}
    </>
  );
}

function List({ of }: { of: Permission[] }) {
  return (
    <ul>
      {of.map((permission) => (
        <li key={permission}>
          {uses[permission]} <small>({permission})</small>
        </li>
      ))}
    </ul>
  );
}
