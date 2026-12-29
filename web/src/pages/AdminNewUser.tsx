import { UserRound, UserRoundPlus } from "lucide-react";
import { send } from "../api";
import { Field, Form, RoleField } from "../Form";
import { GeneratedPassword, type UserWithPassword } from "../GeneratedPassword";
import { Link } from "../Link";
import type { AdminNewUser as Data } from "../pagedata.gen";
import { useSecret } from "../useSecret";

const focus = (element: HTMLElement | null) => element?.focus();

export function AdminNewUser({ data }: { data: Data }) {
  const [created, setCreated] = useSecret<UserWithPassword>();
  return (
    <>
      <h1>New user</h1>
      {created && (
        // It takes the focus, which was in the form that is gone.
        <section ref={focus} tabIndex={-1} aria-label="The new user">
          <p>{created.name} is created.</p>
          <GeneratedPassword {...created} />
          <p>
            <Link className="button" href={`/admin/users/${created.id}`}>
              <UserRound />
              Go to {created.name}
            </Link>
          </p>
        </section>
      )}
      {!created && (
        <Form
          label="Create user"
          icon={<UserRoundPlus />}
          submit={async (values) =>
            setCreated(
              await send<UserWithPassword>("POST", "/admin/users", {
                name: values.get("name"),
                role: values.get("role"),
              }),
            )
          }
        >
          <Field
            label="Name"
            name="name"
            autoComplete="off"
            hint="1 to 32 letters (a-z), digits, dots, hyphens and underscores."
          />
          <RoleField label="Role" roles={data.roles} />
          <p>mikao makes up a password and shows it afterwards.</p>
        </Form>
      )}
    </>
  );
}
