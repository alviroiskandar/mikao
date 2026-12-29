import { UserRoundPlus } from "lucide-react";
import { Link } from "../Link";
import { Pager } from "../Pager";
import type { AdminUsers as Data } from "../pagedata.gen";
import { State } from "../State";
import { Table } from "../Table";
import { Time } from "../Time";

export function AdminUsers({ data }: { data: Data }) {
  const { items, next } = data.users;
  return (
    <>
      <div className="page-head">
        <h1>Users</h1>
        <Link className="button main-button" href="/admin/users/new">
          <UserRoundPlus />
          New user
        </Link>
      </div>
      {items.length === 0 ? (
        <p>There are no users here that you can manage.</p>
      ) : (
        <Table
          columns={["Name", "Role", "State", "Second login step", "Created"]}
          rows={items.map((user) => ({
            key: user.id,
            cells: [
              <Link key="name" href={`/admin/users/${user.id}`}>
                {user.name}
              </Link>,
              user.role,
              <State key="state" good={!user.disabled}>
                {user.disabled ? "disabled" : "enabled"}
              </State>,
              user.totp ? "on" : "off",
              <Time key="created" value={user.createdAt} />,
            ],
          }))}
        />
      )}
      <Pager path="/admin/users" first={data.first} next={next} />
    </>
  );
}
