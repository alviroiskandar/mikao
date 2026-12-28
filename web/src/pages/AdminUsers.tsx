import { Administration, Pager } from "../Administration";
import { Link } from "../Link";
import type { AdminUsers as Data } from "../pagedata.gen";
import { Time } from "../Time";

export function AdminUsers({ data }: { data: Data }) {
  const { items, next } = data.users;
  return (
    <Administration section="/admin/users">
      <h1>Users</h1>
      <p>
        <Link href="/admin/users/new">New user</Link>
      </p>
      {items.length === 0 ? (
        <p>There are no users here that you can manage.</p>
      ) : (
        <div className="table">
          <table>
            <thead>
              <tr>
                <th scope="col">Name</th>
                <th scope="col">Role</th>
                <th scope="col">State</th>
                <th scope="col">Second login step</th>
                <th scope="col">Created</th>
              </tr>
            </thead>
            <tbody>
              {items.map((user) => (
                <tr key={user.id}>
                  <td>
                    <Link href={`/admin/users/${user.id}`}>{user.name}</Link>
                  </td>
                  <td>{user.role}</td>
                  <td>{user.disabled ? "disabled" : "enabled"}</td>
                  <td>{user.totp ? "on" : "off"}</td>
                  <td>
                    <Time value={user.createdAt} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <Pager path="/admin/users" first={data.first} next={next} />
    </Administration>
  );
}
